// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// codexHarness registers the Codex CLI with the gateway registry.
var codexHarness = funcHarness{
	id:      "codex",
	aliases: []string{"openai", "codex-cli"},
	enable:  EnableCodex,
	disable: DisableCodex,
	status:  StatusCodex,
	refresh: func(ctx *Context) int { RefreshCodexCatalog(ctx, true, nil); return 0 },
}

// codexProviderBaseURL returns the Codex provider base URL for this gateway.
// A free function rather than a Context method: the path is Codex's, and the
// shared Context should not grow a member per harness.
func codexProviderBaseURL(ctx *Context) string {
	return ctx.GatewayBase() + "/codex/v1"
}

// EnableCodex enables gateway mode for Codex.
// Mirrors enable_codex from gateway_cmd.py.
func EnableCodex(ctx *Context, model string) int {
	var models []map[string]any
	if !ctx.NoProbe {
		models = FetchCodexModels(ctx)
		if len(models) == 0 {
			_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: gateway model discovery failed at %s\n", codexProviderBaseURL(ctx))
			return 1
		}
	}

	current := CodexCurrentTop(ctx.Paths.CodexConfig())
	if current["model_provider"] != ProviderName {
		SaveCodexBackup(ctx, current)
	}

	if !ctx.NoProbe {
		RefreshCodexCatalog(ctx, true, models)
	}

	selected := SelectCodexModel(models, model, current["model"])
	WriteCodexGatewayConfig(ctx, selected)
	InstallCodexHook(ctx)

	_, _ = fmt.Fprintf(ctx.Stdout, "  Codex gateway mode enabled with model '%s'.\n", selected)
	_, _ = fmt.Fprintf(ctx.Stdout, "  Provider: %s\n", codexProviderBaseURL(ctx))
	return 0
}

// DisableCodex disables gateway mode for Codex.
// Mirrors disable_codex from gateway_cmd.py.
func DisableCodex(ctx *Context) int {
	RestoreCodexDirectConfig(ctx)
	RemoveCodexHook(ctx)
	_, _ = fmt.Fprintln(ctx.Stdout, "  Codex gateway disabled. OpenAI auth and auth.json were left untouched.")
	return 0
}

// StatusCodex reports the gateway status for Codex.
// Mirrors status_codex from gateway_cmd.py.
func StatusCodex(ctx *Context) int {
	current := CodexCurrentTop(ctx.Paths.CodexConfig())
	table := CodexProviderTable(ctx.Paths.CodexConfig())
	hooks := ReadJSONObject(ctx.Paths.CodexHooks())

	_, _ = fmt.Fprintf(ctx.Stdout, "  config.toml: %s\n", FmtPath(ctx.Paths.CodexConfig()))
	_, _ = fmt.Fprintf(ctx.Stdout, "  model: %s\n", FmtValue(current["model"]))
	_, _ = fmt.Fprintf(ctx.Stdout, "  model_provider: %s\n", FmtValue(current["model_provider"]))
	_, _ = fmt.Fprintf(ctx.Stdout, "  model_catalog_json: %s\n", FmtValue(current["model_catalog_json"]))
	_, _ = fmt.Fprintf(ctx.Stdout, "  provider base_url: %s\n", FmtValue(table["base_url"]))
	_, _ = fmt.Fprintf(ctx.Stdout, "  requires_openai_auth: %s\n", FmtValue(table["requires_openai_auth"]))

	hookInstalled := false
	if hooks != nil {
		hookInstalled = HookCommandPresent(hooks, "gateway refresh")
	}
	_, _ = fmt.Fprintf(ctx.Stdout, "  SessionStart hook: %s\n",
		func() string {
			if hookInstalled {
				return "installed"
			}
			return "not installed"
		}(),
	)

	cachePath := ctx.Paths.CodexCatalog()
	_, _ = fmt.Fprintf(ctx.Stdout, "  catalog file: %s\n",
		func() string {
			if _, err := os.Stat(cachePath); err == nil {
				return FmtPath(cachePath)
			}
			return "<missing>"
		}(),
	)
	return 0
}

