package track

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatusReportsOrphanFilesPresentOnDiskUntracked(t *testing.T) {
	repoRoot := t.TempDir()

	// One tracked agnostic agent.
	tracked := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if err := os.MkdirAll(filepath.Dir(tracked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("tracked"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic", Path: tracked},
	})

	// An untracked file sitting in the managed .agents/ tree.
	orphan := filepath.Join(repoRoot, ".agents", "agents", "orphan-agent.md")
	if err := os.WriteFile(orphan, []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	entry := report.Scopes["local"]

	if entry.OrphanCount != 1 {
		t.Fatalf("orphan_count = %d; want 1", entry.OrphanCount)
	}
	found := false
	for _, o := range entry.Orphan {
		if o == orphan {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("orphan list = %v; want %s", entry.Orphan, orphan)
	}
	// The tracked file is not an orphan.
	for _, o := range entry.Orphan {
		if o == tracked {
			t.Fatal("tracked file should not be in orphans")
		}
	}
}

func TestStatusOrphanSectionEmptyWhenAllTracked(t *testing.T) {
	repoRoot := t.TempDir()

	tracked := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if err := os.MkdirAll(filepath.Dir(tracked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("tracked"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic", Path: tracked},
	})

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	entry := report.Scopes["local"]
	if entry.OrphanCount != 0 {
		t.Fatalf("orphan_count = %d; want 0", entry.OrphanCount)
	}
	if len(entry.Orphan) != 0 {
		t.Fatalf("orphan = %v; want []", entry.Orphan)
	}
}

func TestStatusTreatsTrackedSkillResourcesAsManaged(t *testing.T) {
	repoRoot := t.TempDir()

	skill := filepath.Join(repoRoot, ".agents", "skills", "skill-a", "SKILL.md")
	sidecar := filepath.Join(repoRoot, ".agents", "skills", "skill-a", "references", "guide.md")
	for _, p := range []string{skill, sidecar} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "skill", ID: "skill-a", Target: "agnostic", Path: skill},
		{Type: "skill-resource", ID: "skill-a", Target: "agnostic", Path: sidecar},
	})

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	entry := report.Scopes["local"]
	if entry.OrphanCount != 0 {
		t.Fatalf("orphan_count = %d; want 0", entry.OrphanCount)
	}
}

func TestStatusNoManifestHasEmptyOrphanSection(t *testing.T) {
	repoRoot := t.TempDir()
	report := BuildStatusReport(repoRoot, scopePtr("local"))
	entry := report.Scopes["local"]
	if entry.ManifestFound {
		t.Fatal("manifest_found should be false")
	}
	if entry.OrphanCount != 0 {
		t.Fatalf("orphan_count = %d; want 0", entry.OrphanCount)
	}
	if len(entry.Orphan) != 0 {
		t.Fatalf("orphan = %v; want []", entry.Orphan)
	}
}

func TestStatusReportsCountsAndDrift(t *testing.T) {
	repoRoot := t.TempDir()

	existing := filepath.Join(repoRoot, ".claude", "agents", "architecture-reviewer.md")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("agent"), 0o644); err != nil {
		t.Fatal(err)
	}

	missing := filepath.Join(repoRoot, ".claude", "skills", "hexagonal-architecture", "SKILL.md")

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "architecture-reviewer", Target: "claude", Path: existing},
		{Type: "skill", ID: "hexagonal-architecture", Target: "claude", Path: missing},
	})

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	local := report.Scopes["local"]

	if !local.ManifestFound {
		t.Fatal("manifest_found should be true")
	}
	if local.FileCount != 2 {
		t.Fatalf("file_count = %d; want 2", local.FileCount)
	}
	if local.Targets["claude"] != 2 {
		t.Fatalf("targets[claude] = %d; want 2", local.Targets["claude"])
	}
	if local.MissingCount != 1 {
		t.Fatalf("missing_count = %d; want 1", local.MissingCount)
	}
	if len(local.Missing) != 1 {
		t.Fatalf("missing = %v; want 1 entry", local.Missing)
	}
	lastPart := filepath.Base(local.Missing[0])
	if lastPart != "SKILL.md" {
		t.Errorf("missing[0] base = %q; want SKILL.md", lastPart)
	}
}

func TestStatusReportsMissingManifest(t *testing.T) {
	repoRoot := t.TempDir()
	report := BuildStatusReport(repoRoot, scopePtr("local"))
	local := report.Scopes["local"]
	if local.ManifestFound {
		t.Fatal("manifest_found should be false")
	}
	if local.FileCount != 0 {
		t.Fatalf("file_count = %d; want 0", local.FileCount)
	}
	if len(local.Targets) != 0 {
		t.Fatalf("targets = %v; want {}", local.Targets)
	}
}

func TestBuildStatusReportScopeNil(t *testing.T) {
	report := BuildStatusReport(t.TempDir(), nil)
	if _, ok := report.Scopes["local"]; !ok {
		t.Fatal("should have 'local' scope")
	}
	if _, ok := report.Scopes["global"]; !ok {
		t.Fatal("should have 'global' scope")
	}
}

