package track

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
)

// UninstallTrackedAssets removes tracked files from manifest(s), optionally
// filtering by targets and/or IDs.
//
// Mirrors Python uninstall_tracked_assets.
//
// Args:
//
//	repoRoot: Root of the repository (install destination).
//	scope:    "local", "global", or "both".
//	targets:  Platform targets to limit removal to (e.g. ["claude"]).
//	          nil / empty / ["all"] removes all targets.
//	dryRun:   When true prints planned operations without writing.
//	skillIDs: If provided, only skill/skill-resource assets whose ID is in
//	          this list are removed.
//	agentIDs: If provided, only agent assets whose ID is in this list are removed.
//
// Returns removed and planned counts.
func UninstallTrackedAssets(repoRoot, scope string, targets []string, dryRun bool, skillIDs, agentIDs []string) (removed, planned int) {
	selectedTargets := normalizeTargets(targets)
	// Mirrors tracking.py: nil/empty/["all"] all mean a full uninstall.
	fullUninstall := len(selectedTargets) == 0 || selectedTargets["all"]

	skillSet := make(map[string]bool, len(skillIDs))
	for _, s := range skillIDs {
		sk := strip(s)
		if sk != "" {
			skillSet[sk] = true
		}
	}
	agentSet := make(map[string]bool, len(agentIDs))
	for _, a := range agentIDs {
		ak := strip(a)
		if ak != "" {
			agentSet[ak] = true
		}
	}
	hasIDFilter := len(skillSet) > 0 || len(agentSet) > 0

	for _, activeScope := range scopesFor(scope) {
		payload, err := LoadManifest(repoRoot, activeScope)
		if err != nil {
			msg.Warn(fmt.Sprintf("error loading manifest scope=%s: %v", activeScope, err))
			continue
		}
		if payload == nil {
			msg.Warn(fmt.Sprintf("manifest not found for scope=%s: %s", activeScope, ManifestPath(repoRoot, activeScope)))
			continue
		}

		var toRemove []Asset
		var remaining []Asset

		if fullUninstall && !hasIDFilter {
			toRemove = payload.Assets
			remaining = []Asset{}
		} else if fullUninstall && hasIDFilter {
			for _, a := range payload.Assets {
				if matchesIDFilter(a, skillSet, agentSet) {
					toRemove = append(toRemove, a)
				} else {
					remaining = append(remaining, a)
				}
			}
		} else {
			for _, a := range payload.Assets {
				t := stripLower(a.Target)
				if (selectedTargets[t] || selectedTargets["all"]) && matchesIDFilter(a, skillSet, agentSet) {
					toRemove = append(toRemove, a)
				} else {
					remaining = append(remaining, a)
				}
			}
		}

		for _, asset := range toRemove {
			assetType := strip(asset.Type)
			path := asset.Path

			// Schedule assets carry no file path — skip them.
			if assetType == "schedule" {
				continue
			}

			// Settings-file-mutating asset types are removed via their
			// owner module's surgical uninstaller — never unlink. The
			// uninstallers live in internal/install/overlay (D06, not yet
			// ported), so these assets stay tracked in the manifest rather
			// than being silently dropped.
			if assetType == "mcp" || assetType == "hook" {
				if dryRun {
					claim := asset.Claim
					claimStr := fmt.Sprintf("%v", claim)
					if claimStr == "<nil>" {
						claimStr = "nil"
					}
					msg.Info(fmt.Sprintf("[dry-run] remove %s entry %s from %s (claim=%s)", assetType, asset.ID, path, claimStr))
					planned++
					continue
				}
				msg.Warn(fmt.Sprintf("%s entry %s requires surgical removal (install/overlay); keeping it tracked", assetType, asset.ID))
				remaining = append(remaining, asset)
				continue
			}

			if dryRun {
				msg.Info(fmt.Sprintf("[dry-run] remove %s", path))
				planned++
				continue
			}

			if info, err := os.Stat(path); err == nil {
				// A skill-resource asset may be a directory standing for its
				// whole subtree (see internal/track/status.go). os.Remove
				// fails on a non-empty directory, so those need RemoveAll.
				remove := os.Remove
				if info.IsDir() {
					remove = os.RemoveAll
				}
				if err := remove(path); err != nil {
					msg.Warn(fmt.Sprintf("failed to remove %s: %v", path, err))
					continue
				}
				removed++
				msg.Info(fmt.Sprintf("removed %s", path))
				cleanupEmptyDirectories(filepath.Dir(path), repoRoot)
			} else {
				msg.Warn(fmt.Sprintf("tracked file already missing: %s", path))
			}
		}

		// The manifest is fully deleted only when the caller requested a
		// scope-wide uninstall with no ID filter AND nothing had to stay
		// tracked (mcp/hook assets await their D06 surgical uninstallers).
		_deletesManifest := fullUninstall && !hasIDFilter && len(remaining) == 0

		if dryRun {
			if _deletesManifest {
				manifestPath := ManifestPath(repoRoot, activeScope)
				if _, err := os.Stat(manifestPath); err == nil {
					msg.Info(fmt.Sprintf("[dry-run] remove %s", manifestPath))
					planned++
				}
			}
			continue
		}

		if _deletesManifest {
			manifestPath := ManifestPath(repoRoot, activeScope)
			if _, err := os.Stat(manifestPath); err == nil {
				_ = os.Remove(manifestPath)
				cleanupEmptyDirectories(filepath.Dir(manifestPath), repoRoot)
			}
		} else {
			payload.Assets = remaining
			_ = writeManifestPayload(ManifestPath(repoRoot, activeScope), *payload)
		}
	}

	return removed, planned
}

