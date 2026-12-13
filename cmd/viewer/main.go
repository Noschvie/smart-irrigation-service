// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Command viewer is the web GUI of Smart Irrigation (Smart Irrigation
// Viewer, docs/WEB-GUI-SPEZIFIKATION.md). It runs in its own container in
// front of the Go backend and signs users in with Keycloak.
//
// Usage:
//
//	viewer              run the viewer
//	viewer healthcheck  check /healthz of a running viewer (exit 0 or 1)
//	viewer version      print the version
//
// Operating parameters come from environment variables IRRIGATION_* (see
// package internal/viewer/config). The viewer does not start with an
// invalid configuration and names every wrong variable in the log.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// The distroless image has no time zone database.
	_ "time/tzdata"

	"github.com/Noschvie/smart-irrigation-service/internal/logsplit"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/config"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/web"
)

// version is set at build time: -ldflags "-X main.version=2026.12.09".
var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(version)
			return
		case "healthcheck":
			os.Exit(healthcheck())
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q (version, healthcheck)\n", os.Args[1])
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		slog.Error("viewer stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	// JSON from the first line on, also for configuration errors: ERROR and
	// above on stderr, the rest on stdout (#95).
	level := new(slog.LevelVar)
	logger := slog.New(logsplit.NewJSONHandler(os.Stdout, os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	cfg, err := config.FromEnvironment()
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	level.Set(cfg.LogLevel)
	oidcManager, err := auth.NewOIDCManager(context.Background(), auth.OIDCConfig{
		IssuerURL:    cfg.OIDC.IssuerURL,
		InternalURL:  cfg.OIDC.InternalURL,
		ClientID:     cfg.OIDC.ClientID,
		ClientSecret: cfg.OIDC.ClientSecret,
		CallbackURL:  cfg.OIDC.CallbackURL,
		BasePath:     cfg.BasePath,
		CookieSecure: cfg.OIDC.CookieSecure,
	})
	if err != nil {
		return fmt.Errorf("initialize Keycloak sign-in: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	handler := web.NewHandler(web.Dependencies{
		Auth:         oidcManager,
		SignIn:       oidcManager,
		BasePath:     cfg.BasePath,
		BackendURL:   cfg.BackendURL,
		BackendWSURL: cfg.BackendWSURL,
		CookieSecure: cfg.OIDC.CookieSecure,
		Version:      version,
		Logger:       logger,
	})
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errs := make(chan error, 1)
	go func() {
		logger.Info("Smart Irrigation Viewer started",
			"version", version, "addr", cfg.ListenAddr, "basePath", cfg.BasePath,
			"backend", cfg.BackendURL, "backendWS", cfg.BackendWSURL, "oidc", cfg.OIDC.String(),
			"signIn", "Keycloak OIDC")
		errs <- server.ListenAndServe()
	}()

	select {
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}
	return nil
}

// healthcheck is the Docker health check of the distroless image (no shell,
// no wget): GET /healthz of the running viewer on the local port.
func healthcheck() int {
	addr := os.Getenv(config.EnvListenAddr)
	if addr == "" {
		addr = config.DefaultListenAddr
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid "+config.EnvListenAddr+":", err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "unhealthy:", resp.Status)
		return 1
	}
	return 0
}
