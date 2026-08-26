// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// JSON helpers
// ---------------------------------------------------------------------------

// ReadJSONObject reads a JSON file and returns it as map[string]any.
// Returns an empty map if the file does not exist, is invalid JSON,
// or the top-level value is not a JSON object.
func ReadJSONObject(path string) map[string]any {
	// Mirrors _read_json_object: always a usable (possibly empty) dict,
	// never nil — callers mutate the result in place.
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return map[string]any{}
	}
	m, ok := parsed.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return m
}

// WriteJSONObject writes data as indented JSON to path, creating parents.
// If ctx.DryRun is true, prints a dry-run message and skips the write.
func WriteJSONObject(path string, data map[string]any, ctx *Context) {
	if ctx.DryRun {
		DryRun(ctx, fmt.Sprintf("write %s", path))
		return
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: failed to marshal JSON: %v\n", err)
		return
	}
	if err := WriteTextAtomic(path, string(encoded)+"\n"); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: failed to write %s: %v\n", path, err)
	}
}

// ---------------------------------------------------------------------------
// Atomic text write
// ---------------------------------------------------------------------------

// WriteTextAtomic writes text to path atomically via a tmp file + rename.
func WriteTextAtomic(path string, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---------------------------------------------------------------------------
// Dict helper
// ---------------------------------------------------------------------------

// EnsureDict ensures data[key] is a map[string]any, creating one if needed.
func EnsureDict(data map[string]any, key string) map[string]any {
	v := data[key]
	if m, ok := v.(map[string]any); ok {
		return m
	}
	m := make(map[string]any)
	data[key] = m
	return m
}

// ---------------------------------------------------------------------------
// Hook helpers
// ---------------------------------------------------------------------------

// HookCommandPresent checks if needle appears in any command hook within settings.
func HookCommandPresent(settings map[string]any, needle string) bool {
	hooksRaw, ok := settings["hooks"]
	if !ok {
		return false
	}
	hooks, ok := hooksRaw.(map[string]any)
	if !ok {
		return false
	}
	for _, groupsRaw := range hooks {
		groups, ok := groupsRaw.([]any)
		if !ok {
			continue
		}
		for _, groupRaw := range groups {
			group, ok := groupRaw.(map[string]any)
			if !ok {
				continue
			}
			hooksArr, ok := group["hooks"]
			if !ok {
				continue
			}
			hList, ok := hooksArr.([]any)
			if !ok {
				continue
			}
			for _, hookRaw := range hList {
				hook, ok := hookRaw.(map[string]any)
				if !ok {
					continue
				}
				cmd := hook["command"]
				if cmd != nil && strings.Contains(fmt.Sprint(cmd), needle) {
					return true
				}
			}
		}
	}
	return false
}

// managedHookCommand reports whether a hook command string is an ASI-managed
// gateway refresh hook. Matched on the subcommand rather than on the binary
// path so that a differently-named asi binary still gets its hooks cleaned up.
func managedHookCommand(cmd string) bool {
	return strings.Contains(cmd, "gateway refresh")
}

// RemoveManagedHookCommands removes managed gateway refresh hooks from settings.
// marker is a required substring; the hook is also removed if it contains
// "asi-gateway" or "gateway refresh".
func RemoveManagedHookCommands(settings map[string]any, marker string) {
	hooksRaw, ok := settings["hooks"]
	if !ok {
		return
	}
	hooks, ok := hooksRaw.(map[string]any)
	if !ok {
		return
	}

	emptyEvents := make([]string, 0)
	for event, groupsRaw := range hooks {
		groups, ok := groupsRaw.([]any)
		if !ok {
			continue
		}
		newGroups := make([]any, 0)
		for _, groupRaw := range groups {
			group, ok := groupRaw.(map[string]any)
			if !ok {
				newGroups = append(newGroups, groupRaw)
				continue
			}
			hooksArr, ok := group["hooks"]
			if !ok {
				newGroups = append(newGroups, groupRaw)
				continue
			}
			hList, ok := hooksArr.([]any)
			if !ok {
				newGroups = append(newGroups, groupRaw)
				continue
			}
			remaining := make([]any, 0)
			for _, hookRaw := range hList {
				hook, ok := hookRaw.(map[string]any)
				if !ok {
					remaining = append(remaining, hookRaw)
					continue
				}
				cmd := hook["command"]
				if cmd == nil {
					remaining = append(remaining, hookRaw)
					continue
				}
				cmdStr := fmt.Sprint(cmd)
				// Two independent removal predicates:
				//
				//  1. managedHookCommand — any hook invoking "gateway refresh".
				//     DELIBERATE DEVIATION from _remove_managed_hook_commands,
				//     which additionally required the command to contain "asi"
				//     or "installer". Because InstallClaudeHook embeds
				//     os.Executable() in the command, that extra condition made
				//     removal depend on the binary being *named* asi: build or
				//     install it as anything else and `gateway off` silently
				//     left its own SessionStart hook behind while reporting it
				//     removed. "gateway refresh" alone identifies the hook — it
				//     is this feature's own subcommand — and is the same string
				//     HookCommandPresent already uses to report status, so
				//     install, status and removal now agree on one predicate.
				//
				//  2. marker — legacy script-era hooks (refresh-gateway-cache.,
				//     refresh-codex-model-catalog.) that predate the subcommand.
				if managedHookCommand(cmdStr) || strings.Contains(cmdStr, marker) {
					continue
				}
				remaining = append(remaining, hookRaw)
			}
			if len(remaining) > 0 {
				updated := make(map[string]any)
				for k, v := range group {
					updated[k] = v
				}
				updated["hooks"] = remaining
				newGroups = append(newGroups, updated)
			}
			// A fully-emptied group is simply dropped; the event is only
			// removed when NO groups survive (mirrors Python's event-level
			// empty_events, not group-level).
		}
		if len(newGroups) > 0 {
			hooks[event] = newGroups
		} else {
			emptyEvents = append(emptyEvents, event)
		}
	}
	for _, event := range emptyEvents {
		delete(hooks, event)
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	}
}

// ---------------------------------------------------------------------------
// HTTP fetch / probe
// ---------------------------------------------------------------------------

// FetchText fetches the body of a URL as a string. Returns "" on error.
func FetchText(rawURL string, timeout float64) string {
	return FetchTextWithHeaders(rawURL, timeout, nil)
}

// FetchTextWithHeaders is FetchText with extra request headers attached —
// used to carry the machine-profile key to profile-scoped proxy endpoints.
func FetchTextWithHeaders(rawURL string, timeout float64, headers map[string]string) string {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return ""
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: time.Duration(timeout * float64(time.Second))}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	return string(data)
}

