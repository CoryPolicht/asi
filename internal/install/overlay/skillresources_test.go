package overlay

import (
	"os"
	"path/filepath"
	"testing"
)

// writeSkillFixture builds a catalog skill that ships a SKILL.md, a top-level
// sidecar file, a nested sidecar directory, and an ignored cache directory.
func writeSkillFixture(t *testing.T, catalogRoot, skillID string) {
	t.Helper()
	skillDir := filepath.Join(catalogRoot, "skills", skillID)
	for _, dir := range []string{
		skillDir,
		filepath.Join(skillDir, "scripts"),
		filepath.Join(skillDir, "tests", "integration"),
		filepath.Join(skillDir, "__pycache__"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	files := map[string]string{
		filepath.Join(skillDir, "SKILL.md"):                       "# skill body",
		filepath.Join(skillDir, "pyproject.toml"):                 "[project]",
		filepath.Join(skillDir, "scripts", "tool.py"):             "print('hi')",
		filepath.Join(skillDir, "tests", "test_tool.py"):          "def test(): pass",
		filepath.Join(skillDir, "tests", "integration", "e2e.py"): "def e2e(): pass",
		filepath.Join(skillDir, "__pycache__", "tool.pyc"):        "cached",
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
}

// Regression: the overlay installer used to skip every directory entry
// outright, so a skill's scripts/ and tests/ never reached the install
// destination. Only top-level files were copied.
func TestCopySkillResources_copiesSubdirectories(t *testing.T) {
	catalogRoot := t.TempDir()
	dstDir := t.TempDir()
	writeSkillFixture(t, catalogRoot, "demo-skill")

	assets, errs := copySkillResources(catalogRoot, "demo-skill", dstDir, false, "claude")
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}

	for _, rel := range []string{
		"pyproject.toml",
		filepath.Join("scripts", "tool.py"),
		filepath.Join("tests", "test_tool.py"),
		filepath.Join("tests", "integration", "e2e.py"),
	} {
		if _, err := os.Stat(filepath.Join(dstDir, rel)); err != nil {
			t.Errorf("expected %s to be installed: %v", rel, err)
		}
	}

	if _, err := os.Stat(filepath.Join(dstDir, "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("SKILL.md is rendered separately and must not be copied as a resource")
	}
	if _, err := os.Stat(filepath.Join(dstDir, "__pycache__")); !os.IsNotExist(err) {
		t.Errorf("__pycache__ is in the ignore list and must not be installed")
	}

	// One asset per top-level sidecar entry: pyproject.toml, scripts, tests.
	if len(assets) != 3 {
		t.Errorf("expected 3 skill-resource assets, got %d: %+v", len(assets), assets)
	}
	recorded := make(map[string]bool, len(assets))
	for _, a := range assets {
		if a.Type != "skill-resource" {
			t.Errorf("asset %+v: expected type skill-resource", a)
		}
		recorded[filepath.Base(a.Path)] = true
	}
	for _, name := range []string{"pyproject.toml", "scripts", "tests"} {
		if !recorded[name] {
			t.Errorf("sidecar %q was installed but never recorded as an asset", name)
		}
	}
}

// A dry run reports every sidecar entry as an asset and writes nothing.
func TestCopySkillResources_dryRunWritesNothing(t *testing.T) {
	catalogRoot := t.TempDir()
	dstDir := t.TempDir()
	writeSkillFixture(t, catalogRoot, "demo-skill")

	assets, errs := copySkillResources(catalogRoot, "demo-skill", dstDir, true, "claude")
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if len(assets) != 3 {
		t.Errorf("expected 3 reported assets, got %d", len(assets))
	}
	entries, err := os.ReadDir(dstDir)
	if err != nil {
		t.Fatalf("read dst: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("dry run wrote %d entries; expected none", len(entries))
	}
}
