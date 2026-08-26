package validate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Test fixtures
// ---------------------------------------------------------------------------

func validAgentsJSON() []byte {
	data, _ := json.Marshal([]map[string]interface{}{
		{"id": "code-reviewer", "displayName": "Code Reviewer", "skills": []string{"code-review"}},
		{"id": "qwen-heavy", "displayName": "Qwen Heavy", "skills": "codebase-context-management"},
	})
	return data
}

func validSkillsJSON() []byte {
	data, _ := json.Marshal([]map[string]interface{}{
		{"id": "code-review"},
		{"id": "codebase-context-management"},
	})
	return data
}

func createValidCatalog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "agents"), 0755)
	_ = os.MkdirAll(filepath.Join(dir, "skills"), 0755)
	_ = os.WriteFile(filepath.Join(dir, "agents.json"), validAgentsJSON(), 0644)
	_ = os.WriteFile(filepath.Join(dir, "skills.json"), validSkillsJSON(), 0644)
	return dir
}

// ---------------------------------------------------------------------------
// ValidateFrontmatter
// ---------------------------------------------------------------------------

func TestValidateFrontmatter(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"valid", "---\nname: test-skill\ndescription: A test skill\n---\nbody", true},
		{"no leading dashes", "name: test", false},
		{"missing closing", "---\nname: test\ndescription: desc", false},
		{"missing name", "---\ndescription: desc\n---\nbody", false},
		{"missing description", "---\nname: test\n---\nbody", false},
		{"empty name", "---\nname: \"\"\ndescription: desc\n---\nbody", false},
		{"name too long", "---\nname: " + strings.Repeat("a", 65) + "\ndescription: desc\n---\nbody", false},
		{"invalid name uppercase", "---\nname: Test-Skill\ndescription: desc\n---\nbody", false},
		{"invalid name underscore", "---\nname: test_skill\ndescription: desc\n---\nbody", false},
		{"description too long", "---\nname: test\ndescription: " + string(make([]byte, 1025)) + "\n---\nbody", false},
		{"compatibility empty", "---\nname: test\ndescription: desc\ncompatibility:\n---\nbody", true},
		{"compatibility too long", "---\nname: test\ndescription: desc\ncompatibility: " + strings.Repeat("x", 501) + "\n---\nbody", false},
		{"malformed closing dashes", "---\nname: x---", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateFrontmatter(tt.input)
			if got != tt.want {
				t.Errorf("ValidateFrontmatter(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ValidateOpenAIAgentConfig
// ---------------------------------------------------------------------------

func TestValidateOpenAIAgentConfig(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"valid", "[agent]\nname = \"code-reviewer\"\ndescription = \"Reviews code\"\ndeveloper_instructions = \"Be thorough\"", true},
		{"invalid toml", "not valid toml = [", false},
		{"missing name", "[agent]\ndescription = \"desc\"\ndeveloper_instructions = \"instr\"", false},
		{"empty name", "[agent]\nname = \"\"\ndescription = \"desc\"\ndeveloper_instructions = \"instr\"", false},
		{"invalid name", "[agent]\nname = \"Bad_Name\"\ndescription = \"desc\"\ndeveloper_instructions = \"instr\"", false},
		{"name too long", "[agent]\nname = \"" + string(make([]byte, 65)) + "\"\ndescription = \"desc\"\ndeveloper_instructions = \"instr\"", false},
		{"missing description", "[agent]\nname = \"test\"\ndeveloper_instructions = \"instr\"", false},
		{"empty description", "[agent]\nname = \"test\"\ndescription = \"\"\ndeveloper_instructions = \"instr\"", false},
		{"description too long", "[agent]\nname = \"test\"\ndescription = \"" + string(make([]byte, 1025)) + "\"\ndeveloper_instructions = \"instr\"", false},
		{"missing developer_instructions", "[agent]\nname = \"test\"\ndescription = \"desc\"", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateOpenAIAgentConfig(tt.input)
			if got != tt.want {
				t.Errorf("ValidateOpenAIAgentConfig(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ValidateTarget
// ---------------------------------------------------------------------------

func TestValidateTarget(t *testing.T) {
	agents := []Agent{
		{ID: "code-reviewer", DisplayName: "Code Reviewer"},
		{ID: "qwen-heavy", DisplayName: "Qwen Heavy"},
	}
	skills := []Skill{
		{ID: "code-review"},
		{ID: "codebase-context-management"},
	}

	t.Run("missing target folder", func(t *testing.T) {
		errs := ValidateTarget("claude", agents, skills, t.TempDir())
		if len(errs) != 1 || errs[0] == "" {
			t.Errorf("expected 1 error for missing target, got %v", errs)
		}
	})

	t.Run("missing agents folder", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "claude", "skills"), 0755)
		errs := ValidateTarget("claude", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Missing agents folder") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing agents folder error, got %v", errs)
		}
	})

	t.Run("missing skills folder", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "claude", "agents"), 0755)
		errs := ValidateTarget("claude", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Missing skills folder") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing skills folder error, got %v", errs)
		}
	})

	t.Run("invalid frontmatter in agent file", func(t *testing.T) {
		dir := t.TempDir()
		agentsDir := filepath.Join(dir, "claude", "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		_ = os.WriteFile(filepath.Join(agentsDir, "code-reviewer.md"), []byte("no frontmatter"), 0644)
		errs := ValidateTarget("claude", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Invalid frontmatter") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected invalid frontmatter error, got %v", errs)
		}
	})

	t.Run("extra agent file", func(t *testing.T) {
		dir := t.TempDir()
		agentsDir := filepath.Join(dir, "claude", "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		for _, a := range agents {
			_ = os.WriteFile(filepath.Join(agentsDir, a.ID+".md"), []byte(validAgentBody(a.ID)), 0644)
		}
		_ = os.WriteFile(filepath.Join(agentsDir, "extra.md"), []byte(validAgentBody("extra")), 0644)
		errs := ValidateTarget("claude", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Extra generated agent file") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected extra agent file error, got %v", errs)
		}
	})

	t.Run("missing skill file", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "claude", "agents"), 0755)
		skillsDir := filepath.Join(dir, "claude", "skills")
		_ = os.MkdirAll(skillsDir, 0755)
		errs := ValidateTarget("claude", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Missing generated skill file") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing skill file error, got %v", errs)
		}
	})

	t.Run("extra skill folder", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "claude", "agents"), 0755)
		skillsDir := filepath.Join(dir, "claude", "skills")
		_ = os.MkdirAll(skillsDir, 0755)
		for _, s := range skills {
			_ = os.MkdirAll(filepath.Join(skillsDir, s.ID), 0755)
			_ = os.WriteFile(filepath.Join(skillsDir, s.ID, "SKILL.md"), []byte(validSkillBody(s.ID)), 0644)
		}
		_ = os.MkdirAll(filepath.Join(skillsDir, "extra"), 0755)
		errs := ValidateTarget("claude", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Extra generated skill folder") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected extra skill folder error, got %v", errs)
		}
	})

	t.Run("openai target uses toml validation", func(t *testing.T) {
		dir := t.TempDir()
		agentsDir := filepath.Join(dir, "openai", "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		for _, a := range agents {
			_ = os.WriteFile(filepath.Join(agentsDir, a.ID+".toml"), []byte(validAgentBody(a.ID)), 0644)
		}
		errs := ValidateTarget("openai", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Invalid Codex custom agent config") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected invalid Codex config error, got %v", errs)
		}
	})

	t.Run("openai target extra file detection", func(t *testing.T) {
		dir := t.TempDir()
		agentsDir := filepath.Join(dir, "openai", "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		for _, a := range agents {
			tomlContent := "[agent]\nname = \"" + a.ID + "\"\ndescription = \"desc\"\ndeveloper_instructions = \"instr\"\n"
			_ = os.WriteFile(filepath.Join(agentsDir, a.ID+".toml"), []byte(tomlContent), 0644)
		}
		_ = os.WriteFile(filepath.Join(agentsDir, "extra.txt"), []byte("extra"), 0644)
		errs := ValidateTarget("openai", agents, skills, dir)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Extra generated agent file") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected extra file error for openai, got %v", errs)
		}
	})
}

