// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package mqtt

import "testing"

func TestParseMoisture(t *testing.T) {
	tests := []struct {
		topic, payload string
		id             int64
		value          float64
		ok             bool
	}{
		{"irrigation/moisture/zone/3", "44", 3, 44, true},
		{"irrigation/moisture/zone/3", "0", 3, 0, true},
		{"irrigation/moisture/zone/3", " 37.5%", 3, 37.5, true},
		{"irrigation/moisture/zone/3", "abc", 0, 0, false},
		{"irrigation/moisture/zone/3", "", 0, 0, false},
		{"irrigation/moisture/zone/x", "44", 0, 0, false},
		{"irrigation/moisture/zone/0", "44", 0, 0, false},
		{"irrigation/moisture/zone/3/x", "44", 0, 0, false},
		{"other/moisture/zone/3", "44", 0, 0, false},
		{"irrigation/command/zone/3", "44", 0, 0, false},
	}
	for _, tc := range tests {
		id, v, ok := ParseMoisture("irrigation", Message{Topic: tc.topic, Payload: []byte(tc.payload)})
		if ok != tc.ok || (ok && (id != tc.id || v != tc.value)) {
			t.Errorf("ParseMoisture(%q, %q) = %d %v %v", tc.topic, tc.payload, id, v, ok)
		}
	}
	// Base topics with several levels.
	if id, v, ok := ParseMoisture("home/garden", Message{Topic: "home/garden/moisture/zone/12", Payload: []byte("55")}); !ok || id != 12 || v != 55 {
		t.Errorf("nested base: %d %v %v", id, v, ok)
	}
}

func TestParseCommand(t *testing.T) {
	tests := []struct {
		topic, payload string
		id             int64
		cmd            string
		ok             bool
	}{
		{"irrigation/command/zone/2", "start", 2, "start", true},
		{"irrigation/command/zone/2", "STOP", 2, "stop", true},
		{"irrigation/command/zone/2", "restart", 2, "restart", false},
		{"irrigation/command/zone/a", "start", 0, "", false},
		{"irrigation/moisture/zone/2", "start", 0, "", false},
	}
	for _, tc := range tests {
		id, cmd, ok := ParseCommand("irrigation", Message{Topic: tc.topic, Payload: []byte(tc.payload)})
		if ok != tc.ok || id != tc.id || cmd != tc.cmd {
			t.Errorf("ParseCommand(%q, %q) = %d %q %v", tc.topic, tc.payload, id, cmd, ok)
		}
	}
}

func TestParseSensor(t *testing.T) {
	tests := []struct {
		topic, payload string
		device         string
		value          float64
		ok             bool
	}{
		{"tele/beet/SENSOR", `{"Time":"2026-06-10T12:00:00","Moisture":41}`, "beet", 41, true},
		{"tele/beet/SENSOR", `{"Moisture":0}`, "beet", 0, true},
		{"tele/beet/SENSOR", `{"ANALOG":{"Moisture":41}}`, "", 0, false},
		{"tele/beet/SENSOR", `not json`, "", 0, false},
		{"tele/beet/STATE", `{"Moisture":41}`, "", 0, false},
		{"stat/beet/SENSOR", `{"Moisture":41}`, "", 0, false},
	}
	for _, tc := range tests {
		d, v, ok := ParseSensor(Message{Topic: tc.topic, Payload: []byte(tc.payload)})
		if ok != tc.ok || d != tc.device || v != tc.value {
			t.Errorf("ParseSensor(%q, %q) = %q %v %v", tc.topic, tc.payload, d, v, ok)
		}
	}
}

func TestSubscriptions(t *testing.T) {
	var topics []string
	for _, s := range Subscriptions("irrigation") {
		topics = append(topics, s.Topic)
	}

	want := []string{"stat/+/+", "tele/+/SENSOR", "irrigation/moisture/zone/+", "irrigation/command/zone/+"}
	if len(topics) != len(want) {
		t.Fatalf("subscriptions %v", topics)
	}

	for i := range want {
		if topics[i] != want[i] {
			t.Errorf("subscriptions %v, want %v", topics, want)
		}
	}
}

func TestSubscriptionsWithoutMoisture(t *testing.T) {
	subs := subscriptions("garden", false)
	if len(subs) != 2 || subs[0].Topic != "stat/+/+" || subs[1].Topic != "garden/command/zone/+" {
		t.Fatalf("subscriptions without moisture: %+v", subs)
	}
}
