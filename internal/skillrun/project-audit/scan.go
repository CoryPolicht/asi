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
	skillrun.Register("project-audit", "scan", HandleScan)
}

// DefaultSince is the git activity window when the caller does not specify one.
const DefaultSince = "30d"

// ScanArgs are the parsed inputs to the scan action.
type ScanArgs struct {
	VaultRoot string
	Project   string
	ReposRoot string
	Since     string
	Format    string
}

// ScanResult is the JSON document the scan emits. It is evidence plus classified
// findings — it deliberately contains no scores and no narrative, because those are the
// agent's job in the Evaluate and Cross-validate phases.
type ScanResult struct {
	Project    *ProjectShape `json:"project"`
	Repo       *RepoInfo     `json:"repo"`
	Git        *GitSignals   `json:"git"`
	Deviations []Deviation   `json:"deviations"`
	Counts     map[string]int `json:"counts"`
	Notes      []string      `json:"notes"`
}

// HandleScan is the skillrun entry point for `asi run project-audit:scan`. Always read-only.
func HandleScan(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := ParseScanArgs(args)
	if err != nil {
		return err
	}

	result, err := Scan(parsed)
	if err != nil {
		return err
	}

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("serialize scan: %w", err)
	}
	_, _ = fmt.Fprintln(stdout, string(encoded))
	return nil
}

// Scan resolves the project, cross-references its repo, and classifies every finding.
func Scan(a *ScanArgs) (*ScanResult, error) {
	shape, devs := AnalyzeProject(a.VaultRoot, a.Project)

	result := &ScanResult{
		Project:    shape,
		Deviations: []Deviation{},
		Counts:     map[string]int{},
		Notes:      []string{},
	}

	repo, err := ResolveRepo(a.VaultRoot, a.ReposRoot, a.Project)
	if err != nil {
		return nil, fmt.Errorf("resolve repo: %w", err)
	}
	result.Repo = repo

	switch {
	case repo.Mapped == "":
		dev := Deviation{
			Code: CodeRepoUnmapped, Severity: SeverityHigh,
			File:    RepoMapRelPath,
			Field:   a.Project,
			Message: fmt.Sprintf("%s has no entry in repo-map.yml, so no repo evidence can be gathered", a.Project),
		}
		if suggestion := SuggestRepoFolder(a.ReposRoot, a.Project); suggestion != "" {
			dev.AutoFixable = true
			dev.Value = suggestion
			dev.ProposedFix = fmt.Sprintf("add mapping %s: %s", a.Project, suggestion)
		} else {
			dev.ProposedFix = "add a mapping naming the repo folder under the repos root"
		}
		devs = append(devs, dev)
	case !repo.Exists:
		devs = append(devs, Deviation{
			Code: CodeRepoMissing, Severity: SeverityHigh,
			File: RepoMapRelPath,
			Message: fmt.Sprintf("repo-map.yml maps %s to %q, which does not exist under %s",
				a.Project, repo.Mapped, a.ReposRoot),
			ProposedFix: "correct the mapping, or note the repo as archived/renamed",
		})
	case !repo.IsGitRepo:
		result.Notes = append(result.Notes,
			fmt.Sprintf("%s exists but is not a git checkout; git-based checks were skipped", repo.Path))
	}

	result.Git = CollectGitSignals(repoPathFor(repo), a.Since)
	if repo.IsGitRepo {
		devs = append(devs, CheckDeliverables(&DeliverableScope{
			RepoPath: repo.Path, VaultRoot: a.VaultRoot, ReposRoot: a.ReposRoot,
		}, shape.WorkItems)...)
		devs = append(devs, CheckActivity(shape.WorkItems, result.Git)...)
	}

	devs = append(devs, checkGeneratedSections(a.VaultRoot, shape, result)...)

	SortDeviations(devs)
	result.Deviations = devs

	result.Counts["deviations"] = len(devs)
	result.Counts["workItems"] = len(shape.WorkItems)
	result.Counts["epics"] = len(shape.Epics)
	result.Counts["autoFixable"] = 0
	for _, d := range devs {
		result.Counts["severity"+d.Severity]++
		if d.AutoFixable {
			result.Counts["autoFixable"]++
		}
	}
	return result, nil
}