// ---------------------------------------------------------------------------
// ValidateCategoryAddons
// ---------------------------------------------------------------------------

func TestValidateCategoryAddons(t *testing.T) {
	t.Run("no categories.json returns empty", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 0 {
			t.Errorf("expected no errors, got %v", errs)
		}
	})

	t.Run("invalid JSON in categories.json", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), []byte("{invalid"), 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error for invalid JSON, got %d: %v", len(errs), errs)
		}
	})

	t.Run("non-array root", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), []byte(`{"key": "val"}`), 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error for non-array root, got %d: %v", len(errs), errs)
		}
	})

	t.Run("missing referenced agent", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		categories := []map[string]interface{}{
			{"name": "test-category", "agents": []interface{}{"nonexistent"}},
		}
		data, _ := json.Marshal(categories)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), data, 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error, got %d: %v", len(errs), errs)
		}
	})

	t.Run("missing referenced skill", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		categories := []map[string]interface{}{
			{"name": "test-category", "skills": []interface{}{"nonexistent"}},
		}
		data, _ := json.Marshal(categories)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), data, 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error, got %d: %v", len(errs), errs)
		}
	})

	t.Run("missing hook config", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		categories := []map[string]interface{}{
			{"name": "test-category", "hooks": []interface{}{"nonexistent"}},
		}
		data, _ := json.Marshal(categories)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), data, 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error, got %d: %v", len(errs), errs)
		}
	})

	t.Run("missing slash command", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		categories := []map[string]interface{}{
			{"name": "test-category", "slashCommands": []interface{}{"nonexistent"}},
		}
		data, _ := json.Marshal(categories)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), data, 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error, got %d: %v", len(errs), errs)
		}
	})

	t.Run("missing MCP config", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		categories := []map[string]interface{}{
			{"name": "test-category", "mcpServers": []interface{}{"nonexistent"}},
		}
		data, _ := json.Marshal(categories)
		_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), data, 0644)
		errs := ValidateCategoryAddons(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error, got %d: %v", len(errs), errs)
		}
	})
}

