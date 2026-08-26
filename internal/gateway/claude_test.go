// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// enable_claude — mirrors test_gateway_cmd.py::test_claude_enable_disable_preserves_user_settings_and_managed_hook_only
// ---------------------------------------------------------------------------

func TestClaudeEnablePreservesUserSettings(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// Seed settings.json with user data that must be preserved.
	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)
	settings := map[string]any{
		"permissions": map[string]any{
			"allow": []any{"Bash(git status)"},
		},
		"env": map[string]any{
			"KEEP_ME":              "yes",
			"ANTHROPIC_AUTH_TOKEN": "stale-token",
		},
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "echo user hook",
						},
					},
				},
			},
		},
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	env := NewMemoryEnv(map[string]string{
		"ANTHROPIC_AUTH_TOKEN": "stale-token",
	})
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true, // skip probe
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := EnableClaude(ctx)
	if rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}

	// Read back settings.
	restored, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated map[string]any
	if err := json.Unmarshal(restored, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	// Permissions preserved.
	perms, ok := updated["permissions"].(map[string]any)
	if !ok {
		t.Fatal("permissions block missing from settings.json")
	}
	allow, ok := perms["allow"].([]any)
	if !ok {
		t.Fatal("permissions.allow not []any")
	}
	if len(allow) != 1 || allow[0] != "Bash(git status)" {
		t.Fatalf("permissions.allow = %v, want [\"Bash(git status)\"]", allow)
	}

	// KEEP_ME preserved.
	envBlock, ok := updated["env"].(map[string]any)
	if !ok {
		t.Fatal("env block missing from settings.json")
	}
	if envBlock["KEEP_ME"] != "yes" {
		t.Fatalf("env[KEEP_ME] = %v, want \"yes\"", envBlock["KEEP_ME"])
	}

	// ANTHROPIC_AUTH_TOKEN scrubbed from settings.
	if _, exists := envBlock[ClaudeAuthTokenVar]; exists {
		t.Errorf("env still has %s", ClaudeAuthTokenVar)
	}

	// Gateway vars written.
	if envBlock[ClaudeBaseURLVar] != DefaultGatewayURL {
		t.Errorf("env[%s] = %v, want %s", ClaudeBaseURLVar, envBlock[ClaudeBaseURLVar], DefaultGatewayURL)
	}
	if envBlock[ClaudeDiscoveryVar] != "1" {
		t.Errorf("env[%s] = %v, want 1", ClaudeDiscoveryVar, envBlock[ClaudeDiscoveryVar])
	}

	// User env: ANTHROPIC_AUTH_TOKEN deleted.
	if v := env.Get(ClaudeAuthTokenVar); v != "" {
		t.Errorf("MemoryEnv[%s] = %q, want \"\"", ClaudeAuthTokenVar, v)
	}

	// User env: gateway vars set.
	if v := env.Get(ClaudeBaseURLVar); v != DefaultGatewayURL {
		t.Errorf("MemoryEnv[%s] = %q, want %q", ClaudeBaseURLVar, v, DefaultGatewayURL)
	}
	if v := env.Get(ClaudeDiscoveryVar); v != "1" {
		t.Errorf("MemoryEnv[%s] = %q, want 1", ClaudeDiscoveryVar, v)
	}

	// Hook installed: both "echo user hook" and "gateway refresh" present.
	blob, _ := json.Marshal(updated)
	if !strings.Contains(string(blob), "echo user hook") {
		t.Error("user hook disappeared after enable")
	}
	if !strings.Contains(string(blob), "gateway refresh") {
		t.Error("gateway refresh hook not installed")
	}
}

