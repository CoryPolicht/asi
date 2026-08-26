// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// enable_codex — mirrors test_gateway_cmd.py::test_codex_enable_writes_provider_catalog_backup_and_hook_then_off_restores
// ---------------------------------------------------------------------------

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/codex/v1/models":
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `{"data":[
				{"id":"local-qwen-coder","object":"model","owned_by":"local","context_length":100000,"max_context_length":262144},
				{"id":"gpt-5.5","object":"model","owned_by":"openai"}
			]}`)
		case "/admin/model-cache":
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `{"baseUrl":"`+DefaultGatewayURL+`","models":[{"id":"local-qwen-coder","display_name":"Qwen Coder"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestCodexEnableWritesProviderAndHook(t *testing.T) {
	t.Helper()
	srv := newTestServer(t)
	defer srv.Close()

	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	codexDir := filepath.Join(home, ".codex")
	configPath := filepath.Join(codexDir, "config.toml")
	_ = os.MkdirAll(codexDir, 0755)
	_ = os.WriteFile(configPath, []byte(`sandbox_mode = "workspace-write"

[sandbox_workspace_write]
network_access = false
`), 0644)

	// auth.json must exist (Python test creates it).
	_ = os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{}`), 0644)

	env := NewMemoryEnv(nil)
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: srv.URL,
		DryRun:     false,
		NoProbe:    false,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := EnableCodex(ctx, "")
	if rc != 0 {
		t.Fatalf("EnableCodex returned %d, want 0", rc)
	}

	// Read config.toml.
	cfgText := CodexText(ctx.Paths.CodexConfig())
	if !strings.Contains(cfgText, `model = "local-qwen-coder"`) {
		t.Error("config missing model = \"local-qwen-coder\"")
	}
	if !strings.Contains(cfgText, `model_provider = "llm-proxy"`) {
		t.Error("config missing model_provider")
	}
	if !strings.Contains(cfgText, `model_catalog_json = "~/.codex/cache/llm-proxy-models.json"`) {
		t.Error("config missing model_catalog_json")
	}
	if !strings.Contains(cfgText, `base_url = "`+srv.URL+`/codex/v1"`) {
		t.Errorf("config missing base_url pointing to %s/codex/v1", srv.URL)
	}
	if !strings.Contains(cfgText, `wire_api = "responses"`) {
		t.Error("config missing wire_api")
	}
	if !strings.Contains(cfgText, "requires_openai_auth = true") {
		t.Error("config missing requires_openai_auth")
	}
	if !strings.Contains(cfgText, "[model_providers.llm-proxy]") {
		t.Error("config missing [model_providers.llm-proxy]")
	}
	// Original network_access preserved.
	if !strings.Contains(cfgText, "network_access = false") {
		t.Error("original network_access not preserved")
	}

	// Backup exists.
	backupData := ReadCodexBackup(ctx.Paths.CodexBackup())
	if backupData == nil {
		t.Fatal("backup file missing")
	}

	// Catalog written.
	catalogData := ReadJSONObject(ctx.Paths.CodexCatalog())
	if catalogData == nil {
		t.Fatal("catalog file missing")
	}
	if catalogData["proxy_base_url"] != srv.URL+"/codex/v1" {
		t.Errorf("catalog proxy_base_url = %v, want %s", catalogData["proxy_base_url"], srv.URL+"/codex/v1")
	}
	models, _ := catalogData["models"].([]any)
	if len(models) < 2 {
		t.Fatalf("catalog models = %d, want >= 2", len(models))
	}

	// Hooks installed.
	hooks := ReadJSONObject(ctx.Paths.CodexHooks())
	hooksBlob, _ := json.Marshal(hooks)
	if !strings.Contains(string(hooksBlob), "gateway refresh") {
		t.Error("hooks missing gateway refresh")
	}
}

