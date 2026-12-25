// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":3000" || cfg.WSPort != 3001 || cfg.DBPath != "/data/irrigation.db" ||
		cfg.ConfigFile != "/data/config.json" || cfg.Timezone.String() != "Europe/Vienna" ||
		cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 10*time.Second ||
		cfg.MaxRequestBytes != DefaultMaxRequestBytes || cfg.ExportDir != "/data/exports" || cfg.DatabaseReset {
		t.Errorf("defaults %+v", cfg)
	}
	if cfg.Loxone.Host != "" || cfg.MQTT.Enabled || cfg.MQTT.Broker != "" || cfg.MQTT.BaseTopic != DefaultMQTTBaseTopic {
		t.Errorf("device defaults %+v", cfg)
	}
}

func TestLoadValues(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		EnvListenAddr:      "127.0.0.1:8000",
		EnvWSPort:          "8001",
		EnvDBPath:          "/tmp/x.db",
		EnvConfigFile:      "/tmp/c.json",
		EnvTimezone:        "UTC",
		EnvLogLevel:        "debug",
		EnvShutdownTimeout: "3s",
		EnvExportDir:       "/tmp/exports",
		EnvDatabaseReset:   "true",
		EnvLoxoneHost:      "https://lox.example.org:8443",
		EnvLoxoneUsername:  "irrigation",
		EnvLoxonePassword:  "lox-secret",
		EnvMQTTEnabled:     "true",
		EnvMQTTBroker:      "mqtts://broker.example.org:8883",
		EnvMQTTUsername:    "irrigation",
		EnvMQTTPassword:    "mqtt-secret",
		EnvMQTTBaseTopic:   "garden/irrigation",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:8000" || cfg.WSPort != 8001 || cfg.DBPath != "/tmp/x.db" ||
		cfg.ConfigFile != "/tmp/c.json" || cfg.Timezone != time.UTC || cfg.LogLevel != slog.LevelDebug ||
		cfg.ShutdownTimeout != 3*time.Second || cfg.ExportDir != "/tmp/exports" || !cfg.DatabaseReset {
		t.Errorf("values %+v", cfg)
	}
	if cfg.Loxone.Host != "https://lox.example.org:8443" || cfg.Loxone.Username != "irrigation" ||
		cfg.Loxone.Password != "lox-secret" || !cfg.MQTT.Enabled || cfg.MQTT.Broker != "mqtts://broker.example.org:8883" ||
		cfg.MQTT.Username != "irrigation" || cfg.MQTT.Password != "mqtt-secret" || cfg.MQTT.BaseTopic != "garden/irrigation" {
		t.Errorf("device settings %+v", cfg)
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := Load(env(map[string]string{
		EnvListenAddr:      "3000",
		EnvWSPort:          "70000",
		EnvTimezone:        "Mars/Olympus",
		EnvLogLevel:        "loud",
		EnvShutdownTimeout: "-1s",
		EnvMaxRequestBytes: "10",
		EnvDatabaseReset:   "maybe",
		EnvLoxoneHost:      "lox:80",
		EnvLoxoneUsername:  "user",
		EnvMQTTEnabled:     "true",
		EnvMQTTBroker:      "not a url",
		EnvMQTTBaseTopic:   "garden/#",
	}))
	if err == nil {
		t.Fatal("invalid configuration accepted")
	}

	// Every error is reported at once.
	for _, name := range []string{EnvListenAddr, EnvWSPort, EnvTimezone, EnvLogLevel, EnvShutdownTimeout, EnvMaxRequestBytes,
		EnvDatabaseReset, EnvLoxoneHost, EnvLoxonePassword, EnvMQTTEnabled, EnvMQTTBroker, EnvMQTTBaseTopic} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %s: %v", name, err)
		}
	}

	if strings.Contains(err.Error(), "not a url") || strings.Contains(err.Error(), "secret") {
		t.Errorf("validation error leaks setting values: %v", err)
	}
}

func TestLoadRejectsInvalidMQTTEnabled(t *testing.T) {
	_, err := Load(env(map[string]string{EnvMQTTEnabled: "yes"}))
	if err == nil || !strings.Contains(err.Error(), EnvMQTTEnabled) {
		t.Fatalf("invalid MQTT enabled value: %v", err)
	}
}

func TestLoadValidatesLoxoneHost(t *testing.T) {
	for _, host := range []string{
		"loxone", "loxone:80", "https://loxone.example.org:8443",
		"[::1]", "[::1]:8080", "http://[::1]:8080/",
	} {
		t.Run(host, func(t *testing.T) {
			_, err := Load(env(map[string]string{
				EnvLoxoneHost: host, EnvLoxoneUsername: "user", EnvLoxonePassword: "password",
			}))
			if err != nil {
				t.Fatalf("valid host rejected: %v", err)
			}
		})
	}
	for _, host := range []string{
		"loxone:", "loxone:0", "loxone:65536", "loxone:invalid",
		"https://user@loxone", "https://loxone/path", "http://loxone?query=1",
	} {
		t.Run(host, func(t *testing.T) {
			_, err := Load(env(map[string]string{
				EnvLoxoneHost: host, EnvLoxoneUsername: "user", EnvLoxonePassword: "password",
			}))
			if err == nil || !strings.Contains(err.Error(), EnvLoxoneHost) {
				t.Fatalf("invalid host accepted: %v", err)
			}
		})
	}
}

func TestLoadAppriseURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                                     "",
		"http://apprise:8000":                  "http://apprise:8000/notify",
		"http://apprise:8000/":                 "http://apprise:8000/notify",
		"https://apprise.lan/notify/key?tag=a": "https://apprise.lan/notify/key?tag=a",
	} {
		cfg, err := Load(env(map[string]string{EnvAppriseURL: in}))
		if err != nil || cfg.AppriseURL != want {
			t.Errorf("%q: %+v, %v", in, cfg, err)
		}
	}
	for _, in := range []string{"apprise:8000", "mailto://user:secret@relay", "http://", "http://apprise:99999"} {
		if _, err := Load(env(map[string]string{EnvAppriseURL: in})); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", in, err)
		}
	}
}
