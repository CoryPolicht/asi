// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"strings"
)

// claudeHarness is spec-driven: see specs/claude.json. The only Go left in
// this file is the [1m] cache transform, which encodes knowledge about Claude
// Code's internal context table that no declaration can express, and the
// presence-masking helper the status renderer uses for secrets.
var claudeHarness = mustBuiltinHarness("claude")

// EnableClaude enables gateway mode for Claude Code.
func EnableClaude(ctx *Context) int { return claudeHarness.Enable(ctx, "") }

// DisableClaude disables gateway mode for Claude Code.
func DisableClaude(ctx *Context) int { return claudeHarness.Disable(ctx) }

// StatusClaude reports the gateway status for Claude Code.
func StatusClaude(ctx *Context) int { return claudeHarness.Status(ctx) }

// RefreshClaudeCache refreshes Claude's gateway-models.json from the proxy.
func RefreshClaudeCache(ctx *Context) { _ = claudeHarness.Refresh(ctx) }

// InstallClaudeHook installs the SessionStart refresh hook in settings.json.
func InstallClaudeHook(ctx *Context) { claudeHarness.(specHarness).installHook(ctx) }

// RemoveClaudeHook removes the SessionStart refresh hook from settings.json.
func RemoveClaudeHook(ctx *Context) { claudeHarness.(specHarness).removeHook(ctx) }

// claude1MSuffixAnthropicExempt lists Anthropic model ids that Claude Code's
// hardcoded context table already sizes natively as 1M (Opus/Sonnet 4.8+ as of
// CLI 2.1.223), so they need no "[1m]" tag. This is the Fable-less counterpart
// of the original one-id allowlist: every OTHER model reporting >=1M context —
// backend models like modelstudio-*, and any claude-* Claude Code does not yet
// recognise (see claude1MAdditionalIDExceptions) — gets the client-side suffix
// so the /model picker offers an entry whose context sizing uses the 1M window.
// Claude Code strips the suffix before the API call, so the wire model id is
// unchanged.
var claude1MAdditionalIDExceptions = map[string]bool{
	// Claude models Claude Code does NOT yet size natively as 1M (Fable as of
	// CLI 2.1.223): they need the suffix like backend models do.
	"claude-fable-5": true,
}

// claude1MSuffixable reports whether a cache id should carry the "[1m]"
// suffix, given its declared context length. Anthropic ids that Claude Code
// already sizes natively at 1M are exempt; everything else that reports a 1M
// window (backend models, and unrecognised claude-* ids) gets the tag.
func claude1MSuffixable(id string, contextLength any) bool {
	if id == "" || strings.HasSuffix(id, "[1m]") {
		return false
	}
	cl, ok := toFloat64(contextLength)
	if !ok || cl < 1_000_000 {
		return false
	}
	// claude-* ids are exempt unless explicitly listed: Claude Code's hardcoded
	// table already gives the recognised frontier models (opus-5, sonnet-5) a
	// native 1M window, and tagging them is a no-op at best. Fable is the known
	// exception that still needs the tag.
	if strings.HasPrefix(id, "claude-") && !claude1MAdditionalIDExceptions[id] {
		return false
	}
	return true
}

// applyClaude1MSuffix rewrites every non-exempt cache entry that reports a
// >=1M context, appending "[1m]" to id and display_name. Idempotent (already
// suffixed ids are never re-tagged). Returns the number of entries patched.
func applyClaude1MSuffix(parsed map[string]any) int {
	models, ok := parsed["models"].([]any)
	if !ok {
		return 0
	}
	patched := 0
	for _, raw := range models {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := entry["id"].(string)
		if !claude1MSuffixable(id, entry["context_length"]) {
			continue
		}
		entry["id"] = id + "[1m]"
		if name, ok := entry["display_name"].(string); ok && name != "" {
			entry["display_name"] = name + " [1m]"
		}
		patched++
	}
	return patched
}

// maskPresence reports whether a status value is set without printing it.
func maskPresence(v any) string {
	switch t := v.(type) {
	case nil:
		return "<unset>"
	case string:
		if t == "" {
			return "<unset>"
		}
	}
	return "<set>"
}