// RefreshCodexCatalog refreshes the Codex model catalog from the proxy.
// Mirrors refresh_codex_catalog from gateway_cmd.py, including its bool
// return: false only when the gateway is unreachable or the write fails.
func RefreshCodexCatalog(ctx *Context, force bool, proxyModels []map[string]any) bool {
	if ctx.NoProbe {
		_, _ = fmt.Fprintln(ctx.Stdout, "  Codex catalog refresh skipped because probing is disabled.")
		return true
	}
	if !force {
		current := CodexCurrentTop(ctx.Paths.CodexConfig())
		if current["model_provider"] != ProviderName {
			_, _ = fmt.Fprintln(ctx.Stdout, "  Codex catalog refresh skipped because Codex is not using llm-proxy.")
			return true
		}
	}

	models := proxyModels
	if models == nil {
		models = FetchCodexModels(ctx)
	}
	if len(models) == 0 {
		_, _ = fmt.Fprintf(ctx.Stdout, "  Codex catalog refresh skipped; gateway unavailable at %s.\n", codexProviderBaseURL(ctx))
		return false
	}

	builtinEntries := ReadCodexBuiltinCatalog(ctx.Paths.CodexModelsCache())
	entries := make([]map[string]any, 0)
	seen := make(map[string]bool)
	for _, entry := range builtinEntries {
		slug := fmt.Sprint(entry["slug"])
		if slug != "" && !seen[slug] {
			entries = append(entries, entry)
			seen[slug] = true
		}
	}

	localCount := 0
	for _, model := range models {
		modelID := fmt.Sprint(model["id"])
		if modelID == "" || seen[modelID] {
			continue
		}
		isLocal := !isOpenAIModelID(modelID)
		if isLocal {
			localCount++
		}
		entries = append(entries, CodexCatalogEntry(model, isLocal, codexProviderBaseURL(ctx)))
		seen[modelID] = true
	}

	catalog := map[string]any{
		"fetched_at":     time.Now().UTC().Format(time.RFC3339),
		"source":         "llm-proxy",
		"proxy_base_url": codexProviderBaseURL(ctx),
		"models":         entries,
	}

	if ctx.DryRun {
		DryRun(ctx, fmt.Sprintf("write %s", ctx.Paths.CodexCatalog()))
		return true
	}

	if err := os.MkdirAll(ctx.Paths.CodexCacheDir(), 0755); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: cannot create directory %s: %v\n", ctx.Paths.CodexCacheDir(), err)
		return false
	}
	data, _ := json.MarshalIndent(catalog, "", "  ")
	if err := WriteTextAtomic(ctx.Paths.CodexCatalog(), string(data)+"\n"); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: failed to write catalog: %v\n", err)
		return false
	}

	_, _ = fmt.Fprintf(ctx.Stdout, "  refreshed Codex catalog with %d model(s), including %d proxy-local model(s)\n", len(entries), localCount)
	return true
}

// SelectCodexModel picks the model to use for Codex.
// Mirrors select_codex_model from gateway_cmd.py.
func SelectCodexModel(models []map[string]any, requestedModel, currentModel string) string {
	if requestedModel != "" && strings.TrimSpace(requestedModel) != "" {
		return strings.TrimSpace(requestedModel)
	}
	var ids []string
	for _, m := range models {
		if id := fmt.Sprint(m["id"]); id != "" {
			ids = append(ids, id)
		}
	}
	localIDs := make([]string, 0)
	for _, id := range ids {
		if !isOpenAIModelID(id) {
			localIDs = append(localIDs, id)
		}
	}
	// Sort: coder/code/qwen/deepseek/llama/gemma first, then alphabetical.
	sorted := make([]string, len(localIDs))
	copy(sorted, localIDs)
	priorityRE := regexp.MustCompile(`(?i)(coder|code|qwen|deepseek|llama|gemma)`)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			priorityI := func() int {
				if priorityRE.MatchString(sorted[i]) {
					return 0
				}
				return 1
			}()
			priorityJ := func() int {
				if priorityRE.MatchString(sorted[j]) {
					return 0
				}
				return 1
			}()
			if priorityI > priorityJ || (priorityI == priorityJ && sorted[i] > sorted[j]) {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	if len(sorted) > 0 {
		return sorted[0]
	}
	if len(ids) > 0 {
		return ids[0]
	}
	if currentModel != "" && strings.TrimSpace(currentModel) != "" {
		return strings.TrimSpace(currentModel)
	}
	return CodexDefaultModel
}

// InstallCodexHook installs the SessionStart refresh hook in hooks.json.
// Mirrors install_codex_hook from gateway_cmd.py.
func InstallCodexHook(ctx *Context) {
	data := ReadJSONObject(ctx.Paths.CodexHooks())
	// Remove any previously managed hooks (both markers).
	RemoveManagedHookCommands(data, "refresh-codex-model-catalog.")
	RemoveManagedHookCommands(data, "gateway refresh")

	command := GatewayRefreshCommand("codex")
	if !HookCommandPresent(data, command) {
		hooks := EnsureDict(data, "hooks")
		sessionRaw := hooks["SessionStart"]
		var session []any
		if s, ok := sessionRaw.([]any); ok {
			session = s
		} else {
			session = make([]any, 0)
			hooks["SessionStart"] = session
		}
		session = append(session, map[string]any{
			"matcher": CodexSessionMatcher,
			"hooks": []any{
				map[string]any{
					"type":          "command",
					"command":       command,
					"timeout":       float64(10),
					"statusMessage": "Refreshing llm-proxy model catalog",
				},
			},
		})
		hooks["SessionStart"] = session
	}

	WriteJSONObject(ctx.Paths.CodexHooks(), data, ctx)
	_, _ = fmt.Fprintln(ctx.Stdout, "  Codex SessionStart refresh hook installed.")
}

// RemoveCodexHook removes the SessionStart refresh hook from hooks.json.
// Mirrors remove_codex_hook from gateway_cmd.py.
func RemoveCodexHook(ctx *Context) {
	data := ReadJSONObject(ctx.Paths.CodexHooks())
	// Python calls _remove_managed_hook_commands with "refresh-codex-model-catalog." first.
	RemoveManagedHookCommands(data, "refresh-codex-model-catalog.")

	WriteJSONObject(ctx.Paths.CodexHooks(), data, ctx)
	_, _ = fmt.Fprintln(ctx.Stdout, "  Codex SessionStart refresh hook removed.")
}
