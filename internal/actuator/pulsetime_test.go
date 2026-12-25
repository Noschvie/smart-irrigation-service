// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParsePulseTime(t *testing.T) {
	const topic = "stat/garden/RESULT"
	for _, tt := range []struct {
		topic, payload string
		want           PulseTime
		ok             bool
	}{
		{topic, `{"PulseTime1":{"Set":1000,"Remaining":0}}`, PulseTime{"garden", 1, 15 * time.Minute}, true},
		{topic, `{"PulseTime2":{"Set":0,"Remaining":0}}`, PulseTime{"garden", 2, 0}, true},
		{topic, `{"PULSETIME1":{"Set":111,"Remaining":0}}`, PulseTime{"garden", 1, 11100 * time.Millisecond}, true},
		{topic, `{"PulseTime1":{"Set":112,"Remaining":5}}`, PulseTime{"garden", 1, 12 * time.Second}, true},
		{topic, `{"PulseTime1":{"Set":64900,"Remaining":0}}`, PulseTime{"garden", 1, 18 * time.Hour}, true},
		{topic, `{"POWER1":"ON"}`, PulseTime{}, false},
		{topic, `{"PulseTime":{"Set":[0,0],"Remaining":[0,0]}}`, PulseTime{}, false},
		{topic, `{"PulseTime1":{"Remaining":0}}`, PulseTime{}, false},
		{topic, `{"PulseTime0":{"Set":1000}}`, PulseTime{}, false},
		{topic, `ON`, PulseTime{}, false},
		{"tele/garden/RESULT", `{"PulseTime1":{"Set":1000}}`, PulseTime{}, false},
		{"stat//RESULT", `{"PulseTime1":{"Set":1000}}`, PulseTime{}, false},
	} {
		if got, ok := ParsePulseTime(tt.topic, []byte(tt.payload)); got != tt.want || ok != tt.ok {
			t.Errorf("%s %s = %+v %v, want %+v %v", tt.topic, tt.payload, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPulseTimeQuery(t *testing.T) {
	ctx := context.Background()
	p := NewPulseTimes()
	pub := &fakePub{connected: true, device: func(string, []byte) {
		p.Report(PulseTime{"garden", 1, time.Minute}) // other relay
		p.Report(PulseTime{"garden", 2, 15 * time.Minute})
	}}
	got, err := p.Query(ctx, pub, "garden", 2, 5*time.Second)
	if err != nil || got != 15*time.Minute {
		t.Fatalf("Query = %s, %v", got, err)
	}
	// An empty payload only asks.
	if want := (pubMsg{"cmnd/garden/PulseTime2", "", 1, false}); len(pub.msgs) != 1 || pub.msgs[0] != want {
		t.Fatalf("published %+v, want %+v", pub.msgs, want)
	}
	if after, ok := p.Known("garden", 2); !ok || after != 15*time.Minute {
		t.Fatalf("Known = %s %v", after, ok)
	}
	if _, ok := p.Known("other", 1); ok {
		t.Fatal("unknown relay is known")
	}

	if _, err := p.Query(ctx, &fakePub{connected: true}, "garden", 1, 10*time.Millisecond); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("silent device: %v", err)
	}
	if _, err := p.Query(ctx, &fakePub{}, "garden", 1, 0); !errors.Is(err, ErrNotConnected) {
		t.Errorf("not connected: %v", err)
	}
	failed := errors.New("publish failed")
	if _, err := p.Query(ctx, &fakePub{connected: true, err: failed}, "garden", 1, 0); !errors.Is(err, failed) {
		t.Errorf("publish error: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Query(canceled, &fakePub{connected: true}, "garden", 1, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	if len(p.waiting) != 0 {
		t.Errorf("%d queries left waiting", len(p.waiting))
	}
}
