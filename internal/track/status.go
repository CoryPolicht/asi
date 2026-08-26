package track

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
)

// ---------------------------------------------------------------------------
// StatusReport — output of BuildStatusReport
// ---------------------------------------------------------------------------

// StatusReport is the top-level status structure.
type StatusReport struct {
	Scopes map[string]ScopeStatus
}

// ScopeStatus holds per-scope status entries.
type ScopeStatus struct {
	ManifestFound bool           `json:"manifest_found"`
	ManifestPath  string         `json:"manifest_path,omitempty"`
	Source        string         `json:"source,omitempty"`
	InstalledAt   string         `json:"installed_at,omitempty"`
	FileCount     int            `json:"file_count"`
	Targets       map[string]int `json:"targets"`
	MissingCount  int            `json:"missing_count"`
	Missing       []string       `json:"missing"`
	OrphanCount   int            `json:"orphan_count"`
	Orphan        []string       `json:"orphan"`
}

// ---------------------------------------------------------------------------
// BuildStatusReport
// ---------------------------------------------------------------------------

// BuildStatusReport builds manifest status for one or more scopes, including
// drift information (missing files and orphan files).
//
// Scope values: "local", "global", "both", or nil (== both).
func BuildStatusReport(repoRoot string, scope *string) StatusReport {
	report := StatusReport{Scopes: make(map[string]ScopeStatus)}
	var scopes []string
	switch {
	case scope == nil || *scope == "both":
		scopes = []string{"local", "global"}
	case *scope == "local" || *scope == "global":
		scopes = []string{*scope}
	default:
		msg.Warn("unsupported scope '" + *scope + "'")
	}

	for _, s := range scopes {
		report.Scopes[s] = buildScopeStatus(repoRoot, s)
	}
	return report
}

func buildScopeStatus(repoRoot, scope string) ScopeStatus {
	manifestPath := ManifestPath(repoRoot, scope)
	payload, err := LoadManifest(repoRoot, scope)
	if err != nil {
		return ScopeStatus{
			ManifestFound: false,
			ManifestPath:  manifestPath,
		}
	}
	if payload == nil {
		return ScopeStatus{
			ManifestFound: false,
			ManifestPath:  manifestPath,
		}
	}

	assets := payload.Assets
	targets := make(map[string]int)
	var missing []string
	trackedPaths := make(map[string]bool)

	for _, a := range assets {
		t := strings.TrimSpace(a.Target)
		if t != "" {
			targets[t] = targets[t] + 1
		}
		p := strings.TrimSpace(a.Path)
		if p != "" {
			trackedPaths[p] = true
		}
		if p != "" && !fileExists(p) {
			missing = append(missing, p)
		}
	}

	orphans := scanOrphanFiles(repoRoot, scope, trackedPaths)
	sort.Strings(orphans)

	return ScopeStatus{
		ManifestFound: true,
		ManifestPath:  manifestPath,
		Source:        payload.Source,
		InstalledAt:   payload.InstalledAt,
		FileCount:     len(assets),
		Targets:       targets,
		MissingCount:  len(missing),
		Missing:       missing,
		OrphanCount:   len(orphans),
		Orphan:        orphans,
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}

// ---------------------------------------------------------------------------
// Orphan scanning
// ---------------------------------------------------------------------------

// managedDirsForScope returns the managed install directories scanned for
// orphan files.
func managedDirsForScope(repoRoot, scope string) []string {
	var base string
	if scope == "local" {
		base = repoRoot
	} else {
		home, _ := os.UserHomeDir()
		base = home
	}

	var roots []string
	roots = append(roots,
		filepath.Join(base, ".agents"),
		filepath.Join(base, ".claude", "agents"),
		filepath.Join(base, ".claude", "skills"),
		filepath.Join(base, ".github", "agents"),
		filepath.Join(base, ".github", "skills"),
		filepath.Join(base, ".codex", "agents"),
	)
	if scope == "local" {
		roots = append(roots,
			filepath.Join(base, ".openai", "agents"),
			filepath.Join(base, ".openai", "skills"),
		)
	}
	roots = append(roots,
		filepath.Join(base, ".gemini", "agents"),
		filepath.Join(base, ".gemini", "skills"),
	)
	return roots
}

func scanOrphanFiles(repoRoot, scope string, trackedPaths map[string]bool) []string {
	trackedResolved := make(map[string]bool, len(trackedPaths))
	for raw := range trackedPaths {
		if raw != "" {
			trackedResolved[filepath.Clean(raw)] = true
		}
	}

	var orphans []string
	seen := make(map[string]bool)
	for _, managed := range managedDirsForScope(repoRoot, scope) {
		managedClean := filepath.Clean(managed)
		_ = filepath.WalkDir(managed, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				// A tracked directory covers everything beneath it, so skip the
				// whole subtree. CopySkillResources records one skill-resource
				// asset per top-level sidecar entry — for a directory sidecar
				// (scripts/, tests/, references/) that entry is the directory
				// itself, and the files inside it are never listed individually.
				if trackedResolved[filepath.Clean(path)] {
					return filepath.SkipDir
				}
				return nil
			}
			resolved := filepath.Clean(path)
			if trackedResolved[resolved] || seen[resolved] {
				return nil
			}
			if isUnderTrackedDir(resolved, managedClean, trackedResolved) {
				return nil
			}
			seen[resolved] = true
			orphans = append(orphans, path)
			return nil
		})
	}
	return orphans
}

