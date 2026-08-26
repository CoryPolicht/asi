package exec

import (
	"os"
	"path/filepath"
	"testing"
)

// ---------------------------------------------------------------------------
// Test 1: ResolveAgentBody_prefersTargetBody
// ---------------------------------------------------------------------------

func TestResolveAgentBody_PrefersTargetBody(t *testing.T) {
	// Tests that ResolveAgentBody prefers the target body over the catalog body.

	tmpDir := t.TempDir()
	agentID := "test-agent"

	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")

	// Create both bodies.
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bodyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	targetBody := "target body text"
	catalogBody := "catalog body text"

	if err := os.WriteFile(filepath.Join(targetDir, agentID+".md"), []byte(targetBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bodyDir, agentID+".md"), []byte(catalogBody), 0o644); err != nil {
		t.Fatal(err)
	}

	body, model, err := ResolveAgentBody(agentID, bodyDir, targetDir, "default-model")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if body != targetBody {
		t.Errorf("expected target body, got %q", body)
	}
	if model != "default-model" {
		t.Errorf("expected default model, got %q", model)
	}
}

// ---------------------------------------------------------------------------
// Test 2: ResolveAgentBody_fallsBackToCatalogBody
// ---------------------------------------------------------------------------

func TestResolveAgentBody_FallsBackToCatalogBody(t *testing.T) {
	// Tests that ResolveAgentBody falls back to the catalog body when
	// the target body is absent.

	tmpDir := t.TempDir()
	agentID := "test-agent"

	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")

	if err := os.MkdirAll(bodyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Only create the catalog body.
	catalogBody := "catalog body text"
	if err := os.WriteFile(filepath.Join(bodyDir, agentID+".md"), []byte(catalogBody), 0o644); err != nil {
		t.Fatal(err)
	}

	body, model, err := ResolveAgentBody(agentID, bodyDir, targetDir, "default-model")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if body != catalogBody {
		t.Errorf("expected catalog body, got %q", body)
	}
	if model != "default-model" {
		t.Errorf("expected default model, got %q", model)
	}
}

// ---------------------------------------------------------------------------
// Test 3: ResolveAgentBody_usesFrontmatterModel
// ---------------------------------------------------------------------------

func TestResolveAgentBody_UsesFrontmatterModel(t *testing.T) {
	// Tests that the model from the frontmatter is extracted and returned.

	tmpDir := t.TempDir()
	agentID := "test-agent"

	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}

	frontmatterBody := "---\nmodel: frontier-model\n---\n\nagent body text"
	if err := os.WriteFile(filepath.Join(targetDir, agentID+".md"), []byte(frontmatterBody), 0o644); err != nil {
		t.Fatal(err)
	}

	body, model, err := ResolveAgentBody(agentID, bodyDir, targetDir, "default-model")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if body != frontmatterBody {
		t.Errorf("expected frontmatter body, got %q", body)
	}
	if model != "frontier-model" {
		t.Errorf("expected frontier-model, got %q", model)
	}
}

// ---------------------------------------------------------------------------
// Test 4: ResolveAgentBody_noFrontmatterUsesDefaultModel
// ---------------------------------------------------------------------------

func TestResolveAgentBody_NoFrontmatterUsesDefaultModel(t *testing.T) {
	// Tests that when no model is declared in frontmatter, the default
	// model is returned.

	tmpDir := t.TempDir()
	agentID := "test-agent"

	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Body without frontmatter.
	bodyText := "plain agent body text"
	if err := os.WriteFile(filepath.Join(targetDir, agentID+".md"), []byte(bodyText), 0o644); err != nil {
		t.Fatal(err)
	}

	_, model, err := ResolveAgentBody(agentID, bodyDir, targetDir, "default-model")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if model != "default-model" {
		t.Errorf("expected default-model, got %q", model)
	}
}

// ---------------------------------------------------------------------------
// Test 5: ResolveAgentBody_agentNotFound
// ---------------------------------------------------------------------------

