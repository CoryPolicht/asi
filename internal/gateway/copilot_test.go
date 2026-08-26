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

func newCopilotContext(t *testing.T, gatewayURL string) *Context {
	t.Helper()
	home := t.TempDir()
	paths := NewPaths(home)
	paths.VSCodeUserRoot = filepath.Join(home, "vscode-user")
	return &Context{
		Paths:      paths,
		Env:        NewMemoryEnv(nil),
		GatewayURL: gatewayURL,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}
}

func readCopilotConfig(t *testing.T, path string) []any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read Copilot config: %v", err)
	}
	var providers []any
	if err := json.Unmarshal(data, &providers); err != nil {
		t.Fatalf("parse Copilot config: %v", err)
	}
	return providers
}

func copilotServer(t *testing.T, body func() string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/admin/model-cache" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, body())
	}))
}

func TestEnableCopilotCreatesProviderAndPreservesOthers(t *testing.T) {
	server := copilotServer(t, func() string {
		return `{"models":[
			{"id":"lm-qwen","display_name":"Qwen Coder","context_length":131072,"max_context_length":262144},
			{"id":"lm-small","max_context_length":8192},
			{"id":"lm-qwen","display_name":"duplicate"}
		]}`
	})
	defer server.Close()

	ctx := newCopilotContext(t, server.URL)
	path := ctx.Paths.CopilotLanguageModels()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`[
	  {"name":"User provider","vendor":"customendpoint","models":[{"id":"keep-me"}]}
	]`), 0644); err != nil {
		t.Fatal(err)
	}

	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d; stderr=%s", rc, ctx.Stderr)
	}

	providers := readCopilotConfig(t, path)
	if len(providers) != 2 {
		t.Fatalf("provider count = %d, want 2", len(providers))
	}
	userProvider := providers[0].(map[string]any)
	if userProvider["name"] != "User provider" {
		t.Fatalf("unrelated provider changed: %#v", userProvider)
	}

	managed := findCopilotProvider(providers)
	if managed == nil {
		t.Fatal("ASI provider missing")
	}
	models := providerModels(managed)
	if len(models) != 2 {
		t.Fatalf("model count = %d, want 2", len(models))
	}
	if models[0]["name"] != "Qwen Coder" {
		t.Errorf("display name = %v, want Qwen Coder", models[0]["name"])
	}
	if models[0]["url"] != server.URL+"/openai/v1/chat/completions" {
		t.Errorf("model URL = %v", models[0]["url"])
	}
	if models[0]["contextWindow"] != float64(131072) {
		t.Errorf("contextWindow = %v, want 131072", models[0]["contextWindow"])
	}
	if models[1]["maxOutputTokens"] != float64(2048) {
		t.Errorf("small maxOutputTokens = %v, want 2048", models[1]["maxOutputTokens"])
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("second EnableCopilot returned %d", rc)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("EnableCopilot is not idempotent")
	}
}

func TestDisableCopilotRemovesOnlyManagedProviders(t *testing.T) {
	ctx := newCopilotContext(t, DefaultGatewayURL)
	path := ctx.Paths.CopilotLanguageModels()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	content := `[
	  {"name":"ASI llm-proxy","vendor":"customendpoint","models":[]},
	  {"name":"User provider","vendor":"customendpoint","models":[]},
	  {"name":"ASI llm-proxy","vendor":"customendpoint","models":[]}
	]`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	if rc := DisableCopilot(ctx); rc != 0 {
		t.Fatalf("DisableCopilot returned %d", rc)
	}
	providers := readCopilotConfig(t, path)
	if len(providers) != 1 {
		t.Fatalf("provider count = %d, want 1", len(providers))
	}
	if providers[0].(map[string]any)["name"] != "User provider" {
		t.Fatalf("wrong provider remains: %#v", providers[0])
	}
}

func TestEnableCopilotInvalidJSONDoesNotOverwrite(t *testing.T) {
	ctx := newCopilotContext(t, DefaultGatewayURL)
	ctx.NoProbe = true
	path := ctx.Paths.CopilotLanguageModels()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	const invalid = `{not-json`
	if err := os.WriteFile(path, []byte(invalid), 0644); err != nil {
		t.Fatal(err)
	}

	if rc := EnableCopilot(ctx); rc != 1 {
		t.Fatalf("EnableCopilot returned %d, want 1", rc)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != invalid {
		t.Fatalf("invalid config was overwritten: %q", data)
	}
}

func TestEnableCopilotDiscoveryFailureLeavesConfigUntouched(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	ctx := newCopilotContext(t, server.URL)
	path := ctx.Paths.CopilotLanguageModels()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	const original = `[{"name":"User provider","vendor":"customendpoint"}]`
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}

	if rc := EnableCopilot(ctx); rc != 1 {
		t.Fatalf("EnableCopilot returned %d, want 1", rc)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Error("config changed after failed discovery")
	}
}

