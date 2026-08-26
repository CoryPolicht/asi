package projectaudit

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/skillrun"
	"github.com/corypolicht/asi/internal/skillrun/product-owner/sections"
)

func init() {
	skillrun.Register("project-audit", "apply", HandleApply)
}

// autoFixableCodes is the allowlist apply dispatches on. A deviation carrying
// AutoFixable true in a plan file is still refused unless its code appears here, so a
// hand-edited plan cannot widen what apply is willing to do.
var autoFixableCodes = map[string]bool{
	CodeFMBadStatusProject:      true,
	CodeFMBadTypeEpic:           true,
	CodeFMMissingField:          true,
	CodeStructTrackerMissing:    true,
	CodeStructEpicReadmeMissing: true,
	CodeRepoUnmapped:            true,
}

// humanOnlyStatuses may never be set by an agent. obsidian-sync/AGENTS.md marks both
// transitions HUMAN ONLY; this is enforced here rather than trusted to the caller.
var humanOnlyStatuses = map[string]bool{"done": true, "superseded": true}

// ApplyPlan is the confirmed subset of scan findings. The skill writes it after the user
// approves; apply never derives its own work list.
type ApplyPlan struct {
	Project    string      `json:"project"`
	Deviations []Deviation `json:"deviations"`
}

// ApplyArgs are the parsed inputs to the apply action.
type ApplyArgs struct {
	VaultRoot string
	PlanFile  string
	DryRun    bool
}

// ApplyOutcome records what happened to one deviation.
type ApplyOutcome struct {
	Code   string `json:"code"`
	File   string `json:"file"`
	Status string `json:"status"` // applied | skipped | refused | failed
	Detail string `json:"detail"`
}

// ApplyResult is the JSON summary apply emits.
type ApplyResult struct {
	Project  string         `json:"project"`
	DryRun   bool           `json:"dryRun"`
	Outcomes []ApplyOutcome `json:"outcomes"`
	Counts   map[string]int `json:"counts"`
}

// HandleApply is the skillrun entry point for `asi run project-audit:apply`.
func HandleApply(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := ParseApplyArgs(args)
	if err != nil {
		return err
	}

	plan, err := LoadPlan(parsed.PlanFile)
	if err != nil {
		return err
	}

	result, err := Apply(parsed, plan)
	if err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("serialize apply result: %w", err)
	}
	_, _ = fmt.Fprintln(stdout, string(encoded))
	return nil
}

