// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testProfileHeaders = "x-api-key: FAKE-TEST-VALUE-NOT-A-REAL-SECRET"

func newHeaderTestContext(t *testing.T, customHeaders string) (*Context, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0755)

	ctx := &Context{
		Paths:                 NewPaths(home),
		Env:                   NewMemoryEnv(map[string]string{}),
		GatewayURL:            DefaultGatewayURL,
		NoProbe:               true,
		Stdout:                &strings.Builder{},
		Stderr:                &strings.Builder{},
		GatewayProfileHeaders: customHeaders,
	}
	return ctx, filepath.Join(home, ".claude", "settings.json")
}

func readSettingsEnv(t *testing.T, settingsPath string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	env, _ := settings["env"].(map[string]any)
	return env
}

func TestClaudeEnableAppliesConfiguredCustomHeaders(t *testing.T) {
	ctx, settingsPath := newHeaderTestContext(t, testProfileHeaders)

	if rc := EnableClaude(ctx); rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}

	env := readSettingsEnv(t, settingsPath)
	if env[ClaudeCustomHeadersVar] != testProfileHeaders {
		t.Errorf("settings %s = %v, want %q", ClaudeCustomHeadersVar, env[ClaudeCustomHeadersVar], testProfileHeaders)
	}
	if got := ctx.Env.Get(ClaudeCustomHeadersVar); got != testProfileHeaders {
		t.Errorf("user env %s = %q, want %q", ClaudeCustomHeadersVar, got, testProfileHeaders)
	}
}

func TestClaudeEnableScrubsStaleCustomHeadersWhenUnconfigured(t *testing.T) {
	ctx, settingsPath := newHeaderTestContext(t, "")

	// Seed a stale managed value in both stores.
	seed := map[string]any{"env": map[string]any{ClaudeCustomHeadersVar: "x-api-key: stale"}}
	data, _ := json.MarshalIndent(seed, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)
	ctx.Env.Set(ClaudeCustomHeadersVar, "x-api-key: stale")

	if rc := EnableClaude(ctx); rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}

	env := readSettingsEnv(t, settingsPath)
	if _, exists := env[ClaudeCustomHeadersVar]; exists {
		t.Errorf("settings %s still present after enable with no configured headers", ClaudeCustomHeadersVar)
	}
	if got := ctx.Env.Get(ClaudeCustomHeadersVar); got != "" {
		t.Errorf("user env %s = %q, want scrubbed", ClaudeCustomHeadersVar, got)
	}
}

func TestClaudeDisableRemovesCustomHeaders(t *testing.T) {
	ctx, settingsPath := newHeaderTestContext(t, testProfileHeaders)

	if rc := EnableClaude(ctx); rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}
	if rc := DisableClaude(ctx); rc != 0 {
		t.Fatalf("DisableClaude returned %d, want 0", rc)
	}

	env := readSettingsEnv(t, settingsPath)
	if _, exists := env[ClaudeCustomHeadersVar]; exists {
		t.Errorf("settings %s survives disable — gateway-off sessions would send the profile key to Anthropic", ClaudeCustomHeadersVar)
	}
	if got := ctx.Env.Get(ClaudeCustomHeadersVar); got != "" {
		t.Errorf("user env %s = %q after disable, want scrubbed", ClaudeCustomHeadersVar, got)
	}
}

func TestRefreshClaudeCacheSendsConfiguredHeaders(t *testing.T) {
	var receivedKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedKey = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"id":"modelstudio-glm-5.2"}]}`))
	}))
	defer server.Close()

	ctx, _ := newHeaderTestContext(t, testProfileHeaders)
	ctx.GatewayURL = server.URL
	ctx.NoProbe = false

	RefreshClaudeCache(ctx)

	if receivedKey != "FAKE-TEST-VALUE-NOT-A-REAL-SECRET" {
		t.Errorf("model-cache fetch x-api-key = %q, want the configured profile key", receivedKey)
	}
	if _, err := os.Stat(ctx.Paths.ClaudeGatewayCache()); err != nil {
		t.Errorf("gateway cache not written: %v", err)
	}
}

func TestStatusClaudeMasksCustomHeaderValue(t *testing.T) {
	ctx, _ := newHeaderTestContext(t, testProfileHeaders)
	if rc := EnableClaude(ctx); rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}

	out := &strings.Builder{}
	ctx.Stdout = out
	if rc := StatusClaude(ctx); rc != 0 {
		t.Fatalf("StatusClaude returned %d, want 0", rc)
	}
	if strings.Contains(out.String(), "FAKE-TEST-VALUE-NOT-A-REAL-SECRET") {
		t.Error("status output leaks the custom-header secret")
	}
	if !strings.Contains(out.String(), ClaudeCustomHeadersVar) {
		t.Error("status output does not report the custom-headers variable at all")
	}
}

func TestParseCustomHeaders(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want map[string]string
	}{
		{"empty", "", nil},
		{"whitespace", "   \n  ", nil},
		{"single", "x-api-key: abc", map[string]string{"x-api-key": "abc"}},
		{"multi", "x-api-key: abc\nx-other: def", map[string]string{"x-api-key": "abc", "x-other": "def"}},
		{"malformed lines skipped", "no-colon-here\nx-api-key: abc\n: novalue-name", map[string]string{"x-api-key": "abc"}},
		{"value with colon", "authorization: Bearer a:b", map[string]string{"authorization": "Bearer a:b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseCustomHeaders(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("ParseCustomHeaders(%q) = %v, want %v", tc.in, got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("header %q = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

// The profile headers gate which backends llm-proxy is willing to describe on
// /admin/model-cache. Copilot reads that same endpoint, so it must send them
// too — otherwise `gateway on --targets copilot` silently registers only the
// unrestricted subset of models.
func TestFetchCopilotModelsSendsConfiguredHeaders(t *testing.T) {
	var receivedKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedKey = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		// Profile-gated backend is only described to an authenticated caller.
		if receivedKey == "" {
			_, _ = w.Write([]byte(`{"models":[{"id":"public-model"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"models":[{"id":"public-model"},{"id":"gated-model"}]}`))
	}))
	defer server.Close()

	ctx, _ := newHeaderTestContext(t, testProfileHeaders)
	ctx.GatewayURL = server.URL
	ctx.NoProbe = false

	models := FetchCopilotModels(ctx)

	if receivedKey != "FAKE-TEST-VALUE-NOT-A-REAL-SECRET" {
		t.Errorf("model-cache fetch x-api-key = %q, want the configured profile key", receivedKey)
	}
	if len(models) != 2 {
		t.Fatalf("FetchCopilotModels returned %d model(s), want 2 (profile-gated backend missing)", len(models))
	}
	ids := []string{
		strings.TrimSpace(models[0]["id"].(string)),
		strings.TrimSpace(models[1]["id"].(string)),
	}
	if ids[0] != "public-model" || ids[1] != "gated-model" {
		t.Errorf("model ids = %v, want [public-model gated-model]", ids)
	}
}
