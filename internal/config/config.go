// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package config reads operating and device connection settings from
// environment variables with the prefix IRRIGATION_.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

// Environment variables read by Load.
const (
	EnvListenAddr        = "IRRIGATION_LISTEN_ADDR"
	EnvWSPort            = "IRRIGATION_WS_PORT"
	EnvDBPath            = "IRRIGATION_DB_PATH"
	EnvConfigFile        = "IRRIGATION_CONFIG_FILE"
	EnvTimezone          = "IRRIGATION_TIMEZONE"
	EnvLogLevel          = "IRRIGATION_LOG_LEVEL"
	EnvShutdownTimeout   = "IRRIGATION_SHUTDOWN_TIMEOUT"
	EnvReadHeaderTimeout = "IRRIGATION_HTTP_READ_HEADER_TIMEOUT"
	EnvIdleTimeout       = "IRRIGATION_HTTP_IDLE_TIMEOUT"
	EnvMaxRequestBytes   = "IRRIGATION_MAX_REQUEST_BYTES"
	EnvExportDir         = "IRRIGATION_EXPORT_DIR"
	EnvDatabaseReset     = "IRRIGATION_DATABASE_RESET"
	EnvLoxoneHost        = "IRRIGATION_LOXONE_HOST"
	EnvLoxoneUsername    = "IRRIGATION_LOXONE_USERNAME"
	EnvLoxonePassword    = "IRRIGATION_LOXONE_PASSWORD"
	EnvMQTTEnabled       = "IRRIGATION_MQTT_ENABLED"
	EnvMQTTBroker        = "IRRIGATION_MQTT_BROKER"
	EnvMQTTUsername      = "IRRIGATION_MQTT_USERNAME"
	EnvMQTTPassword      = "IRRIGATION_MQTT_PASSWORD"
	EnvMQTTBaseTopic     = "IRRIGATION_MQTT_BASE_TOPIC"
	EnvAppriseURL        = "IRRIGATION_APPRISE_URL"
)

// Defaults match the container layout: one writable volume at /data.
const (
	DefaultListenAddr      = ":3000"
	DefaultWSPort          = 3001
	DefaultDBPath          = "/data/irrigation.db"
	DefaultConfigFile      = "/data/config.json"
	DefaultTimezone        = "Europe/Vienna"
	DefaultMaxRequestBytes = 10 << 20
	DefaultExportDir       = "/data/exports"
	DefaultMQTTBaseTopic   = "irrigation"
)

// Config holds the operating parameters.
type Config struct {
	// ListenAddr is the address of the HTTP server (REST API).
	ListenAddr string
	// WSPort is the port of the WebSocket server, reported by
	// GET /api/config/ws-port.
	WSPort int
	// DBPath is the SQLite database file.
	DBPath string
	// ConfigFile is read only for one-time migration of legacy settings.
	ConfigFile string
	// Timezone is the one time zone of schedules, the daily check, the
	// current month and the log lines (E-08).
	Timezone *time.Location
	// LogLevel is the minimum level of log records.
	LogLevel slog.Level
	// ShutdownTimeout is how long open requests may run after SIGTERM.
	ShutdownTimeout time.Duration
	// ReadHeaderTimeout and IdleTimeout of the HTTP server.
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	// MaxRequestBytes limits request bodies.
	MaxRequestBytes int64
	// ExportDir receives the files of POST /api/backup/export.
	ExportDir string
	// DatabaseReset enables POST /api/database/reset (off: 404, as the
	// Node backend in production).
	DatabaseReset bool
	// Loxone and MQTT are runtime-only device settings from the environment;
	// they are never read from or written to the application JSON file.
	Loxone appconfig.Loxone
	MQTT   appconfig.MQTT
	// AppriseURL is the notify address of the Apprise API server (#116);
	// empty: no notifications.
	AppriseURL string
}

