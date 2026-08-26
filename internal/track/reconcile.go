package track

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
)

// _pruneFileAssetTypes is the set of asset types whose path is a standalone
// file we may unlink during prune.  Settings-mutating types (mcp, hook) are
// intentionally excluded — their removal is surgical and owned by the
// relevant module's uninstaller.
var _pruneFileAssetTypes = map[string]bool{
	"agent": true, "skill": true, "skill-resource": true,
	"shared-script": true, "command": true,
}

// PruneOrphans removes manifest-tracked file assets absent from currentAssets.
//
// Mirrors Python reconcile.py:prune_orphans.
//
// Args:
//
//	repoRoot:      Repository root (local-scope destination anchor).
//	scope:         "local", "global", "both", or nil (== both).
//	currentAssets: The asset records produced by the current render.  Any
//	               manifest file asset whose (type, id, target) triple is not
//	               in this set is an orphan and is removed (and de-listed).
//	dryRun:        If true, report intended deletions without touching disk.
//	prunedAssets:  Optional collector — if non-nil and not empty, the IDs of
//	               assets that will be (or would be) pruned are set to true.
//	               Populated for both dry-run and real prune so the caller
//	               can inspect before committing side-effects.
//
// Returns pruned and planned counts.
func PruneOrphans(repoRoot string, scope *string, currentAssets []Asset, dryRun bool, prunedAssets map[string]bool) (pruned, planned int) {
	// Build the current triples set.
	currentTriples := make(map[string]bool, len(currentAssets))
	currentTargets := make(map[string]bool, len(currentAssets))
	for _, a := range currentAssets {
		t := strings.TrimSpace(a.Target)
		if t == "" {
			continue
		}
		tt := strings.ToLower(t)
		currentTargets[tt] = true
		triple := strings.TrimSpace(a.Type) + "|" + strings.TrimSpace(a.ID) + "|" + tt
		currentTriples[triple] = true
	}

	var scopes []string
	switch {
	case scope == nil || *scope == "both":
		scopes = []string{"local", "global"}
	case *scope == "local" || *scope == "global":
		scopes = []string{*scope}
	default:
		msg.Warn("unsupported scope '" + *scope + "'")
		return 0, 0
	}

	for _, activeScope := range scopes {
		payload, err := LoadManifest(repoRoot, activeScope)
		if err != nil || payload == nil {
			continue
		}

		kept := make([]Asset, 0, len(payload.Assets))
		for _, asset := range payload.Assets {
			assetType := strings.TrimSpace(asset.Type)
			assetTarget := strings.ToLower(strings.TrimSpace(asset.Target))

			// Keep if the asset's (type, id, target) triple is still in the
			// current render.  path is intentionally excluded: --scope both
			// installs the same asset to two locations with different paths.
			assetTriple := strings.TrimSpace(asset.Type) + "|" +
				strings.TrimSpace(asset.ID) + "|" + assetTarget
			if currentTriples[assetTriple] || !_pruneFileAssetTypes[assetType] {
				kept = append(kept, asset)
				continue
			}

			// Target-scoped safety: when the current install only rendered a
			// subset of targets, do not reconcile unrelated target entries.
			if len(currentTargets) > 0 && !currentTargets[assetTarget] {
				kept = append(kept, asset)
				continue
			}

			path := asset.Path
			if dryRun {
				msg.Info("[dry-run] prune " + assetType + " " + asset.ID + " -> " + path)
				planned++
				kept = append(kept, asset) // keep manifest entry in dry-run
				if prunedAssets != nil {
					prunedAssets[asset.ID] = true
				}
				continue
			}

			if _, err := os.Stat(path); err == nil {
				if err := os.Remove(path); err != nil {
					msg.Warn("failed to prune " + path + ": " + err.Error())
				} else {
					pruned++
					msg.Info("pruned " + path)
					cleanupEmptyDirectories(filepath.Dir(path), repoRoot)
					if prunedAssets != nil {
						prunedAssets[asset.ID] = true
					}
				}
			} else {
				msg.Warn("orphan already missing: " + path)
				pruned++
				if prunedAssets != nil {
					prunedAssets[asset.ID] = true
				}
			}
			// Drop the entry from the manifest (de-list).
		}

		if !dryRun {
			payload.Assets = kept
			_ = writeManifestPayload(ManifestPath(repoRoot, activeScope), *payload)
		}
	}

	return pruned, planned
}
