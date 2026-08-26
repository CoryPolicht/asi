// Package profile handles the "profile:<name>" install scope.
//
// A profile scope targets ~/.claude-profiles/<name>/.claude/{agents,skills}
// and installs only the entries listed in the keep-list stored at
// $ASI_HOME/profile-keep-list.json.
package profile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// KeepList defines which agents and skills are installed for a profile scope.
type KeepList struct {
	Agents []string `json:"agents"`
	Skills []string `json:"skills"`
}

// ProfileEntry is a single agent or skill to install.
type ProfileEntry struct {
	ID  string `json:"id"`
	Type string `json:"type"` // "agent" or "skill"
}

var validProfileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// ValidateScope reports whether the scope string is a valid "profile:<name>"
// scope.  Valid names are non-empty, contain only ASCII alphanumerics,
// underscores, dots and hyphens, and must not contain separators (/ or \).
func ValidateScope(scope string) bool {
	if !strings.HasPrefix(scope, "profile:") {
		return false
	}
	name := strings.TrimPrefix(scope, "profile:")
	if name == "" {
		return false
	}
	if !validProfileName.MatchString(name) {
		return false
	}
	return true
}

// ResolveProfilePath parses a "profile:<name>" scope and returns the name
// and the base profile directory (~/.claude-profiles/<name>).
// It panics on an invalid scope — callers must ValidateScope first.
func ResolveProfilePath(scope string) (name string, path string) {
	if !ValidateScope(scope) {
		panic("profile: ResolveProfilePath called with invalid scope " + scope)
	}
	name = strings.TrimPrefix(scope, "profile:")
	return name, filepath.Join(profileHome(), ".claude-profiles", name)
}

// profileHome mirrors the HOME -> USERPROFILE fallback in
// internal/install/agnostic.AgnosticPaths. HOME is normally unset on Windows,
// where asi.exe actually runs, so relying on it alone resolved the profile to
// "\.claude-profiles\<name>" at the drive root.
func profileHome() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return os.Getenv("USERPROFILE")
}

// ProfileOverlayDest returns the agents and skills install paths for a
// profile scope. Returns empty strings for non-profile scopes.
func ProfileOverlayDest(scope string) (agents, skills string) {
	if !ValidateScope(scope) {
		return "", ""
	}
	name := strings.TrimPrefix(scope, "profile:")
	base := filepath.Join(profileHome(), ".claude-profiles", name)
	// NOT base/.claude/agents. A profile directory IS the config dir — the
	// launcher sets CLAUDE_CONFIG_DIR=~/.claude-profiles/<name>, so Claude Code
	// reads <configDir>/agents and <configDir>/skills. The existing qwen-slim
	// profile on disk has exactly that layout and no .claude subdirectory, so
	// nesting one here installed into a path nothing ever reads.
	return filepath.Join(base, "agents"), filepath.Join(base, "skills")
}

// LoadKeepList reads the keep-list from $ASI_HOME/profile-keep-list.json.
// Returns an empty list when the file does not exist.
func LoadKeepList() []ProfileEntry {
	asiHome := os.Getenv("ASI_HOME")
	if asiHome == "" {
		return nil
	}

	keepPath := filepath.Join(asiHome, "profile-keep-list.json")
	data, err := os.ReadFile(keepPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return nil
	}

	var kl KeepList
	if err := json.Unmarshal(data, &kl); err != nil {
		return nil
	}

	out := make([]ProfileEntry, 0, len(kl.Agents)+len(kl.Skills))
	for _, id := range kl.Agents {
		out = append(out, ProfileEntry{ID: id, Type: "agent"})
	}
	for _, id := range kl.Skills {
		out = append(out, ProfileEntry{ID: id, Type: "skill"})
	}
	return out
}

// FilterByKeepList reports whether id is listed in the keep-list for its type.
func FilterByKeepList(id, typ string, kl KeepList) bool {
	switch typ {
	case "agent":
		for _, a := range kl.Agents {
			if a == id {
				return true
			}
		}
	case "skill":
		for _, s := range kl.Skills {
			if s == id {
				return true
			}
		}
	}
	return false
}