// Load reads and validates the configuration. All errors are reported
// together.
func Load(getenv func(string) string) (*Config, error) {
	var errs []error
	get := func(name, def string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return def
	}
	duration := func(name string, def time.Duration) time.Duration {
		v := get(name, "")
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("%s: %q is not a positive duration", name, v))
			return def
		}
		return d
	}

	cfg := &Config{
		ListenAddr:        get(EnvListenAddr, DefaultListenAddr),
		DBPath:            get(EnvDBPath, DefaultDBPath),
		ConfigFile:        get(EnvConfigFile, DefaultConfigFile),
		ExportDir:         get(EnvExportDir, DefaultExportDir),
		ShutdownTimeout:   duration(EnvShutdownTimeout, 10*time.Second),
		ReadHeaderTimeout: duration(EnvReadHeaderTimeout, 10*time.Second),
		IdleTimeout:       duration(EnvIdleTimeout, 120*time.Second),
	}

	cfg.Loxone = appconfig.Loxone{
		Host:     strings.TrimSpace(getenv(EnvLoxoneHost)),
		Username: strings.TrimSpace(getenv(EnvLoxoneUsername)),
		Password: getenv(EnvLoxonePassword),
	}
	if cfg.Loxone.Host != "" || cfg.Loxone.Username != "" || cfg.Loxone.Password != "" {
		if cfg.Loxone.Host == "" || cfg.Loxone.Username == "" || cfg.Loxone.Password == "" {
			errs = append(errs, fmt.Errorf("%s, %s and %s must all be set when configuring Loxone",
				EnvLoxoneHost, EnvLoxoneUsername, EnvLoxonePassword))
		} else if !validLoxoneHost(cfg.Loxone.Host) {
			errs = append(errs, fmt.Errorf("%s must be a hostname, host:port, or HTTP(S) URL", EnvLoxoneHost))
		}
	}

	cfg.MQTT = appconfig.MQTT{
		Broker:    strings.TrimSpace(getenv(EnvMQTTBroker)),
		Username:  strings.TrimSpace(getenv(EnvMQTTUsername)),
		Password:  getenv(EnvMQTTPassword),
		BaseTopic: get(EnvMQTTBaseTopic, DefaultMQTTBaseTopic),
	}
	if v := get(EnvMQTTEnabled, "false"); v != "" {
		enabled, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not true or false", EnvMQTTEnabled, v))
		} else {
			cfg.MQTT.Enabled = enabled
		}
	}
	if cfg.MQTT.Enabled && !validMQTTBroker(cfg.MQTT.Broker) {
		errs = append(errs, fmt.Errorf("%s must be a valid mqtt(s), tcp, ssl, or ws(s) URL when %s is true",
			EnvMQTTBroker, EnvMQTTEnabled))
	}
	if strings.ContainsAny(cfg.MQTT.BaseTopic, "+#\x00") {
		errs = append(errs, fmt.Errorf("%s must be a publishable MQTT topic prefix without wildcards", EnvMQTTBaseTopic))
	}

	if v := get(EnvAppriseURL, ""); v != "" {
		// The value is not repeated: it may hold credentials.
		if u, ok := appriseURL(v); ok {
			cfg.AppriseURL = u
		} else {
			errs = append(errs, fmt.Errorf("%s must be an HTTP(S) URL such as http://apprise:8000", EnvAppriseURL))
		}
	}

	if _, port, err := net.SplitHostPort(cfg.ListenAddr); err != nil || port == "" {
		errs = append(errs, fmt.Errorf("%s: %q is not host:port", EnvListenAddr, cfg.ListenAddr))
	}

	cfg.WSPort = DefaultWSPort
	if v := get(EnvWSPort, ""); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("%s: %q is not a port", EnvWSPort, v))
		} else {
			cfg.WSPort = p
		}
	}

	tz := get(EnvTimezone, DefaultTimezone)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: unknown time zone %q", EnvTimezone, tz))
		loc = time.UTC
	}
	cfg.Timezone = loc

	if v := get(EnvLogLevel, "info"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not debug, info, warn or error", EnvLogLevel, v))
		}
	}

	cfg.MaxRequestBytes = DefaultMaxRequestBytes
	if v := get(EnvMaxRequestBytes, ""); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1<<20 {
			errs = append(errs, fmt.Errorf("%s: %q is not a number of at least 1048576", EnvMaxRequestBytes, v))
		} else {
			cfg.MaxRequestBytes = n
		}
	}

	if v := get(EnvDatabaseReset, ""); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %q is not true or false", EnvDatabaseReset, v))
		}
		cfg.DatabaseReset = b
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

// appriseURL checks the address of the Apprise API server; without a path
// it becomes the address of its stateless notify endpoint.
func appriseURL(v string) (string, bool) {
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !validHostPort(u.Host) || u.Fragment != "" {
		return "", false
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/notify"
	}
	return u.String(), true
}

func validMQTTBroker(broker string) bool {
	u, err := url.Parse(broker)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "mqtt", "mqtts", "tcp", "ssl", "ws", "wss":
		return true
	default:
		return false
	}
}

func validLoxoneHost(host string) bool {
	if strings.Contains(host, "://") {
		u, err := url.Parse(host)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
			u.Host == "" || u.User != nil || u.Path != "" && u.Path != "/" ||
			u.RawQuery != "" || u.Fragment != "" {
			return false
		}
		return validHostPort(u.Host)
	}
	if strings.ContainsAny(host, "/?#@") {
		return false
	}
	return validHostPort(host)
}

func validHostPort(host string) bool {
	u, err := url.Parse("http://" + host)
	if err != nil || u.Host == "" || u.User != nil || u.Hostname() == "" {
		return false
	}
	if strings.HasSuffix(host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return true
}
