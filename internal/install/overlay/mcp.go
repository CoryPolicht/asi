package overlay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/track"
)

var supportedTargets = map[string]bool{
	"claude": true,
	"gemini": true,
}

var unsupportedTargets = map[string]bool{
	"copilot": true,
	"openai":  true,
}

// LoadMCPConfig loads and parses catalog/mcp/<mcpID>.json.
func LoadMCPConfig(catalogRoot, mcpID string) (map[string]any, error) {
	path := filepath.Join(catalogRoot, "mcp", mcpID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("MCP config not found: %s", path)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ComputeBlockHash returns a deterministic sha256:... hash of an MCP server block.
func ComputeBlockHash(block map[string]any) string {
	canonical := canonicalJSON(block)
	digest := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(digest[:])
}

// canonicalJSON returns a canonically-serialized JSON byte slice (sorted keys, no whitespace).
func canonicalJSON(v any) []byte {
	switch v := v.(type) {
	case map[string]any:
		return canonicalMap(v)
	case []any:
		return canonicalSlice(v)
	default:
		b, _ := json.Marshal(v)
		return b
	}
}

func canonicalMap(m map[string]any) []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`"` + k + `"`)
		sb.WriteString(":")
		sb.Write(canonicalJSON(m[k]))
	}
	sb.WriteString("}")
	return []byte(sb.String())
}

func canonicalSlice(s []any) []byte {
	var sb strings.Builder
	sb.WriteString("[")
	for i, v := range s {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.Write(canonicalJSON(v))
	}
	sb.WriteString("]")
	return []byte(sb.String())
}

// SettingsPath returns the settings.json path for a (target, scope) pair.
func SettingsPath(target, scope, repoRoot string) (string, error) {
	if !supportedTargets[target] && !unsupportedTargets[target] {
		return "", fmt.Errorf("unsupported MCP target '%s'", target)
	}
	base := ""
	switch target {
	case "claude":
		base = ".claude"
	case "gemini":
		base = ".gemini"
	default:
		return "", fmt.Errorf("unsupported MCP target '%s'", target)
	}

	if scope == "local" {
		return filepath.Join(repoRoot, base, "settings.json"), nil
	}
	if scope == "global" {
		home, err := homeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, base, "settings.json"), nil
	}
	return "", fmt.Errorf("unsupported scope '%s'", scope)
}

