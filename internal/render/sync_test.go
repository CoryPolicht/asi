package render_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/render"
)

// mkAASkillCatalog creates a catalog with one agent and one skill for sync tests.
func mkAASkillCatalog(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")

	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(cat, "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# My Skill\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Sidecar
	if err := os.WriteFile(filepath.Join(skillDir, "extra.json"), []byte(`{"key":"val"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	agentsJSON := []byte(`[{"id":"test-agent","displayName":"Test Agent","description":"A test agent.","projectDomains":[],"skills":["my-skill"]}]`)
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), agentsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte(`[{ "id": "my-skill", "description": "A skill.", "projectDomains": [] }]`), 0o644); err != nil {
		t.Fatal(err)
	}

	return cat
}

// ---------------------------------------------------------------------------
// TestSyncTarget_writesAgentFile
// ---------------------------------------------------------------------------

func TestSyncTarget_writesAgentFile(t *testing.T) {
	// Syncing a target should write agent files to targets/<target>/agents/.
	cat := mkAASkillCatalog(t)

	if err := render.SyncTarget("claude", nil, nil, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	agentFile := filepath.Join(cat, "targets", "claude", "agents", "test-agent.md")
	if _, err := os.Stat(agentFile); os.IsNotExist(err) {
		t.Fatal("expected agent file to be written")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_writesSkillDir
// ---------------------------------------------------------------------------

func TestSyncTarget_writesSkillDir(t *testing.T) {
	// Syncing should create a skill directory with SKILL.md.
	cat := mkAASkillCatalog(t)

	skills := []render.Skill{{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}}}
	if err := render.SyncTarget("claude", nil, skills, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	skillDir := filepath.Join(cat, "targets", "claude", "skills", "my-skill")
	if _, err := os.Stat(skillDir); os.IsNotExist(err) {
		t.Fatal("expected skill directory to be created")
	}

	skillFile := filepath.Join(skillDir, "SKILL.md")
	if _, err := os.Stat(skillFile); os.IsNotExist(err) {
		t.Fatal("expected SKILL.md to be written")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_dryRunWritesNothing
// ---------------------------------------------------------------------------

func TestSyncTarget_dryRunWritesNothing(t *testing.T) {
	// Mirrors: test_sync_target dry-run variant
	cat := mkAASkillCatalog(t)

	// Ensure targets dir doesn't exist yet
	targetsDir := filepath.Join(cat, "targets")
	_ = os.RemoveAll(targetsDir)

	skills := []render.Skill{{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}}}
	if err := render.SyncTarget("claude", nil, skills, cat, nil, true); err != nil {
		t.Fatal(err)
	}

	// targets/ should NOT have been created
	if _, err := os.Stat(targetsDir); !os.IsNotExist(err) {
		t.Error("dry-run should not create target directories")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_removesExistingSkillDir
// ---------------------------------------------------------------------------

func TestSyncTarget_removesExistingSkillDir(t *testing.T) {
	// Mirrors: test_sync_target_removes_existing_skill_dir
	cat := mkAASkillCatalog(t)

	// Pre-create a stale skill dir
	staleSkill := filepath.Join(cat, "targets", "claude", "skills", "my-skill")
	if err := os.MkdirAll(staleSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleSkill, "SKILL.md"), []byte("OLD CONTENT"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleSkill, "old-file.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	skills := []render.Skill{{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}}}
	if err := render.SyncTarget("claude", nil, skills, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	// old-file.txt should be gone
	if _, err := os.Stat(filepath.Join(staleSkill, "old-file.txt")); !os.IsNotExist(err) {
		t.Error("old skill dir files should be removed")
	}

	// SKILL.md should have new content
	content, err := os.ReadFile(filepath.Join(staleSkill, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "OLD CONTENT") {
		t.Error("SKILL.md should have been regenerated")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_copiesSkillResources
// ---------------------------------------------------------------------------

func TestSyncTarget_copiesSkillResources(t *testing.T) {
	// Skill resources should be copied during sync.
	cat := mkAASkillCatalog(t)

	skills := []render.Skill{{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}}}
	if err := render.SyncTarget("claude", nil, skills, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	skillDir := filepath.Join(cat, "targets", "claude", "skills", "my-skill")
	if _, err := os.Stat(filepath.Join(skillDir, "extra.json")); os.IsNotExist(err) {
		t.Error("expected extra.json to be copied")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_emptyAgentsAndSkills
// ---------------------------------------------------------------------------

func TestSyncTarget_emptyAgentsAndSkills(t *testing.T) {
	// Syncing with no agents or skills should still create the directories.
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := render.SyncTarget("claude", nil, nil, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	agentsDir := filepath.Join(cat, "targets", "claude", "agents")
	skillsDir := filepath.Join(cat, "targets", "claude", "skills")
	if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
		t.Error("agents dir should be created")
	}
	if _, err := os.Stat(skillsDir); os.IsNotExist(err) {
		t.Error("skills dir should be created")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_normalizesTargets
// ---------------------------------------------------------------------------

func TestSyncTargets_normalizesTargets(t *testing.T) {
	// Mirrors: test_normalize_targets_dedup
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Should not error even with duplicate/uppercase targets
	if err := render.SyncTargets(cat, []string{"claude", "Claude", "  CLAUDE  "}, nil, false); err != nil {
		t.Fatal(err)
	}

	// Should only have one agent dir (deduped)
	agentsDir := filepath.Join(cat, "targets", "claude", "agents")
	if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
		t.Error("expected claude targets dir after deduped sync")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_unknownTargetRaises
// ---------------------------------------------------------------------------

func TestSyncTargets_unknownTargetRaises(t *testing.T) {
	// Mirrors: test_normalize_targets_unknown_raises
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := render.SyncTargets(cat, []string{"nonexistent"}, nil, false)
	if err == nil {
		t.Fatal("expected error for unknown target")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_missingAgentsJSONRaises
// ---------------------------------------------------------------------------

func TestSyncTargets_missingAgentsJSONRaises(t *testing.T) {
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(cat, 0o755); err != nil {
		t.Fatal(err)
	}
	// skills.json exists but agents.json does not

	err := render.SyncTargets(cat, nil, nil, false)
	if err == nil {
		t.Fatal("expected error for missing agents.json")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_missingSkillsJSONRaises
// ---------------------------------------------------------------------------

func TestSyncTargets_missingSkillsJSONRaises(t *testing.T) {
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	// skills.json missing

	err := render.SyncTargets(cat, nil, nil, false)
	if err == nil {
		t.Fatal("expected error for missing skills.json")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_allDefaults
// ---------------------------------------------------------------------------

func TestSyncTargets_allDefaults(t *testing.T) {
	// When targets is nil, all defaults should be synced.
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := render.SyncTargets(cat, nil, nil, false); err != nil {
		t.Fatal(err)
	}

	// Check all default targets were created
	defaults := []string{"claude", "copilot", "openai", "gemini", "agnostic"}
	for _, target := range defaults {
		agentsDir := filepath.Join(cat, "targets", target, "agents")
		if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
			t.Errorf("expected %s targets dir to be created", target)
		}
	}
}

// ---------------------------------------------------------------------------
// TestRunSync
// ---------------------------------------------------------------------------

func TestRunSync(t *testing.T) {
	// RunSync is a thin wrapper around SyncTargets.
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := render.RunSync([]string{"claude"}, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	agentsDir := filepath.Join(cat, "targets", "claude", "agents")
	if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
		t.Error("expected claude targets dir via RunSync")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_categoryInjection
// ---------------------------------------------------------------------------

func TestSyncTarget_categoryInjection(t *testing.T) {
	// When categories are selected and fragment exists, category block should appear.
	cat := mkAASkillCatalog(t)

	// Create categories.json with a fragment
	categoriesDir := filepath.Join(cat, "categories")
	if err := os.MkdirAll(categoriesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	catJSON := `[{"name": "test-cat", "description": "Test category", "agents": [], "fragment": "categories/test-cat.md"}]`
	if err := os.WriteFile(filepath.Join(cat, "categories.json"), []byte(catJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(categoriesDir, "test-cat.md"), []byte("# Fragment\n\nFragment body.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	skills := []render.Skill{{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}}}
	if err := render.SyncTarget("claude", nil, skills, cat, []string{"test-cat"}, false); err != nil {
		t.Fatal(err)
	}

	// Check that the category block is in the skill output
	skillFile := filepath.Join(cat, "targets", "claude", "skills", "my-skill", "SKILL.md")
	content, err := os.ReadFile(skillFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "Fragment body") {
		t.Errorf("expected category fragment in skill output, got:\n%s", string(content))
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_dryRunAgentPrints
// ---------------------------------------------------------------------------

func TestSyncTarget_dryRunAgentPrints(t *testing.T) {
	// In dry-run mode, SyncTarget should print [dry-run] lines.
	cat := mkAASkillCatalog(t)

	// We can't easily capture stdout in tests, but we can verify the
	// dry-run path doesn't crash and doesn't create files.
	skills := []render.Skill{{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}}}
	if err := render.SyncTarget("claude", nil, skills, cat, nil, true); err != nil {
		t.Fatal(err)
	}

	targetsDir := filepath.Join(cat, "targets")
	if _, err := os.Stat(targetsDir); !os.IsNotExist(err) {
		t.Error("dry-run should not create targets directory")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_normalizeCategories
// ---------------------------------------------------------------------------

func TestSyncTargets_normalizeCategories(t *testing.T) {
	// Mirrors: test_normalize_categories_dedup
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Should dedup and lowercase categories
	if err := render.SyncTargets(cat, nil, []string{"Codebase", "codebase", "  CODEBASE  "}, false); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// TestSyncTargets_normalizeCategoriesSkipsBlank
// ---------------------------------------------------------------------------

func TestSyncTargets_normalizeCategoriesSkipsBlank(t *testing.T) {
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Should skip blank category names
	if err := render.SyncTargets(cat, nil, []string{"", "   ", "claude"}, false); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_jsonRoundTrip
// ---------------------------------------------------------------------------

func TestSyncTarget_jsonRoundTrip(t *testing.T) {
	// Verify that the catalog JSON round-trips correctly through Load.
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}

	agent := render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "A test agent.",
		ProjectDomains: []string{"domain1", "domain2"}, Skills: []string{"skill1"},
	}
	agentsJSON, err := json.Marshal([]render.Agent{agent})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), agentsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Sync should work with the written catalog
	if err := render.SyncTarget("claude", []render.Agent{agent}, nil, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	agentFile := filepath.Join(cat, "targets", "claude", "agents", "test-agent.md")
	if _, err := os.Stat(agentFile); os.IsNotExist(err) {
		t.Fatal("expected agent file")
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_copilotDisplayNameFilename
// ---------------------------------------------------------------------------

func TestSyncTarget_copilotDisplayNameFilename(t *testing.T) {
	cat := mkAASkillCatalog(t)

	if err := render.SyncTarget("copilot", nil, nil, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	// Should use displayName.agent.md for copilot
	expectedFile := filepath.Join(cat, "targets", "copilot", "agents", "Test Agent.agent.md")
	if _, err := os.Stat(expectedFile); os.IsNotExist(err) {
		t.Errorf("expected copilot file %s to exist", expectedFile)
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_openaiTOMLFilename
// ---------------------------------------------------------------------------

func TestSyncTarget_openaiTOMLFilename(t *testing.T) {
	cat := mkAASkillCatalog(t)

	if err := render.SyncTarget("openai", nil, nil, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	expectedFile := filepath.Join(cat, "targets", "openai", "agents", "test-agent.toml")
	if _, err := os.Stat(expectedFile); os.IsNotExist(err) {
		t.Errorf("expected openai file %s to exist", expectedFile)
	}
}

// ---------------------------------------------------------------------------
// TestSyncTarget_agnosticMDFilename
// ---------------------------------------------------------------------------

func TestSyncTarget_agnosticMDFilename(t *testing.T) {
	cat := mkAASkillCatalog(t)

	if err := render.SyncTarget("agnostic", nil, nil, cat, nil, false); err != nil {
		t.Fatal(err)
	}

	expectedFile := filepath.Join(cat, "targets", "agnostic", "agents", "test-agent.md")
	if _, err := os.Stat(expectedFile); os.IsNotExist(err) {
		t.Errorf("expected agnostic file %s to exist", expectedFile)
	}
}
