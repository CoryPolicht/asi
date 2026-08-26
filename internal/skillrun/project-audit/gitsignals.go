package projectaudit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// gitTimeout bounds every git invocation so a wedged repo cannot hang a scan.
const gitTimeout = 30 * time.Second

// Record/field separators for the git log format. ASCII RS/US never appear in commit
// subjects in practice and, unlike newlines, need no escaping.
const (
	recSep = "\x1e"
	fldSep = "\x1f"
)

// Commit is one commit in the activity window.
type Commit struct {
	SHA     string   `json:"sha"`
	Date    string   `json:"date"`
	Subject string   `json:"subject"`
	Files   []string `json:"files"`
}

// GitSignals is the deterministic repo-side evidence the scan collects. The agent judges
// what it means; this struct makes no claims about drift.
type GitSignals struct {
	Available       bool     `json:"available"`
	Reason          string   `json:"reason,omitempty"`
	Branch          string   `json:"branch"`
	Head            string   `json:"head"`
	LastCommitDate  string   `json:"lastCommitDate"`
	Since           string   `json:"since"`
	CommitsInWindow []Commit `json:"commitsInWindow"`
	Branches        []string `json:"branches"`
}

// sinceRe matches the shorthand window spec (30d, 2w) that the CLI accepts.
var sinceRe = regexp.MustCompile(`^(\d+)([dw])$`)

// NormalizeSince converts the CLI shorthand into a git approxidate string. Anything that
// is not shorthand passes through, so callers can hand git a literal date.
func NormalizeSince(since string) string {
	m := sinceRe.FindStringSubmatch(strings.TrimSpace(since))
	if m == nil {
		return since
	}
	unit := "days"
	if m[2] == "w" {
		unit = "weeks"
	}
	return fmt.Sprintf("%s %s ago", m[1], unit)
}

// runGit executes a git subcommand in repoPath with a bounded timeout.
func runGit(repoPath string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()

	full := append([]string{"-C", repoPath}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	// Keep the child from inheriting a pager or prompting for credentials.
	cmd.Env = append(os.Environ(), "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// CollectGitSignals gathers branch, HEAD, and windowed commit data for a repo.
//
// A missing or non-git path is not an error: it yields Available false with a Reason, so
// the scan still emits a complete document for projects whose repo is absent.
func CollectGitSignals(repoPath, since string) *GitSignals {
	sig := &GitSignals{
		Since:           NormalizeSince(since),
		CommitsInWindow: []Commit{},
		Branches:        []string{},
	}
	if repoPath == "" {
		sig.Reason = "project is not mapped to a repo"
		return sig
	}
	if st, err := os.Stat(repoPath); err != nil || !st.IsDir() {
		sig.Reason = "mapped repo folder does not exist"
		return sig
	}
	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
		sig.Reason = "mapped folder is not a git checkout"
		return sig
	}

	if out, err := runGit(repoPath, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		sig.Branch = strings.TrimSpace(out)
	}
	if out, err := runGit(repoPath, "rev-parse", "HEAD"); err == nil {
		sig.Head = strings.TrimSpace(out)
	}
	if out, err := runGit(repoPath, "log", "-1", "--format=%cI"); err == nil {
		sig.LastCommitDate = strings.TrimSpace(out)
	}
	if sig.Head == "" {
		// An initialised repo with no commits: everything below would fail noisily.
		sig.Available = true
		sig.Reason = "repo has no commits"
		return sig
	}

	sig.CommitsInWindow = collectCommits(repoPath, sig.Since)
	sig.Branches = collectBranches(repoPath)
	sig.Available = true
	return sig
}

// collectCommits reads the commit log for the window, including per-commit file lists.
func collectCommits(repoPath, since string) []Commit {
	format := "--format=" + recSep + "%H" + fldSep + "%ct" + fldSep + "%s"
	out, err := runGit(repoPath, "log", "--since="+since, "--name-only", "--no-merges", format)
	if err != nil {
		return []Commit{}
	}

	commits := []Commit{}
	for _, rec := range strings.Split(out, recSep) {
		rec = strings.Trim(rec, "\n")
		if rec == "" {
			continue
		}
		lines := strings.Split(rec, "\n")
		fields := strings.Split(lines[0], fldSep)
		if len(fields) < 3 {
			continue
		}
		c := Commit{SHA: fields[0], Subject: fields[2], Files: []string{}}
		if ts, convErr := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64); convErr == nil {
			c.Date = time.Unix(ts, 0).UTC().Format(time.RFC3339)
		}
		for _, f := range lines[1:] {
			if f = strings.TrimSpace(f); f != "" {
				c.Files = append(c.Files, f)
			}
		}
		commits = append(commits, c)
	}
	return commits
}

// collectBranches lists local branch names.
func collectBranches(repoPath string) []string {
	out, err := runGit(repoPath, "branch", "--format=%(refname:short)")
	if err != nil {
		return []string{}
	}
	var branches []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			branches = append(branches, l)
		}
	}
	sort.Strings(branches)
	if branches == nil {
		return []string{}
	}
	return branches
}