// ---------------------------------------------------------------------------
// ValidateAgentSkillReferences
// ---------------------------------------------------------------------------

func TestValidateAgentSkillReferences(t *testing.T) {
	t.Run("valid references", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		errs := ValidateAgentSkillReferences(catalogRoot)
		if len(errs) != 0 {
			t.Errorf("expected no errors, got %v", errs)
		}
	})

	t.Run("missing skill reference", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agents := []map[string]interface{}{
			{"id": "test-agent", "displayName": "Test", "skills": []string{"nonexistent"}},
		}
		data, _ := json.Marshal(agents)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), data, 0644)
		errs := ValidateAgentSkillReferences(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error, got %d: %v", len(errs), errs)
		}
	})

	t.Run("invalid skills field type", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agents := []map[string]interface{}{
			{"id": "test-agent", "displayName": "Test", "skills": 123},
		}
		data, _ := json.Marshal(agents)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), data, 0644)
		errs := ValidateAgentSkillReferences(catalogRoot)
		if len(errs) != 1 {
			t.Errorf("expected 1 error for invalid skills type, got %d: %v", len(errs), errs)
		}
	})

	t.Run("empty agents array", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), []byte("[]"), 0644)
		errs := ValidateAgentSkillReferences(catalogRoot)
		if len(errs) != 0 {
			t.Errorf("expected no errors for empty agents, got %v", errs)
		}
	})

	t.Run("agent with no skills field", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agents := []map[string]interface{}{
			{"id": "test-agent", "displayName": "Test"},
		}
		data, _ := json.Marshal(agents)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), data, 0644)
		errs := ValidateAgentSkillReferences(catalogRoot)
		if len(errs) != 0 {
			t.Errorf("expected no errors for agent without skills, got %v", errs)
		}
	})
}

// ---------------------------------------------------------------------------
// ValidateAgnostic
// ---------------------------------------------------------------------------

func TestValidateAgnostic(t *testing.T) {
	t.Run("no .agents directory returns empty", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		errs := ValidateAgnostic(catalogRoot, t.TempDir())
		if len(errs) != 0 {
			t.Errorf("expected no errors, got %v", errs)
		}
	})

	t.Run("missing agents folder", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		skillsDir := filepath.Join(catalogRoot, "..", ".agents", "skills")
		_ = os.MkdirAll(skillsDir, 0755)
		errs := ValidateAgnostic(catalogRoot, t.TempDir())
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Missing agnostic agents folder") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing agnostic agents folder error, got %v", errs)
		}
	})

	t.Run("missing skills folder", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agentsDir := filepath.Join(catalogRoot, "..", ".agents", "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		errs := ValidateAgnostic(catalogRoot, t.TempDir())
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Missing agnostic skills folder") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing agnostic skills folder error, got %v", errs)
		}
	})

	t.Run("extra agnostic agent file", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agentsDir := filepath.Join(catalogRoot, "..", ".agents", "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		for _, a := range []Agent{{ID: "code-reviewer"}, {ID: "qwen-heavy"}} {
			_ = os.WriteFile(filepath.Join(agentsDir, a.ID+".md"), []byte(validAgentBody(a.ID)), 0644)
		}
		_ = os.WriteFile(filepath.Join(agentsDir, "extra.md"), []byte(validAgentBody("extra")), 0644)
		errs := ValidateAgnostic(catalogRoot, t.TempDir())
		found := false
		for _, e := range errs {
			if strings.Contains(e, "Extra agnostic agent file") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected extra agnostic agent file error, got %v", errs)
		}
	})
}

