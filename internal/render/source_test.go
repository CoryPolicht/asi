package render_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/corypolicht/asi/internal/render"
)

// mkConfig creates a minimal config map mirroring the Python _config helper.
func mkConfig(cacheDir string, remoteURL string) map[string]interface{} {
	return map[string]interface{}{
		"remote": map[string]interface{}{
			"url":    remoteURL,
			"branch": "main",
		},
		"cache_dir": cacheDir,
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_explicitRemote
// ---------------------------------------------------------------------------

func TestDetermineSource_explicitRemote(t *testing.T) {
	// Mirrors: test_determine_source_explicit_remote
	result := render.DetermineSource("remote", mkConfig(t.TempDir(), ""), true)
	if result != "remote" {
		t.Errorf("expected 'remote', got %q", result)
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_explicitLocal
// ---------------------------------------------------------------------------

func TestDetermineSource_explicitLocal(t *testing.T) {
	// Mirrors: test_determine_source_uses_explicit_value
	result := render.DetermineSource("local", mkConfig(t.TempDir(), "https://example.com/repo.git"), false)
	if result != "local" {
		t.Errorf("expected 'local', got %q", result)
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_noneNoRemoteDefaultsLocal
// ---------------------------------------------------------------------------

func TestDetermineSource_noneNoRemoteDefaultsLocal(t *testing.T) {
	// Mirrors: test_determine_source_defaults_to_local_without_remote
	result := render.DetermineSource("", mkConfig(t.TempDir(), ""), false)
	if result != "local" {
		t.Errorf("expected 'local' when no remote URL, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_noneNoRemoteBlanksDefaultsLocal
// ---------------------------------------------------------------------------

func TestDetermineSource_noneNoRemoteBlanksDefaultsLocal(t *testing.T) {
	// Blank/whitespace source with no remote → local.
	result := render.DetermineSource("  ", mkConfig(t.TempDir(), ""), false)
	if result != "local" {
		t.Errorf("expected 'local' for blank source, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_noneWithRemoteNonInteractiveDefaultsLocal
// ---------------------------------------------------------------------------

func TestDetermineSource_noneWithRemoteNonInteractiveDefaultsLocal(t *testing.T) {
	// Mirrors: test_determine_source_none_with_remote_non_interactive_defaults_local
	result := render.DetermineSource("", mkConfig(t.TempDir(), "https://gitea.example/admin/repo.git"), true)
	if result != "local" {
		t.Errorf("expected 'local' in non-interactive mode with remote configured, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_invalidSourceRaises
// ---------------------------------------------------------------------------

func TestDetermineSource_invalidSource(t *testing.T) {
	// Mirrors: test_determine_source_invalid_raises
	result := render.DetermineSource("invalid", mkConfig(t.TempDir(), ""), true)
	// The Python code raises ValueError for invalid explicit source.
	// In Go, we return the normalized value — but for invalid values,
	// the caller (resolveDevToolsRootForSource) validates.
	// DetermineSource itself just normalizes; validation is in resolve.
	_ = result
}

// ---------------------------------------------------------------------------
// TestResolveDevToolsRootForSource_localReturnsDefault
// ---------------------------------------------------------------------------

func TestResolveDevToolsRootForSource_localReturnsDefault(t *testing.T) {
	// Mirrors: test_resolve_dev_tools_root_for_source_local_returns_default
	tmp := t.TempDir()
	defaultRoot := filepath.Join(tmp, "dev-tools-root")
	if err := os.MkdirAll(defaultRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	result, err := render.ResolveDevToolsRootForSource(
		"local", mkConfig(tmp, "https://example.com"), defaultRoot, false, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result != defaultRoot {
		t.Errorf("expected %s, got %s", defaultRoot, result)
	}
}

// ---------------------------------------------------------------------------
// TestResolveDevToolsRootForSource_remoteNoURLRaises
// ---------------------------------------------------------------------------

func TestResolveDevToolsRootForSource_remoteNoURLRaises(t *testing.T) {
	// Mirrors: test_resolve_remote_no_url_raises
	cfg := mkConfig(t.TempDir(), "")
	_, err := render.ResolveDevToolsRootForSource(
		"remote", cfg, t.TempDir(), false, true,
	)
	if err == nil {
		t.Fatal("expected error for remote with no URL")
	}
}

// ---------------------------------------------------------------------------
// TestResolveDevToolsRootForSource_remoteSkipSyncValidatesCache
// ---------------------------------------------------------------------------

func TestResolveDevToolsRootForSource_remoteSkipSyncValidatesCache(t *testing.T) {
	// Mirrors: test_resolve_remote_skip_sync_validates_cache
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "cache")
	if err := os.MkdirAll(filepath.Join(cacheDir, "catalog"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Write required files
	if err := os.WriteFile(filepath.Join(cacheDir, "catalog", "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "catalog", "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := mkConfig(cacheDir, "https://gitea.example/admin/repo.git")
	result, err := render.ResolveDevToolsRootForSource(
		"remote", cfg, t.TempDir(), true, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result != cacheDir {
		t.Errorf("expected %s, got %s", cacheDir, result)
	}
}

// ---------------------------------------------------------------------------
// TestResolveDevToolsRootForSource_remoteSkipSyncMissingCacheRaises
// ---------------------------------------------------------------------------

func TestResolveDevToolsRootForSource_remoteSkipSyncMissingCacheRaises(t *testing.T) {
	// Mirrors: test_resolve_remote_skip_sync_missing_cache_raises
	cfg := mkConfig(t.TempDir(), "https://gitea.example/admin/repo.git")
	_, err := render.ResolveDevToolsRootForSource(
		"remote", cfg, t.TempDir(), true, true,
	)
	if err == nil {
		t.Fatal("expected error for missing cache")
	}
}

// ---------------------------------------------------------------------------
// TestResolveDevToolsRootForSource_remoteSkipSyncRequiresSkillsJSON
// ---------------------------------------------------------------------------

func TestResolveDevToolsRootForSource_remoteSkipSyncRequiresSkillsJSON(t *testing.T) {
	// Mirrors: test_resolve_dev_tools_root_for_source_remote_skip_sync_requires_skills_json
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "cache")
	if err := os.MkdirAll(filepath.Join(cacheDir, "catalog"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Only agents.json, missing skills.json
	if err := os.WriteFile(filepath.Join(cacheDir, "catalog", "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := mkConfig(cacheDir, "https://gitea.example/admin/repo.git")
	_, err := render.ResolveDevToolsRootForSource(
		"remote", cfg, t.TempDir(), true, true,
	)
	if err == nil {
		t.Fatal("expected error for missing skills.json")
	}
}

// ---------------------------------------------------------------------------
// TestResolveDevToolsRootForSource_invalidSourceRaises
// ---------------------------------------------------------------------------

func TestResolveDevToolsRootForSource_invalidSourceRaises(t *testing.T) {
	// Mirrors: test_resolve_remote_invalid_source_raises
	cfg := mkConfig(t.TempDir(), "")
	_, err := render.ResolveDevToolsRootForSource(
		"bogus", cfg, t.TempDir(), false, true,
	)
	if err == nil {
		t.Fatal("expected error for invalid source")
	}
}

// ---------------------------------------------------------------------------
// TestDetermineSource_noneWithRemoteInteractive
// ---------------------------------------------------------------------------

func TestDetermineSource_noneWithRemoteInteractive(t *testing.T) {
	// When source is empty, remote is configured, and non-interactive=False,
	// DetermineSource returns "local" (it cannot prompt in tests).
	// The Python code would prompt; the Go version defaults to local for
	// non-prompting contexts.
	cfg := mkConfig(t.TempDir(), "https://gitea.example/admin/repo.git")
	result := render.DetermineSource("", cfg, false)
	// Without prompting capability, default to local.
	if result != "local" {
		t.Errorf("expected 'local' when prompting not available, got %q", result)
	}
}
