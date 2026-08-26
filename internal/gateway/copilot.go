// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	copilotProviderName    = "ASI llm-proxy"
	copilotProviderVendor  = "customendpoint"
	copilotDefaultContext  = int64(128000)
	copilotMaxOutputTokens = int64(16384)
)

// DefaultCopilotModels contains the default SGLang and localmoe model definitions
// registered for GitHub Copilot when no pre-existing models are configured.
var DefaultCopilotModels = []map[string]any{
	{
		"id":                 "localmoe-qwen3.6-35b",
		"display_name":       "LocalMoE Qwen 3.6 35B (SGLang)",
		"context_length":     32768,
		"max_context_length": 32768,
	},
	{
		"id":                 "localmoe-qwen3.6-27b",
		"display_name":       "LocalMoE Qwen 3.6 27B (SGLang)",
		"context_length":     80000,
		"max_context_length": 80000,
	},
}

func defaultCopilotModelEntries(endpoint string) []map[string]any {
	entries := make([]map[string]any, 0, len(DefaultCopilotModels))
	for _, m := range DefaultCopilotModels {
		entries = append(entries, copilotModelEntry(m, endpoint))
	}
	return entries
}

// copilotHarness registers GitHub Copilot in VS Code with the gateway registry.
var copilotHarness = funcHarness{
	id:      "copilot",
	aliases: []string{"github-copilot"},
	enable:  func(ctx *Context, _ string) int { return EnableCopilot(ctx) },
	disable: DisableCopilot,
	status:  StatusCopilot,
	refresh: RefreshCopilotModels,
}

// copilotChatCompletionsURL returns the OpenAI-compatible endpoint Copilot
// posts to. A free function for the same reason as codexProviderBaseURL.
func copilotChatCompletionsURL(ctx *Context) string {
	return ctx.GatewayBase() + "/openai/v1/chat/completions"
}

// EnableCopilot configures VS Code's Custom Endpoint provider for llm-proxy.
func EnableCopilot(ctx *Context) int {
	path := ctx.Paths.CopilotLanguageModels()
	providers, err := readCopilotProviders(path)
	if err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot read Copilot model configuration: %v\n", err)
		return 1
	}

	var models []map[string]any
	if ctx.NoProbe {
		models = existingCopilotModels(providers)
		if len(models) == 0 {
			models = defaultCopilotModelEntries(copilotChatCompletionsURL(ctx))
		} else {
			models = rebaseCopilotModels(models, copilotChatCompletionsURL(ctx))
		}
	} else {
		models = FetchCopilotModels(ctx)
		if len(models) == 0 {
			_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: gateway model discovery failed at %s\n", ctx.AdminModelCacheURL())
			return 1
		}
	}

	updated := replaceCopilotProvider(providers, buildCopilotProvider(ctx, models))
	if err := writeCopilotProviders(path, updated, ctx); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot write Copilot model configuration: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(ctx.Stdout, "  GitHub Copilot gateway enabled with %d model(s).\n", len(models))
	_, _ = fmt.Fprintf(ctx.Stdout, "  Provider: %s\n", copilotChatCompletionsURL(ctx))
	return 0
}

// DisableCopilot removes only the ASI-managed llm-proxy provider from VS Code.
func DisableCopilot(ctx *Context) int {
	path := ctx.Paths.CopilotLanguageModels()
	providers, err := readCopilotProviders(path)
	if err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot read Copilot model configuration: %v\n", err)
		return 1
	}

	updated, removed := removeCopilotProviders(providers)
	if removed > 0 {
		if err := writeCopilotProviders(path, updated, ctx); err != nil {
			_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot write Copilot model configuration: %v\n", err)
			return 1
		}
	}

	_, _ = fmt.Fprintln(ctx.Stdout, "  GitHub Copilot gateway disabled. Other model providers were not changed.")
	return 0
}

// StatusCopilot reports the ASI-managed GitHub Copilot gateway state.
func StatusCopilot(ctx *Context) int {
	path := ctx.Paths.CopilotLanguageModels()
	providers, err := readCopilotProviders(path)
	if err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot read Copilot model configuration: %v\n", err)
		return 1
	}

	provider := findCopilotProvider(providers)
	_, _ = fmt.Fprintf(ctx.Stdout, "  chatLanguageModels.json: %s\n", FmtPath(path))
	if provider == nil {
		_, _ = fmt.Fprintln(ctx.Stdout, "  ASI llm-proxy provider: not configured")
		return 0
	}

	models := providerModels(provider)
	_, _ = fmt.Fprintln(ctx.Stdout, "  ASI llm-proxy provider: configured")
	_, _ = fmt.Fprintf(ctx.Stdout, "  endpoint: %s\n", FmtValue(firstCopilotModelURL(models)))
	_, _ = fmt.Fprintf(ctx.Stdout, "  models: %d\n", len(models))
	return 0
}

// RefreshCopilotModels refreshes the ASI-managed provider without enabling it.
func RefreshCopilotModels(ctx *Context) int {
	path := ctx.Paths.CopilotLanguageModels()
	providers, err := readCopilotProviders(path)
	if err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot read Copilot model configuration: %v\n", err)
		return 1
	}
	if findCopilotProvider(providers) == nil {
		_, _ = fmt.Fprintln(ctx.Stdout, "  Copilot model refresh skipped because the ASI llm-proxy provider is not configured.")
		return 0
	}
	if ctx.NoProbe {
		_, _ = fmt.Fprintln(ctx.Stdout, "  Copilot model refresh skipped because probing is disabled.")
		return 0
	}

	models := FetchCopilotModels(ctx)
	if len(models) == 0 {
		_, _ = fmt.Fprintf(ctx.Stdout, "  Copilot model refresh skipped; gateway unavailable at %s.\n", ctx.AdminModelCacheURL())
		return 0
	}

	updated := replaceCopilotProvider(providers, buildCopilotProvider(ctx, models))
	if err := writeCopilotProviders(path, updated, ctx); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: cannot write Copilot model configuration: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(ctx.Stdout, "  refreshed GitHub Copilot provider with %d model(s)\n", len(models))
	return 0
}