// ---------------------------------------------------------------------------
// ValidateCatalogSources
// ---------------------------------------------------------------------------

func TestValidateCatalogSources(t *testing.T) {
	t.Run("valid catalog sources", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "code-review"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "codebase-context-management"), 0755)
		// Write body files matching the registry IDs
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "code-reviewer.md"), []byte("body"), 0644)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "qwen-heavy.md"), []byte("body"), 0644)
		_ = os.WriteFile(filepath.Join(catalogRoot, "skills", "code-review", "SKILL.md"), []byte("skill"), 0644)
		_ = os.WriteFile(filepath.Join(catalogRoot, "skills", "codebase-context-management", "SKILL.md"), []byte("skill"), 0644)
		errs := ValidateCatalogSources(catalogRoot)
		if len(errs) != 0 {
			t.Errorf("expected no errors, got %v", errs)
		}
	})

	t.Run("missing agent body file", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills"), 0755)
		// Write only one body file; the other is missing
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "code-reviewer.md"), []byte("body"), 0644)
		errs := ValidateCatalogSources(catalogRoot)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "has no body file") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing body file error, got %v", errs)
		}
	})

	t.Run("orphan agent body", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agentsDir := filepath.Join(catalogRoot, "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		_ = os.WriteFile(filepath.Join(agentsDir, "code-reviewer.md"), []byte("body"), 0644)
		_ = os.WriteFile(filepath.Join(agentsDir, "qwen-heavy.md"), []byte("body"), 0644)
		// Add an orphan body file not in the registry
		_ = os.WriteFile(filepath.Join(agentsDir, "orphan.md"), []byte("body"), 0644)
		errs := ValidateCatalogSources(catalogRoot)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "orphan body") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected orphan body error, got %v", errs)
		}
	})

	t.Run("orphan tool agent is exempt", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		agentsDir := filepath.Join(catalogRoot, "agents")
		_ = os.MkdirAll(agentsDir, 0755)
		_ = os.WriteFile(filepath.Join(agentsDir, "code-reviewer.md"), []byte("body"), 0644)
		_ = os.WriteFile(filepath.Join(agentsDir, "qwen-heavy.md"), []byte("body"), 0644)
		// Add a tool agent body that is NOT in the registry — should NOT be flagged
		_ = os.WriteFile(filepath.Join(agentsDir, "correction-miner.md"), []byte("body"), 0644)
		errs := ValidateCatalogSources(catalogRoot)
		for _, e := range errs {
			if strings.Contains(e, "correction-miner") {
				t.Errorf("correction-miner should be exempt from orphan check, got %v", errs)
			}
		}
	})

	t.Run("missing skill body directory", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills"), 0755)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "code-reviewer.md"), []byte("body"), 0644)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "qwen-heavy.md"), []byte("body"), 0644)
		// Write only one skill body directory
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "code-review"), 0755)
		errs := ValidateCatalogSources(catalogRoot)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "has no body directory") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected missing skill directory error, got %v", errs)
		}
	})

	t.Run("orphan skill directory", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills"), 0755)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "code-reviewer.md"), []byte("body"), 0644)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "qwen-heavy.md"), []byte("body"), 0644)
		for _, s := range []Skill{{ID: "code-review"}, {ID: "codebase-context-management"}} {
			_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", s.ID), 0755)
		}
		// Add an unregistered skill directory
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "orphan-skill"), 0755)
		errs := ValidateCatalogSources(catalogRoot)
		found := false
		for _, e := range errs {
			if strings.Contains(e, "orphan directory") {
				found = true
			}
		}
		if !found {
			t.Errorf("expected orphan skill directory error, got %v", errs)
		}
	})

	t.Run("empty agents array", func(t *testing.T) {
		catalogRoot := createValidCatalog(t)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "code-review"), 0755)
		_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "codebase-context-management"), 0755)
		_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), []byte("[]"), 0644)
		errs := ValidateCatalogSources(catalogRoot)
		if len(errs) != 0 {
			t.Errorf("expected no errors for empty agents, got %v", errs)
		}
	})
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func validAgentBody(id string) string {
	return "---\nname: " + id + "\ndescription: A test agent\n---\nbody\n"
}

func validSkillBody(id string) string {
	return "---\nname: " + id + "\ndescription: A test skill\n---\nbody\n"
}
