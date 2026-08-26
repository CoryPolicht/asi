// Package track provides install-manifest tracking, status reporting,
// and orphan reconciliation.  Ported from
// installer/install_dev_tools/tracking.py and reconcile.py.
package track

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Asset — the shared installed-asset record
// ---------------------------------------------------------------------------

// Asset is a single installed asset entry in the manifest.
type Asset struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Target string `json:"target"`
	Path   string `json:"path"`
	// Claim is present for settings-mutating types (mcp, hook).
	Claim map[string]any `json:"claim,omitempty"`
	// Scripts lists script files placed by script-backed hooks
	// (mirrors the "scripts" asset key written by hooks.py).
	Scripts []string `json:"scripts,omitempty"`
}

// ---------------------------------------------------------------------------
// Manifest schema (v2)
// ---------------------------------------------------------------------------

const manifestVersion = 2

// Manifest is the in-memory representation of installed.json.
type Manifest struct {
	ManifestVersion int     `json:"manifest_version"`
	InstalledAt     string  `json:"installed_at"`
	LastUpdated     string  `json:"last_updated"`
	Source          string  `json:"source"`
	Scope           string  `json:"scope"`
	Assets          []Asset `json:"assets"`
}

// emptyManifest returns a fresh v2 manifest with the given scope and source.
func emptyManifest(scope, source string) Manifest {
	now := isoNow()
	return Manifest{
		ManifestVersion: manifestVersion,
		InstalledAt:     now,
		LastUpdated:     now,
		Source:          source,
		Scope:           scope,
		Assets:          []Asset{},
	}
}

// isoNow returns the current UTC time in ISO-8601 format with trailing Z.
func isoNow() string {
	return time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
}

// ---------------------------------------------------------------------------
// ManifestPath — location of the manifest file
// ---------------------------------------------------------------------------

// ManifestPath returns the primary manifest path for the given scope.
//
// Scope values:
//
//	"local"  → <repoRoot>/.asi/installed.json
//	"global" → ~/.asi/installed.json
//
// The legacy .bears-eat-beets path is used as a read-fallback only
// (LoadManifest checks it when the primary is absent).
func ManifestPath(repoRoot, scope string) string {
	if scope == "global" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".asi", "installed.json")
	}
	return filepath.Join(repoRoot, ".asi", "installed.json")
}

// legacyManifestPath returns the legacy read-fallback path.
func legacyManifestPath(repoRoot, scope string) string {
	if scope == "global" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".bears-eat-beets", "installed.json")
	}
	return filepath.Join(repoRoot, ".bears-eat-beets", "installed.json")
}

// ---------------------------------------------------------------------------
// LoadManifest — load or nil
// ---------------------------------------------------------------------------

// LoadManifest reads the manifest for *scope*.  It first tries the primary
// path (ManifestPath); if that does not exist it falls back to the legacy
// .bears-eat-beets path.  Returns nil when neither exists.
func LoadManifest(repoRoot, scope string) (*Manifest, error) {
	primary := ManifestPath(repoRoot, scope)
	if data, err := os.ReadFile(primary); err == nil {
		m, _, err := decodeManifest(data)
		if err != nil {
			return nil, err
		}
		return m, nil
	}

	// Legacy fallback.
	legacy := legacyManifestPath(repoRoot, scope)
	if data, err := os.ReadFile(legacy); err == nil {
		m, upgraded, err := decodeManifest(data)
		if err != nil {
			return nil, err
		}
		// Upgrade: write back as v2 if the legacy was v1. Written directly
		// (not via WriteManifest) because WriteManifest merges against
		// LoadManifest's result, which would re-enter this same legacy
		// branch before the primary file exists and recurse indefinitely.
		// Best-effort: if a concurrent writer wins the race, this write is
		// silently superseded rather than forced (see IP-ASI-FIX-E edge
		// cases — non-destructive best-effort is acceptable here).
		if upgraded {
			primaryPath := ManifestPath(repoRoot, scope)
			_ = writeManifestPayload(primaryPath, *m) // ignore error
		}
		return m, nil
	}
	return nil, nil
}