func TestResolveAgentBody_AgentNotFound(t *testing.T) {
	// Tests that a missing agent body returns an error.

	tmpDir := t.TempDir()
	agentID := "nonexistent-agent"

	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")

	// Neither directory has the agent body.
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bodyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	_, _, err := ResolveAgentBody(agentID, bodyDir, targetDir, "default-model")
	if err == nil {
		t.Fatal("expected error for missing agent body")
	}

	// Error should mention the agent ID.
	if !containsString(err.Error(), agentID) {
		t.Errorf("error should mention agent ID %q; got: %s", agentID, err.Error())
	}
}

// ---------------------------------------------------------------------------
// Test 6: stripFrontmatterModel_noFrontmatter
// ---------------------------------------------------------------------------

func TestStripFrontmatterModel_NoFrontmatter(t *testing.T) {
	// Tests that a body without frontmatter returns empty string.
	result := stripFrontmatterModel("plain text body")
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// Test 7: stripFrontmatterModel_noModelKey
// ---------------------------------------------------------------------------

func TestStripFrontmatterModel_NoModelKey(t *testing.T) {
	// Tests that a frontmatter without a model key returns empty string.
	frontmatter := "---\ndescription: test agent\n---\n\nbody text"
	result := stripFrontmatterModel(frontmatter)
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// Test 8: stripFrontmatterModel_emptyModelValue
// ---------------------------------------------------------------------------

func TestStripFrontmatterModel_EmptyModelValue(t *testing.T) {
	// Tests that an empty model value (model:) returns empty string.
	frontmatter := "---\nmodel:\n---\n\nbody text"
	result := stripFrontmatterModel(frontmatter)
	if result != "" {
		t.Errorf("expected empty string for empty model value, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// Test 9: stripFrontmatterModel_quotedModelValue
// ---------------------------------------------------------------------------

func TestStripFrontmatterModel_QuotedModelValue(t *testing.T) {
	// Tests that quoted model values are unquoted.
	frontmatter := `---
model: "quoted-model"
---

body text`
	result := stripFrontmatterModel(frontmatter)
	if result != "quoted-model" {
		t.Errorf("expected quoted-model, got %q", result)
	}

	frontmatter2 := `---
model: 'single-quoted'
---

body text`
	result2 := stripFrontmatterModel(frontmatter2)
	if result2 != "single-quoted" {
		t.Errorf("expected single-quoted, got %q", result2)
	}
}

// ---------------------------------------------------------------------------
// Test 10: stripFrontmatterModel_noLeadingDashes
// ---------------------------------------------------------------------------

func TestStripFrontmatterModel_NoLeadingDashes(t *testing.T) {
	// Tests that text not starting with --- is treated as no frontmatter.
	result := stripFrontmatterModel("model: test\n\nbody text")
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// Test 11: ResolveAgentBody_usesTargetEvenWhenCatalogExists
// ---------------------------------------------------------------------------

func TestResolveAgentBody_TargetAlwaysWins(t *testing.T) {
	// Tests that the target body is always preferred, even when the catalog
	// body declares a different model.

	tmpDir := t.TempDir()
	agentID := "test-agent"

	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bodyDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Target body with no model.
	targetBody := "---\nmodel: target-model\n---\n\ntarget body"
	if err := os.WriteFile(filepath.Join(targetDir, agentID+".md"), []byte(targetBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// Catalog body with a different model.
	catalogBody := "---\nmodel: catalog-model\n---\n\ncatalog body"
	if err := os.WriteFile(filepath.Join(bodyDir, agentID+".md"), []byte(catalogBody), 0o644); err != nil {
		t.Fatal(err)
	}

	body, model, err := ResolveAgentBody(agentID, bodyDir, targetDir, "default-model")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if body != targetBody {
		t.Errorf("expected target body, got %q", body)
	}
	if model != "target-model" {
		t.Errorf("expected target-model, got %q", model)
	}
}

// containsString checks if s contains substr.
func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(substr); i++ {
				if s[i:i+len(substr)] == substr {
					return true
				}
			}
			return false
		}())
}