// isUnderTrackedDir reports whether any ancestor of path (up to, but excluding,
// the managed root) is itself a tracked path. WalkDir's SkipDir already prunes
// tracked subtrees on the way down; this covers the same case for callers that
// reach a file without having walked its parents.
func isUnderTrackedDir(path, managedRoot string, trackedResolved map[string]bool) bool {
	for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
		if parent == managedRoot || parent == "" {
			return false
		}
		if trackedResolved[parent] {
			return true
		}
		next := filepath.Dir(parent)
		if next == parent {
			return false
		}
	}
}

// ---------------------------------------------------------------------------
// InstalledSchedules
// ---------------------------------------------------------------------------

// InstalledSchedules extracts schedule entries from a manifest payload.
func InstalledSchedules(m *Manifest) []Asset {
	if m == nil {
		return nil
	}
	var schedules []Asset
	for _, a := range m.Assets {
		if strings.TrimSpace(strings.ToLower(a.Type)) == "schedule" {
			schedules = append(schedules, a)
		}
	}
	return schedules
}

// ---------------------------------------------------------------------------
// PrintStatusReport
// ---------------------------------------------------------------------------

// PrintStatusReport prints a status report generated by BuildStatusReport.
func PrintStatusReport(report StatusReport) {
	scopes := report.Scopes
	scopeNames := make([]string, 0, len(scopes))
	for s := range scopes {
		scopeNames = append(scopeNames, s)
	}
	sort.Strings(scopeNames)

	for _, s := range scopeNames {
		entry := scopes[s]
		if !entry.ManifestFound {
			msg.Info("scope=" + s + " status=not-installed manifest=" + entry.ManifestPath)
			continue
		}

		targets := entry.Targets
		var targetParts []string
		for t := range targets {
			targetParts = append(targetParts, t)
		}
		sort.Strings(targetParts)
		var targetSummary []string
		for _, t := range targetParts {
			targetSummary = append(targetSummary, t+":"+strconv.Itoa(targets[t]))
		}
		if len(targetSummary) == 0 {
			targetSummary = append(targetSummary, "none")
		}

		parts := []string{
			"scope=" + s,
			"source=" + entry.Source,
			"files=" + strconv.Itoa(entry.FileCount),
			"targets=" + strings.Join(targetSummary, ","),
			"missing_files=" + strconv.Itoa(entry.MissingCount),
			"orphan_files=" + strconv.Itoa(entry.OrphanCount),
		}
		msg.Info(strings.Join(parts, " "))

		for _, mp := range entry.Missing {
			msg.Warn("missing " + mp)
		}
		for _, op := range entry.Orphan {
			msg.Warn("orphan " + op)
		}
		if len(entry.Orphan) > 0 {
			msg.Info(strconv.Itoa(len(entry.Orphan)) + " orphan file(s) not in manifest; run with --prune to remove them")
		}
	}
}