func TestBuildStatusReportInvalidScope(t *testing.T) {
	report := BuildStatusReport(t.TempDir(), scopePtr("weird"))
	// Invalid scope produces no scopes (warns but doesn't panic).
	if len(report.Scopes) > 0 {
		t.Logf("unexpected scopes for invalid scope: %v", report.Scopes)
	}
}

func TestPrintStatusReportManifestNotFound(t *testing.T) {
	report := StatusReport{
		Scopes: map[string]ScopeStatus{
			"local": {
				ManifestFound: false,
				ManifestPath:  "/nonexistent/manifest.json",
			},
		},
	}
	// Just verify it doesn't panic.
	PrintStatusReport(report)
}

func TestPrintStatusReportWithOrphans(t *testing.T) {
	repoRoot := t.TempDir()
	tracked := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if err := os.MkdirAll(filepath.Dir(tracked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("tracked"), 0o644); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(repoRoot, ".agents", "agents", "orphan-agent.md")
	if err := os.WriteFile(orphan, []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic", Path: tracked},
	})

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	// Just verify it doesn't panic.
	PrintStatusReport(report)
}

func TestInstalledSchedulesNoneManifest(t *testing.T) {
	result := InstalledSchedules(nil)
	if result != nil {
		t.Fatalf("InstalledSchedules(nil) = %v; want nil", result)
	}
}

func TestInstalledSchedulesNonListAssets(t *testing.T) {
	m := &Manifest{}
	result := InstalledSchedules(m)
	if result != nil {
		t.Fatalf("InstalledSchedules(empty) = %v; want nil", result)
	}
}

func TestInstalledSchedulesExtractsSchedules(t *testing.T) {
	m := &Manifest{
		Assets: []Asset{
			{Type: "agent", ID: "a", Target: "claude", Path: "/a.md"},
			{Type: "schedule", ID: "sched-1", Target: "claude", Path: ""},
			{Type: "schedule", ID: "sched-2", Target: "claude", Path: ""},
		},
	}
	result := InstalledSchedules(m)
	if len(result) != 2 {
		t.Fatalf("InstalledSchedules = %d; want 2", len(result))
	}
}

// scopePtr returns a pointer to a string for use with BuildStatusReport.
func scopePtr(s string) *string {
	return &s
}

// A skill-resource asset recorded as a *directory* (CopySkillResources records
// one asset per top-level sidecar entry, and a sidecar like scripts/ or tests/
// is a directory) must cover every file beneath it. Otherwise status reports
// each file inside as an orphan and advises --prune to remove them.
func TestStatusTreatsTrackedSkillResourceDirAsManaged(t *testing.T) {
	repoRoot := t.TempDir()

	skillRoot := filepath.Join(repoRoot, ".agents", "skills", "skill-a")
	skill := filepath.Join(skillRoot, "SKILL.md")
	scriptsDir := filepath.Join(skillRoot, "scripts")
	nested := []string{
		filepath.Join(scriptsDir, "run.py"),
		filepath.Join(scriptsDir, "helpers", "util.py"),
	}
	for _, p := range append([]string{skill}, nested...) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Only the directory is tracked, not the files inside it.
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "skill", ID: "skill-a", Target: "agnostic", Path: skill},
		{Type: "skill-resource", ID: "skill-a", Target: "agnostic", Path: scriptsDir},
	})

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	entry := report.Scopes["local"]
	if entry.OrphanCount != 0 {
		t.Fatalf("orphan_count = %d; want 0 (orphans: %v)", entry.OrphanCount, entry.Orphan)
	}
}

// An untracked file that merely sits beside a tracked directory is still an
// orphan — the subtree rule must not swallow real drift.
func TestStatusStillReportsOrphanBesideTrackedDir(t *testing.T) {
	repoRoot := t.TempDir()

	skillRoot := filepath.Join(repoRoot, ".agents", "skills", "skill-a")
	skill := filepath.Join(skillRoot, "SKILL.md")
	scriptsDir := filepath.Join(skillRoot, "scripts")
	tracked := filepath.Join(scriptsDir, "run.py")
	stray := filepath.Join(skillRoot, "leftover.md")
	for _, p := range []string{skill, tracked, stray} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "skill", ID: "skill-a", Target: "agnostic", Path: skill},
		{Type: "skill-resource", ID: "skill-a", Target: "agnostic", Path: scriptsDir},
	})

	report := BuildStatusReport(repoRoot, scopePtr("local"))
	entry := report.Scopes["local"]
	if entry.OrphanCount != 1 {
		t.Fatalf("orphan_count = %d; want 1 (orphans: %v)", entry.OrphanCount, entry.Orphan)
	}
	if filepath.Clean(entry.Orphan[0]) != filepath.Clean(stray) {
		t.Errorf("orphan = %q; want %q", entry.Orphan[0], stray)
	}
}
