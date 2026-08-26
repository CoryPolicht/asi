package overlay

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlayDestinations(t *testing.T) {
	type want struct {
		agents string
		skills string // empty string means nil
	}
	tests := []struct {
		target, scope string
		wantDests     []want
	}{
		{
			target: "claude", scope: "local",
			wantDests: []want{{
				agents: ".claude/agents",
				skills: ".claude/skills",
			}},
		},
		{
			target: "claude", scope: "global",
			wantDests: []want{{
				agents: "~/.claude/agents",
				skills: "~/.claude/skills",
			}},
		},
		{
			target: "claude", scope: "both",
			wantDests: []want{
				{agents: ".claude/agents", skills: ".claude/skills"},
				{agents: "~/.claude/agents", skills: "~/.claude/skills"},
			},
		},
		{
			target: "copilot", scope: "local",
			wantDests: []want{{
				agents: ".github/agents",
				skills: ".github/skills",
			}},
		},
		{
			target: "copilot", scope: "global",
			wantDests: []want{{
				agents: "<copilot-user-prompts>",
				skills: "",
			}},
		},
		{
			target: "openai", scope: "local",
			wantDests: []want{{
				agents: ".codex/agents",
				skills: "",
			}},
		},
		{
			target: "openai", scope: "global",
			wantDests: []want{{
				agents: "~/.codex/agents",
				skills: "",
			}},
		},
		{
			target: "gemini", scope: "local",
			wantDests: []want{{
				agents: ".gemini/agents",
				skills: ".gemini/skills",
			}},
		},
		{
			target: "gemini", scope: "global",
			wantDests: []want{{
				agents: "~/.gemini/agents",
				skills: "~/.gemini/skills",
			}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.target+"_"+tc.scope, func(t *testing.T) {
			repo := t.TempDir()
			dests, err := OverlayDestinations(tc.target, tc.scope, repo)
			if err != nil {
				t.Fatalf("OverlayDestinations returned error: %v", err)
			}
			if len(dests) != len(tc.wantDests) {
				t.Fatalf("got %d dests, want %d", len(dests), len(tc.wantDests))
			}
			home, _ := os.UserHomeDir()
			for i, w := range tc.wantDests {
				got := dests[i]
				// "~/..." expectations resolve against the real home dir.
				wantAgents := filepath.Join(repo, w.agents)
				if strings.HasPrefix(w.agents, "~/") {
					wantAgents = filepath.Join(home, w.agents[2:])
				}
				if got.Agents != wantAgents && w.agents != "<copilot-user-prompts>" {
					t.Errorf("dest[%d].Agents = %s, want %s", i, got.Agents, wantAgents)
				}
				if w.skills == "" {
					if got.Skills != nil {
						t.Errorf("dest[%d].Skills = %v, want nil", i, got.Skills)
					}
				} else {
					if got.Skills == nil {
						t.Errorf("dest[%d].Skills = nil, want %s", i, w.skills)
					}
				}
			}
		})
	}
}

// TestHomeDirUnsetErrors proves homeDir() fails loudly instead of silently
// returning "" when neither HOME nor USERPROFILE is set (IP-ASI-FIX-J
// deliverable 2). A silent "" return collapses a "global" destination to a
// relative path under cwd via filepath.Join("", ...).
func TestHomeDirUnsetErrors(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	_, err := homeDir()
	if err == nil {
		t.Fatal("expected homeDir() to error when HOME and USERPROFILE are both unset")
	}
}

// TestOverlayDestinationsGlobalHomeUnset proves a "global" scope destination
// resolution errors (rather than silently degrading to a relative path)
// when HOME and USERPROFILE are both unset.
func TestOverlayDestinationsGlobalHomeUnset(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	repo := t.TempDir()
	dests, err := OverlayDestinations("claude", "global", repo)
	if err == nil {
		for _, d := range dests {
			if !filepath.IsAbs(d.Agents) {
				t.Fatalf("global destination resolved to a relative path: %s", d.Agents)
			}
		}
		t.Fatal("expected OverlayDestinations to error when HOME and USERPROFILE are both unset")
	}
}

// TestInstallAgentUsesCatalogBody proves overlay.Install renders an agent's
// actual catalog master body, not the generic "You are the X agent"
// fallback template. Regression test for a bug where the internal
// renderAgent/renderSkill helpers were passed filepath.Dir(catalogRoot) (the
// repo root, one directory above catalog/) instead of catalogRoot itself.
// render.RenderAgent's loadAgentBody looks for "<root>/agents/<id>.md" —
// with the wrong root that path never exists, so every real install
// silently fell through to the generic fallback body regardless of how
// detailed the actual catalog/agents/<id>.md content was.
func TestInstallAgentUsesCatalogBody(t *testing.T) {
	repo := t.TempDir()
	catalogRoot := filepath.Join(repo, "catalog")
	_ = os.MkdirAll(catalogRoot, 0o755)

	const marker = "You are a distinctive, hand-authored agent body — not a generated placeholder."
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), []byte(`[
		{"id": "rich-agent", "displayName": "Rich Agent", "description": "test agent"}
	]`), 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), []byte(`[]`), 0o644)

	agentDir := filepath.Join(catalogRoot, "agents")
	_ = os.MkdirAll(agentDir, 0o755)
	_ = os.WriteFile(filepath.Join(agentDir, "rich-agent.md"), []byte(marker+"\n"), 0o644)

	overrideDir := filepath.Join(catalogRoot, "overrides", "claude", "agents")
	_ = os.MkdirAll(overrideDir, 0o755)
	_ = os.WriteFile(filepath.Join(overrideDir, "rich-agent.md"), []byte("---\n---\n"), 0o644)

	_, err := Install(
		catalogRoot, filepath.Join(repo, "targets"), repo,
		"local", "claude",
		nil, nil, nil, nil, // skills filter: nil = no filter
		false,
	)
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}

	// TestInstallAgentUsesCatalogBody assertions
	installedPath := filepath.Join(repo, ".claude", "agents", "rich-agent.md")
	installed, err := os.ReadFile(installedPath)
	if err != nil {
		t.Fatalf("rich-agent.md not installed: %v", err)
	}

	if !strings.Contains(string(installed), marker) {
		t.Errorf("installed content missing catalog body marker; got fallback template instead:\n%s", installed)
	}
	if strings.Contains(string(installed), "You are the Rich Agent agent.") {
		t.Errorf("installed content is the generic fallback template, not the catalog body:\n%s", installed)
	}
}