// repoPathFor returns the checkout path only when it is a real repo, so git collection
// reports a precise reason rather than shelling out to a non-repo directory.
func repoPathFor(repo *RepoInfo) string {
	if repo != nil && repo.IsGitRepo {
		return repo.Path
	}
	return ""
}

// checkGeneratedSections reports drift in po:-marker blocks.
//
// The generated-section engine is umbrella-scoped, so drift can only be computed for a
// project that belongs to an umbrella. For projects outside one the marker blocks are
// still detected and a note explains why they were not evaluated — silently reporting
// "no drift" for an unevaluated project would be a false clean bill of health.
func checkGeneratedSections(vaultRoot string, shape *ProjectShape, result *ScanResult) []Deviation {
	var devs []Deviation

	hasMarkers := false
	for _, item := range shape.WorkItems {
		if strings.Contains(readFile(filepath.Join(vaultRoot, filepath.FromSlash(item.File))), "po:begin") {
			hasMarkers = true
			break
		}
	}
	if !hasMarkers && shape.MainFile != "" {
		hasMarkers = strings.Contains(
			readFile(filepath.Join(vaultRoot, filepath.FromSlash(shape.MainFile))), "po:begin")
	}
	if !hasMarkers {
		return devs
	}

	if len(shape.Umbrellas) == 0 {
		result.Notes = append(result.Notes,
			"project has po: generated-section markers but belongs to no umbrella, so "+
				"drift could not be computed; add it to _Portfolio/umbrellas.yml to enable this check")
		return devs
	}

	umbrella := shape.Umbrellas[0]
	analysis, err := sections.Analyze(vaultRoot, umbrella)
	if err != nil {
		result.Notes = append(result.Notes, fmt.Sprintf("generated-section analysis failed: %v", err))
		return devs
	}

	for _, r := range analysis.Results {
		if !strings.EqualFold(r.Project, shape.Name) {
			continue
		}
		if !r.Stale && !r.HandEdited {
			continue
		}
		reason := "is stale relative to frontmatter"
		if r.HandEdited {
			reason = "was hand-edited inside the markers"
		}
		devs = append(devs, Deviation{
			Code: CodeGenDrift, Severity: SeverityMed,
			File:    r.File,
			Message: fmt.Sprintf("generated section %q %s", r.Section, reason),
			ProposedFix: "regenerate with the product-owner skill, which owns po: blocks — " +
				"never hand-edit between the markers",
		})
	}
	return devs
}

// ParseScanArgs parses the scan flags. Write-intent flags are rejected outright so the
// read-only boundary is enforced at the entry point rather than trusted downstream.
func ParseScanArgs(args []string) (*ScanArgs, error) {
	out := &ScanArgs{Since: DefaultSince, Format: "json"}

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--vault-root", "--project", "--repos-root", "--since", "--format":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s requires a value", args[i])
			}
			value := args[i+1]
			switch args[i] {
			case "--vault-root":
				out.VaultRoot = value
			case "--project":
				out.Project = value
			case "--repos-root":
				out.ReposRoot = value
			case "--since":
				out.Since = value
			case "--format":
				out.Format = value
			}
			i++
		case "--force", "--write", "--apply", "--fix":
			return nil, fmt.Errorf("unsafe flag %s rejected — project-audit:scan is always read-only; "+
				"use project-audit:apply with a confirmed plan file", args[i])
		default:
			return nil, fmt.Errorf("unknown argument: %s", args[i])
		}
	}

	if out.VaultRoot == "" {
		return nil, fmt.Errorf("--vault-root is required")
	}
	if out.Project == "" {
		return nil, fmt.Errorf("--project is required")
	}
	if out.Format != "json" {
		return nil, fmt.Errorf("unsupported --format %q (only json)", out.Format)
	}
	if strings.ContainsAny(out.Project, `/\`) {
		return nil, fmt.Errorf("--project must be a project name, not a path: %q", out.Project)
	}

	if out.ReposRoot == "" {
		// The vault is a sibling of every repo under Developer/, so its parent is the
		// repos root unless the caller says otherwise.
		abs, err := filepath.Abs(out.VaultRoot)
		if err != nil {
			return nil, fmt.Errorf("resolve vault root: %w", err)
		}
		out.ReposRoot = filepath.Dir(abs)
	}

	if st, err := os.Stat(filepath.Join(out.VaultRoot, "Projects")); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("vault root %q has no Projects/ directory", out.VaultRoot)
	}

	return out, nil
}
