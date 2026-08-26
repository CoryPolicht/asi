// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package gateway manages the local llm-proxy gateway configuration
// for Claude, Codex, Antigravity, and GitHub Copilot.
package gateway

import (
	"os"
	"path/filepath"
	"runtime"
)

// Paths holds the user-space paths touched by gateway enable/disable/status/refresh.
type Paths struct {
	Home           string
	VSCodeUserRoot string
}

// NewPaths creates a Paths rooted at the given home directory.
func NewPaths(home string) *Paths {
	return &Paths{
		Home:           home,
		VSCodeUserRoot: defaultVSCodeUserRoot(home),
	}
}

func defaultVSCodeUserRoot(home string) string {
	switch runtime.GOOS {
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "Code", "User")
		}
		return filepath.Join(home, "AppData", "Roaming", "Code", "User")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Code", "User")
	default:
		configHome := os.Getenv("XDG_CONFIG_HOME")
		if configHome == "" {
			configHome = filepath.Join(home, ".config")
		}
		return filepath.Join(configHome, "Code", "User")
	}
}

// CopilotLanguageModels returns the stable VS Code user model configuration path.
func (p *Paths) CopilotLanguageModels() string {
	return filepath.Join(p.VSCodeUserRoot, "chatLanguageModels.json")
}

// ClaudeDir returns the path to ~/.claude.
func (p *Paths) ClaudeDir() string {
	return filepath.Join(p.Home, ".claude")
}

// ClaudeSettings returns the path to ~/.claude/settings.json.
func (p *Paths) ClaudeSettings() string {
	return filepath.Join(p.ClaudeDir(), "settings.json")
}

// ClaudeCredentials returns the path to ~/.claude/.credentials.json.
func (p *Paths) ClaudeCredentials() string {
	return filepath.Join(p.ClaudeDir(), ".credentials.json")
}

// ClaudeCacheDir returns the path to ~/.claude/cache.
func (p *Paths) ClaudeCacheDir() string {
	return filepath.Join(p.ClaudeDir(), "cache")
}

// ClaudeGatewayCache returns the path to ~/.claude/cache/gateway-models.json.
func (p *Paths) ClaudeGatewayCache() string {
	return filepath.Join(p.ClaudeCacheDir(), "gateway-models.json")
}

// ClaudeScriptDir returns the path to ~/.claude/asi-gateway.
func (p *Paths) ClaudeScriptDir() string {
	return filepath.Join(p.ClaudeDir(), "asi-gateway")
}

// CodexDir returns the path to ~/.codex.
func (p *Paths) CodexDir() string {
	return filepath.Join(p.Home, ".codex")
}

// CodexConfig returns the path to ~/.codex/config.toml.
func (p *Paths) CodexConfig() string {
	return filepath.Join(p.CodexDir(), "config.toml")
}

// CodexCacheDir returns the path to ~/.codex/cache.
func (p *Paths) CodexCacheDir() string {
	return filepath.Join(p.CodexDir(), "cache")
}

// CodexCatalog returns the path to ~/.codex/cache/llm-proxy-models.json.
func (p *Paths) CodexCatalog() string {
	return filepath.Join(p.CodexCacheDir(), "llm-proxy-models.json")
}

// CodexBackup returns the path to ~/.codex/cache/llm-proxy-config-backup.json.
func (p *Paths) CodexBackup() string {
	return filepath.Join(p.CodexCacheDir(), "llm-proxy-config-backup.json")
}

// CodexHooks returns the path to ~/.codex/hooks.json.
func (p *Paths) CodexHooks() string {
	return filepath.Join(p.CodexDir(), "hooks.json")
}

// CodexModelsCache returns the path to ~/.codex/models_cache.json.
func (p *Paths) CodexModelsCache() string {
	return filepath.Join(p.CodexDir(), "models_cache.json")
}

// CodexScriptDir returns the path to ~/.codex/asi-gateway.
func (p *Paths) CodexScriptDir() string {
	return filepath.Join(p.CodexDir(), "asi-gateway")
}