func TestInstallOpenAIAgentUsesCodexTOMLFilename(t *testing.T) {
	repo := t.TempDir()
	catalogRoot := filepath.Join(repo, "catalog")
	_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0o755)
	_ = os.MkdirAll(filepath.Join(catalogRoot, "overrides", "openai", "agents"), 0o755)

	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), []byte(`[
		{"id": "codex-reviewer", "displayName": "Codex Reviewer", "description": "Reviews code"}
	]`), 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), []byte(`[]`), 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents", "codex-reviewer.md"), []byte("Review carefully.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "overrides", "openai", "agents", "codex-reviewer.md"), []byte("---\nmodel_reasoning_effort: high\n---\n"), 0o644)

	_, err := Install(catalogRoot, filepath.Join(repo, "targets"), repo, "local", "openai", nil, nil, nil, nil, false)
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}

	tomlPath := filepath.Join(repo, ".codex", "agents", "codex-reviewer.toml")
	if _, err := os.Stat(tomlPath); err != nil {
		t.Fatalf("Codex TOML agent was not installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".codex", "agents", "codex-reviewer.md")); !os.IsNotExist(err) {
		t.Fatal("Codex agent must not be installed as a Markdown file")
	}
	content, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"name = \"codex-reviewer\"", "description = \"Reviews code\"", "developer_instructions ="} {
		if !strings.Contains(string(content), required) {
			t.Errorf("installed Codex agent missing %q:\n%s", required, content)
		}
	}
}