// decodeManifest parses JSON bytes into a Manifest, handling v1→v2 upgrade.
// Returns the manifest, an upgraded bool (true if the input was a v1 manifest
// that needed upgrading), and any error.
func decodeManifest(data []byte) (*Manifest, bool, error) {
	// Peek at version.
	var raw struct {
		Version json.RawMessage `json:"manifest_version"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, false, err
	}
	if raw.Version == nil {
		// v1 manifest — wrap into v2 shape.
		var old struct {
			InstalledAt string          `json:"installed_at"`
			Source      string          `json:"source"`
			Scope       string          `json:"scope"`
			Assets      json.RawMessage `json:"assets"`
		}
		if err := json.Unmarshal(data, &old); err != nil {
			return nil, false, err
		}
		var assets []Asset
		if err := json.Unmarshal(old.Assets, &assets); err != nil {
			return nil, false, err
		}
		return &Manifest{
			ManifestVersion: manifestVersion,
			InstalledAt:     old.InstalledAt,
			LastUpdated:     old.InstalledAt,
			Source:          old.Source,
			Scope:           old.Scope,
			Assets:          assets,
		}, true, nil
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false, err
	}
	return &m, false, nil
}

// ---------------------------------------------------------------------------
// WriteManifest — cumulative write
// ---------------------------------------------------------------------------

// WriteManifest writes a scope-specific manifest, merging with any existing
// manifest by asset identity tuple (type, id, target, path).
//
// This is cumulative (F1): assets are unioned with whatever the existing
// manifest holds.  A re-install is a no-op at the manifest level and lets
// multi-target installs accumulate rather than clobber each other.
func WriteManifest(repoRoot, scope, source string, assets []Asset) error {
	existing, err := LoadManifest(repoRoot, scope)
	if err != nil {
		return err
	}

	merged := mergeAssets(existing, assets)
	now := isoNow()

	m := Manifest{
		ManifestVersion: manifestVersion,
		InstalledAt:     now,
		LastUpdated:     now,
		Source:          source,
		Scope:           scope,
		Assets:          merged,
	}
	// The original first-install time is preserved; LastUpdated records this
	// write (mirrors tracking.py write_manifest).
	if existing != nil && existing.InstalledAt != "" {
		m.InstalledAt = existing.InstalledAt
	}

	path := ManifestPath(repoRoot, scope)
	return writeManifestPayload(path, m)
}

// mergeAssets unions *existing* and *new* assets by identity tuple
// (type, id, target, path).  Existing order is preserved.
func mergeAssets(existing *Manifest, newAssets []Asset) []Asset {
	var merged []Asset
	if existing != nil && existing.Assets != nil {
		merged = append(merged, existing.Assets...)
	}
	seen := make(map[string]bool, len(merged))
	for _, a := range merged {
		seen[assetKey(a)] = true
	}
	for _, a := range newAssets {
		k := assetKey(a)
		if seen[k] {
			// Replace in-place (update claim/hash).
			for i, e := range merged {
				if assetKey(e) == k {
					merged[i] = a
					break
				}
			}
		} else {
			merged = append(merged, a)
			seen[k] = true
		}
	}
	return merged
}

func assetKey(a Asset) string {
	return a.Type + "|" + a.ID + "|" + a.Target + "|" + a.Path
}

// ---------------------------------------------------------------------------
// WriteManifests — scope-aware dispatch
// ---------------------------------------------------------------------------

// WriteManifests writes manifest(s) for an install run based on selected scope.
//
// Scope values:
//
//	"local"  → local manifest only
//	"global" → global manifest only
//	"both"   → split assets by whether path is under repoRoot
func WriteManifests(repoRoot, scope, source string, assets []Asset) error {
	if scope == "local" {
		return WriteManifest(repoRoot, "local", source, assets)
	}
	if scope == "global" {
		return WriteManifest(repoRoot, "global", source, assets)
	}
	if scope != "both" {
		return &scopeError{scope}
	}

	// Split by whether path is under repoRoot.
	var localAssets, globalAssets []Asset
	repoAbs, _ := filepath.Abs(repoRoot)
	for _, a := range assets {
		p := a.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(repoRoot, p)
		}
		rel, err := filepath.Rel(repoAbs, p)
		if err != nil {
			globalAssets = append(globalAssets, a)
			continue
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			localAssets = append(localAssets, a)
			continue
		}
		globalAssets = append(globalAssets, a)
	}

	if err := WriteManifest(repoRoot, "local", source, localAssets); err != nil {
		return err
	}
	return WriteManifest(repoRoot, "global", source, globalAssets)
}

// ---------------------------------------------------------------------------
// Internal: atomic write
// ---------------------------------------------------------------------------

// writeManifestPayload writes the manifest atomically via a temp-file + os.Replace swap.
func writeManifestPayload(path string, m Manifest) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(m, "", "  ")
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

// ---------------------------------------------------------------------------
// scopeError
// ---------------------------------------------------------------------------

type scopeError struct {
	scope string
}

func (e *scopeError) Error() string {
	return "Unsupported scope '" + e.scope + "'"
}