// ParseCustomHeaders parses Claude Code's ANTHROPIC_CUSTOM_HEADERS format —
// newline-separated "Name: Value" pairs — into a header map. Malformed lines
// (no colon, empty name) are skipped. Returns nil for empty input so callers
// can pass the result straight to FetchTextWithHeaders.
func ParseCustomHeaders(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	headers := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		name, value, found := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !found || name == "" {
			continue
		}
		headers[name] = strings.TrimSpace(value)
	}
	if len(headers) == 0 {
		return nil
	}
	return headers
}

// FetchJSON fetches a URL and unmarshals the response as any. Returns nil on error.
func FetchJSON(rawURL string, timeout float64, headers map[string]string) any {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	ctx := &http.Client{Timeout: time.Duration(timeout * float64(time.Second))}
	resp, err := ctx.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var result any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil
	}
	return result
}

// ProbeHTTP checks if a URL returns valid JSON with status 200.
func ProbeHTTP(rawURL string, timeout float64) bool {
	return FetchJSON(rawURL, timeout, nil) != nil
}

// ProbePort checks if a TCP port is open for the given URL.
func ProbePort(rawURL string, timeout float64) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := parsed.Hostname()
	if host == "" {
		return false
	}
	port := parsed.Port()
	if port == "" {
		if parsed.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := host + ":" + port
	conn, err := net.DialTimeout("tcp", addr, time.Duration(timeout*float64(time.Second)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// ---------------------------------------------------------------------------
// Codex model helpers
// ---------------------------------------------------------------------------

// FetchCodexModels fetches the model list from the Codex provider base URL.
// Returns nil on error or if no models found.
func FetchCodexModels(ctx *Context) []map[string]any {
	if !ProbePort(ctx.GatewayURL, 0.8) {
		return nil
	}
	token := os.Getenv("CODEX_GATEWAY_OPENAI_TOKEN")
	if token == "" {
		token = os.Getenv("OPENAI_API_KEY")
	}
	headers := map[string]string{}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	payload := FetchJSON(codexProviderBaseURL(ctx)+"/models", 5, headers)
	if payload == nil {
		return nil
	}
	parsed, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	data, ok := parsed["data"]
	if !ok {
		return nil
	}
	models, ok := data.([]any)
	if !ok {
		return nil
	}
	result := make([]map[string]any, 0, len(models))
	for _, item := range models {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if m["id"] == nil {
			continue
		}
		result = append(result, m)
	}
	return result
}

// openAIModelRE matches OpenAI model ID prefixes.
var openAIModelRE = regexp.MustCompile(`^(gpt-|o[0-9]|o1|o3|o4|o5|chatgpt-|codex-)`)

// isOpenAIModelID returns true if modelID looks like an OpenAI model ID.
func isOpenAIModelID(modelID string) bool {
	return openAIModelRE.MatchString(modelID)
}

// ReadCodexBuiltinCatalog reads the Codex built-in model cache file.
func ReadCodexBuiltinCatalog(path string) []map[string]any {
	parsed := ReadJSONObject(path)
	if parsed == nil {
		return nil
	}
	modelsRaw, ok := parsed["models"]
	if !ok {
		return nil
	}
	models, ok := modelsRaw.([]any)
	if !ok {
		return nil
	}
	result := make([]map[string]any, 0, len(models))
	for _, item := range models {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, m)
	}
	return result
}

// CodexCatalogEntry builds a Codex model catalog entry from a proxy model response.
// NOTE (intentional deviation from Python _codex_catalog_entry): Go defaults
// each optional field only when the key is ABSENT (x == nil), whereas the
// Python source defaults on any falsy value (model.get("x") or <default>).
// An explicit false/0/"" from the proxy is therefore preserved here rather
// than coerced to the default — the more correct behavior for a real value.
func CodexCatalogEntry(model map[string]any, isLocal bool, providerBaseURL string) map[string]any {
	modelID := fmt.Sprint(model["id"])
	displayName := model["display_name"]
	if displayName == nil {
		displayName = modelID
	}
	displayNameStr := fmt.Sprint(displayName)

	// Mirrors _codex_catalog_entry: prefer the loaded context_length, fall
	// back to max_context_length, then the legacy constant; max_context_window
	// is max_context_length or whatever context_window resolved to.
	var contextLength, maxContextLength int64
	if cl, ok := toFloat64(model["context_length"]); ok {
		contextLength = int64(cl)
	}
	if mcl, ok := toFloat64(model["max_context_length"]); ok {
		maxContextLength = int64(mcl)
	}
	contextWindow := contextLength
	if contextWindow == 0 {
		contextWindow = maxContextLength
	}
	if contextWindow == 0 {
		contextWindow = int64(128000) // legacy default
	}
	maxContextWindow := maxContextLength
	if maxContextWindow == 0 {
		maxContextWindow = contextWindow
	}

	ownedBy := model["owned_by"]
	if ownedBy == nil {
		ownedBy = ProviderName
	}

	baseInstructions := model["base_instructions"]
	if baseInstructions == nil {
		baseInstructions = ""
	}

	supportsReasoning := model["supports_reasoning_summaries"]
	if supportsReasoning == nil {
		supportsReasoning = true
	}

	includeSkills := model["include_skills_usage_instructions"]
	if includeSkills == nil {
		includeSkills = false
	}

	defaultReasoningSummary := model["default_reasoning_summary"]
	if defaultReasoningSummary == nil {
		defaultReasoningSummary = "none"
	}

	supportVerbosity := model["support_verbosity"]
	if supportVerbosity == nil {
		supportVerbosity = true
	}

	defaultVerbosity := model["default_verbosity"]
	if defaultVerbosity == nil {
		defaultVerbosity = "medium"
	}

	applyPatchTool := model["apply_patch_tool_type"]
	if applyPatchTool == nil {
		applyPatchTool = "freeform"
	}

	webSearchTool := model["web_search_tool_type"]
	if webSearchTool == nil {
		webSearchTool = "text_and_image"
	}

	truncationPolicy := model["truncation_policy"]
	if truncationPolicy == nil {
		truncationPolicy = map[string]any{"mode": "tokens", "limit": float64(10000)}
	}

	supportsImageDetail := model["supports_image_detail_original"]
	if supportsImageDetail == nil {
		supportsImageDetail = true
	}

	effectiveContextPct := model["effective_context_window_percent"]
	if effectiveContextPct == nil {
		effectiveContextPct = float64(95)
	}

	experimentalTools := model["experimental_supported_tools"]
	if experimentalTools == nil {
		experimentalTools = []any{}
	}

	supportsSearch := model["supports_search_tool"]
	if supportsSearch == nil {
		supportsSearch = true
	}

	additionalSpeedTiers := model["additional_speed_tiers"]
	if additionalSpeedTiers == nil {
		additionalSpeedTiers = []any{}
	}

	serviceTiers := model["service_tiers"]
	if serviceTiers == nil {
		serviceTiers = []any{}
	}

	return map[string]any{
		"slug":         modelID,
		"display_name": displayNameStr,
		"description": func() string {
			if isLocal {
				return "LLM proxy backend model served through " + providerBaseURL + "."
			}
			return "OpenAI-compatible model discovered through llm-proxy."
		}(),
		"default_reasoning_level": "medium",
		"supported_reasoning_levels": []any{
			map[string]any{"effort": "low", "description": "Fast responses with lighter reasoning"},
			map[string]any{"effort": "medium", "description": "Balances speed and reasoning depth"},
			map[string]any{"effort": "high", "description": "Greater reasoning depth for complex tasks"},
		},
		"shell_type":       "shell_command",
		"visibility":       "list",
		"supported_in_api": true,
		"priority": func() float64 {
			if isLocal {
				return 40
			}
			return 90
		}(),
		"supports_parallel_tool_calls":      true,
		"context_window":                    float64(contextWindow),
		"max_context_window":                float64(maxContextWindow),
		"input_modalities":                  []any{"text"},
		"use_responses_lite":                false,
		"owned_by":                          ownedBy,
		"base_instructions":                 baseInstructions,
		"supports_reasoning_summaries":      supportsReasoning,
		"include_skills_usage_instructions": includeSkills,
		"default_reasoning_summary":         defaultReasoningSummary,
		"support_verbosity":                 supportVerbosity,
		"default_verbosity":                 defaultVerbosity,
		"apply_patch_tool_type":             applyPatchTool,
		"web_search_tool_type":              webSearchTool,
		"truncation_policy":                 truncationPolicy,
		"supports_image_detail_original":    supportsImageDetail,
		"effective_context_window_percent":  effectiveContextPct,
		"experimental_supported_tools":      experimentalTools,
		"supports_search_tool":              supportsSearch,
		"additional_speed_tiers":            additionalSpeedTiers,
		"service_tiers":                     serviceTiers,
		"availability_nux":                  model["availability_nux"],
		"upgrade":                           model["upgrade"],
		"model_messages":                    model["model_messages"],
	}
}

// toFloat64 converts any numeric type to float64.
func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case nil:
		return 0, false
	default:
		return 0, false
	}
}