// TestBackupExisting proves writeFile preserves a destination's prior
// content as a timestamped sibling before overwriting it with different
// content — the safety net for the global ~/.claude/ scope, which has no
// version control of its own to fall back on if a future install bug
// writes wrong content (as happened with the devToolsRoot bug this same
// change fixes).
func TestBackupExisting(t *testing.T) {
	t.Run("backs up prior content on real change", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "agent.md")
		_ = os.WriteFile(path, []byte("old content"), 0o644)

		if err := backupExisting(path, "new content"); err != nil {
			t.Fatalf("backupExisting returned error: %v", err)
		}

		matches, _ := filepath.Glob(path + ".asi-backup-*")
		if len(matches) != 1 {
			t.Fatalf("got %d backup files, want 1: %v", len(matches), matches)
		}
		backedUp, err := os.ReadFile(matches[0])
		if err != nil {
			t.Fatal(err)
		}
		if string(backedUp) != "old content" {
			t.Errorf("backup content = %q, want %q", backedUp, "old content")
		}
	})

	t.Run("no-op when destination does not exist yet", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "agent.md")

		if err := backupExisting(path, "new content"); err != nil {
			t.Fatalf("backupExisting returned error: %v", err)
		}
		matches, _ := filepath.Glob(path + ".asi-backup-*")
		if len(matches) != 0 {
			t.Errorf("got %d backup files for a nonexistent destination, want 0", len(matches))
		}
	})

	t.Run("no-op when content is unchanged", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "agent.md")
		_ = os.WriteFile(path, []byte("same content"), 0o644)

		if err := backupExisting(path, "same content"); err != nil {
			t.Fatalf("backupExisting returned error: %v", err)
		}
		matches, _ := filepath.Glob(path + ".asi-backup-*")
		if len(matches) != 0 {
			t.Errorf("got %d backup files for an unchanged write, want 0", len(matches))
		}
	})

	t.Run("writeFile end-to-end triggers a backup", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "agent.md")
		_ = os.WriteFile(path, []byte("v1"), 0o644)

		if err := writeFile(path, "v2", false); err != nil {
			t.Fatalf("writeFile returned error: %v", err)
		}

		content, _ := os.ReadFile(path)
		if string(content) != "v2" {
			t.Fatalf("path content = %q, want %q", content, "v2")
		}
		matches, _ := filepath.Glob(path + ".asi-backup-*")
		if len(matches) != 1 {
			t.Fatalf("got %d backup files after writeFile, want 1", len(matches))
		}
	})
}

func TestInstallSkillFilter(t *testing.T) {
	repo := t.TempDir()
	catalogRoot := filepath.Join(repo, "catalog")
	_ = os.MkdirAll(catalogRoot, 0o755)

	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), []byte(`[]`), 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), []byte(`[
		{"id": "skill-a", "description": "Skill A"},
		{"id": "skill-b", "description": "Skill B"}
	]`), 0o644)

	for _, id := range []string{"skill-a", "skill-b"} {
		skillDir := filepath.Join(catalogRoot, "skills", id)
		_ = os.MkdirAll(skillDir, 0o755)
		_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(fmt.Sprintf(
			"---\nname: %s\ndescription: test skill\n---\n\nbody\n", id)), 0o644)

		overrideDir := filepath.Join(catalogRoot, "overrides", "claude", "skills")
		_ = os.MkdirAll(overrideDir, 0o755)
		_ = os.WriteFile(filepath.Join(overrideDir, id+".md"), []byte("---\n---\n"), 0o644)
	}

	assets, err := Install(
		catalogRoot, filepath.Join(repo, "targets"), repo,
		"local", "claude",
		nil, nil, nil, []string{"skill-a"}, // skills filter: only skill-a
		false,
	)
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}

	var skillIDs []string
	for _, a := range assets {
		if a.Type == "skill" {
			skillIDs = append(skillIDs, a.ID)
		}
	}
	if len(skillIDs) != 1 || skillIDs[0] != "skill-a" {
		t.Fatalf("skill assets = %v, want exactly [skill-a]", skillIDs)
	}

	if _, err := os.Stat(filepath.Join(repo, ".claude", "skills", "skill-a", "SKILL.md")); err != nil {
		t.Errorf("skill-a not installed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude", "skills", "skill-b", "SKILL.md")); !os.IsNotExist(err) {
		t.Errorf("skill-b should not have been installed (filtered out), got err=%v", err)
	}
}