func TestClaudeDisableRemovesGatewayVars(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)
	settings := map[string]any{
		"permissions": map[string]any{
			"allow": []any{"Bash(git status)"},
		},
		"env": map[string]any{
			"KEEP_ME":            "yes",
			"ANTHROPIC_BASE_URL": "http://127.0.0.1:1235",
			"CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY": "1",
			"ANTHROPIC_AUTH_TOKEN":                       "some-token",
		},
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "echo user hook",
						},
					},
				},
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "asi gateway refresh --targets claude",
						},
					},
				},
			},
		},
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	env := NewMemoryEnv(map[string]string{
		"ANTHROPIC_BASE_URL":                         "http://127.0.0.1:1235",
		"CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY": "1",
	})
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := DisableClaude(ctx)
	if rc != 0 {
		t.Fatalf("DisableClaude returned %d, want 0", rc)
	}

	// Read back.
	restored, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated map[string]any
	if err := json.Unmarshal(restored, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	// env block: only KEEP_ME remains.
	envBlock, ok := updated["env"].(map[string]any)
	if !ok {
		t.Fatal("env block missing")
	}
	if len(envBlock) != 1 || envBlock["KEEP_ME"] != "yes" {
		t.Errorf("env = %v, want {KEEP_ME: yes}", envBlock)
	}

	// User env cleaned.
	for _, k := range []string{ClaudeBaseURLVar, ClaudeDiscoveryVar, ClaudeAuthTokenVar} {
		if v := env.Get(k); v != "" {
			t.Errorf("MemoryEnv[%s] = %q, want \"\"", k, v)
		}
	}

	// User hook preserved.
	blob, _ := json.Marshal(updated)
	if !strings.Contains(string(blob), "echo user hook") {
		t.Error("user hook disappeared after disable")
	}
	if strings.Contains(string(blob), "gateway refresh") {
		t.Error("gateway refresh hook still present after disable")
	}
}

func TestClaudeEnableDryRun(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)
	settings := map[string]any{
		"env": map[string]any{
			"ANTHROPIC_AUTH_TOKEN": "stale-token",
		},
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	env := NewMemoryEnv(map[string]string{
		"ANTHROPIC_AUTH_TOKEN": "stale-token",
	})
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		DryRun:     true,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := EnableClaude(ctx)
	if rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}

	// Settings unchanged.
	restored, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated map[string]any
	if err := json.Unmarshal(restored, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	envBlock, _ := updated["env"].(map[string]any)
	if _, exists := envBlock[ClaudeBaseURLVar]; exists {
		t.Error("gateway vars written in dry-run mode")
	}
	if _, exists := envBlock[ClaudeAuthTokenVar]; !exists {
		t.Error("ANTHROPIC_AUTH_TOKEN scrubbed in dry-run mode")
	}

	// User env unchanged.
	if v := env.Get(ClaudeBaseURLVar); v != "" {
		t.Errorf("MemoryEnv[%s] set in dry-run mode", ClaudeBaseURLVar)
	}
	if v := env.Get(ClaudeAuthTokenVar); v != "stale-token" {
		t.Errorf("MemoryEnv[%s] deleted in dry-run mode", ClaudeAuthTokenVar)
	}

	// Dry-run message in output.
	out := ctx.Stdout.(*strings.Builder)
	if !strings.Contains(out.String(), "[dry-run]") {
		t.Error("no [dry-run] message in output")
	}
}

// ---------------------------------------------------------------------------
// Hook install/remove idempotency
// ---------------------------------------------------------------------------

func TestClaudeHookInstallIdempotent(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)
	settings := map[string]any{}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        NewMemoryEnv(nil),
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	// Install twice.
	InstallClaudeHook(ctx)
	InstallClaudeHook(ctx)

	// Read back and count hooks.
	restored, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated map[string]any
	if err := json.Unmarshal(restored, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	hooksRaw, _ := updated["hooks"].(map[string]any)
	sessionRaw, _ := hooksRaw["SessionStart"].([]any)
	if len(sessionRaw) != 1 {
		t.Fatalf("SessionStart hooks = %d, want 1", len(sessionRaw))
	}
}

func TestClaudeHookRemoveIdempotent(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)
	settings := map[string]any{}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        NewMemoryEnv(nil),
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	// Remove from empty hooks.
	RemoveClaudeHook(ctx)
	RemoveClaudeHook(ctx)

	// Should not panic; settings.json should be valid.
	restored, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated map[string]any
	if err := json.Unmarshal(restored, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if _, exists := updated["hooks"]; exists {
		t.Error("hooks key still present after double remove")
	}
}

