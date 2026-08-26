// Package overlay provides the Tier-2 (tool-specific) install path:
// overlay destinations, Claude settings.json hook entries, and MCP server
// settings blocks.
package overlay

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/track"
)

// ---------------------------------------------------------------------------
// HookClaim is the manifest claim stored for a hook entry.
// Keys: "event", "matcher", "command_hash".
type HookClaim = map[string]any

// ---------------------------------------------------------------------------
// Validated events
// ---------------------------------------------------------------------------

var validEvents = map[string]bool{
	"PreToolUse":       true,
	"PostToolUse":      true,
	"UserPromptSubmit": true,
	"SessionStart":     true,
	"Stop":             true,
	"SubagentStop":     true,
	"Notification":     true,
}

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

// LoadHookConfig reads and parses catalog/hooks/<id>.json.
// Returns os.ErrNotExist if the file is missing, json.SyntaxError for
// malformed JSON.
func LoadHookConfig(catalogRoot, id string) (map[string]any, error) {
	path := filepath.Join(catalogRoot, "hooks", id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ComputeCommandHash returns a deterministic sha256:... hash of the hooks
// array, keyed on canonical (sorted-keys, no-whitespace) JSON.
// Mirrors Python: json.dumps(hooks, sort_keys=True, separators=(",", ":"))
// Go maps marshal with sorted keys; json.Encoder default is compact
// (no spaces), matching Python's separators. SetEscapeHTML(false) prevents
// Go from escaping < > & which Python's json.dumps does not do.
func ComputeCommandHash(hooks []any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(hooks); err != nil {
		return ""
	}
	// json.Encoder appends a trailing \n — strip it to match Python json.dumps.
	canonical := bytes.TrimRight(buf.Bytes(), "\n")
	digest := sha256.Sum256(canonical)
	return "sha256:" + fmt.Sprintf("%x", digest)
}

// InstallHooks merges each listed hook into Claude's settings.json.
// Returns manifest-shaped assets. Idempotent: re-installing a hook whose
// claim already matches an existing entry skips silently.
func InstallHooks(
	catalogRoot, repoRoot, scope string,
	hookIDs []string,
	dryRun bool,
) ([]track.Asset, error) {
	if len(hookIDs) == 0 {
		return nil, nil
	}

	scopes, err := scopesFor(scope)
	if err != nil {
		return nil, err
	}
	var allAssets []track.Asset

	for _, activeScope := range scopes {
		settingsPath := hookSettingsPath(activeScope, repoRoot)
		data, err := readSettings(settingsPath)
		if err != nil {
			msg.Warn(fmt.Sprintf("settings.json is not valid JSON: %s", settingsPath))
			continue
		}

		changed := false
		for _, hid := range hookIDs {
			cfg, err := LoadHookConfig(catalogRoot, hid)
			if err != nil {
				if os.IsNotExist(err) {
					msg.Warn(fmt.Sprintf("hook config not found in catalog: '%s'", hid))
				} else {
					msg.Warn(fmt.Sprintf("error reading hook config '%s': %v", hid, err))
				}
				continue
			}

			event := cfg["event"]
			if evStr, ok := event.(string); !ok || !validEvents[evStr] {
				msg.Warn(fmt.Sprintf(
					"hook '%s' has invalid event '%v'. Valid: %s",
					hid, event, validEventsList(),
				))
				continue
			}

			var hookSteps []any
			var placedScripts []string
			if _, ok := cfg["scriptAssets"].(map[string]any); ok {
				var err error
				hookSteps, placedScripts, err = materializeScriptHook(cfg, catalogRoot, settingsPath, dryRun)
				if err != nil {
					msg.Warn(fmt.Sprintf("hook '%s' script materialization failed: %v", hid, err))
					continue
				}
			} else {
				if hs, ok := cfg["hooks"].([]any); ok {
					hookSteps = hs
				} else {
					hookSteps = []any{}
				}
			}

			// Resolve {asi_bin} token dynamically.
			asiBin := resolveAsiBin(repoRoot)
			for i := range hookSteps {
				if step, ok := hookSteps[i].(map[string]any); ok {
					if cmd, ok := step["command"].(string); ok && cmd != "" {
						step["command"] = replaceAsiBinToken(cmd, asiBin)
					}
				}
			}

			commandHash := ComputeCommandHash(hookSteps)
			claim := HookClaim{
				"event":        event,
				"matcher":      cfg["matcher"],
				"command_hash": commandHash,
			}

			// Merge into settings.
			entryAdded, err := mergeHookEntry(data, event, cfg["matcher"], hookSteps, commandHash, dryRun)
			if err != nil {
				msg.Warn(fmt.Sprintf("hook '%s' merge error: %v", hid, err))
				continue
			}
			changed = changed || entryAdded

			asset := track.Asset{
				Type:    "hook",
				ID:      hid,
				Target:  "claude",
				Path:    settingsPath,
				Claim:   claim,
				Scripts: placedScripts,
			}
			allAssets = append(allAssets, asset)

			if dryRun {
				msg.Info(fmt.Sprintf("[dry-run] claude [hook] %s -> %s", hid, settingsPath))
			} else {
				msg.Info(fmt.Sprintf("claude [hook] %s -> %s", hid, settingsPath))
			}
		}

		if changed && !dryRun {
			if err := writeSettings(settingsPath, data); err != nil {
				msg.Warn(fmt.Sprintf("error writing settings.json: %v", err))
			}
		}
	}

	return allAssets, nil
}

// UninstallHookEntry removes a single hook entry identified by claim.
// Returns true when the entry was found AND removed (or would be in dry-run).
func UninstallHookEntry(settingsPath string, claim map[string]any, dryRun bool) (bool, error) {
	if _, err := os.Stat(settingsPath); os.IsNotExist(err) {
		return false, nil
	}

	data, err := readSettings(settingsPath)
	if err != nil {
		msg.Warn(fmt.Sprintf("settings.json is not valid JSON: %s", settingsPath))
		return false, nil
	}

	hooksMap, ok := data["hooks"].(map[string]interface{})
	if !ok {
		return false, nil
	}

	event := claim["event"]
	evStr, _ := event.(string)
	matcher, _ := claim["matcher"].(string)
	eventArray, ok := hooksMap[evStr].([]interface{})
	if !ok {
		return false, nil
	}

	expectedHash, _ := claim["command_hash"].(string)
	matchedIndex, driftIndex := findHookEntry(eventArray, matcher, expectedHash)

	if matchedIndex < 0 {
		if driftIndex >= 0 {
			msg.Warn(fmt.Sprintf(
				"hook drift: matcher '%s' exists for event '%v' but command was edited; skipping uninstall",
				matcher, event,
			))
		}
		return false, nil
	}

	if dryRun {
		msg.Info(fmt.Sprintf(
			"[dry-run] remove hook entry event=%v matcher=%s from %s",
			event, matcher, settingsPath,
		))
		return true, nil
	}

	// Remove the entry.
	newArray := make([]interface{}, 0, len(eventArray)-1)
	for i, entry := range eventArray {
		if i == matchedIndex {
			continue
		}
		newArray = append(newArray, entry)
	}

	if len(newArray) == 0 {
		delete(hooksMap, evStr)
	} else {
		hooksMap[evStr] = newArray
	}

	if len(hooksMap) == 0 {
		delete(data, "hooks")
	}

	if len(data) == 0 {
		_ = os.Remove(settingsPath)
		return true, nil
	}

	if err := writeSettings(settingsPath, data); err != nil {
		return false, err
	}
	return true, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func validEventsList() string {
	var events []string
	for e := range validEvents {
		events = append(events, e)
	}
	// Sort for deterministic output.
	for i := 0; i < len(events); i++ {
		for j := i + 1; j < len(events); j++ {
			if events[i] > events[j] {
				events[i], events[j] = events[j], events[i]
			}
		}
	}
	return fmt.Sprintf("%v", events)
}

func materializeScriptHook(
	cfg map[string]any,
	catalogRoot, settingsPath string,
	dryRun bool,
) ([]any, []string, error) {
	spec, ok := cfg["scriptAssets"].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("hook config has no scriptAssets block")
	}
	sourceDir, ok := spec["sourceDir"].(string)
	if !ok {
		return nil, nil, fmt.Errorf("scriptAssets.sourceDir missing or not a string")
	}
	srcDir := filepath.Join(catalogRoot, "hooks", sourceDir)
	installSubdir, _ := spec["installSubdir"].(string)
	if installSubdir == "" {
		installSubdir = "asi-scripts"
	}
	destDir := filepath.Join(filepath.Dir(settingsPath), installSubdir)

	filesAny, ok := spec["files"]
	if !ok {
		return nil, nil, fmt.Errorf("scriptAssets missing 'files' array")
	}
	files, ok := filesAny.([]any)
	if !ok {
		return nil, nil, fmt.Errorf("scriptAssets 'files' is not an array: %T", filesAny)
	}

	var placed []string
	for _, f := range files {
		fname, ok := f.(string)
		if !ok {
			return nil, nil, fmt.Errorf("scriptAssets 'files' entry is not a string: %T", f)
		}
		src := filepath.Join(srcDir, fname)
		dst := filepath.Join(destDir, fname)
		if dryRun {
			placed = append(placed, dst)
			continue
		}
		if _, err := os.Stat(src); os.IsNotExist(err) {
			msg.Warn(fmt.Sprintf("hook script asset missing in catalog: %s", src))
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			msg.Warn(fmt.Sprintf("error reading hook script asset %s: %v", src, err))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			msg.Warn(fmt.Sprintf("error creating directory %s: %v", filepath.Dir(dst), err))
			continue
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			msg.Warn(fmt.Sprintf("error writing hook script asset %s: %v", dst, err))
			continue
		}
		placed = append(placed, dst)
	}

	// Pick the OS-appropriate command template, falling back to the other
	// OS's template when only one is provided (Python indexes strictly and
	// would KeyError; the graceful fallback keeps single-OS hook configs
	// usable cross-platform).
	cmdMap, ok := spec["command"].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("scriptAssets.command missing or not a map")
	}
	osKey, altKey := "unix", "windows"
	if isWindows() {
		osKey, altKey = "windows", "unix"
	}
	cmdTemplate, ok := cmdMap[osKey].(string)
	if !ok {
		if cmdTemplate, ok = cmdMap[altKey].(string); !ok {
			return nil, nil, fmt.Errorf("scriptAssets.command has no usable template")
		}
	}

	// Resolve {script_dir} token.
	scriptDir := destDir
	command := replaceScriptDirToken(cmdTemplate, scriptDir)

	timeout, _ := cfg["timeout"].(float64)
	if timeout == 0 {
		timeout = 10000 // default
	}

	return []any{
		map[string]any{
			"type":    "command",
			"command": command,
			"timeout": timeout,
		},
	}, placed, nil
}

func hookSettingsPath(scope, repoRoot string) string {
	if scope == "local" {
		return filepath.Join(repoRoot, ".claude", "settings.json")
	}
	// global
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	if home == "" {
		home = "/Users/anonymous"
	}
	return filepath.Join(home, ".claude", "settings.json")
}

func scopesFor(scope string) ([]string, error) {
	switch scope {
	case "both":
		return []string{"local", "global"}, nil
	case "local", "global":
		return []string{scope}, nil
	default:
		return nil, fmt.Errorf("unsupported scope '%s'", scope)
	}
}

func readSettings(path string) (map[string]interface{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]interface{}{}, nil
		}
		return nil, err
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// writeSettings writes settings.json atomically via a temp-file + os.Rename
// swap in the same directory as the target, mirroring
// track.writeManifestPayload. This ensures a kill mid-write never leaves
// invalid JSON behind for a later install to silently skip.
func writeSettings(path string, data map[string]interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Swap failed — remove the temp file so no partial artifact remains.
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func mergeHookEntry(
	data map[string]interface{},
	event, matcher any,
	hooks []any,
	commandHash string,
	dryRun bool,
) (bool, error) {
	hooksMap, ok := data["hooks"].(map[string]interface{})
	if !ok {
		hooksMap = map[string]interface{}{}
		data["hooks"] = hooksMap
	}

	evStr, _ := event.(string)
	eventArray, ok := hooksMap[evStr].([]interface{})
	if !ok {
		eventArray = []interface{}{}
	}

	// Idempotent dedupe: if any existing entry matches our claim, skip.
	if entryMatchesExists(eventArray, matcher, commandHash) {
		return false, nil
	}

	// Append new entry.
	newEntry := map[string]interface{}{
		"matcher": matcher,
		"hooks":   hooks,
	}
	eventArray = append(eventArray, newEntry)
	hooksMap[evStr] = eventArray
	return true, nil
}

func entryMatchesExists(eventArray []interface{}, matcher, commandHash any) bool {
	matcherStr, _ := matcher.(string)
	hashStr, _ := commandHash.(string)
	for _, entry := range eventArray {
		e, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		entryMatcher, _ := e["matcher"].(string)
		if entryMatcher != matcherStr {
			continue
		}
		entryHooks, _ := e["hooks"].([]any)
		if ComputeCommandHash(entryHooks) == hashStr {
			return true
		}
	}
	return false
}

func findHookEntry(eventArray []interface{}, matcher, commandHash any) (matched, drift int) {
	matcherStr, _ := matcher.(string)
	hashStr, _ := commandHash.(string)
	for i, entry := range eventArray {
		e, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		entryMatcher, _ := e["matcher"].(string)
		if entryMatcher != matcherStr {
			continue
		}
		entryHooks, _ := e["hooks"].([]any)
		if ComputeCommandHash(entryHooks) == hashStr {
			return i, -1
		}
		drift = i
	}
	return -1, drift
}

func resolveAsiBin(repoRoot string) string {
	execPath, err := os.Executable()
	if err != nil {
		return "asi"
	}
	return execPath
}

func replaceAsiBinToken(command, asiBin string) string {
	return replaceToken(command, "{asi_bin}", asiBin)
}

func replaceScriptDirToken(command, scriptDir string) string {
	return replaceToken(command, "{script_dir}", scriptDir)
}

func replaceToken(command, token, replacement string) string {
	if command == "" {
		return ""
	}
	return strings.ReplaceAll(command, token, replacement)
}

func isWindows() bool {
	return runtime.GOOS == "windows"
}