func TestInstallHooks(t *testing.T) {
	hookCfg := map[string]any{
		"id":          "test-hook",
		"description": "test",
		"event":       "PreToolUse",
		"matcher":     "Write|Edit",
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": "python validate.py",
				"timeout": float64(5000),
			},
		},
	}

	t.Run("creates settings when absent", func(t *testing.T) {
		repo := t.TempDir()
		writeHook(t, repo, "test-hook", hookCfg)

		assets, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"test-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(assets) != 1 {
			t.Fatalf("got %d assets, want 1", len(assets))
		}
		if assets[0].Type != "hook" || assets[0].ID != "test-hook" {
			t.Fatalf("asset = %+v", assets[0])
		}

		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		if _, err := os.Stat(settingsPath); os.IsNotExist(err) {
			t.Fatal("settings.json not created")
		}
		data := readJSON(t, settingsPath)
		entries := getPreToolUse(t, data)
		if len(entries) != 1 {
			t.Fatalf("got %d entries, want 1", len(entries))
		}
		entry := entries[0].(map[string]any)
		if entry["matcher"] != "Write|Edit" {
			t.Errorf("matcher = %v", entry["matcher"])
		}
	})

	t.Run("preserves user entries", func(t *testing.T) {
		repo := t.TempDir()
		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		_ = os.MkdirAll(filepath.Dir(settingsPath), 0o755)
		writeJSON(t, settingsPath, map[string]any{
			"model": "claude-opus-4-7",
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{
						"matcher": "Bash",
						"hooks":   []any{map[string]any{"type": "command", "command": "echo user"}},
					},
				},
				"Stop": []any{
					map[string]any{
						"matcher": "",
						"hooks":   []any{map[string]any{"type": "command", "command": "cleanup"}},
					},
				},
			},
		})
		writeHook(t, repo, "test-hook", hookCfg)

		_, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"test-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}
		data := readJSON(t, settingsPath)
		if data["model"] != "claude-opus-4-7" {
			t.Error("model was removed")
		}
		pretool := getPreToolUse(t, data)
		matchers := []string{}
		for _, e := range pretool {
			matchers = append(matchers, e.(map[string]any)["matcher"].(string))
		}
		found := false
		for _, m := range matchers {
			if m == "Write|Edit" {
				found = true
			}
		}
		if !found {
			t.Error("our entry not added")
		}
	})

	t.Run("idempotent reinstall", func(t *testing.T) {
		repo := t.TempDir()
		writeHook(t, repo, "test-hook", hookCfg)

		_, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"test-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"test-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}

		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		data := readJSON(t, settingsPath)
		entries := getPreToolUse(t, data)
		if len(entries) != 1 {
			t.Fatalf("got %d entries, want 1 (idempotent)", len(entries))
		}
	})

	t.Run("dry run writes nothing", func(t *testing.T) {
		repo := t.TempDir()
		writeHook(t, repo, "test-hook", hookCfg)

		assets, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"test-hook"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(assets) != 1 {
			t.Fatalf("got %d assets, want 1", len(assets))
		}
		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		if _, err := os.Stat(settingsPath); err == nil {
			t.Fatal("settings.json was created in dry-run")
		}
	})

	t.Run("empty list is no-op", func(t *testing.T) {
		repo := t.TempDir()
		assets, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(assets) != 0 {
			t.Fatalf("got %d assets, want 0", len(assets))
		}
	})

	t.Run("missing catalog warns", func(t *testing.T) {
		repo := t.TempDir()
		// No hooks dir at all.
		_, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"ghost"}, false)
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("invalid event warns", func(t *testing.T) {
		repo := t.TempDir()
		badCfg := map[string]any{
			"id":      "bad-hook",
			"event":   "UnknownEvent",
			"matcher": "X",
			"hooks":   []any{},
		}
		writeHook(t, repo, "bad-hook", badCfg)
		_, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"bad-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("invalid scope raises", func(t *testing.T) {
		repo := t.TempDir()
		_, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "weird", []string{"test-hook"}, false)
		if err == nil {
			t.Fatal("expected error for invalid scope")
		}
	})
}