// vaultTopLevelDirs are vault-root folders. A backticked path starting with one of these
// is a reference to a vault note, not a repo deliverable, and checking it against the
// repo would manufacture a finding.
var vaultTopLevelDirs = map[string]bool{
	"Projects": true, "Tasks": true, "Documentation": true, "Templates": true,
	"Archive": true, "Technical Notes": true, "Ideas": true, "DnD": true,
}

// isVaultReference reports whether a extracted path points into the vault rather than the
// repo — either by its leading folder or by actually resolving inside the vault.
func isVaultReference(vaultRoot, p string) bool {
	if head, _, ok := strings.Cut(p, "/"); ok && vaultTopLevelDirs[head] {
		return true
	}
	if vaultRoot == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(vaultRoot, filepath.FromSlash(p)))
	return err == nil
}

// DeliverableScope carries the roots needed to tell a repo deliverable apart from a vault
// note, a sibling repo's file, or a path written relative to a subdirectory.
type DeliverableScope struct {
	RepoPath  string
	VaultRoot string
	ReposRoot string

	// tracked is the repo's git-tracked file list, used for suffix matching.
	tracked []string
	// siblings are the other repo folder names under ReposRoot.
	siblings map[string]bool
}

// skipWalkDirs are directories excluded from the fallback file walk.
var skipWalkDirs = map[string]bool{
	".git": true, "node_modules": true, "bin": true, "obj": true,
	"dist": true, "vendor": true, ".venv": true,
}