// LoadPlan reads and validates the confirmed plan file.
func LoadPlan(path string) (*ApplyPlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read plan file: %w", err)
	}
	var plan ApplyPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("parse plan file: %w", err)
	}
	if strings.TrimSpace(plan.Project) == "" {
		return nil, fmt.Errorf(`plan file must name a project: {"project":"<Name>","deviations":[...]}`)
	}
	if strings.ContainsAny(plan.Project, `/\`) {
		return nil, fmt.Errorf("plan project must be a name, not a path: %q", plan.Project)
	}
	return &plan, nil
}

// Apply executes the approved deviations, refusing anything outside the safety envelope.
func Apply(a *ApplyArgs, plan *ApplyPlan) (*ApplyResult, error) {
	result := &ApplyResult{
		Project:  plan.Project,
		DryRun:   a.DryRun,
		Outcomes: []ApplyOutcome{},
		Counts:   map[string]int{},
	}

	for _, dev := range plan.Deviations {
		outcome := ApplyOutcome{Code: dev.Code, File: dev.File}

		if !autoFixableCodes[dev.Code] {
			outcome.Status = "refused"
			outcome.Detail = "code is not auto-fixable; resolve it by hand or with the delegated skill"
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		if !dev.AutoFixable {
			outcome.Status = "refused"
			outcome.Detail = "scan marked this finding not auto-fixable"
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}
		if dev.Field == "status" && humanOnlyStatuses[strings.ToLower(dev.Value)] {
			outcome.Status = "refused"
			outcome.Detail = fmt.Sprintf("status %q is HUMAN ONLY per AGENTS.md", dev.Value)
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}

		target, err := resolveWritePath(a.VaultRoot, plan.Project, dev)
		if err != nil {
			outcome.Status = "refused"
			outcome.Detail = err.Error()
			result.Outcomes = append(result.Outcomes, outcome)
			continue
		}

		detail, err := applyOne(a, plan.Project, dev, target)
		switch {
		case err != nil:
			outcome.Status = "failed"
			outcome.Detail = err.Error()
		case detail == "":
			outcome.Status = "skipped"
			outcome.Detail = "already conformant"
		default:
			outcome.Status = "applied"
			outcome.Detail = detail
		}
		result.Outcomes = append(result.Outcomes, outcome)
	}

	for _, o := range result.Outcomes {
		result.Counts[o.Status]++
	}
	return result, nil
}

// resolveWritePath converts a deviation's vault-relative File into an absolute path and
// enforces the write envelope: everything must live under Projects/<Name>/, except the
// single portfolio file that owns repo mappings.
func resolveWritePath(vaultRoot, project string, dev Deviation) (string, error) {
	rel := filepath.ToSlash(strings.TrimSpace(dev.File))
	if rel == "" {
		return "", fmt.Errorf("deviation has no file")
	}
	if strings.Contains(rel, "..") {
		return "", fmt.Errorf("path escapes the vault: %q", rel)
	}

	if dev.Code == CodeRepoUnmapped {
		if rel != RepoMapRelPath {
			return "", fmt.Errorf("repo mapping must target %s, got %q", RepoMapRelPath, rel)
		}
		return filepath.Join(vaultRoot, filepath.FromSlash(RepoMapRelPath)), nil
	}

	prefix := "Projects/" + project + "/"
	if rel != "Projects/"+project && !strings.HasPrefix(rel, prefix) {
		return "", fmt.Errorf("path %q is outside Projects/%s/", rel, project)
	}
	return filepath.Join(vaultRoot, filepath.FromSlash(rel)), nil
}

// applyOne dispatches a single approved deviation. It returns a human-readable detail on
// change, an empty string when the file was already conformant, or an error.
func applyOne(a *ApplyArgs, project string, dev Deviation, target string) (string, error) {
	switch dev.Code {
	case CodeFMBadStatusProject, CodeFMBadTypeEpic, CodeFMMissingField:
		if dev.Field == "" || dev.Value == "" {
			return "", fmt.Errorf("finding lacks the field/value needed to apply it")
		}
		return setFrontmatterField(a, target, dev.Field, dev.Value)
	case CodeStructTrackerMissing:
		return createStub(a, filepath.Join(target, "README.md"), trackerStub(project))
	case CodeStructEpicReadmeMissing:
		return createStub(a, filepath.Join(target, "README.md"), epicStub(project, filepath.Base(target)))
	case CodeRepoUnmapped:
		return appendRepoMapping(a, target, dev.Field, dev.Value)
	default:
		return "", fmt.Errorf("no applier for code %s", dev.Code)
	}
}

// setFrontmatterField rewrites one key in a note's frontmatter, leaving the body and
// every other key untouched. It refuses to touch a file whose frontmatter is absent, and
// never writes inside po: marker blocks because frontmatter always precedes them.
func setFrontmatterField(a *ApplyArgs, path, field, value string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")

	if !strings.HasPrefix(strings.TrimLeft(text, "ï»¿"), "---") {
		return "", fmt.Errorf("%s has no frontmatter block", filepath.Base(path))
	}
	lines := strings.Split(text, "\n")

	closeIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 {
		return "", fmt.Errorf("%s has an unterminated frontmatter block", filepath.Base(path))
	}

	newLine := field + ": " + value
	replaced := false
	for i := 1; i < closeIdx; i++ {
		colon := strings.Index(lines[i], ":")
		if colon < 0 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(lines[i][:colon]), field) {
			continue
		}
		if strings.TrimSpace(lines[i]) == newLine {
			return "", nil // already conformant
		}
		lines[i] = newLine
		replaced = true
		break
	}
	if !replaced {
		// Insert just before the closing delimiter to preserve key order.
		lines = append(lines[:closeIdx], append([]string{newLine}, lines[closeIdx:]...)...)
	}

	updated := strings.Join(lines, "\n")
	action := "set"
	if !replaced {
		action = "added"
	}
	detail := fmt.Sprintf("%s %s: %s", action, field, value)

	if a.DryRun {
		return detail + " (dry-run, not written)", nil
	}
	if !sections.WritePreservingEOL(path, updated) {
		return "", fmt.Errorf("write %s failed", filepath.Base(path))
	}
	return detail, nil
}

// createStub writes a new note, refusing to overwrite an existing one.
func createStub(a *ApplyArgs, path, content string) (string, error) {
	if _, err := os.Stat(path); err == nil {
		return "", nil // already present
	}
	if a.DryRun {
		return fmt.Sprintf("would create %s", filepath.Base(path)) + " (dry-run, not written)", nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create parent dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return "created " + filepath.Base(path), nil
}

// appendRepoMapping adds a project -> repo-folder line to repo-map.yml, keeping the file
// sorted. It refuses to change an existing mapping, since that is a correction a human
// should make deliberately.
func appendRepoMapping(a *ApplyArgs, path, project, folder string) (string, error) {
	if project == "" || folder == "" {
		return "", fmt.Errorf("repo mapping needs both a project and a repo folder")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read repo-map.yml: %w", err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")

	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if colon := strings.Index(trimmed, ":"); colon >= 0 {
			if strings.EqualFold(strings.TrimSpace(trimmed[:colon]), project) {
				return "", nil // already mapped
			}
		}
	}

	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	entry := project + ": " + folder

	insertAt := len(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed > entry {
			insertAt = i
			break
		}
	}
	lines = append(lines[:insertAt], append([]string{entry}, lines[insertAt:]...)...)
	updated := strings.Join(lines, "\n") + "\n"

	detail := "mapped " + entry
	if a.DryRun {
		return detail + " (dry-run, not written)", nil
	}
	if !sections.WritePreservingEOL(path, updated) {
		return "", fmt.Errorf("write repo-map.yml failed")
	}
	return detail, nil
}

func trackerStub(project string) string {
	return fmt.Sprintf(`---
type: tracker
project: %s
category: Work
status: backlog
tags:
  - tracker
---

# %s — Execution Tracking

Scaffolded by project-audit. Replace this with the project's real tracker content.
`, project, project)
}

func epicStub(project, epic string) string {
	return fmt.Sprintf(`---
type: epic
project: %s
epic: %s
status: backlog
tags:
  - epic
---

# %s

Scaffolded by project-audit. Describe the epic's scope and list its implementation plans.
`, project, epic, epic)
}

// ParseApplyArgs parses the apply flags.
func ParseApplyArgs(args []string) (*ApplyArgs, error) {
	out := &ApplyArgs{}

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--vault-root", "--plan-file":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s requires a value", args[i])
			}
			if args[i] == "--vault-root" {
				out.VaultRoot = args[i+1]
			} else {
				out.PlanFile = args[i+1]
			}
			i++
		case "--dry-run":
			out.DryRun = true
		case "--force":
			return nil, fmt.Errorf("unsafe flag --force rejected — project-audit:apply only " +
				"executes findings the scan marked auto-fixable")
		default:
			return nil, fmt.Errorf("unknown argument: %s", args[i])
		}
	}

	if out.VaultRoot == "" {
		return nil, fmt.Errorf("--vault-root is required")
	}
	if out.PlanFile == "" {
		return nil, fmt.Errorf("--plan-file is required")
	}
	if st, err := os.Stat(filepath.Join(out.VaultRoot, "Projects")); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("vault root %q has no Projects/ directory", out.VaultRoot)
	}
	return out, nil
}
