// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEnableAntigravitySetsOnlyEndpointVars(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `{"ok":true}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	env := NewMemoryEnv(map[string]string{
		"GEMINI_API_KEY": "existing-gemini-key",
		"GOOGLE_API_KEY": "existing-google-key",
	})
	ctx := &Context{
		Paths:      NewPaths(t.TempDir()),
		Env:        env,
		GatewayURL: server.URL + "/",
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	if rc := EnableAntigravity(ctx); rc != 0 {
		t.Fatalf("EnableAntigravity returned %d, want 0", rc)
	}
	for _, name := range AntigravityEndpointVars {
		if got := env.Get(name); got != server.URL {
			t.Errorf("%s = %q, want %q", name, got, server.URL)
		}
	}
	if got := env.Get("GEMINI_API_KEY"); got != "existing-gemini-key" {
		t.Errorf("GEMINI_API_KEY changed to %q", got)
	}
	if got := env.Get("GOOGLE_API_KEY"); got != "existing-google-key" {
		t.Errorf("GOOGLE_API_KEY changed to %q", got)
	}
}

func TestEnableAntigravityDryRunDoesNotModifyEnvironment(t *testing.T) {
	t.Parallel()

	env := NewMemoryEnv(nil)
	stdout := &strings.Builder{}
	ctx := &Context{
		Paths:      NewPaths(t.TempDir()),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		NoProbe:    true,
		DryRun:     true,
		Stdout:     stdout,
		Stderr:     &strings.Builder{},
	}

	if rc := EnableAntigravity(ctx); rc != 0 {
		t.Fatalf("EnableAntigravity returned %d, want 0", rc)
	}
	for _, name := range AntigravityEndpointVars {
		if env.Get(name) != "" {
			t.Errorf("%s was set during dry-run", name)
		}
		if !strings.Contains(stdout.String(), "set user env "+name+"="+DefaultGatewayURL) {
			t.Errorf("dry-run output missing %s operation: %s", name, stdout.String())
		}
	}
}

func TestEnableAntigravityFailsWhenGatewayIsDown(t *testing.T) {
	t.Parallel()

	ctx := &Context{
		Paths:      NewPaths(t.TempDir()),
		Env:        NewMemoryEnv(nil),
		GatewayURL: "http://127.0.0.1:1",
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	if rc := EnableAntigravity(ctx); rc == 0 {
		t.Fatal("EnableAntigravity returned 0 with gateway down")
	}
}

func TestDisableAntigravityClearsEndpointsAndPreservesCredentials(t *testing.T) {
	t.Parallel()

	env := NewMemoryEnv(map[string]string{
		"ANTIGRAVITY_BASE_URL": DefaultGatewayURL,
		"CLOUD_CODE_URL":       DefaultGatewayURL,
		"GEMINI_API_KEY":       "local-proxy-key",
		"GOOGLE_API_KEY":       "real-google-key",
	})
	ctx := &Context{
		Paths:      NewPaths(t.TempDir()),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	if rc := DisableAntigravity(ctx); rc != 0 {
		t.Fatalf("DisableAntigravity returned %d, want 0", rc)
	}
	for _, name := range AntigravityEndpointVars {
		if env.Get(name) != "" {
			t.Errorf("%s = %q after disable", name, env.Get(name))
		}
	}
	if got := env.Get("GEMINI_API_KEY"); got != "local-proxy-key" {
		t.Errorf("GEMINI_API_KEY changed to %q", got)
	}
	if got := env.Get("GOOGLE_API_KEY"); got != "real-google-key" {
		t.Errorf("GOOGLE_API_KEY changed to %q", got)
	}
}

func TestStatusAntigravityDoesNotExposeCredentials(t *testing.T) {
	t.Parallel()

	stdout := &strings.Builder{}
	ctx := &Context{
		Paths: NewPaths(t.TempDir()),
		Env: NewMemoryEnv(map[string]string{
			"ANTIGRAVITY_BASE_URL": DefaultGatewayURL,
			"CLOUD_CODE_URL":       DefaultGatewayURL,
			"GOOGLE_API_KEY":       "must-not-appear",
		}),
		GatewayURL: DefaultGatewayURL,
		NoProbe:    true,
		Stdout:     stdout,
		Stderr:     &strings.Builder{},
	}

	if rc := StatusAntigravity(ctx); rc != 0 {
		t.Fatalf("StatusAntigravity returned %d, want 0", rc)
	}
	body := stdout.String()
	for _, name := range AntigravityEndpointVars {
		if !strings.Contains(body, name+": "+DefaultGatewayURL) {
			t.Errorf("status missing %s: %s", name, body)
		}
	}
	if strings.Contains(body, "must-not-appear") {
		t.Fatalf("status exposed a credential: %s", body)
	}
	if !strings.Contains(body, "client-owned (not inspected or modified)") {
		t.Fatalf("status missing credential ownership statement: %s", body)
	}
}

func TestAntigravityEnableDisableRoundTrip(t *testing.T) {
	t.Parallel()

	env := NewMemoryEnv(nil)
	ctx := &Context{
		Paths:      NewPaths(t.TempDir()),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	if rc := EnableAntigravity(ctx); rc != 0 {
		t.Fatalf("EnableAntigravity returned %d, want 0", rc)
	}
	for _, name := range AntigravityEndpointVars {
		if env.Get(name) != DefaultGatewayURL {
			t.Errorf("%s = %q after enable", name, env.Get(name))
		}
	}

	if rc := DisableAntigravity(ctx); rc != 0 {
		t.Fatalf("DisableAntigravity returned %d, want 0", rc)
	}
	for _, name := range AntigravityEndpointVars {
		if env.Get(name) != "" {
			t.Errorf("%s = %q after disable", name, env.Get(name))
		}
	}
}
