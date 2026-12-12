// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

func loxone(t *testing.T, h http.HandlerFunc) (*Loxone, Zone) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cfg := appconfig.Loxone{Host: strings.TrimPrefix(srv.URL, "http://"), Username: "u", Password: "p"}
	return &Loxone{Config: func() appconfig.Loxone { return cfg }, Timeout: 200 * time.Millisecond},
		Zone{ID: 1, Name: "Rasen", Method: "loxone", LoxoneOutput: "VI_1"}
}

func TestLoxoneSuccess(t *testing.T) {
	var path string
	l, z := loxone(t, func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "u" || p != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		path = r.URL.Path
		w.Write([]byte(`<LL control="dev/sps/io/VI_1/1" value="1" Code="200"/>`))
	})
	res, err := l.Switch(context.Background(), z, true)
	if err != nil || res.Feedback != NoFeedback {
		t.Fatalf("Switch = %+v, %v", res, err)
	}
	if path != "/dev/sps/io/VI_1/1" {
		t.Fatalf("path %q", path)
	}
}

func TestLoxoneFailures(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"http 500": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
		"http 401": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) },
		"code 500": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`<LL control="dev/sps/io/VI_1/1" value="0" Code="500"/>`))
		},
		"timeout": func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			l, z := loxone(t, h)
			if _, err := l.Switch(context.Background(), z, true); err == nil {
				t.Fatal("no error")
			} else if NotSent(err) {
				t.Fatalf("%v counted as not sent", err)
			}
		})
	}
}

func TestLoxoneNotSent(t *testing.T) {
	l, z := loxone(t, func(w http.ResponseWriter, r *http.Request) { t.Error("request sent") })
	z.LoxoneOutput = ""
	if _, err := l.Switch(context.Background(), z, true); !errors.Is(err, ErrNoTarget) {
		t.Fatalf("without output: %v", err)
	}
	l.Config = func() appconfig.Loxone { return appconfig.Loxone{} }
	z.LoxoneOutput = "VI_1"
	if _, err := l.Switch(context.Background(), z, true); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("without host: %v", err)
	}
}

// fakePub is a broker connection; device, if set, answers published
// commands like a Tasmota device.
type fakePub struct {
	mu        sync.Mutex
	connected bool
	err       error
	msgs      []pubMsg
	device    func(topic string, payload []byte)
}

type pubMsg struct {
	Topic   string
	Payload string
	QoS     byte
	Retain  bool
}

func (p *fakePub) Connected() bool { return p.connected }

func (p *fakePub) Publish(_ context.Context, topic string, payload []byte, qos byte, retain bool) error {
	p.mu.Lock()
	p.msgs = append(p.msgs, pubMsg{topic, string(payload), qos, retain})
	dev, err := p.device, p.err
	p.mu.Unlock()
	if err != nil {
		return err
	}
	if dev != nil {
		go dev(topic, payload)
	}
	return nil
}

func tasmota(answer func(hub *FeedbackHub, topic string, payload []byte)) (*Tasmota, *fakePub) {
	hub := NewFeedbackHub()
	pub := &fakePub{connected: true}
	if answer != nil {
		pub.device = func(topic string, payload []byte) { answer(hub, topic, payload) }
	}
	return &Tasmota{Pub: pub, Feedback: hub, Timeout: 100 * time.Millisecond}, pub
}

func echo(hub *FeedbackHub, topic string, payload []byte) {
	// Like Tasmota: RESULT, then stat/<topic>/POWER<n>.
	parts := strings.Split(topic, "/")
	b, _ := json.Marshal(map[string]string{parts[2]: string(payload)})
	for _, r := range ParseStat("stat/"+parts[1]+"/RESULT", b) {
		hub.Report(r)
	}
}