func TestCodexDisableRestoresConfig(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	codexDir := filepath.Join(home, ".codex")
	configPath := filepath.Join(codexDir, "config.toml")
	cacheDir := filepath.Join(codexDir, "cache")
	_ = os.MkdirAll(cacheDir, 0755)

	// Write gateway-enabled config.
	gwConfig := `model = "local-qwen-coder"
model_provider = "llm-proxy"
model_catalog_json = "~/.codex/cache/llm-proxy-models.json"

[model_providers.llm-proxy]
name = "LLM Proxy"
base_url = "` + DefaultGatewayURL + `/codex/v1"
wire_api = "responses"
requires_openai_auth = true
`
	_ = os.WriteFile(configPath, []byte(gwConfig), 0644)

	// Write backup.
	backup := map[string]any{
		"created_at":         "2026-01-01T00:00:00Z",
		"model":              "gpt-5.5",
		"model_provider":     "openai",
		"model_catalog_json": "~/.codex/cache/builtin-models.json",
	}
	backupData, _ := json.MarshalIndent(backup, "", "  ")
	_ = os.WriteFile(filepath.Join(cacheDir, "llm-proxy-config-backup.json"), backupData, 0644)

	// Write hooks with gateway refresh.
	hooks := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "asi gateway refresh --targets codex",
						},
					},
				},
			},
		},
	}
	hooksData, _ := json.MarshalIndent(hooks, "", "  ")
	_ = os.WriteFile(filepath.Join(codexDir, "hooks.json"), hooksData, 0644)

	// Write auth.json (must survive disable).
	_ = os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{"key":"secret"}`), 0644)

	env := NewMemoryEnv(nil)
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := DisableCodex(ctx)
	if rc != 0 {
		t.Fatalf("DisableCodex returned %d, want 0", rc)
	}

	// Config restored.
	cfgText := CodexText(ctx.Paths.CodexConfig())
	if strings.Contains(cfgText, `model_provider = "llm-proxy"`) {
		t.Error("config still has llm-proxy provider after disable")
	}
	if strings.Contains(cfgText, "[model_providers.llm-proxy]") {
		t.Error("config still has [model_providers.llm-proxy] after disable")
	}
	if !strings.Contains(cfgText, `model = "gpt-5.5"`) {
		t.Error("config missing restored model = \"gpt-5.5\"")
	}
	if !strings.Contains(cfgText, `model_provider = "openai"`) {
		t.Error("config missing restored model_provider = \"openai\"")
	}

	// auth.json still exists.
	if _, err := os.Stat(filepath.Join(codexDir, "auth.json")); os.IsNotExist(err) {
		t.Error("auth.json was deleted by disable")
	}

	// Hooks cleaned.
	hooks = ReadJSONObject(ctx.Paths.CodexHooks())
	hooksBlob, _ := json.Marshal(hooks)
	if strings.Contains(string(hooksBlob), "gateway refresh") {
		t.Error("hooks still contain gateway refresh after disable")
	}
}

// ---------------------------------------------------------------------------
// refresh_codex_catalog — mirrors test_refresh_proxy_down_exits_zero_and_leaves_config_intact
// ---------------------------------------------------------------------------

func TestRefreshCodexCatalogProxyDown(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	codexDir := filepath.Join(home, ".codex")
	configDir := filepath.Join(codexDir, "cache")
	_ = os.MkdirAll(configDir, 0755)

	// Write config with llm-proxy enabled.
	config := `model = "keep-me"