// ---------------------------------------------------------------------------
// TOML helpers
// ---------------------------------------------------------------------------

// TomlEscape escapes a string for safe embedding in a TOML double-quoted value.
func TomlEscape(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "\\", "\\\\"), `"`, `\"`)
}

// TomlStringLine produces a TOML key = "value" line with proper escaping.
func TomlStringLine(key, value string) string {
	return key + ` = "` + TomlEscape(value) + `"`
}

// CodexText reads a file's content, returning "" if it doesn't exist.
func CodexText(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// TopLevelTomlValue extracts the value of a top-level TOML key from text.
// Only looks before the first [table] header.
func TopLevelTomlValue(text, key string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			break
		}
		// Quoted value
		if m := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=\s*"([^"]*)"`).FindStringSubmatch(line); m != nil {
			return m[1]
		}
		// Bare value
		if m := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=\s*([^#\s]+)`).FindStringSubmatch(line); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

// CodexCurrentTop extracts the top-level model, model_provider, and model_catalog_json from a Codex config.
func CodexCurrentTop(configPath string) map[string]string {
	text := CodexText(configPath)
	return map[string]string{
		"model":              TopLevelTomlValue(text, "model"),
		"model_provider":     TopLevelTomlValue(text, "model_provider"),
		"model_catalog_json": TopLevelTomlValue(text, "model_catalog_json"),
	}
}

// CodexProviderTable extracts key-value pairs from the [model_providers.llm-proxy] table.
func CodexProviderTable(configPath string) map[string]string {
	text := CodexText(configPath)
	values := make(map[string]string)
	inTable := false
	for _, line := range strings.Split(text, "\n") {
		header := regexp.MustCompile(`^\s*\[([^\]]+)\]\s*$`).FindStringSubmatch(line)
		if header != nil {
			inTable = header[1] == "model_providers."+ProviderName
			continue
		}
		if !inTable {
			continue
		}
		if m := regexp.MustCompile(`^\s*([^=\s]+)\s*=\s*"([^"]*)"`).FindStringSubmatch(line); m != nil {
			values[m[1]] = m[2]
			continue
		}
		if m := regexp.MustCompile(`^\s*([^=\s]+)\s*=\s*([^#\s]+)`).FindStringSubmatch(line); m != nil {
			values[m[1]] = strings.TrimSpace(m[2])
		}
	}
	return values
}

// ReadConfigLines reads a file and returns its lines.
func ReadConfigLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	// Mirrors Python splitlines(): no trailing empty entry, tolerate CRLF.
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return []string{}
	}
	return strings.Split(text, "\n")
}