func TestUninstallHookEntry(t *testing.T) {
	claim := func(event, matcher string, hooks []map[string]any) map[string]any {
		steps := make([]any, len(hooks))
		for i, h := range hooks {
			steps[i] = h
		}
		hash := computeHash(steps)
		return map[string]any{
			"event":        event,
			"matcher":      matcher,
			"command_hash": hash,
		}
	}

	t.Run("removes only claimed entry", func(t *testing.T) {
		repo := t.TempDir()
		settingsPath := filepath.Join(repo, "settings.json")
		writeJSON(t, settingsPath, map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "echo user"}}},
					map[string]any{"matcher": "Write|Edit", "hooks": []any{map[string]any{"type": "command", "command": "python validate.py"}}},
				},
			},
		})
		ourHooks := []map[string]any{{"type": "command", "command": "python validate.py"}}
		c := claim("PreToolUse", "Write|Edit", ourHooks)

		removed, err := UninstallHookEntry(settingsPath, c, false)
		if err != nil {
			t.Fatal(err)
		}
		if !removed {
			t.Fatal("expected removed=true")
		}
		data := readJSON(t, settingsPath)
		pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)
		if len(pretool) != 1 {
			t.Fatalf("got %d entries, want 1", len(pretool))
		}
		if pretool[0].(map[string]any)["matcher"] != "Bash" {
			t.Error("wrong entry removed")
		}
	})

	t.Run("prunes empty event array", func(t *testing.T) {
		repo := t.TempDir()
		settingsPath := filepath.Join(repo, "settings.json")
		ourHooks := []map[string]any{{"type": "command", "command": "x"}}
		writeJSON(t, settingsPath, map[string]any{
			"model": "claude-opus-4-7",
			"hooks": map[string]any{
				"PreToolUse": []any{map[string]any{"matcher": "Write", "hooks": []any{ourHooks[0]}}},
			},
		})
		c := claim("PreToolUse", "Write", ourHooks)
		_, err := UninstallHookEntry(settingsPath, c, false)
		if err != nil {
			t.Fatal(err)
		}
		data := readJSON(t, settingsPath)
		// The emptied event is pruned; an emptied hooks dict may itself be popped.
		if hooksRaw, ok := data["hooks"]; ok {
			if _, ok := hooksRaw.(map[string]any)["PreToolUse"]; ok {
				t.Error("PreToolUse not pruned")
			}
		}
		if data["model"] != "claude-opus-4-7" {
			t.Error("model was removed")
		}
	})

	t.Run("removes file when empty", func(t *testing.T) {
		repo := t.TempDir()
		settingsPath := filepath.Join(repo, "settings.json")
		ourHooks := []map[string]any{{"type": "command", "command": "x"}}
		writeJSON(t, settingsPath, map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{map[string]any{"matcher": "Write", "hooks": []any{ourHooks[0]}}},
			},
		})
		c := claim("PreToolUse", "Write", ourHooks)
		_, err := UninstallHookEntry(settingsPath, c, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(settingsPath); err == nil {
			t.Fatal("file should be removed")
		}
	})

	t.Run("drift detected returns false", func(t *testing.T) {
		repo := t.TempDir()
		settingsPath := filepath.Join(repo, "settings.json")
		editedHooks := []map[string]any{{"type": "command", "command": "python EDITED.py"}}
		writeJSON(t, settingsPath, map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{map[string]any{"matcher": "Write|Edit", "hooks": []any{editedHooks[0]}}},
			},
		})
		originalHooks := []map[string]any{{"type": "command", "command": "python validate.py"}}
		c := claim("PreToolUse", "Write|Edit", originalHooks)
		removed, err := UninstallHookEntry(settingsPath, c, false)
		if err != nil {
			t.Fatal(err)
		}
		if removed {
			t.Fatal("expected removed=false on drift")
		}
		data := readJSON(t, settingsPath)
		cmd := data["hooks"].(map[string]any)["PreToolUse"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"]
		if cmd != "python EDITED.py" {
			t.Error("user edit was removed")
		}
	})

	t.Run("missing file returns false", func(t *testing.T) {
		c := claim("PreToolUse", "X", []map[string]any{{"type": "command", "command": "y"}})
		removed, err := UninstallHookEntry(filepath.Join(t.TempDir(), "nope.json"), c, false)
		if err != nil {
			t.Fatal(err)
		}
		if removed {
			t.Fatal("expected false for missing file")
		}
	})

	t.Run("dry run makes no changes", func(t *testing.T) {
		repo := t.TempDir()
		settingsPath := filepath.Join(repo, "settings.json")
		ourHooks := []map[string]any{{"type": "command", "command": "x"}}
		writeJSON(t, settingsPath, map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{map[string]any{"matcher": "Write", "hooks": []any{ourHooks[0]}}},
			},
		})
		c := claim("PreToolUse", "Write", ourHooks)
		removed, err := UninstallHookEntry(settingsPath, c, true)
		if err != nil {
			t.Fatal(err)
		}
		if !removed {
			t.Fatal("expected removed=true in dry-run")
		}
		data := readJSON(t, settingsPath)
		if data["hooks"] == nil {
			t.Fatal("dry-run modified file")
		}
	})
}

