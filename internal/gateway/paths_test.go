// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"path/filepath"
	"testing"
)

func TestPaths(t *testing.T) {
	t.Parallel()

	home := "/home/testuser"
	p := NewPaths(home)

	cases := []struct {
		name     string
		got      string
		expected string
	}{
		{"ClaudeDir", p.ClaudeDir(), filepath.Join(home, ".claude")},
		{"ClaudeSettings", p.ClaudeSettings(), filepath.Join(home, ".claude", "settings.json")},
		{"ClaudeCredentials", p.ClaudeCredentials(), filepath.Join(home, ".claude", ".credentials.json")},
		{"ClaudeCacheDir", p.ClaudeCacheDir(), filepath.Join(home, ".claude", "cache")},
		{"ClaudeGatewayCache", p.ClaudeGatewayCache(), filepath.Join(home, ".claude", "cache", "gateway-models.json")},
		{"ClaudeScriptDir", p.ClaudeScriptDir(), filepath.Join(home, ".claude", "asi-gateway")},
		{"CodexDir", p.CodexDir(), filepath.Join(home, ".codex")},
		{"CodexConfig", p.CodexConfig(), filepath.Join(home, ".codex", "config.toml")},
		{"CodexCacheDir", p.CodexCacheDir(), filepath.Join(home, ".codex", "cache")},
		{"CodexCatalog", p.CodexCatalog(), filepath.Join(home, ".codex", "cache", "llm-proxy-models.json")},
		{"CodexBackup", p.CodexBackup(), filepath.Join(home, ".codex", "cache", "llm-proxy-config-backup.json")},
		{"CodexHooks", p.CodexHooks(), filepath.Join(home, ".codex", "hooks.json")},
		{"CodexModelsCache", p.CodexModelsCache(), filepath.Join(home, ".codex", "models_cache.json")},
		{"CodexScriptDir", p.CodexScriptDir(), filepath.Join(home, ".codex", "asi-gateway")},
		{"CopilotLanguageModels", p.CopilotLanguageModels(), filepath.Join(p.VSCodeUserRoot, "chatLanguageModels.json")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.expected {
				t.Errorf("%s: got %q, want %q", tc.name, tc.got, tc.expected)
			}
		})
	}
}

func TestPathsWindowsStyle(t *testing.T) {
	t.Parallel()

	home := `C:\Users\testuser`
	p := NewPaths(home)

	// On Windows, filepath.Join uses backslashes; on Unix it uses forward slashes.
	// Just verify the join produces a valid path.
	if p.ClaudeSettings() == "" {
		t.Error("ClaudeSettings() returned empty string")
	}
	if p.CodexConfig() == "" {
		t.Error("CodexConfig() returned empty string")
	}
	if p.CopilotLanguageModels() == "" {
		t.Error("CopilotLanguageModels() returned empty string")
	}
}