// RemoveCodexGatewayConfig removes gateway-related top-level keys and the llm-proxy provider table.
func RemoveCodexGatewayConfig(lines []string, removeModel bool) []string {
	output := make([]string, 0, len(lines))
	topLevel := true
	skipTable := false

	for _, line := range lines {
		header := regexp.MustCompile(`^\s*\[([^\]]+)\]\s*$`).FindStringSubmatch(line)
		if header != nil {
			topLevel = false
			table := header[1]
			skipTable = table == "model_providers."+ProviderName || strings.HasPrefix(table, "model_providers."+ProviderName+".")
			if skipTable {
				continue
			}
		}
		if skipTable {
			continue
		}
		if topLevel {
			if regexp.MustCompile(`^\s*model_provider\s*=`).MatchString(line) {
				continue
			}
			if regexp.MustCompile(`^\s*model_catalog_json\s*=`).MatchString(line) {
				continue
			}
			if removeModel && regexp.MustCompile(`^\s*model\s*=`).MatchString(line) {
				continue
			}
		}
		output = append(output, line)
	}
	return output
}

// InsertTopLevelLines inserts topLines before the first [table] header in lines.
func InsertTopLevelLines(lines []string, topLines []string) []string {
	if len(topLines) == 0 {
		return append([]string(nil), lines...)
	}
	output := make([]string, 0, len(lines)+len(topLines)+1)
	inserted := false
	for _, line := range lines {
		if !inserted && regexp.MustCompile(`^\s*\[`).MatchString(line) {
			output = append(output, topLines...)
			output = append(output, "")
			inserted = true
		}
		output = append(output, line)
	}
	if !inserted {
		if len(output) > 0 && strings.TrimSpace(output[len(output)-1]) != "" {
			output = append(output, "")
		}
		output = append(output, topLines...)
	}
	return output
}