// InstallMCPServers merges MCP server entries into the target's settings.json.
func InstallMCPServers(
	catalogRoot, repoRoot, scope, target string,
	mcpIDs []string,
	dryRun bool,
	overwriteLocal bool,
	priorClaims map[string]map[string]any,
) ([]track.Asset, error) {
	if len(mcpIDs) == 0 {
		return nil, nil
	}

	// Check unsupported targets.
	if unsupportedTargets[target] {
		msg.Warn("MCP servers are not supported for target '" + target + "'; skipping " + fmt.Sprint(len(mcpIDs)) + " entries")
		return nil, nil
	}

	if !supportedTargets[target] {
		return nil, fmt.Errorf("unsupported MCP target '%s'. Must be one of: claude, gemini", target)
	}

	scopes, err := scopesFor(scope)
	if err != nil {
		return nil, err
	}
	var installed []track.Asset

	for _, s := range scopes {
		settingsPath, err := SettingsPath(target, s, repoRoot)
		if err != nil {
			msg.Warn("settings path error: " + err.Error())
			continue
		}

		data, err := readSettings(settingsPath)
		if err != nil {
			msg.Warn("failed to read settings.json: " + settingsPath)
			continue
		}

		changed := false
		mcpServers, _ := data["mcpServers"].(map[string]any)
		if mcpServers == nil {
			mcpServers = make(map[string]any)
			data["mcpServers"] = mcpServers
		}

		for _, mid := range mcpIDs {
			cfg, err := LoadMCPConfig(catalogRoot, mid)
			if err != nil {
				msg.Warn("MCP config not found in catalog: '" + mid + "'")
				// Record a nil claim so callers know we attempted it.
				installed = append(installed, track.Asset{
					Type:   "mcp",
					ID:     mid,
					Target: target,
					Path:   settingsPath,
					Claim:  map[string]any{},
				})
				continue
			}

			block, _ := cfg[target].(map[string]any)
			if block == nil {
				msg.Warn("MCP '" + mid + "' has no '" + target + "' block; skipping")
				installed = append(installed, track.Asset{
					Type:   "mcp",
					ID:     mid,
					Target: target,
					Path:   settingsPath,
					Claim:  map[string]any{},
				})
				continue
			}

			blockHash := ComputeBlockHash(block)
			existing, _ := mcpServers[mid].(map[string]any)
			priorClaim := priorClaims[mid]
			priorHash, _ := priorClaim["block_hash"].(string)
			driftSkipped := false

			if existing == nil {
				// New entry.
				mcpServers[mid] = block
				changed = true
			} else if ComputeBlockHash(existing) == blockHash {
				// On-disk matches catalog — true no-op.
			} else if overwriteLocal {
				// --force: restore catalog block.
				mcpServers[mid] = block
				changed = true
			} else if priorHash != "" && ComputeBlockHash(existing) == priorHash {
				// On-disk matches prior claim (what WE installed) but catalog changed — refresh.
				mcpServers[mid] = block
				changed = true
			} else {
				// Drift: skip with warning.
				msg.Warn("MCP drift: '" + mid + "' block for target '" + target + "' was edited on disk; skipping (use --force to overwrite)")
				driftSkipped = true
			}

			asset := track.Asset{
				Type:   "mcp",
				ID:     mid,
				Target: target,
				Path:   settingsPath,
				Claim: map[string]any{
					"map":        "mcpServers",
					"key":        mid,
					"block_hash": blockHash,
				},
			}
			installed = append(installed, asset)

			if dryRun {
				msg.Info("[dry-run] " + target + " [mcp] " + mid + " -> " + settingsPath)
			} else if driftSkipped {
				msg.Info(target + " [mcp] " + mid + " -> skipped (user edit preserved)")
			} else {
				msg.Info(target + " [mcp] " + mid + " -> " + settingsPath)
			}
		}

		if changed && !dryRun {
			data["mcpServers"] = mcpServers
			if err := writeSettings(settingsPath, data); err != nil {
				msg.Warn("failed to write settings.json: " + settingsPath + ": " + err.Error())
			}
		}
	}

	return installed, nil
}

// UninstallMCPEntry removes mcpServers[mcpID] from settingsPath.
func UninstallMCPEntry(settingsPath, mcpID string, dryRun bool, claim map[string]any) (bool, error) {
	if _, err := os.Stat(settingsPath); os.IsNotExist(err) {
		return false, nil
	}

	data, err := readSettings(settingsPath)
	if err != nil {
		msg.Warn("settings.json is not valid JSON: " + settingsPath)
		return false, nil
	}

	mcpServers, _ := data["mcpServers"].(map[string]any)
	if mcpServers == nil {
		return false, nil
	}

	block, ok := mcpServers[mcpID].(map[string]any)
	if !ok {
		return false, nil
	}

	expectedHash := ""
	if claim != nil {
		expectedHash, _ = claim["block_hash"].(string)
	}
	if expectedHash != "" {
		onDiskHash := ComputeBlockHash(block)
		if onDiskHash != expectedHash {
			msg.Warn("MCP drift: '" + mcpID + "' block was edited on disk; skipping uninstall to preserve the edit")
			return false, nil
		}
	}

	if dryRun {
		msg.Info("[dry-run] remove mcpServers." + mcpID + " from " + settingsPath)
		return true, nil
	}

	delete(mcpServers, mcpID)

	if len(mcpServers) == 0 {
		delete(data, "mcpServers")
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
