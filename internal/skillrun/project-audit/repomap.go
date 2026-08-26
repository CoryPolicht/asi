// Package projectaudit implements the deterministic half of the project-audit skill:
// a read-only scan that resolves one vault project, diffs it against the structural
// rules in Vault-Conventions-Contract v2, cross-references the repo it maps to, and
// emits a JSON finding-set; plus an apply action that executes only the subset of
// findings a human has confirmed.
//
// The engine never edits repo code. Repo-side findings are reported, never fixed.
package projectaudit

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RepoMapRelPath is the vault-relative location of the canonical project -> repo-folder
// mapping. It is the only file outside Projects/<Name>/ that apply may write.
const RepoMapRelPath = "Projects/_Portfolio/repo-map.yml"

// RepoInfo is the resolved repository for a vault project.
type RepoInfo struct {
	// Mapped is the repo folder name from repo-map.yml, empty when unmapped.
	Mapped string `json:"mapped"`
	// Path is the absolute path the folder resolves to under reposRoot, empty when unmapped.
	Path string `json:"path"`
	// Exists reports whether Path is a directory containing a .git entry.
	Exists bool `json:"exists"`
	// IsGitRepo distinguishes "folder present but not a checkout" from a real repo.
	IsGitRepo bool `json:"isGitRepo"`
	// Source names where the mapping came from, for report provenance.
	Source string `json:"source"`
}

// LoadRepoMap parses Projects/_Portfolio/repo-map.yml into a project -> repo-folder map.
//
// The file is a flat one-level YAML mapping maintained mechanically, so a line-based
// parse is sufficient and keeps this package free of a YAML dependency (matching the
// approach in state.ParseFrontmatter). Comments and blank lines are skipped; a missing
// file is not an error and yields an empty map, because an unmapped project is a
// reportable finding rather than a failure.
func LoadRepoMap(vaultRoot string) (map[string]string, error) {
	path := filepath.Join(vaultRoot, filepath.FromSlash(RepoMapRelPath))
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}

	out := make(map[string]string)
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		// Nested keys would arrive indented; this file is documented flat, so an indented
		// line means the shape changed and we skip rather than mis-associate a value.
		if raw != "" && (raw[0] == ' ' || raw[0] == '\t') {
			continue
		}
		colon := strings.Index(line, ":")
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		value := strings.TrimSpace(line[colon+1:])
		if idx := strings.Index(value, " #"); idx >= 0 {
			value = strings.TrimSpace(value[:idx])
		}
		value = strings.Trim(value, `"'`)
		if key == "" || value == "" {
			continue
		}
		out[key] = value
	}
	return out, nil
}

// ResolveRepo maps a vault project name to its checkout under reposRoot.
//
// A project absent from repo-map.yml returns an entry with Mapped empty; callers turn
// that into a REPO-UNMAPPED finding. A mapped-but-absent folder returns Exists false,
// which becomes REPO-MISSING.
func ResolveRepo(vaultRoot, reposRoot, project string) (*RepoInfo, error) {
	mapping, err := LoadRepoMap(vaultRoot)
	if err != nil {
		return nil, err
	}

	info := &RepoInfo{Source: RepoMapRelPath}
	folder, ok := mapping[project]
	if !ok {
		return info, nil
	}

	info.Mapped = folder
	info.Path = filepath.Join(reposRoot, folder)
	if st, statErr := os.Stat(info.Path); statErr == nil && st.IsDir() {
		info.Exists = true
		if _, gitErr := os.Stat(filepath.Join(info.Path, ".git")); gitErr == nil {
			info.IsGitRepo = true
		}
	}
	return info, nil
}

// SuggestRepoFolder proposes a repo-folder name for an unmapped project by looking for a
// case-insensitive directory match under reposRoot. It returns an empty string when no
// unambiguous candidate exists, so apply never invents a mapping.
func SuggestRepoFolder(reposRoot, project string) string {
	entries, err := os.ReadDir(reposRoot)
	if err != nil {
		return ""
	}
	var matches []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.EqualFold(e.Name(), project) {
			matches = append(matches, e.Name())
		}
	}
	if len(matches) != 1 {
		return ""
	}
	sort.Strings(matches)
	return matches[0]
}