// WriteCodexGatewayConfig writes gateway config to the Codex config.toml.
func WriteCodexGatewayConfig(ctx *Context, selectedModel string) {
	clean := RemoveCodexGatewayConfig(ReadConfigLines(ctx.Paths.CodexConfig()), true)
	topLines := []string{
		TomlStringLine("model", selectedModel),
		TomlStringLine("model_provider", ProviderName),
		TomlStringLine("model_catalog_json", CodexCatalogTOMLPath),
	}
	lines := InsertTopLevelLines(clean, topLines)
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
		lines = append(lines, "")
	}
	lines = append(lines,
		"[model_providers."+ProviderName+"]",
		TomlStringLine("name", "LLM Proxy"),
		TomlStringLine("base_url", codexProviderBaseURL(ctx)),
		TomlStringLine("wire_api", "responses"),
		"requires_openai_auth = true",
	)
	if ctx.DryRun {
		DryRun(ctx, "write "+ctx.Paths.CodexConfig())
		return
	}
	if err := os.MkdirAll(filepath.Dir(ctx.Paths.CodexConfig()), 0755); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: cannot create directory %s: %v\n", filepath.Dir(ctx.Paths.CodexConfig()), err)
		return
	}
	if err := WriteTextAtomic(ctx.Paths.CodexConfig(), strings.Join(lines, "\n")+"\n"); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: failed to write %s: %v\n", ctx.Paths.CodexConfig(), err)
	}
}