func TestTasmotaConfirmed(t *testing.T) {
	ta, pub := tasmota(echo)
	z := Zone{ID: 3, Method: "tasmota", TasmotaTopic: "garden", TasmotaRelay: 2}
	res, err := ta.Switch(context.Background(), z, true)
	if err != nil || res.Feedback != Confirmed {
		t.Fatalf("Switch = %+v, %v", res, err)
	}
	want := pubMsg{"cmnd/garden/POWER2", "ON", 1, false}
	if len(pub.msgs) != 1 || pub.msgs[0] != want {
		t.Fatalf("published %+v, want %+v", pub.msgs, want)
	}
}

func TestTasmotaUnconfirmed(t *testing.T) {
	ta, _ := tasmota(nil) // silent device
	res, err := ta.Switch(context.Background(), Zone{TasmotaTopic: "silent"}, false)
	if err != nil || res.Feedback != Unconfirmed {
		t.Fatalf("Switch = %+v, %v; want unconfirmed", res, err)
	}
}

func TestTasmotaOppositeState(t *testing.T) {
	ta, _ := tasmota(func(hub *FeedbackHub, topic string, _ []byte) {
		hub.Report(Report{Device: "stuck", Relay: 1, On: false})
	})
	if _, err := ta.Switch(context.Background(), Zone{TasmotaTopic: "stuck"}, true); err == nil {
		t.Fatal("device reporting OFF after ON: no error")
	}
}

func TestTasmotaOtherRelayIgnored(t *testing.T) {
	ta, _ := tasmota(func(hub *FeedbackHub, topic string, _ []byte) {
		hub.Report(Report{Device: "garden", Relay: 1, On: true})
	})
	res, err := ta.Switch(context.Background(), Zone{TasmotaTopic: "garden", TasmotaRelay: 2}, true)
	if err != nil || res.Feedback != Unconfirmed {
		t.Fatalf("Switch = %+v, %v; want unconfirmed", res, err)
	}
}

func TestTasmotaErrors(t *testing.T) {
	ta, pub := tasmota(nil)
	if _, err := ta.Switch(context.Background(), Zone{}, true); !errors.Is(err, ErrNoTarget) || !NotSent(err) {
		t.Fatalf("no topic: %v", err)
	}
	pub.err = errors.New("broker gone")
	if _, err := ta.Switch(context.Background(), Zone{TasmotaTopic: "x"}, true); err == nil || NotSent(err) {
		t.Fatalf("publish error: %v", err)
	}
	pub.connected = false
	if _, err := ta.Switch(context.Background(), Zone{TasmotaTopic: "x"}, true); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("not connected: %v", err)
	}
}

func TestParseStat(t *testing.T) {
	tests := []struct {
		topic, payload string
		want           []Report
	}{
		{"stat/garden/POWER", "ON", []Report{{"garden", 1, true}}},
		{"stat/garden/POWER3", "OFF", []Report{{"garden", 3, false}}},
		{"stat/garden/POWER2", "1", []Report{{"garden", 2, true}}},
		{"stat/garden/RESULT", `{"POWER2":"ON"}`, []Report{{"garden", 2, true}}},
		{"stat/garden/RESULT", `{"POWER":"OFF","Dimmer":30}`, []Report{{"garden", 1, false}}},
		{"stat/garden/RESULT", `{"Time":"x"}`, nil},
		{"stat/garden/RESULT", `not json`, nil},
		{"stat/garden/POWER1", "TOGGLE", nil},
		{"stat/garden/STATUS", "ON", nil},
		{"tele/garden/POWER1", "ON", nil},
		{"stat/a/b/POWER1", "ON", nil},
	}
	for _, tt := range tests {
		got := ParseStat(tt.topic, []byte(tt.payload))
		if !slices.Equal(got, tt.want) {
			t.Errorf("ParseStat(%q, %q) = %v, want %v", tt.topic, tt.payload, got, tt.want)
		}
	}
}

func TestSetUnknownMethod(t *testing.T) {
	s := Set{}
	if _, err := s.Switch(context.Background(), Zone{Method: "zigbee"}, true); !errors.Is(err, ErrUnknownMethod) || !NotSent(err) {
		t.Fatalf("unknown method: %v", err)
	}
}