// matchesIDFilter returns true when asset satisfies the active skill/agent ID filter.
func matchesIDFilter(asset Asset, skillSet, agentSet map[string]bool) bool {
	if len(skillSet) == 0 && len(agentSet) == 0 {
		return true
	}
	at := strip(asset.Type)
	ai := strip(asset.ID)
	if at == "skill" || at == "skill-resource" {
		return len(skillSet) > 0 && skillSet[ai]
	}
	if at == "agent" {
		return len(agentSet) > 0 && agentSet[ai]
	}
	// mcp / hook / schedule / unknown: never collateral damage.
	return false
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func scopesFor(scope string) []string {
	switch scope {
	case "", "both":
		return []string{"local", "global"}
	case "local", "global":
		return []string{scope}
	default:
		msg.Warn(fmt.Sprintf("unsupported scope '%s'", scope))
		return nil
	}
}

func normalizeTargets(targets []string) map[string]bool {
	m := make(map[string]bool)
	for _, t := range targets {
		v := stripLower(t)
		if v != "" && !m[v] {
			m[v] = true
		}
	}
	return m
}

func strip(s string) string {
	return strings.TrimSpace(s)
}

func stripLower(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// cleanupEmptyDirectories removes empty directories walking up from startDir,
// stopping at repoRoot or home.
func cleanupEmptyDirectories(startDir, repoRoot string) {
	home, _ := os.UserHomeDir()
	// Normalize stop paths to absolute for reliable comparison.
	stopPaths := map[string]bool{
		filepath.Clean(repoRoot): true,
		filepath.Clean(home):     true,
	}
	if !filepath.IsAbs(repoRoot) {
		if abs, err := filepath.Abs(repoRoot); err == nil {
			stopPaths[filepath.Clean(abs)] = true
		}
	}

	current, err := filepath.Abs(startDir)
	if err != nil {
		return
	}

	for {
		info, err := os.Stat(current)
		if err != nil || !info.IsDir() {
			return
		}
		resolved := filepath.Clean(current)
		if stopPaths[resolved] {
			return
		}
		if filepath.Dir(resolved) == resolved {
			return // filesystem root
		}
		entries, err := os.ReadDir(current)
		if err != nil || len(entries) != 0 {
			return
		}
		if err := os.Remove(current); err != nil {
			return
		}
		current = filepath.Dir(current)
	}
}