func TestInstallHooksASIBinToken(t *testing.T) {
	t.Run("resolves asi_bin token", func(t *testing.T) {
		repo := t.TempDir()
		cfg := map[string]any{
			"id":      "asi-bin-hook",
			"event":   "SessionStart",
			"matcher": "",
			"hooks": []any{
				map[string]any{
					"type":    "command",
					"command": "{asi_bin} gateway refresh --targets claude",
					"timeout": float64(10000),
				},
			},
		}
		writeHook(t, repo, "asi-bin-hook", cfg)

		_, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"asi-bin-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}
		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		data := readJSON(t, settingsPath)
		cmd := data["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
		if cmd == "" {
			t.Fatal("empty command")
		}
	})
}

func TestInstallScriptHook(t *testing.T) {
	t.Run("places scripts and builds command", func(t *testing.T) {
		repo := t.TempDir()
		cfg := map[string]any{
			"id":      "gw-hook",
			"event":   "SessionStart",
			"matcher": "",
			"timeout": float64(9000),
			"scriptAssets": map[string]any{
				"sourceDir":     "gw-hook",
				"installSubdir": "asi-gateway",
				"files":         []any{"refresh.ps1", "refresh.sh"},
				"command": map[string]any{
					"windows": "powershell.exe -File \"{script_dir}/refresh.ps1\"",
					"unix":    "bash \"{script_dir}/refresh.sh\"",
				},
			},
		}
		writeHook(t, repo, "gw-hook", cfg)
		// Create source scripts.
		srcDir := filepath.Join(repo, "catalog", "hooks", "gw-hook")
		_ = os.MkdirAll(srcDir, 0o755)
		_ = os.WriteFile(filepath.Join(srcDir, "refresh.ps1"), []byte("# ps\n"), 0o644)
		_ = os.WriteFile(filepath.Join(srcDir, "refresh.sh"), []byte("# bash\n"), 0o644)

		assets, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"gw-hook"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(assets) != 1 {
			t.Fatalf("got %d assets, want 1", len(assets))
		}
		if len(assets[0].Scripts) != 2 {
			t.Fatalf("got %d scripts, want 2", len(assets[0].Scripts))
		}

		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		data := readJSON(t, settingsPath)
		entry := data["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)
		if entry["matcher"] != "" {
			t.Errorf("matcher = %v, want empty", entry["matcher"])
		}
	})

	t.Run("dry run copies nothing", func(t *testing.T) {
		repo := t.TempDir()
		cfg := map[string]any{
			"id":      "gw-hook",
			"event":   "SessionStart",
			"matcher": "",
			"scriptAssets": map[string]any{
				"sourceDir":     "gw-hook",
				"installSubdir": "asi-gateway",
				"files":         []any{"refresh.sh"},
				"command": map[string]any{
					"unix": "bash \"{script_dir}/refresh.sh\"",
				},
			},
		}
		writeHook(t, repo, "gw-hook", cfg)
		srcDir := filepath.Join(repo, "catalog", "hooks", "gw-hook")
		_ = os.MkdirAll(srcDir, 0o755)
		_ = os.WriteFile(filepath.Join(srcDir, "refresh.sh"), []byte("# bash\n"), 0o644)

		assets, err := InstallHooks(filepath.Join(repo, "catalog"), repo, "local", []string{"gw-hook"}, true)
		if err != nil {
			t.Fatal(err)
		}
		settingsPath := filepath.Join(repo, ".claude", "settings.json")
		if _, err := os.Stat(settingsPath); err == nil {
			t.Fatal("dry-run created settings.json")
		}
		// Scripts still reported.
		if len(assets) != 1 || len(assets[0].Scripts) != 1 {
			t.Fatalf("expected 1 asset with 1 script in dry-run")
		}
	})
}

// --- helpers ---

func writeHook(t *testing.T, repo, id string, cfg map[string]any) {
	hooksDir := filepath.Join(repo, "catalog", "hooks")
	_ = os.MkdirAll(hooksDir, 0o755)
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(hooksDir, id+".json"), data, 0o644)
}

func readJSON(t *testing.T, path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func writeJSON(t *testing.T, path string, data map[string]any) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path, encoded, 0o644)
}

func getPreToolUse(t *testing.T, data map[string]any) []any {
	hooks := data["hooks"].(map[string]any)
	return hooks["PreToolUse"].([]any)
}

func computeHash(hooks []any) string {
	canonical, err := json.Marshal(hooks)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(canonical)
	return "sha256:" + fmt.Sprintf("%x", digest)
}
