// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func refreshFromStub(t *testing.T, payload string) map[string]any {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer server.Close()

	ctx, _ := newHeaderTestContext(t, "")
	ctx.GatewayURL = server.URL
	ctx.NoProbe = false

	RefreshClaudeCache(ctx)

	data, err := os.ReadFile(ctx.Paths.ClaudeGatewayCache())
	if err != nil {
		t.Fatalf("gateway cache not written: %v", err)
	}
	var written map[string]any
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatalf("cache is not valid JSON after refresh: %v", err)
	}
	return written
}

func cacheModelByID(t *testing.T, doc map[string]any, id string) map[string]any {
	t.Helper()
	models, _ := doc["models"].([]any)
	for _, raw := range models {
		entry, _ := raw.(map[string]any)
		if entry["id"] == id {
			return entry
		}
	}
	return nil
}

func TestRefreshClaudeCacheAppends1MSuffixToFable(t *testing.T) {
	// Fable reports a 1M window but Claude Code's hardcoded table clamps the
	// bare id to 200K; the refresh must rewrite it to the [1m]-suffixed form.
	doc := refreshFromStub(t, `{"baseUrl":"http://x","models":[
		{"id":"claude-fable-5","display_name":"Fable 5","context_length":1000000,"max_context_length":1000000},
		{"id":"claude-opus-5","display_name":"Opus 5","context_length":1000000,"max_context_length":1000000},
		{"id":"lm-qwen/qwen3.6-27b","display_name":"qwen","context_length":131072}
	]}`)

	if cacheModelByID(t, doc, "claude-fable-5") != nil {
		t.Error("bare claude-fable-5 still in cache — Claude Code will clamp it to 200K")
	}
	fable := cacheModelByID(t, doc, "claude-fable-5[1m]")
	if fable == nil {
		t.Fatal("claude-fable-5[1m] missing from refreshed cache")
	}
	if fable["display_name"] != "Fable 5 [1m]" {
		t.Errorf("display_name = %v, want %q", fable["display_name"], "Fable 5 [1m]")
	}
	if cl, _ := toFloat64(fable["context_length"]); cl != 1000000 {
		t.Errorf("context_length = %v, want 1000000 preserved through reserialization", fable["context_length"])
	}
	// Models with a native 1M gate in Claude Code stay untouched.
	if cacheModelByID(t, doc, "claude-opus-5") == nil {
		t.Error("claude-opus-5 was rewritten; only ids in claude1MSuffixIDs may be patched")
	}
	if cacheModelByID(t, doc, "lm-qwen/qwen3.6-27b") == nil {
		t.Error("non-anthropic model lost through reserialization")
	}
}

func TestRefreshClaudeCacheSkipsSuffixWhenProxyReportsSmallWindow(t *testing.T) {
	// If the proxy ever reports Fable below 1M, the suffix would lie about the
	// window — leave the entry alone.
	doc := refreshFromStub(t, `{"models":[
		{"id":"claude-fable-5","display_name":"Fable 5","context_length":200000}
	]}`)

	if cacheModelByID(t, doc, "claude-fable-5") == nil {
		t.Error("claude-fable-5 with a 200K window should pass through unpatched")
	}
	if cacheModelByID(t, doc, "claude-fable-5[1m]") != nil {
		t.Error("[1m] suffix applied to a model the proxy reports at 200K")
	}
}