func TestRefreshCopilotUpdatesConfiguredProvider(t *testing.T) {
	modelID := "lm-first"
	server := copilotServer(t, func() string {
		return fmt.Sprintf(`{"models":[{"id":%q,"context_length":32768}]}`, modelID)
	})
	defer server.Close()
	ctx := newCopilotContext(t, server.URL)

	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}
	modelID = "lm-second"
	if rc := RefreshCopilotModels(ctx); rc != 0 {
		t.Fatalf("RefreshCopilotModels returned %d", rc)
	}

	provider := findCopilotProvider(readCopilotConfig(t, ctx.Paths.CopilotLanguageModels()))
	models := providerModels(provider)
	if len(models) != 1 || models[0]["id"] != "lm-second" {
		t.Fatalf("models after refresh = %#v", models)
	}
}

func TestRefreshCopilotUnavailablePreservesProvider(t *testing.T) {
	server := copilotServer(t, func() string {
		return `{"models":[{"id":"lm-first"}]}`
	})
	ctx := newCopilotContext(t, server.URL)
	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}
	server.Close()

	path := ctx.Paths.CopilotLanguageModels()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rc := RefreshCopilotModels(ctx); rc != 0 {
		t.Fatalf("RefreshCopilotModels returned %d", rc)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("refresh changed config while gateway was unavailable")
	}
}

func TestEnableCopilotNoProbePreservesModelsAndRebasesURL(t *testing.T) {
	ctx := newCopilotContext(t, "http://new-gateway:1235")
	ctx.NoProbe = true
	path := ctx.Paths.CopilotLanguageModels()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	content := `[
	  {
	    "name":"ASI llm-proxy",
	    "vendor":"customendpoint",
	    "apiType":"chat-completions",
	    "models":[{"id":"lm-qwen","url":"http://old/openai/v1/chat/completions","toolCalling":true}]
	  }
	]`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}
	provider := findCopilotProvider(readCopilotConfig(t, path))
	models := providerModels(provider)
	if models[0]["url"] != "http://new-gateway:1235/openai/v1/chat/completions" {
		t.Fatalf("model URL = %v", models[0]["url"])
	}
}

func TestCopilotDryRunDoesNotWrite(t *testing.T) {
	ctx := newCopilotContext(t, DefaultGatewayURL)
	ctx.DryRun = true
	ctx.NoProbe = true
	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}
	if _, err := os.Stat(ctx.Paths.CopilotLanguageModels()); !os.IsNotExist(err) {
		t.Fatalf("dry-run created config: %v", err)
	}
}

func TestStatusCopilotReportsConfiguredModelCount(t *testing.T) {
	ctx := newCopilotContext(t, DefaultGatewayURL)
	ctx.NoProbe = true
	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}

	stdout := &strings.Builder{}
	ctx.Stdout = stdout
	if rc := StatusCopilot(ctx); rc != 0 {
		t.Fatalf("StatusCopilot returned %d", rc)
	}
	if !strings.Contains(stdout.String(), "configured") || !strings.Contains(stdout.String(), fmt.Sprintf("models: %d", len(DefaultCopilotModels))) {
		t.Fatalf("unexpected status output: %s", stdout)
	}
}

func TestEnableCopilotNoProbeSeedsDefaultSGLangModels(t *testing.T) {
	ctx := newCopilotContext(t, DefaultGatewayURL)
	ctx.NoProbe = true
	path := ctx.Paths.CopilotLanguageModels()

	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}

	provider := findCopilotProvider(readCopilotConfig(t, path))
	if provider == nil {
		t.Fatal("ASI provider missing")
	}
	models := providerModels(provider)
	if len(models) != len(DefaultCopilotModels) {
		t.Fatalf("model count = %d, want %d", len(models), len(DefaultCopilotModels))
	}

	// Verify key SGLang model IDs are registered
	found := make(map[string]bool)
	for _, m := range models {
		if id, ok := m["id"].(string); ok {
			found[id] = true
		}
	}
	for _, wantID := range []string{"localmoe-qwen3.6-35b", "localmoe-qwen3.6-27b"} {
		if !found[wantID] {
			t.Errorf("model ID %q missing from default SGLang Copilot registrations", wantID)
		}
	}
}

func TestEnableCopilotLiveSGLangModelDiscovery(t *testing.T) {
	server := copilotServer(t, func() string {
		return `{"models":[
			{"id":"localmoe-qwen3.6-35b","display_name":"[localmoe] qwen3.6-35b","context_length":32768,"max_context_length":32768},
			{"id":"localmoe-qwen3.6-27b","display_name":"[localmoe] qwen3.6-27b","context_length":80000,"max_context_length":80000}
		]}`
	})
	defer server.Close()

	ctx := newCopilotContext(t, server.URL)
	path := ctx.Paths.CopilotLanguageModels()

	if rc := EnableCopilot(ctx); rc != 0 {
		t.Fatalf("EnableCopilot returned %d", rc)
	}

	provider := findCopilotProvider(readCopilotConfig(t, path))
	if provider == nil {
		t.Fatal("ASI provider missing")
	}
	models := providerModels(provider)
	if len(models) != 2 {
		t.Fatalf("model count = %d, want 2", len(models))
	}
	if models[0]["id"] != "localmoe-qwen3.6-35b" {
		t.Errorf("first model id = %v, want localmoe-qwen3.6-35b", models[0]["id"])
	}
	if models[0]["url"] != server.URL+"/openai/v1/chat/completions" {
		t.Errorf("model URL = %v, want gateway completions endpoint", models[0]["url"])
	}
}