model_provider = "llm-proxy"
`
	_ = os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(config), 0644)

	// Write catalog.
	catalog := `{"models":[{"slug":"keep-me"}]}`
	_ = os.WriteFile(filepath.Join(configDir, "llm-proxy-models.json"), []byte(catalog), 0644)

	env := NewMemoryEnv(nil)
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: "http://127.0.0.1:9", // dead port
		DryRun:     false,
		NoProbe:    false,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	// Mirrors refresh_codex_catalog: gateway unavailable → returns False
	// (the CLI-level refresh still exits zero; that mapping is D12's).
	rc := RefreshCodexCatalog(ctx, true, nil)
	if rc {
		t.Fatalf("RefreshCodexCatalog returned %v, want false (gateway down)", rc)
	}

	// Config unchanged.
	restored := CodexText(ctx.Paths.CodexConfig())
	if restored != config {
		t.Errorf("config changed: %q", restored)
	}

	// Catalog unchanged.
	catalogRestored := CodexText(ctx.Paths.CodexCatalog())
	if catalogRestored != catalog {
		t.Errorf("catalog changed: %q", catalogRestored)
	}

	out := ctx.Stdout.(*strings.Builder)
	if !strings.Contains(out.String(), "refresh skipped") {
		t.Error("no 'refresh skipped' message in output")
	}
}

// ---------------------------------------------------------------------------
// codex_catalog_entry — mirrors test_codex_catalog_entry_context_window_precedence
// ---------------------------------------------------------------------------

func TestCodexCatalogEntryContextWindowBothKnown(t *testing.T) {
	t.Helper()
	model := map[string]any{
		"id":                 "m",
		"context_length":     float64(100000),
		"max_context_length": float64(262144),
	}
	entry := CodexCatalogEntry(model, true, "http://proxy/codex/v1")
	if f, ok := entry["context_window"].(float64); !ok || f != 100000 {
		t.Errorf("context_window = %v, want 100000", entry["context_window"])
	}
	if f, ok := entry["max_context_window"].(float64); !ok || f != 262144 {
		t.Errorf("max_context_window = %v, want 262144", entry["max_context_window"])
	}
}

func TestCodexCatalogEntryContextWindowMaxOnly(t *testing.T) {
	t.Helper()
	model := map[string]any{
		"id":                 "m",
		"context_length":     nil,
		"max_context_length": float64(262144),
	}
	entry := CodexCatalogEntry(model, true, "http://proxy/codex/v1")
	if f, ok := entry["context_window"].(float64); !ok || f != 262144 {
		t.Errorf("context_window = %v, want 262144", entry["context_window"])
	}
	if f, ok := entry["max_context_window"].(float64); !ok || f != 262144 {
		t.Errorf("max_context_window = %v, want 262144", entry["max_context_window"])
	}
}

func TestCodexCatalogEntryContextWindowNeitherKnown(t *testing.T) {
	t.Helper()
	model := map[string]any{
		"id": "m",
	}
	entry := CodexCatalogEntry(model, true, "http://proxy/codex/v1")
	if f, ok := entry["context_window"].(float64); !ok || f != 128000 {
		t.Errorf("context_window = %v, want 128000", entry["context_window"])
	}
	if f, ok := entry["max_context_window"].(float64); !ok || f != 128000 {
		t.Errorf("max_context_window = %v, want 128000", entry["max_context_window"])
	}
}

// ---------------------------------------------------------------------------
// select_codex_model
// ---------------------------------------------------------------------------

func TestSelectCodexModelRequested(t *testing.T) {
	t.Helper()
	models := []map[string]any{
		{"id": "gpt-5.5"},
		{"id": "local-qwen-coder"},
	}
	got := SelectCodexModel(models, "my-model", "")
	if got != "my-model" {
		t.Errorf("SelectCodexModel = %q, want \"my-model\"", got)
	}
}

func TestSelectCodexModelPreferred(t *testing.T) {
	t.Helper()
	models := []map[string]any{
		{"id": "gpt-5.5"},
		{"id": "local-qwen-coder"},
		{"id": "deepseek-r1"},
	}
	got := SelectCodexModel(models, "", "")
	// "deepseek-r1" and "local-qwen-coder" both match coder/qwen/deepseek/llama/gemma.
	// Alphabetically: deepseek-r1 < local-qwen-coder.
	if got != "deepseek-r1" {
		t.Errorf("SelectCodexModel = %q, want \"deepseek-r1\"", got)
	}
}

func TestSelectCodexModelFallback(t *testing.T) {
	t.Helper()
	models := []map[string]any{
		{"id": "gpt-5.5"},
	}
	got := SelectCodexModel(models, "", "")
	if got != "gpt-5.5" {
		t.Errorf("SelectCodexModel = %q, want \"gpt-5.5\"", got)
	}
}
