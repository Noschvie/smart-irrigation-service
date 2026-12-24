// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Reading the backend for server-rendered views (O-52). Nothing is cached:
// zone and valve states are safety relevant, and the backend caches the
// weather itself.

// maxBackendBody limits a backend answer that the viewer decodes.
const maxBackendBody = 4 << 20

// backendClient never follows redirects: the backend sends none.
var backendClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// backendEndpoint returns the URL of a backend path; the configured URL
// must be a plain HTTP(S) origin.
func backendEndpoint(backendURL, path string) (string, error) {
	target, err := url.Parse(backendURL)
	if err != nil || target.Host == "" || target.User != nil ||
		(target.Scheme != "http" && target.Scheme != "https") ||
		target.RawQuery != "" || target.ForceQuery || target.Fragment != "" ||
		strings.ContainsAny(backendURL, "?#") ||
		(target.Path != "" && target.Path != "/") {
		return "", errors.New("backend URL must be an HTTP(S) origin")
	}
	target.Path = path
	return target.String(), nil
}

// readBackend decodes the JSON answer of GET path into out.
func (h *handler) readBackend(ctx context.Context, path string, out any) error {
	target, err := backendEndpoint(h.BackendURL, path)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	response, err := backendClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("GET %s: status %d", path, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBackendBody))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

// lenient decodes a JSON value that may be missing, null or, in old
// databases, of another type: OK is false then, and the rest of the answer
// stays usable.
type lenient[T any] struct {
	V  T
	OK bool
}

func (l *lenient[T]) UnmarshalJSON(data []byte) error {
	var value *T
	if err := json.Unmarshal(data, &value); err != nil || value == nil {
		*l = lenient[T]{}
		return nil
	}
	*l = lenient[T]{V: *value, OK: true}
	return nil
}

// flag is a boolean that the backend writes as true, 1 or "1".
type flag bool

func (f *flag) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true", "1", `"1"`:
		*f = true
	default:
		*f = false
	}
	return nil
}

// flight shares one running retrieval between all requests that ask for the
// same value. A caller may stop waiting; the retrieval goes on, because the
// backend counts a cancelled weather request as a failure of the provider.
type flight[T any] struct {
	timeout time.Duration
	fetch   func(context.Context) (T, error)

	mu      sync.Mutex
	current *flightCall[T]
}

type flightCall[T any] struct {
	done  chan struct{}
	value T
	err   error
}

// get waits for the running retrieval, or starts one, until ctx ends.
func (f *flight[T]) get(ctx context.Context) (T, error) {
	f.mu.Lock()
	call := f.current
	if call == nil {
		call = &flightCall[T]{done: make(chan struct{})}
		f.current = call
		go f.run(call)
	}
	f.mu.Unlock()

	select {
	case <-call.done:
		return call.value, call.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}

func (f *flight[T]) run(call *flightCall[T]) {
	ctx, cancel := context.WithTimeout(context.Background(), f.timeout)
	defer cancel()
	call.value, call.err = f.fetch(ctx)
	f.mu.Lock()
	f.current = nil
	f.mu.Unlock()
	close(call.done)
}
