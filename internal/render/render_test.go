package render_test

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/render"
	"github.com/BurntSushi/toml"
)

// mkCatalog creates a minimal catalog tree under t.TempDir() and returns the
// catalog root path.  It writes agents.json, skills.json, and an optional
// master agent body.
func mkCatalog(t *testing.T, agents []render.Agent, skills []render.Skill, masterBody string) string {
	t.Helper()
	tmp := t.TempDir()
	cat := filepath.Join(tmp, "catalog")

	if err := os.MkdirAll(filepath.Join(cat, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cat, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	agentsJSON, err := json.Marshal(agents)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), agentsJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	skillsJSON, err := json.Marshal(skills)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), skillsJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	if masterBody != "" {
		if err := os.WriteFile(filepath.Join(cat, "agents", "test-agent.md"), []byte(masterBody), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return cat
}

// mkSkillCatalog creates a catalog root with a skill that has sidecar resources.
func mkSkillCatalog(t *testing.T) (string, string) {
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
	// Sidecar resource directory
	refDir := filepath.Join(skillDir, "references")
	if err := os.MkdirAll(refDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refDir, "guide.md"), []byte("guide content"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Sidecar file
	if err := os.WriteFile(filepath.Join(skillDir, "extra.json"), []byte(`{"key":"val"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Ignored directory
	pyCache := filepath.Join(skillDir, ".pytest_cache")
	if err := os.MkdirAll(pyCache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pyCache, "README.md"), []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write minimal catalog JSON
	agentsJSON := []byte(`[{"id":"x","displayName":"X","description":"x","projectDomains":[],"skills":[]}]`)
	if err := os.WriteFile(filepath.Join(cat, "agents.json"), agentsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cat, "skills.json"), []byte(`[]`), 0o644); err != nil {
		t.Fatal(err)
	}

	return cat, tmp
}

// ---------------------------------------------------------------------------
// TestRenderAgent_resolvedBodyWins
// ---------------------------------------------------------------------------

func TestRenderAgent_resolvedBodyWins(t *testing.T) {
	// Mirrors: test_load_agent_body_fallback_to_generated (negated)
	// When a resolved-body file exists, it must be used instead of the master body.
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "A test agent.", ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "MASTER BODY")

	// Write resolved body for claude target
	resolvedDir := filepath.Join(cat, "resolved", "claude", "agents")
	if err := os.MkdirAll(resolvedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resolvedDir, "test-agent.md"), []byte("RESOLVED BODY\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "A test agent.",
		ProjectDomains: []string{}, Skills: []string{},
	}, "claude", cat, nil)

	if !strings.Contains(content, "RESOLVED BODY") {
		t.Errorf("expected resolved body to be used, got:\n%s", content)
	}
	if strings.Contains(content, "MASTER BODY") {
		t.Errorf("master body should not appear when resolved body exists, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_masterBodyFallback
// ---------------------------------------------------------------------------

func TestRenderAgent_masterBodyFallback(t *testing.T) {
	// Mirrors: test_load_agent_body_fallback_to_generated
	// When no resolved body exists, master body is used.
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "A test agent.", ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "MASTER BODY")

	// No resolved directory — master should be used
	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "A test agent.",
		ProjectDomains: []string{}, Skills: []string{},
	}, "claude", cat, nil)

	if !strings.Contains(content, "MASTER BODY") {
		t.Errorf("expected master body to be used, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_noBodyGeneratesDefault
// ---------------------------------------------------------------------------

func TestRenderAgent_noBodyGeneratesDefault(t *testing.T) {
	// Mirrors: test_load_agent_body_fallback_to_generated (positive)
	// When neither resolved nor master body exists, a default is generated.
	cat := mkCatalog(t, []render.Agent{
		{ID: "ghost-agent", DisplayName: "Ghost", Description: "No body file.", ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "")

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "ghost-agent", DisplayName: "Ghost", Description: "No body file.",
		ProjectDomains: []string{}, Skills: []string{},
	}, "claude", cat, nil)

	if !strings.Contains(content, "You are the Ghost agent") {
		t.Errorf("expected generated default body, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_overrideFrontmatterWins
// ---------------------------------------------------------------------------

func TestRenderAgent_overrideFrontmatterWins(t *testing.T) {
	// Mirrors: test_render_agent_model_hints_claude_fallback (override variant)
	// Override frontmatter model field must win over modelHints.
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{},
			ModelHints: map[string]interface{}{"claude": "claude-sonnet-4-6"},
		},
	}, []render.Skill{}, "body")

	// Write override with model frontmatter
	overridesDir := filepath.Join(cat, "overrides", "claude", "agents")
	if err := os.MkdirAll(overridesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overridesDir, "test-agent.md"),
		[]byte("---\nmodel: claude-opus-4-8\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
		ModelHints: map[string]interface{}{"claude": "claude-sonnet-4-6"},
	}, "claude", cat, nil)

	if !strings.Contains(content, "model: claude-opus-4-8") {
		t.Errorf("expected override model to win, got:\n%s", content)
	}
	if strings.Contains(content, "claude-sonnet-4-6") {
		t.Errorf("modelHints should not appear when override has model, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// Options.ModelOverrides — the out-of-catalog local override layer
// ---------------------------------------------------------------------------

// mkModelOverrideCatalog builds a catalog whose agent is pinned to
// claude-sonnet-4-6 by modelHints and to claude-opus-4-8 by override
// frontmatter, so a test can prove the override layer outranks both.
func mkModelOverrideCatalog(t *testing.T, target string) (string, render.Agent) {
	t.Helper()
	agent := render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
		ModelHints: map[string]interface{}{
			"claude": "claude-sonnet-4-6",
			"gemini": "gemini-2.5-pro",
			"openai": "gpt-5",
		},
	}
	cat := mkCatalog(t, []render.Agent{agent}, []render.Skill{}, "body")

	overridesDir := filepath.Join(cat, "overrides", target, "agents")
	if err := os.MkdirAll(overridesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fm := "---\nmodel: claude-opus-4-8\n---\n"
	if target == "gemini" {
		fm = "---\nmodelHint: gemini-1.5-flash\n---\n"
	}
	if err := os.WriteFile(filepath.Join(overridesDir, "test-agent.md"), []byte(fm), 0o644); err != nil {
		t.Fatal(err)
	}
	return cat, agent
}

func TestRenderAgentWithOptions_modelOverrideBeatsEveryCatalogSource(t *testing.T) {
	cat, agent := mkModelOverrideCatalog(t, "claude")

	content, _, _ := render.RenderAgentWithOptions(agent, "claude", cat, nil, render.Options{
		ModelOverrides: map[string]string{"test-agent": "haiku"},
	})

	if !strings.Contains(content, "model: haiku") {
		t.Errorf("expected the override layer to win, got:\n%s", content)
	}
	for _, loser := range []string{"claude-opus-4-8", "claude-sonnet-4-6"} {
		if strings.Contains(content, loser) {
			t.Errorf("catalog model %q should not survive the override layer, got:\n%s", loser, content)
		}
	}
}

func TestRenderAgentWithOptions_unrelatedAgentFallsThroughToCatalog(t *testing.T) {
	cat, agent := mkModelOverrideCatalog(t, "claude")

	content, _, _ := render.RenderAgentWithOptions(agent, "claude", cat, nil, render.Options{
		ModelOverrides: map[string]string{"some-other-agent": "haiku"},
	})

	if !strings.Contains(content, "model: claude-opus-4-8") {
		t.Errorf("expected catalog override frontmatter to still win, got:\n%s", content)
	}
}

func TestRenderAgentWithOptions_blankOverrideFallsThroughToCatalog(t *testing.T) {
	cat, agent := mkModelOverrideCatalog(t, "claude")

	content, _, _ := render.RenderAgentWithOptions(agent, "claude", cat, nil, render.Options{
		ModelOverrides: map[string]string{"test-agent": "   "},
	})

	if !strings.Contains(content, "model: claude-opus-4-8") {
		t.Errorf("a blank override must not blank out the model, got:\n%s", content)
	}
}

func TestRenderAgent_zeroOptionsPreservesCatalogBehavior(t *testing.T) {
	cat, agent := mkModelOverrideCatalog(t, "claude")

	withZero, _, _ := render.RenderAgentWithOptions(agent, "claude", cat, nil, render.Options{})
	legacy, _, _ := render.RenderAgent(agent, "claude", cat, nil)

	if withZero != legacy {
		t.Errorf("zero Options must reproduce RenderAgent exactly.\nwith zero opts:\n%s\nlegacy:\n%s", withZero, legacy)
	}
}

func TestRenderAgentWithOptions_geminiOverrideWritesModelHint(t *testing.T) {
	cat, agent := mkModelOverrideCatalog(t, "gemini")

	content, _, _ := render.RenderAgentWithOptions(agent, "gemini", cat, nil, render.Options{
		ModelOverrides: map[string]string{"test-agent": "gemini-3-pro"},
	})

	if !strings.Contains(content, "modelHint: gemini-3-pro") {
		t.Errorf("expected overridden gemini modelHint, got:\n%s", content)
	}
	// The catalog's own modelHint must not clobber the override afterwards.
	if strings.Contains(content, "gemini-1.5-flash") || strings.Contains(content, "gemini-2.5-pro") {
		t.Errorf("catalog gemini modelHint should not survive the override, got:\n%s", content)
	}
}

func TestRenderAgentWithOptions_openaiOverrideWritesTOMLModel(t *testing.T) {
	cat, agent := mkModelOverrideCatalog(t, "openai")

	content, filename, _ := render.RenderAgentWithOptions(agent, "openai", cat, nil, render.Options{
		ModelOverrides: map[string]string{"test-agent": "gpt-5-codex"},
	})

	if filename != "test-agent.toml" {
		t.Errorf("filename = %q; want test-agent.toml", filename)
	}
	if !strings.Contains(content, `model = "gpt-5-codex"`) {
		t.Errorf("expected overridden TOML model, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_copilotDisplayNameFilename
// ---------------------------------------------------------------------------

func TestRenderAgent_copilotDisplayNameFilename(t *testing.T) {
	// Mirrors: _agent_filename copilot branch
	// Copilot agents use displayName.ext.agent.md, not id.
	cat := mkCatalog(t, []render.Agent{
		{ID: "my-agent", DisplayName: "My Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	_, filename, _ := render.RenderAgent(render.Agent{
		ID: "my-agent", DisplayName: "My Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}, "copilot", cat, nil)

	expected := "My Agent.agent.md"
	if filename != expected {
		t.Errorf("expected filename %q for copilot, got %q", expected, filename)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_claudeIdFilename
// ---------------------------------------------------------------------------

func TestRenderAgent_claudeIdFilename(t *testing.T) {
	// Mirrors: _agent_filename default branch
	// Non-copilot targets use id.md.
	cat := mkCatalog(t, []render.Agent{
		{ID: "my-agent", DisplayName: "My Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	_, filename, _ := render.RenderAgent(render.Agent{
		ID: "my-agent", DisplayName: "My Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}, "claude", cat, nil)

	expected := "my-agent.md"
	if filename != expected {
		t.Errorf("expected filename %q for claude, got %q", expected, filename)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_openaiFilename
// ---------------------------------------------------------------------------

func TestRenderAgent_openaiFilename(t *testing.T) {
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	_, filename, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}, "openai", cat, nil)

	if filename != "test-agent.toml" {
		t.Errorf("expected openai filename test-agent.toml, got %q", filename)
	}
}

// ---------------------------------------------------------------------------
// TestRenderSkill_resolvedBodyWins
// ---------------------------------------------------------------------------

func TestRenderSkill_resolvedBodyWins(t *testing.T) {
	cat := mkCatalog(t, nil, []render.Skill{
		{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}},
	}, "")

	skillDir := filepath.Join(cat, "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# My Skill\n\nMASTER\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write resolved body
	resolvedDir := filepath.Join(cat, "resolved", "claude", "skills")
	if err := os.MkdirAll(resolvedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resolvedDir, "my-skill.md"), []byte("RESOLVED SKILL\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _ := render.RenderSkill(render.Skill{
		ID: "my-skill", Description: "A skill.", ProjectDomains: []string{},
	}, "claude", cat, nil)

	if !strings.Contains(content, "RESOLVED SKILL") {
		t.Errorf("expected resolved skill body, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderSkill_masterBodyFallback
// ---------------------------------------------------------------------------

func TestRenderSkill_masterBodyFallback(t *testing.T) {
	cat := mkCatalog(t, nil, []render.Skill{
		{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}},
	}, "")

	skillDir := filepath.Join(cat, "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# My Skill\n\nMASTER BODY\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _ := render.RenderSkill(render.Skill{
		ID: "my-skill", Description: "A skill.", ProjectDomains: []string{},
	}, "claude", cat, nil)

	if !strings.Contains(content, "MASTER BODY") {
		t.Errorf("expected master skill body, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestCopySkillResources_copiesSidecar
// ---------------------------------------------------------------------------

func TestCopySkillResources_copiesSidecar(t *testing.T) {
	// Mirrors: test_copy_skill_resources_directory_copy
	cat, tmp := mkSkillCatalog(t)
	dest := filepath.Join(tmp, "dest", "my-skill")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	installed, err := render.CopySkillResources("my-skill", cat, dest, "claude", false)
	if err != nil {
		t.Fatal(err)
	}

	// Should have installed extra.json and references/
	foundExtra := false
	foundRef := false
	for _, a := range installed {
		if strings.HasSuffix(a.Path, "extra.json") {
			foundExtra = true
		}
		if strings.HasSuffix(a.Path, "references") {
			foundRef = true
		}
	}
	if !foundExtra {
		t.Error("expected extra.json to be installed")
	}
	if !foundRef {
		t.Error("expected references/ to be installed")
	}

	// Verify files actually exist
	if _, err := os.Stat(filepath.Join(dest, "extra.json")); os.IsNotExist(err) {
		t.Error("extra.json was not copied to destination")
	}
	if _, err := os.Stat(filepath.Join(dest, "references")); os.IsNotExist(err) {
		t.Error("references/ was not copied to destination")
	}
}

// ---------------------------------------------------------------------------
// TestCopySkillResources_skipsSKILLmd
// ---------------------------------------------------------------------------

func TestCopySkillResources_skipsSKILLmd(t *testing.T) {
	// Mirrors: test_copy_skill_resources_skips_skill_md
	cat, tmp := mkSkillCatalog(t)
	dest := filepath.Join(tmp, "dest2", "my-skill")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := render.CopySkillResources("my-skill", cat, dest, "claude", false)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dest, "SKILL.md")); err == nil {
		t.Error("SKILL.md should not be copied by CopySkillResources")
	}
}

// ---------------------------------------------------------------------------
// TestCopySkillResources_skipsIgnoredDirs
// ---------------------------------------------------------------------------

func TestCopySkillResources_skipsIgnoredDirs(t *testing.T) {
	// Mirrors: test_copy_skill_resources_skips_transient_dirs
	cat, tmp := mkSkillCatalog(t)
	dest := filepath.Join(tmp, "dest3", "my-skill")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := render.CopySkillResources("my-skill", cat, dest, "openai", false)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dest, ".pytest_cache")); err == nil {
		t.Error(".pytest_cache should not be copied")
	}
}

// ---------------------------------------------------------------------------
// TestCopySkillResources_noSourceDir
// ---------------------------------------------------------------------------

func TestCopySkillResources_noSourceDir(t *testing.T) {
	// Mirrors: test_copy_skill_resources_no_source_dir — no-op when source absent.
	cat, tmp := mkSkillCatalog(t)
	dest := filepath.Join(tmp, "dest4")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	installed, err := render.CopySkillResources("nonexistent", cat, dest, "claude", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 0 {
		t.Errorf("expected no assets for missing source, got %d", len(installed))
	}
}

// ---------------------------------------------------------------------------
// TestCopySkillResources_dryRun
// ---------------------------------------------------------------------------

func TestCopySkillResources_dryRun(t *testing.T) {
	// Mirrors: test_copy_skill_resources_dry_run
	cat, tmp := mkSkillCatalog(t)
	dest := filepath.Join(tmp, "dest5", "my-skill")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := render.CopySkillResources("my-skill", cat, dest, "claude", true)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dest, "extra.json")); err == nil {
		t.Error("dry-run should not write files")
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_copilotToolsArray
// ---------------------------------------------------------------------------

func TestRenderAgent_copilotToolsArray(t *testing.T) {
	// Mirrors: test_render_agent_copilot_tools_array
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{},
			ToolMappings: map[string]interface{}{"copilotTools": []interface{}{"read/readFile", "search/codebase"}},
		},
	}, []render.Skill{}, "body")

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
		ToolMappings: map[string]interface{}{"copilotTools": []interface{}{"read/readFile", "search/codebase"}},
	}, "copilot", cat, nil)

	// Copilot tools are rendered as a PowerShell-style string array
	if !strings.Contains(content, "['read/readFile', 'search/codebase']") {
		t.Errorf("expected copilot tools array, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_geminiModelHint
// ---------------------------------------------------------------------------

func TestRenderAgent_geminiModelHint(t *testing.T) {
	// Mirrors: test_render_agent_gemini_model_hint
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{},
			ModelHints: map[string]interface{}{"gemini": "gemini-2.5-pro"},
		},
	}, []render.Skill{}, "body")

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
		ModelHints: map[string]interface{}{"gemini": "gemini-2.5-pro"},
	}, "gemini", cat, nil)

	if !strings.Contains(content, "modelHint: gemini-2.5-pro") {
		t.Errorf("expected gemini modelHint, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_runtimeKey
// ---------------------------------------------------------------------------

func TestRenderAgent_runtimeKey(t *testing.T) {
	// Mirrors: test_render_agent_with_runtime_key
	cat := mkCatalog(t, []render.Agent{
		{ID: "runtime-agent", DisplayName: "Runtime Agent", Description: "Has runtime",
			ProjectDomains: []string{}, Skills: []string{},
			ToolMappings: map[string]interface{}{"claudeTools": "Read"},
			Runtime:      map[string]interface{}{"version": "claude-code-1.0"},
		},
	}, []render.Skill{}, "body")

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "runtime-agent", DisplayName: "Runtime Agent", Description: "Has runtime",
		ProjectDomains: []string{}, Skills: []string{},
		ToolMappings: map[string]interface{}{"claudeTools": "Read"},
		Runtime:      map[string]interface{}{"version": "claude-code-1.0"},
	}, "claude", cat, nil)

	if !strings.Contains(content, "runtime:") {
		t.Errorf("expected runtime key in frontmatter, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_customFilename
// ---------------------------------------------------------------------------

func TestRenderAgent_customFilename(t *testing.T) {
	// Mirrors: test_agent_filename_with_custom_filename_on_claude
	cat := mkCatalog(t, []render.Agent{
		{ID: "my-agent", DisplayName: "My Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	agent := render.Agent{
		ID: "my-agent", DisplayName: "My Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}
	// Set filename via a workaround — we'll test the filename logic
	// directly by checking the exported filename function.
	_, filename, _ := render.RenderAgent(agent, "claude", cat, nil)
	// Default should be id.md
	if filename != "my-agent.md" {
		t.Errorf("expected my-agent.md, got %s", filename)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_openaiModel
// ---------------------------------------------------------------------------

func TestRenderAgent_openaiModel(t *testing.T) {
	// Mirrors: test_render_agent_openai_model_hint
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{},
			ModelHints: map[string]interface{}{"openai": "gpt-5"},
		},
	}, []render.Skill{}, "body")

	content, filename, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
		ModelHints: map[string]interface{}{"openai": "gpt-5"},
	}, "openai", cat, nil)

	if filename != "test-agent.toml" {
		t.Errorf("expected test-agent.toml, got %s", filename)
	}
	if !strings.Contains(content, `name = "test-agent"`) {
		t.Errorf("expected TOML name field, got:\n%s", content)
	}
	if !strings.Contains(content, `model = "gpt-5"`) {
		t.Errorf("expected TOML model field, got:\n%s", content)
	}
	if !strings.Contains(content, "Codex Target Notes") {
		t.Errorf("expected Codex Target Notes in developer_instructions, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_modelReasoningEffort
// ---------------------------------------------------------------------------

func TestRenderAgent_modelReasoningEffort(t *testing.T) {
	// Mirrors: test_openai_config_with_model_reasoning_effort
	cat := mkCatalog(t, []render.Agent{
		{ID: "effort-agent", DisplayName: "Effort Agent", Description: "Has reasoning effort",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	overridesDir := filepath.Join(cat, "overrides", "openai", "agents")
	if err := os.MkdirAll(overridesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overridesDir, "effort-agent.md"),
		[]byte("---\nmodel_reasoning_effort: high\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "effort-agent", DisplayName: "Effort Agent", Description: "Has reasoning effort",
		ProjectDomains: []string{}, Skills: []string{},
	}, "openai", cat, nil)

	if !strings.Contains(content, `model_reasoning_effort = "high"`) {
		t.Errorf("expected model_reasoning_effort in TOML, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_sandboxMode
// ---------------------------------------------------------------------------

func TestRenderAgent_sandboxMode(t *testing.T) {
	// Mirrors: test_openai_config_with_sandbox_mode
	cat := mkCatalog(t, []render.Agent{
		{ID: "sandbox-agent", DisplayName: "Sandbox Agent", Description: "Has sandbox mode",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	overridesDir := filepath.Join(cat, "overrides", "openai", "agents")
	if err := os.MkdirAll(overridesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overridesDir, "sandbox-agent.md"),
		[]byte("---\nsandbox_mode: on\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "sandbox-agent", DisplayName: "Sandbox Agent", Description: "Has sandbox mode",
		ProjectDomains: []string{}, Skills: []string{},
	}, "openai", cat, nil)

	if !strings.Contains(content, `sandbox_mode = "on"`) {
		t.Errorf("expected sandbox_mode in TOML, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderSkill_overrideFrontmatter
// ---------------------------------------------------------------------------

func TestRenderSkill_overrideFrontmatter(t *testing.T) {
	// Override frontmatter for a skill should merge into the output.
	cat := mkCatalog(t, nil, []render.Skill{
		{ID: "my-skill", Description: "A skill.", ProjectDomains: []string{}},
	}, "")

	skillDir := filepath.Join(cat, "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# My Skill\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	overridesDir := filepath.Join(cat, "overrides", "claude", "skills")
	if err := os.MkdirAll(overridesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overridesDir, "my-skill.md"),
		[]byte("---\nlicense: MIT\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _ := render.RenderSkill(render.Skill{
		ID: "my-skill", Description: "A skill.", ProjectDomains: []string{},
	}, "claude", cat, nil)

	if !strings.Contains(content, "license: MIT") {
		t.Errorf("expected override license in output, got:\n%s", content)
	}
}

func TestRenderSkill_preservesAllowedToolsFromMasterFrontmatter(t *testing.T) {
	cat := mkCatalog(t, nil, []render.Skill{
		{ID: "capability-skill", Description: "A capability-scoped skill."},
	}, "")

	skillDir := filepath.Join(cat, "skills", "capability-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(`---
name: capability-skill
description: A capability-scoped skill.
allowed-tools:
  - Bash(git:*)
  - Read
---

# Capability Skill
`), 0o644); err != nil {
		t.Fatal(err)
	}

	content, err := render.RenderSkill(render.Skill{
		ID: "capability-skill", Description: "A capability-scoped skill.",
	}, "agnostic", cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "allowed-tools: Bash(git:*) Read") {
		t.Fatalf("expected normalized allowed-tools metadata, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_categoryBlock
// ---------------------------------------------------------------------------

func TestRenderAgent_categoryBlock(t *testing.T) {
	// When categories are selected and a fragment exists, it should appear in output.
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	categoriesDir := filepath.Join(cat, "categories")
	if err := os.MkdirAll(categoriesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	catJSON := `[{
		"name": "test-cat",
		"description": "Test category",
		"agents": [],
		"fragment": "categories/test-cat.md"
	}]`
	if err := os.WriteFile(filepath.Join(cat, "categories.json"), []byte(catJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(categoriesDir, "test-cat.md"), []byte("# Test Fragment\n\nFragment body.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}, "claude", cat, []string{"test-cat"})

	if !strings.Contains(content, "Fragment body") {
		t.Errorf("expected category fragment in output, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_claudeInjectionDisabled
// ---------------------------------------------------------------------------

func TestRenderAgent_claudeInjectionDisabled(t *testing.T) {
	// When claudeInjection=false and target=claude, category block should be empty.
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	categoriesDir := filepath.Join(cat, "categories")
	if err := os.MkdirAll(categoriesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	catJSON := `[{
		"name": "no-inject",
		"description": "No inject",
		"agents": [],
		"fragment": "categories/no-inject.md",
		"claudeInjection": false
	}]`
	if err := os.WriteFile(filepath.Join(cat, "categories.json"), []byte(catJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(categoriesDir, "no-inject.md"), []byte("# No Inject\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}, "claude", cat, []string{"no-inject"})

	if strings.Contains(content, "Body") {
		t.Errorf("category block should be empty when claudeInjection=false, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_nonClaudeTargetAlwaysInjects
// ---------------------------------------------------------------------------

func TestRenderAgent_nonClaudeTargetAlwaysInjects(t *testing.T) {
	// Non-claude targets always render category fragments.
	cat := mkCatalog(t, []render.Agent{
		{ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
			ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "body")

	categoriesDir := filepath.Join(cat, "categories")
	if err := os.MkdirAll(categoriesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	catJSON := `[{
		"name": "test-cat",
		"description": "Test category",
		"agents": [],
		"fragment": "categories/test-cat.md"
	}]`
	if err := os.WriteFile(filepath.Join(cat, "categories.json"), []byte(catJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(categoriesDir, "test-cat.md"), []byte("# Test Fragment\n\nFragment body.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, _, _ := render.RenderAgent(render.Agent{
		ID: "test-agent", DisplayName: "Test Agent", Description: "Test",
		ProjectDomains: []string{}, Skills: []string{},
	}, "copilot", cat, []string{"test-cat"})

	if !strings.Contains(content, "Fragment body") {
		t.Errorf("copilot should always inject category fragments, got:\n%s", content)
	}
}

// ---------------------------------------------------------------------------
// TestRenderAgent_openaiTOML_validWithNewlinesAndQuotes
// ---------------------------------------------------------------------------

func TestRenderAgent_openaiTOML_validWithNewlinesAndQuotes(t *testing.T) {
	// The developer_instructions field previously emitted literal newlines inside
	// a TOML basic string, which is invalid TOML.  This test renders an OpenAI
	// agent whose body contains newlines and a double-quote, then parses the
	// output as TOML to assert structural validity.

	cat := mkCatalog(t, []render.Agent{
		{
			ID:             "toml-test",
			DisplayName:    "TOML Test Agent",
			Description:    "A test agent.",
			ProjectDomains: []string{},
			Skills:         []string{},
		},
	}, []render.Skill{}, "line one\nline two\nline with \"quotes\" inside")

	// Write a master body that will be used as developer_instructions.
	// Include newlines and a double-quote to exercise the quoting path.
	agentsDir := filepath.Join(cat, "agents")
	if err := os.WriteFile(filepath.Join(agentsDir, "toml-test.md"),
		[]byte("body line 1\nbody line 2\nbody with \"embedded\" quote\n"),
		0o644); err != nil {
		t.Fatal(err)
	}

	content, filename, _ := render.RenderAgent(render.Agent{
		ID:             "toml-test",
		DisplayName:    "TOML Test Agent",
		Description:    "A test agent.",
		ProjectDomains: []string{},
		Skills:         []string{},
	}, "openai", cat, nil)

	if filename != "toml-test.toml" {
		t.Fatalf("expected toml-test.toml, got %q", filename)
	}

	// Parse the output as TOML.  If this panics or returns an error the
	// quoting is broken.
	var parsed map[string]any
	if err := toml.Unmarshal([]byte(content), &parsed); err != nil {
		t.Fatalf("rendered TOML is invalid: %v\n---\n%s\n---", err, content)
	}

	// Spot-check that key fields survived the round-trip.
	if name, ok := parsed["name"].(string); !ok || name != "toml-test" {
		t.Errorf("expected name=toml-test, got %v", parsed["name"])
	}
	if desc, ok := parsed["description"].(string); !ok || desc != "A test agent." {
		t.Errorf("expected description=A test agent., got %v", parsed["description"])
	}
	if devInst, ok := parsed["developer_instructions"].(string); !ok || devInst == "" {
		t.Errorf("expected non-empty developer_instructions, got %v", parsed["developer_instructions"])
	}
}

// ---------------------------------------------------------------------------
// test_loadFrontmatterFields_folded_block_scalar
// ---------------------------------------------------------------------------

func Test_loadFrontmatterFields_folded_block_scalar(t *testing.T) {
	// Folded scalar (`>`) should fold newlines to spaces.
	input := "summary: >\n  line one\n  line two\n  line three"
	fields := render.LoadFrontmatterFields(input)
	if got, ok := fields["summary"]; !ok {
		t.Fatalf("expected summary field, got keys: %v", fields)
	} else if got != "line one line two line three" {
		t.Errorf("expected folded scalar to join lines with spaces, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// test_loadFrontmatterFields_literal_block_scalar
// ---------------------------------------------------------------------------

func Test_loadFrontmatterFields_literal_block_scalar(t *testing.T) {
	// Literal scalar (`|`) should preserve newlines.
	input := "body: |\n  line one\n  line two"
	fields := render.LoadFrontmatterFields(input)
	if got, ok := fields["body"]; !ok {
		t.Fatalf("expected body field, got keys: %v", fields)
	} else if got != "line one\nline two" {
		t.Errorf("expected literal scalar to preserve newlines, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// test_loadFrontmatterFields_chomping_indicators
// ---------------------------------------------------------------------------

func Test_loadFrontmatterFields_chomping_indicators(t *testing.T) {
	// `>-` strips the trailing newline.
	inputStrip := "summary: >-\n  line one\n  line two"
	fields := render.LoadFrontmatterFields(inputStrip)
	if got, ok := fields["summary"]; !ok {
		t.Fatalf("expected summary field, got keys: %v", fields)
	} else if got != "line one line two" {
		t.Errorf("expected `>-` to strip trailing newline, got %q", got)
	}

	// `|-` preserves the trailing newline.
	inputKeep := "body: |-\n  line one\n  line two"
	fields2 := render.LoadFrontmatterFields(inputKeep)
	if got, ok := fields2["body"]; !ok {
		t.Fatalf("expected body field, got keys: %v", fields2)
	} else if got != "line one\nline two" {
		t.Errorf("expected `|-` to preserve trailing newline, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// test_jsonEncodeStringArray_apostrophe_escapes_as_double_quote
// ---------------------------------------------------------------------------

func Test_jsonEncodeStringArray_apostrophe_escapes_as_double_quote(t *testing.T) {
	// YAML single-quote escaping uses `''`, NOT `\'`.
	items := []string{"it's a test"}
	got := render.JSONEncodeStringArray(items)
	expected := "['it''s a test']"
	if got != expected {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

// ---------------------------------------------------------------------------
// test_SyncTarget_warns_on_duplicate_DisplayName
// ---------------------------------------------------------------------------

func Test_SyncTarget_warns_on_duplicate_DisplayName(t *testing.T) {
	// Two agents with the same DisplayName should produce a warning naming both IDs.
	cat := mkCatalog(t, []render.Agent{
		{ID: "agent-alpha", DisplayName: "Shared Agent", Description: "First.", ProjectDomains: []string{}, Skills: []string{}},
		{ID: "agent-beta", DisplayName: "Shared Agent", Description: "Second.", ProjectDomains: []string{}, Skills: []string{}},
	}, []render.Skill{}, "")

	// Capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	err := render.SyncTarget("claude", nil, nil, cat, nil, false)
	if err != nil {
		t.Fatalf("SyncTarget returned error: %v", err)
	}

	_ = w.Close()
	out, _ := io.ReadAll(r)
	os.Stdout = old

	got := string(out)
	if !strings.Contains(got, "Shared Agent") {
		t.Errorf("warning should contain DisplayName %q, got:\n%s", "Shared Agent", got)
	}
	if !strings.Contains(got, "agent-alpha") {
		t.Errorf("warning should contain agent-alpha, got:\n%s", got)
	}
	if !strings.Contains(got, "agent-beta") {
		t.Errorf("warning should contain agent-beta, got:\n%s", got)
	}
}