// EnableClaude on settings with a legacy powershell hook should remove the
// legacy hook and install exactly one ASI hook group.
func TestClaudeEnableRemovesLegacyHook(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)

	// Seed settings with a legacy powershell hook + a user hook.
	settings := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": `powershell.exe -NoProfile -ExecutionPolicy Bypass -File "C:\Users\x\Developer\llm-proxy\scripts\claude-hook\refresh-gateway-cache.ps1"`,
						},
					},
				},
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": "echo user hook",
						},
					},
				},
			},
		},
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        NewMemoryEnv(nil),
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := EnableClaude(ctx)
	if rc != 0 {
		t.Fatalf("EnableClaude returned %d, want 0", rc)
	}

	// Read back.
	restored, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated map[string]any
	if err := json.Unmarshal(restored, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	hooksRaw, ok := updated["hooks"].(map[string]any)
	if !ok {
		t.Fatal("hooks key missing from settings.json")
	}
	sessionRaw, ok := hooksRaw["SessionStart"].([]any)
	if !ok {
		t.Fatal("SessionStart missing from hooks")
	}

	// The legacy hook group is gone; only the user hook and the
	// newly-installed gateway refresh hook remain (2 groups).
	if len(sessionRaw) != 2 {
		t.Fatalf("SessionStart hook groups = %d; want 2", len(sessionRaw))
	}

	// Verify the gateway refresh hook is present.
	var foundRefresh bool
	for _, groupRaw := range sessionRaw {
		group := groupRaw.(map[string]any)
		hooksArr := group["hooks"].([]any)
		for _, hookRaw := range hooksArr {
			hook := hookRaw.(map[string]any)
			cmd := hook["command"].(string)
			if strings.Contains(cmd, "gateway refresh") {
				foundRefresh = true
			}
		}
	}
	if !foundRefresh {
		t.Error("gateway refresh hook not installed")
	}

	// Legacy powershell hook must be gone.
	blob, _ := json.Marshal(updated)
	if strings.Contains(string(blob), "refresh-gateway-cache.ps1") {
		t.Error("legacy powershell hook still present after enable")
	}
}

// ---------------------------------------------------------------------------
// StatusClaude
// ---------------------------------------------------------------------------

func TestStatusClaude(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	settingsDir := filepath.Join(home, ".claude")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	_ = os.MkdirAll(settingsDir, 0755)
	settings := map[string]any{
		"env": map[string]any{
			"ANTHROPIC_BASE_URL":                         "http://127.0.0.1:1235",
			"CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY": "1",
			"ANTHROPIC_AUTH_TOKEN":                       "token123",
		},
	}
	data, _ := json.MarshalIndent(settings, "", "  ")
	_ = os.WriteFile(settingsPath, data, 0644)

	// Create credentials file to test "present" path.
	credsPath := filepath.Join(settingsDir, ".credentials.json")
	_ = os.WriteFile(credsPath, []byte(`{}`), 0644)

	// Create cache file.
	cachePath := filepath.Join(settingsDir, "cache", "gateway-models.json")
	_ = os.MkdirAll(filepath.Dir(cachePath), 0755)
	_ = os.WriteFile(cachePath, []byte(`{"models":[]}`), 0644)

	env := NewMemoryEnv(map[string]string{
		"ANTHROPIC_BASE_URL":                         "http://127.0.0.1:1235",
		"CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY": "1",
		"ANTHROPIC_AUTH_TOKEN":                       "token123",
	})
	ctx := &Context{
		Paths:      NewPaths(home),
		Env:        env,
		GatewayURL: DefaultGatewayURL,
		DryRun:     false,
		NoProbe:    true,
		Stdout:     &strings.Builder{},
		Stderr:     &strings.Builder{},
	}

	rc := StatusClaude(ctx)
	if rc != 0 {
		t.Fatalf("StatusClaude returned %d, want 0", rc)
	}

	out := ctx.Stdout.(*strings.Builder)
	if !strings.Contains(out.String(), "http://127.0.0.1:1235") {
		t.Error("status output missing gateway URL")
	}
	if !strings.Contains(out.String(), "token123") {
		t.Error("status output missing auth token")
	}
	if !strings.Contains(out.String(), "yes") {
		t.Error("status output should show OAuth credentials present")
	}
}

