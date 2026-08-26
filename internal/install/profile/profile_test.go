package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateScope(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"claude", false},
		{"copilot", false},
		{"profile:qwen-slim", true},
		{"profile:my-agent", true},
		{"profile:AB123", true},
		{"profile:", false},
		{"profile:../evil", false},
		{"profile:a/b", false},
		{"profile:a\\b", false},
		{"profile:spÃ©cial", false},
		{"profile:UPPER-case_001", true},
		{"profile:", false},
	}

	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got := ValidateScope(tc.in)
			if got != tc.want {
				t.Errorf("ValidateScope(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestResolveProfilePath(t *testing.T) {
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	tests := []struct {
		scope string
		name  string
		want  string
	}{
		{"profile:qwen-slim", "qwen-slim", filepath.Join(home, ".claude-profiles", "qwen-slim")},
		{"profile:my-agent", "my-agent", filepath.Join(home, ".claude-profiles", "my-agent")},
	}

	for _, tc := range tests {
		t.Run(tc.scope, func(t *testing.T) {
			name, path := ResolveProfilePath(tc.scope)
			if name != tc.name {
				t.Errorf("ResolveProfilePath(%q).name = %q, want %q", tc.scope, name, tc.name)
			}
			if path != tc.want {
				t.Errorf("ResolveProfilePath(%q).path = %q, want %q", tc.scope, path, tc.want)
			}
		})
	}
}

func TestResolveProfilePathPanicsOnInvalid(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("ResolveProfilePath(%q) expected panic on invalid scope", "profile:../evil")
		}
	}()
	ResolveProfilePath("profile:../evil")
}

func TestLoadKeepListMissing(t *testing.T) {
	// Point ASI_HOME at a temp dir so no keep-list exists
	tmp := t.TempDir()
	t.Setenv("ASI_HOME", tmp)

	ids := LoadKeepList()
	if len(ids) != 0 {
		t.Errorf("LoadKeepList() returned %d entries, want 0 for missing file", len(ids))
	}
}

func TestLoadKeepListPresent(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("ASI_HOME", tmp)

	keep := KeepList{
		Agents: []string{"general-local", "qwen-27b-heavy"},
		Skills: []string{"quick-commit"},
	}
	data, _ := json.Marshal(keep)
	keepPath := filepath.Join(tmp, "profile-keep-list.json")
	_ = os.WriteFile(keepPath, data, 0644)

	ids := LoadKeepList()
	if len(ids) != 3 {
		t.Errorf("LoadKeepList() = %d entries, want 3", len(ids))
	}
	if ids[0].ID != "general-local" || ids[0].Type != "agent" {
		t.Errorf("first entry = %+v, want {general-local agent}", ids[0])
	}
}

func TestFilterByKeepList(t *testing.T) {
	keep := KeepList{
		Agents: []string{"general-local", "python-pro"},
		Skills: []string{"quick-commit"},
	}

	tests := []struct {
		id     string
		typ    string
		filter bool
	}{
		{"general-local", "agent", true},
		{"python-pro", "agent", true},
		{"qwen-35b-workhorse", "agent", false},
		{"quick-commit", "skill", true},
		{"hexagonal-architecture", "skill", false},
	}

	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			got := FilterByKeepList(tc.id, tc.typ, keep)
			if got != tc.filter {
				t.Errorf("FilterByKeepList(%q, %q, _) = %v, want %v", tc.id, tc.typ, got, tc.filter)
			}
		})
	}
}

func TestProfileOverlayDest(t *testing.T) {
	tests := []struct {
		scope      string
		wantAgents string
		wantSkills string
	}{
		{
			"profile:qwen-slim",
			"~/.claude-profiles/qwen-slim/.claude/agents",
			"~/.claude-profiles/qwen-slim/.claude/skills",
		},
	}

	for _, tc := range tests {
		t.Run(tc.scope, func(t *testing.T) {
			agents, skills := ProfileOverlayDest(tc.scope)

			if agents == "" {
				t.Error("ProfileOverlayDest returned empty agents path")
			}

			if skills == "" {
				t.Error("ProfileOverlayDest returned empty skills path")
			}

			// The profile directory IS the config dir (CLAUDE_CONFIG_DIR points
			// at it), so agents/skills sit directly under <profile>/ with NO
			// .claude level. The live qwen-slim profile has exactly this shape;
			// asserting ".claude/agents" here previously locked in a path that
			// Claude Code never reads.
			name := strings.TrimPrefix(tc.scope, "profile:")
			if got := filepath.ToSlash(agents); !strings.HasSuffix(got, name+"/agents") {
				t.Errorf("agents path %q should end with %s/agents", agents, name)
			}
			if got := filepath.ToSlash(skills); !strings.HasSuffix(got, name+"/skills") {
				t.Errorf("skills path %q should end with %s/skills", skills, name)
			}
			if strings.Contains(filepath.ToSlash(agents), "/.claude/") {
				t.Errorf("agents path %q must not nest a .claude directory", agents)
			}
		})
	}
}

func TestNonProfileScopeReturnsEmpty(t *testing.T) {
	agents, skills := ProfileOverlayDest("local")
	if agents != "" || skills != "" {
		t.Error("non-profile scope should return empty paths")
	}
	agents2, skills2 := ProfileOverlayDest("global")
	if agents2 != "" || skills2 != "" {
		t.Error("non-profile scope should return empty paths")
	}
}

func TestUninstallProfilePathMatchesInstall(t *testing.T) {
	scope := "profile:qwen-slim"

	// Compare against ResolveProfilePath's own base rather than recomputing it
	// from os.Getenv("HOME"): the resolver falls back to USERPROFILE when HOME
	// is unset (the normal case on Windows), so a local recompute disagreed
	// with the real path and made this test assert the wrong thing.
	_, basePath := ResolveProfilePath(scope)

	agents, skills := ProfileOverlayDest(scope)

	// agents/skills sit ONE level under the base, not two.
	if got := filepath.ToSlash(filepath.Dir(agents)); got != filepath.ToSlash(basePath) {
		t.Errorf("install base %q != profile base %q", got, basePath)
	}
	if got := filepath.ToSlash(filepath.Dir(skills)); got != filepath.ToSlash(basePath) {
		t.Errorf("install skills base %q != profile base %q", got, basePath)
	}
}