// ReadCodexBackup reads the Codex backup file, returning nil if missing or empty.
func ReadCodexBackup(path string) map[string]any {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	data := ReadJSONObject(path)
	if data == nil {
		return nil
	}
	return data
}

// ---------------------------------------------------------------------------
// Dry-run / formatting helpers
// ---------------------------------------------------------------------------

// DryRun prints a [dry-run] message.
func DryRun(ctx *Context, message string) {
	_, _ = fmt.Fprintf(ctx.Stdout, "  [dry-run] %s\n", message)
}

// FmtValue formats a value for display: nil/empty → "<unset>", otherwise str.
func FmtValue(value any) string {
	if value == nil || fmt.Sprint(value) == "" {
		return "<unset>"
	}
	return fmt.Sprint(value)
}

// FmtPath formats a path for display.
func FmtPath(path string) string {
	return path
}

// SaveCodexBackup saves the current Codex config state as a backup file.
func SaveCodexBackup(ctx *Context, current map[string]string) {
	if _, err := os.Stat(ctx.Paths.CodexBackup()); err == nil {
		return // backup already exists
	}
	backup := map[string]any{
		"created_at":         time.Now().UTC().Format(time.RFC3339),
		"model":              current["model"],
		"model_provider":     current["model_provider"],
		"model_catalog_json": current["model_catalog_json"],
	}
	if ctx.DryRun {
		DryRun(ctx, "write "+ctx.Paths.CodexBackup())
		return
	}
	if err := os.MkdirAll(ctx.Paths.CodexCacheDir(), 0755); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: cannot create directory %s: %v\n", ctx.Paths.CodexCacheDir(), err)
		return
	}
	data, _ := json.MarshalIndent(backup, "", "  ")
	if err := WriteTextAtomic(ctx.Paths.CodexBackup(), string(data)+"\n"); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: failed to write backup: %v\n", err)
	}
}

// RestoreCodexDirectConfig restores the Codex config from backup.
func RestoreCodexDirectConfig(ctx *Context) {
	if _, configErr := os.Stat(ctx.Paths.CodexConfig()); os.IsNotExist(configErr) && ReadCodexBackup(ctx.Paths.CodexBackup()) == nil {
		return
	}
	current := CodexCurrentTop(ctx.Paths.CodexConfig())
	removeModel := current["model_provider"] == ProviderName
	clean := RemoveCodexGatewayConfig(ReadConfigLines(ctx.Paths.CodexConfig()), removeModel)
	backup := ReadCodexBackup(ctx.Paths.CodexBackup())
	var topLines []string

	if backup != nil {
		if m, ok := backup["model"]; ok && m != nil {
			topLines = append(topLines, TomlStringLine("model", fmt.Sprint(m)))
		}
		if mp, ok := backup["model_provider"]; ok && mp != nil && fmt.Sprint(mp) != ProviderName {
			topLines = append(topLines, TomlStringLine("model_provider", fmt.Sprint(mp)))
		}
		if mc, ok := backup["model_catalog_json"]; ok && mc != nil && fmt.Sprint(mc) != CodexCatalogTOMLPath {
			topLines = append(topLines, TomlStringLine("model_catalog_json", fmt.Sprint(mc)))
		}
	}

	if len(topLines) == 0 && removeModel {
		topLines = append(topLines, TomlStringLine("model", CodexDefaultModel))
	}

	final := InsertTopLevelLines(clean, topLines)
	if ctx.DryRun {
		DryRun(ctx, "write "+ctx.Paths.CodexConfig())
		return
	}
	if err := os.MkdirAll(filepath.Dir(ctx.Paths.CodexConfig()), 0755); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: cannot create directory %s: %v\n", filepath.Dir(ctx.Paths.CodexConfig()), err)
		return
	}
	if err := WriteTextAtomic(ctx.Paths.CodexConfig(), strings.Join(final, "\n")+"\n"); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: failed to write config: %v\n", err)
	}
}

// osExecutable is the function used to resolve the running binary path.
// Overridden in tests to avoid depending on the real executable.
var osExecutable = os.Executable

// GatewayRefreshCommand builds the command string for refreshing gateway models.
func GatewayRefreshCommand(target string) string {
	exe, err := osExecutable()
	if err == nil {
		return fmt.Sprintf(`"%s" gateway refresh --targets %s`, exe, target)
	}
	// Fallback: bare binary name (works when the dir is on PATH).
	return "asi gateway refresh --targets " + target
}