// prepare loads the repo file list and sibling repo names once per scan.
func (s *DeliverableScope) prepare() {
	if out, err := runGit(s.RepoPath, "ls-files"); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				s.tracked = append(s.tracked, filepath.ToSlash(l))
			}
		}
	}
	if len(s.tracked) == 0 {
		// Not a git checkout, or an empty index: walk the tree so suffix matching still
		// works rather than silently reporting every path as missing.
		_ = filepath.WalkDir(s.RepoPath, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if skipWalkDirs[d.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if rel, relErr := filepath.Rel(s.RepoPath, path); relErr == nil {
				s.tracked = append(s.tracked, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	s.siblings = map[string]bool{}
	if s.ReposRoot == "" {
		return
	}
	entries, err := os.ReadDir(s.ReposRoot)
	if err != nil {
		return
	}
	self := filepath.Base(s.RepoPath)
	for _, e := range entries {
		if e.IsDir() && !strings.EqualFold(e.Name(), self) {
			s.siblings[e.Name()] = true
		}
	}
}

// workspaceRoots are folder names that anchor a path to the machine or the workspace
// umbrella rather than to any repo, so they can never be resolved repo-relatively.
var workspaceRoots = map[string]bool{
	"Developer": true, "AppData": true, "Users": true, "home": true,
}

// present reports whether a named path resolves in this repo, either at the stated
// location or as the tail of a tracked path — notes routinely write a path relative to a
// source subdirectory (Http/ProxyHttp.cs) rather than the repo root, or prefix it with
// the repo's own folder name (llm-proxy/Configuration/ProxyConfig.cs).
func (s *DeliverableScope) present(p string) bool {
	candidates := []string{p}
	if head, tail, ok := strings.Cut(p, "/"); ok && strings.EqualFold(head, filepath.Base(s.RepoPath)) {
		candidates = append(candidates, tail)
	}

	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(s.RepoPath, filepath.FromSlash(c))); err == nil {
			return true
		}
		suffix := "/" + c
		for _, t := range s.tracked {
			if t == c || strings.HasSuffix(t, suffix) {
				return true
			}
		}
	}
	return false
}

// outOfScope reports whether a path belongs to a different repo or is anchored outside
// the repos root entirely. Either way this repo cannot confirm or deny it.
func (s *DeliverableScope) outOfScope(p string) bool {
	head, _, ok := strings.Cut(p, "/")
	if !ok {
		return false
	}
	return s.siblings[head] || workspaceRoots[head]
}

// CheckDeliverables verifies that paths named by settled work items exist in the repo.
//
// Only items at done or review are checked: a backlog or in-progress item is expected to
// name paths that do not exist yet, so flagging those would be pure noise.
//
// Severity is MED rather than HIGH because a regex cannot tell a deliverable from a path
// the note mentions in passing — a rename IP legitimately names the old path it removed.
// The finding is a lead for the agent's cross-validation pass, not a verdict.
func CheckDeliverables(scope *DeliverableScope, items []WorkItem) []Deviation {
	var devs []Deviation
	if scope == nil || scope.RepoPath == "" {
		return devs
	}
	scope.prepare()

	for _, item := range items {
		if item.Status != "done" && item.Status != "review" {
			continue
		}
		var missing []string
		for _, d := range item.Deliverables {
			if isVaultReference(scope.VaultRoot, d) || scope.outOfScope(d) {
				continue
			}
			if !scope.present(d) {
				missing = append(missing, d)
			}
		}
		if len(missing) == 0 {
			continue
		}
		sort.Strings(missing)
		devs = append(devs, Deviation{
			Code: CodeRepoDeliverableMissing, Severity: SeverityMed,
			File: item.File,
			Message: fmt.Sprintf("%s is %s but names %d repo path(s) that do not exist: %s",
				item.ID, item.Status, len(missing), strings.Join(missing, ", ")),
			ProposedFix: "confirm the work shipped. A path the note only mentions — one it " +
				"renamed away or deliberately deleted — is expected to be absent; correct the " +
				"note's status or its paths. Repo code is never edited by this skill",
		})
	}
	return devs
}

// CheckActivity cross-references the commit window against work-item statuses.
//
// Two directions: an in-progress item with no matching commits (stale tracker), and a
// commit naming an item id whose status does not reflect that work (untracked progress).
func CheckActivity(items []WorkItem, sig *GitSignals) []Deviation {
	var devs []Deviation
	if sig == nil || !sig.Available {
		return devs
	}

	touched := map[string]bool{}
	for _, c := range sig.CommitsInWindow {
		for _, f := range c.Files {
			touched[f] = true
		}
	}

	for _, item := range items {
		if item.Status != "in-progress" || len(item.Deliverables) == 0 {
			continue
		}
		active := false
		for _, d := range item.Deliverables {
			if touched[d] {
				active = true
				break
			}
		}
		if !active {
			devs = append(devs, Deviation{
				Code: CodeRepoActivityStale, Severity: SeverityLow,
				File: item.File,
				Message: fmt.Sprintf("%s is in-progress but no commit since %s touched any "+
					"path it names", item.ID, sig.Since),
				ProposedFix: "confirm the work is still active, or move it back to backlog/blocked",
			})
		}
	}

	// Untracked work: a commit subject or branch names an item that is not yet started.
	for _, item := range items {
		if item.Status != "backlog" && item.Status != "blocked" {
			continue
		}
		if item.ID == "" || len(item.ID) < 4 {
			continue
		}
		var evidence []string
		for _, c := range sig.CommitsInWindow {
			if strings.Contains(strings.ToLower(c.Subject), strings.ToLower(item.ID)) {
				evidence = append(evidence, c.SHA[:min(8, len(c.SHA))])
			}
		}
		for _, b := range sig.Branches {
			if strings.Contains(strings.ToLower(b), strings.ToLower(item.ID)) {
				evidence = append(evidence, "branch "+b)
			}
		}
		if len(evidence) == 0 {
			continue
		}
		devs = append(devs, Deviation{
			Code: CodeRepoUntrackedWork, Severity: SeverityMed,
			File: item.File,
			Message: fmt.Sprintf("%s is %s but the repo shows work naming it: %s",
				item.ID, item.Status, strings.Join(evidence, ", ")),
			ProposedFix: "advance the note's status to match reality " +
				"(done and superseded remain human-only)",
		})
	}
	return devs
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