// FetchCopilotModels converts llm-proxy's gateway cache into VS Code model entries.
func FetchCopilotModels(ctx *Context) []map[string]any {
	// Send the machine-profile headers for the same reason Claude's cache
	// refresh does: /admin/model-cache hides profile-gated backends from an
	// unauthenticated caller, and those models would silently go missing from
	// the VS Code provider.
	payload := FetchJSON(ctx.AdminModelCacheURL(), 5, ctx.ProfileHeaders())
	root, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	rawModels, ok := root["models"].([]any)
	if !ok {
		return nil
	}

	seen := make(map[string]bool)
	models := make([]map[string]any, 0, len(rawModels))
	for _, raw := range rawModels {
		model, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(fmt.Sprint(model["id"]))
		if id == "" || id == "<nil>" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, copilotModelEntry(model, copilotChatCompletionsURL(ctx)))
	}
	return models
}

func copilotModelEntry(model map[string]any, endpoint string) map[string]any {
	id := strings.TrimSpace(fmt.Sprint(model["id"]))
	name := id
	if displayName := strings.TrimSpace(fmt.Sprint(model["display_name"])); displayName != "" && displayName != "<nil>" {
		name = displayName
	}

	contextWindow := copilotDefaultContext
	if value, ok := toFloat64(model["context_length"]); ok && value > 0 {
		contextWindow = int64(value)
	} else if value, ok := toFloat64(model["max_context_length"]); ok && value > 0 {
		contextWindow = int64(value)
	}
	maxOutput := copilotMaxOutputTokens
	if contextWindow <= maxOutput {
		maxOutput = contextWindow / 4
		if maxOutput < 1 {
			maxOutput = 1
		}
	}

	return map[string]any{
		"id":              id,
		"name":            name,
		"url":             endpoint,
		"toolCalling":     true,
		"vision":          false,
		"streaming":       true,
		"contextWindow":   contextWindow,
		"maxOutputTokens": maxOutput,
	}
}

func buildCopilotProvider(ctx *Context, models []map[string]any) map[string]any {
	return map[string]any{
		"name":    copilotProviderName,
		"vendor":  copilotProviderVendor,
		"apiType": "chat-completions",
		"models":  models,
	}
}

func readCopilotProviders(path string) ([]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return []any{}, nil
	}

	var providers []any
	if err := json.Unmarshal(data, &providers); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if providers == nil {
		providers = []any{}
	}
	return providers, nil
}

func writeCopilotProviders(path string, providers []any, ctx *Context) error {
	if ctx.DryRun {
		DryRun(ctx, "write "+path)
		return nil
	}
	data, err := json.MarshalIndent(providers, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal providers: %w", err)
	}
	if err := WriteTextAtomic(path, string(data)+"\n"); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func isCopilotProvider(value any) bool {
	provider, ok := value.(map[string]any)
	if !ok {
		return false
	}
	name, nameOK := provider["name"].(string)
	vendor, vendorOK := provider["vendor"].(string)
	return nameOK && vendorOK && name == copilotProviderName && vendor == copilotProviderVendor
}

func findCopilotProvider(providers []any) map[string]any {
	for _, value := range providers {
		if !isCopilotProvider(value) {
			continue
		}
		return value.(map[string]any)
	}
	return nil
}

func removeCopilotProviders(providers []any) ([]any, int) {
	updated := make([]any, 0, len(providers))
	removed := 0
	for _, value := range providers {
		if isCopilotProvider(value) {
			removed++
			continue
		}
		updated = append(updated, value)
	}
	return updated, removed
}

func replaceCopilotProvider(providers []any, desired map[string]any) []any {
	updated := make([]any, 0, len(providers)+1)
	replaced := false
	for _, value := range providers {
		if isCopilotProvider(value) {
			if !replaced {
				updated = append(updated, desired)
				replaced = true
			}
			continue
		}
		updated = append(updated, value)
	}
	if !replaced {
		updated = append(updated, desired)
	}
	return updated
}

func providerModels(provider map[string]any) []map[string]any {
	rawModels, ok := provider["models"].([]any)
	if !ok {
		if typed, typedOK := provider["models"].([]map[string]any); typedOK {
			return append([]map[string]any(nil), typed...)
		}
		return nil
	}
	models := make([]map[string]any, 0, len(rawModels))
	for _, raw := range rawModels {
		if model, ok := raw.(map[string]any); ok {
			models = append(models, model)
		}
	}
	return models
}

func existingCopilotModels(providers []any) []map[string]any {
	provider := findCopilotProvider(providers)
	if provider == nil {
		return nil
	}
	return providerModels(provider)
}

func rebaseCopilotModels(models []map[string]any, endpoint string) []map[string]any {
	rebased := make([]map[string]any, 0, len(models))
	for _, model := range models {
		copyModel := make(map[string]any, len(model))
		for key, value := range model {
			copyModel[key] = value
		}
		copyModel["url"] = endpoint
		rebased = append(rebased, copyModel)
	}
	return rebased
}

func firstCopilotModelURL(models []map[string]any) any {
	if len(models) == 0 {
		return nil
	}
	return models[0]["url"]
}