// ---------------------------------------------------------------------------
// applyClaude1MSuffix
// ---------------------------------------------------------------------------

func TestApplyClaude1MSuffix(t *testing.T) {
	doc := map[string]any{
		"models": []any{
			map[string]any{"id": "modelstudio-qwen3.8-max", "display_name": "Qwen 3.8 Max", "context_length": 1000000},
			map[string]any{"id": "modelstudio-deepseek-v4-flash-0731", "display_name": "DeepSeek v4 Flash 0731", "context_length": 1_000_000},
			map[string]any{"id": "modelstudio-qwen3.6-flash", "display_name": "Qwen 3.6 Flash", "context_length": 1000000},
			map[string]any{"id": "modelstudio-glm-5.2", "display_name": "GLM 5.2", "context_length": 1048576},
			// Anthropic native 1M models must stay untouched.
			map[string]any{"id": "claude-opus-5", "display_name": "Opus 5", "context_length": 1000000},
			map[string]any{"id": "claude-sonnet-5", "display_name": "Sonnet 5", "context_length": 1000000},
			// Fable is the known claude-* exception that still needs the tag.
			map[string]any{"id": "claude-fable-5", "display_name": "Fable 5", "context_length": 1000000},
			// Sub-1M models never get the tag.
			map[string]any{"id": "claude-haiku-4-5-20251001", "display_name": "Haiku 4.5", "context_length": 200000},
			map[string]any{"id": "lm-qwen/qwen3.6-35b-a3b", "display_name": "[lm] Qwen 3.6", "context_length": 230144},
			// Already-tagged entries are idempotent.
			map[string]any{"id": "modelstudio-qwen3.7-max[1m]", "display_name": "Qwen 3.7 Max [1m]", "context_length": 1000000},
		},
	}

	patched := applyClaude1MSuffix(doc)
	if patched != 5 {
		t.Fatalf("patched = %d, want 5", patched)
	}

	models := doc["models"].([]any)
	byID := map[string]map[string]any{}
	for _, raw := range models {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}

	// Modelstudio 1M models (4 new, plus their display_name) carried the tag.
	for _, id := range []string{"modelstudio-qwen3.8-max", "modelstudio-deepseek-v4-flash-0731", "modelstudio-qwen3.6-flash", "modelstudio-glm-5.2"} {
		m, ok := byID[id+"[1m]"]
		if !ok {
			t.Errorf("expected %s[1m] to exist", id)
			continue
		}
		if s, _ := m["display_name"].(string); !strings.HasSuffix(s, " [1m]") {
			t.Errorf("%s[1m] display_name %q missing [1m]", id, s)
		}
	}

	// Anthropic native 1M models and sub-1M models stay as-is.
	for _, id := range []string{"claude-opus-5", "claude-sonnet-5", "claude-haiku-4-5-20251001", "lm-qwen/qwen3.6-35b-a3b"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("expected %s to be untouched (no [1m] variant)", id)
		}
		if _, ok := byID[id+"[1m]"]; ok {
			t.Errorf("expected %s to NOT gain a [1m] variant", id)
		}
	}

	// Fable still gets the tag; the pre-tagged modelstudio entry was not doubled.
	if _, ok := byID["claude-fable-5[1m]"]; !ok {
		t.Error("expected claude-fable-5[1m] to exist")
	}
	if _, ok := byID["modelstudio-qwen3.7-max[1m][1m]"]; ok {
		t.Error("expected pre-tagged entry not to be re-suffixed")
	}
}
