package projectaudit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/skillrun/product-owner/state"
)

// Deviation codes. These are the stable contract between the scan and the SKILL.md
// procedure; the apply action dispatches on Code, so renaming one is a breaking change.
const (
	CodeStructMainMissing       = "STRUCT-MAIN-MISSING"
	CodeStructVariantMixed      = "STRUCT-VARIANT-MIXED"
	CodeStructEpicReadmeMissing = "STRUCT-EPIC-README-MISSING"
	CodeStructTrackerMissing    = "STRUCT-TRACKER-MISSING"
	CodeFMMissingField          = "FM-MISSING-FIELD"
	CodeFMBadStatusProject      = "FM-BAD-STATUS-PROJECT"
	CodeFMBadCategory           = "FM-BAD-CATEGORY"
	CodeFMBadTypeEpic           = "FM-BAD-TYPE-EPIC"
	CodeFMEpicUnresolved        = "FM-EPIC-UNRESOLVED"
	CodeGenDrift                = "GEN-DRIFT"
	CodeRepoUnmapped            = "REPO-UNMAPPED"
	CodeRepoMissing             = "REPO-MISSING"
	CodeRepoDeliverableMissing  = "REPO-DELIVERABLE-MISSING"
	CodeRepoActivityStale       = "REPO-ACTIVITY-STALE"
	CodeRepoUntrackedWork       = "REPO-UNTRACKED-WORK"
)

// Severity levels, ordered most to least urgent by SeverityRank.
const (
	SeverityHigh = "HIGH"
	SeverityMed  = "MED"
	SeverityLow  = "LOW"
)

// Contract v2 §2 allowed values for a project main file.
var (
	validProjectStatus = []string{"backlog", "active", "deferred", "complete"}
	validPriority      = []string{"High", "Medium", "Low", "Deferred"}
	validCategory      = []string{"Work", "Personal", "Creative"}
	// requiredProjectFields are the main-file keys mechanical consumers may read.
	requiredProjectFields = []string{"type", "status", "priority", "category"}
)

// workItemStatusToProject maps the work-item status machine onto the project-level
// vocabulary. A project main file carrying a work-item status is a common drift; the
// mapping is deterministic, so those findings are auto-fixable.
var workItemStatusToProject = map[string]string{
	"in-progress": "active",
	"review":      "active",
	"blocked":     "active",
	"done":        "complete",
	"superseded":  "deferred",
}

var epicDirRe = regexp.MustCompile(`^Epic-.+`)

// epicOrdinalRe captures the numeric ordinal shared by every spelling of an epic's name
// (Epic-22, Epic-22-Vault-Tooling-Hardening, Epic-1-IPs all reduce to their number).
var epicOrdinalRe = regexp.MustCompile(`(?i)^epic-(\d+)\b`)

// epicOrdinal returns an epic name's ordinal, or "" for a non-numbered epic such as
// Epic-Gateway-Core, where only exact identifiers can be compared.
func epicOrdinal(name string) string {
	m := epicOrdinalRe.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return ""
	}
	return m[1]
}

// knownSubdirs are the subfolders the contract recognises. Anything else is reported as
// unexpected — informational only, since the contract permits project-specific folders.
var knownSubdirs = map[string]bool{
	"ADR": true, "Trackers": true, "Reports": true, "Research": true,
	"IPs": true, "Assets": true, "Chronicles": true, "Use-Cases": true,
	"Stories": true, "Sub-Tasks": true, "SubTasks": true, "Standalone-IPs": true,
}

// Deviation is one finding. Field and Value are populated for auto-fixable frontmatter
// findings so apply can act without re-deriving the intended value.
type Deviation struct {
	Code        string `json:"code"`
	Severity    string `json:"severity"`
	File        string `json:"file"`
	Message     string `json:"message"`
	ProposedFix string `json:"proposedFix,omitempty"`
	AutoFixable bool   `json:"autoFixable"`
	Field       string `json:"field,omitempty"`
	Value       string `json:"value,omitempty"`
}

// WorkItem is one implementation-plan/story/sub-task note.
type WorkItem struct {
	ID     string `json:"id"`
	File   string `json:"file"`
	Status string `json:"status"`
	Epic   string `json:"epic"`
	Type   string `json:"type"`
	// Deliverables are repo-relative paths named by the note, used for the
	// claimed-status-vs-code-reality check. Prose deliverables are left to the agent.
	Deliverables []string `json:"deliverables"`
}

// EpicInfo is one epic grouping, whether a folder or a bare frontmatter value.
type EpicInfo struct {
	Name string `json:"name"`
	// Declared is the epic: value the epic note itself declares. It is the authoritative
	// identifier work items point at, and often differs from the folder name.
	Declared string `json:"declared,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Note     string `json:"note,omitempty"`
	HasNote  bool   `json:"hasNote"`
	ItemsLen int    `json:"items"`
}

// ProjectShape is the resolved on-disk shape of one vault project.
type ProjectShape struct {
	Name        string            `json:"name"`
	Path        string            `json:"path"`
	MainFile    string            `json:"mainFile"`
	Exists      bool              `json:"exists"`
	Variant     string            `json:"variant"`
	Frontmatter map[string]string `json:"frontmatter"`
	Present     []string          `json:"present"`
	Unexpected  []string          `json:"unexpected"`
	Epics       []EpicInfo        `json:"epics"`
	WorkItems   []WorkItem        `json:"workItems"`
	Umbrellas   []string          `json:"umbrellas"`
}

// SeverityRank orders severities for stable most-urgent-first sorting.
func SeverityRank(s string) int {
	switch s {
	case SeverityHigh:
		return 0
	case SeverityMed:
		return 1
	default:
		return 2
	}
}

// SortDeviations orders findings most-severe first, then by code and file, so repeated
// scans of an unchanged project produce byte-identical output.
func SortDeviations(d []Deviation) {
	sort.SliceStable(d, func(i, j int) bool {
		if a, b := SeverityRank(d[i].Severity), SeverityRank(d[j].Severity); a != b {
			return a < b
		}
		if d[i].Code != d[j].Code {
			return d[i].Code < d[j].Code
		}
		return d[i].File < d[j].File
	})
}

// scalarString renders a frontmatter scalar as a trimmed string. state.ParseFrontmatter
// returns any (scalar or []any); lists collapse to their first element, which is all the
// single-valued fields this package reads ever need.
func scalarString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case []any:
		if len(t) == 0 {
			return ""
		}
		return scalarString(t[0])
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", t))
	}
}

func containsFold(list []string, v string) bool {
	for _, item := range list {
		if strings.EqualFold(item, v) {
			return true
		}
	}
	return false
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// relTo renders an absolute path vault-relative with forward slashes, so findings are
// stable across OSes and can be pasted into vault wikilinks.
func relTo(root, abs string) string {
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(rel)
}

// deliverableRe matches repo-relative paths in an IP's prose: a slash-separated path with
// a file extension. Deliberately conservative — a false negative costs a missed check,
// a false positive would fabricate a REPO-DELIVERABLE-MISSING finding.
var deliverableRe = regexp.MustCompile("`([A-Za-z0-9_.\\-]+(?:/[A-Za-z0-9_.\\-]+)+\\.[A-Za-z0-9]{1,6})`")

// extractDeliverables pulls backticked repo-relative file paths out of a note body.
func extractDeliverables(body string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range deliverableRe.FindAllStringSubmatch(body, -1) {
		p := m[1]
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// AnalyzeProject resolves a project's on-disk shape and returns its structural and
// frontmatter deviations. It is pure read-only and never touches the repo.
func AnalyzeProject(vaultRoot, project string) (*ProjectShape, []Deviation) {
	projDir := filepath.Join(vaultRoot, "Projects", project)
	shape := &ProjectShape{
		Name:        project,
		Path:        filepath.ToSlash(filepath.Join("Projects", project)),
		Frontmatter: map[string]string{},
		Present:     []string{},
		Unexpected:  []string{},
		Epics:       []EpicInfo{},
		WorkItems:   []WorkItem{},
	}
	var devs []Deviation

	st, err := os.Stat(projDir)
	if err != nil || !st.IsDir() {
		devs = append(devs, Deviation{
			Code: CodeStructMainMissing, Severity: SeverityHigh,
			File:    shape.Path,
			Message: fmt.Sprintf("no project directory at Projects/%s", project),
			ProposedFix: "verify the project name, or scaffold the project with the " +
				"project-structure-setup skill",
		})
		return shape, devs
	}
	shape.Exists = true
	shape.Umbrellas = state.FindUmbrellasFor(vaultRoot, project)

	mainDevs := analyzeMainFile(vaultRoot, projDir, project, shape)
	devs = append(devs, mainDevs...)

	structDevs := analyzeSubdirs(vaultRoot, projDir, shape)
	devs = append(devs, structDevs...)

	itemDevs := analyzeWorkItems(vaultRoot, projDir, shape)
	devs = append(devs, itemDevs...)

	SortDeviations(devs)
	return shape, devs
}

// analyzeMainFile locates Projects/<Name>/<Name>.md (falling back to the first root-level
// note with type: project, per contract §1) and validates its frontmatter against §2.
func analyzeMainFile(vaultRoot, projDir, project string, shape *ProjectShape) []Deviation {
	var devs []Deviation

	mainPath := filepath.Join(projDir, project+".md")
	if _, err := os.Stat(mainPath); err != nil {
		mainPath = findFallbackMainFile(projDir)
	}
	if mainPath == "" {
		devs = append(devs, Deviation{
			Code: CodeStructMainMissing, Severity: SeverityHigh,
			File: shape.Path,
			Message: fmt.Sprintf("no main file: expected Projects/%s/%s.md, and no "+
				"root-level note carries type: project", project, project),
			ProposedFix: "scaffold the main file with the project-structure-setup skill",
		})
		return devs
	}
	shape.MainFile = relTo(vaultRoot, mainPath)

	fm := state.ParseFrontmatter(readFile(mainPath))
	if fm == nil {
		devs = append(devs, Deviation{
			Code: CodeFMMissingField, Severity: SeverityMed,
			File:        shape.MainFile,
			Message:     "main file has no YAML frontmatter block",
			ProposedFix: "add a frontmatter block with type, status, priority, category",
		})
		return devs
	}

	for k, v := range fm {
		if s := scalarString(v); s != "" {
			shape.Frontmatter[k] = s
		}
	}

	for _, field := range requiredProjectFields {
		if scalarString(fm[field]) != "" {
			continue
		}
		dev := Deviation{
			Code: CodeFMMissingField, Severity: SeverityMed,
			File:        shape.MainFile,
			Field:       field,
			Message:     fmt.Sprintf("main file is missing required field %q", field),
			ProposedFix: fmt.Sprintf("add %s: to the frontmatter", field),
		}
		// type is the only required field whose value is derivable from context; the
		// rest encode human intent, so apply must not invent them.
		if field == "type" {
			dev.AutoFixable = true
			dev.Value = "project"
			dev.ProposedFix = "set type: project"
		}
		devs = append(devs, dev)
	}

	status := scalarString(fm["status"])
	if status != "" && !containsFold(validProjectStatus, status) {
		dev := Deviation{
			Code: CodeFMBadStatusProject, Severity: SeverityMed,
			File:  shape.MainFile,
			Field: "status",
			Message: fmt.Sprintf("project status %q is not one of %s", status,
				strings.Join(validProjectStatus, " | ")),
		}
		if mapped, ok := workItemStatusToProject[strings.ToLower(status)]; ok {
			dev.AutoFixable = true
			dev.Value = mapped
			dev.ProposedFix = fmt.Sprintf("set status: %s (work-item status on a project note)", mapped)
		} else {
			dev.ProposedFix = "set a valid project-level status"
		}
		devs = append(devs, dev)
	}

	if priority := scalarString(fm["priority"]); priority != "" && !containsFold(validPriority, priority) {
		devs = append(devs, Deviation{
			Code: CodeFMMissingField, Severity: SeverityLow,
			File: shape.MainFile, Field: "priority",
			Message: fmt.Sprintf("priority %q is not one of %s", priority,
				strings.Join(validPriority, " | ")),
			ProposedFix: "set a valid priority",
		})
	}

	if category := scalarString(fm["category"]); category != "" && !containsFold(validCategory, category) {
		// Not auto-fixable: mapping an ad-hoc category onto Work/Personal/Creative is a
		// classification judgement, not a mechanical rewrite.
		devs = append(devs, Deviation{
			Code: CodeFMBadCategory, Severity: SeverityMed,
			File: shape.MainFile, Field: "category",
			Message: fmt.Sprintf("category %q is not one of %s", category,
				strings.Join(validCategory, " | ")),
			ProposedFix: "choose Work, Personal, or Creative",
		})
	}

	if t := scalarString(fm["type"]); t != "" && !strings.EqualFold(t, "project") {
		devs = append(devs, Deviation{
			Code: CodeFMMissingField, Severity: SeverityMed,
			File: shape.MainFile, Field: "type", Value: "project", AutoFixable: true,
			Message:     fmt.Sprintf("main file has type %q, expected project", t),
			ProposedFix: "set type: project",
		})
	}

	return devs
}

// findFallbackMainFile implements the contract §1 fallback: the first root-level .md
// whose frontmatter declares type: project.
func findFallbackMainFile(projDir string) string {
	entries, err := os.ReadDir(projDir)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		p := filepath.Join(projDir, n)
		fm := state.ParseFrontmatter(readFile(p))
		if fm != nil && strings.EqualFold(scalarString(fm["type"]), "project") {
			return p
		}
	}
	return ""
}

// analyzeSubdirs records which recognised subfolders are present, flags unexpected ones,
// and reports a missing Trackers/ folder.
func analyzeSubdirs(vaultRoot, projDir string, shape *ProjectShape) []Deviation {
	var devs []Deviation
	entries, err := os.ReadDir(projDir)
	if err != nil {
		return devs
	}

	hasTrackers := false
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		shape.Present = append(shape.Present, name)
		if name == "Trackers" {
			hasTrackers = true
		}
		if !knownSubdirs[name] && !epicDirRe.MatchString(name) {
			shape.Unexpected = append(shape.Unexpected, name)
		}
	}
	sort.Strings(shape.Present)
	sort.Strings(shape.Unexpected)

	if !hasTrackers {
		devs = append(devs, Deviation{
			Code: CodeStructTrackerMissing, Severity: SeverityLow,
			File:        shape.Path + "/Trackers",
			AutoFixable: true,
			Message:     "project has no Trackers/ folder",
			ProposedFix: "create Trackers/README.md with type: tracker frontmatter",
		})
	}
	return devs
}

// analyzeWorkItems walks every work-unit directory, classifies the IP-folder variant, and
// validates epic groupings.
//
// Contract §1a: an IP's epic: frontmatter is authoritative, so this must not assume IPs
// live in IPs/. Both the flat and epic-folder variants are legal; only mixing them is a
// deviation.
func analyzeWorkItems(vaultRoot, projDir string, shape *ProjectShape) []Deviation {
	var devs []Deviation

	entries, err := os.ReadDir(projDir)
	if err != nil {
		return devs
	}

	epicDirs := map[string]string{}
	flatDirs := []string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		switch {
		case epicDirRe.MatchString(e.Name()):
			epicDirs[e.Name()] = filepath.Join(projDir, e.Name())
		case e.Name() == "IPs" || e.Name() == "Stories" || e.Name() == "Sub-Tasks" || e.Name() == "SubTasks":
			flatDirs = append(flatDirs, filepath.Join(projDir, e.Name()))
		}
	}

	epicItemCount := map[string]int{}
	flatItemCount := 0

	for name, dir := range epicDirs {
		items, epicDevs := collectDirItems(vaultRoot, dir, name, shape)
		devs = append(devs, epicDevs...)
		epicItemCount[name] = items
	}
	for _, dir := range flatDirs {
		items, flatDevs := collectDirItems(vaultRoot, dir, "", shape)
		devs = append(devs, flatDevs...)
		flatItemCount += items
	}

	epicItemTotal := 0
	for _, n := range epicItemCount {
		epicItemTotal += n
	}

	switch {
	case epicItemTotal > 0 && flatItemCount > 0:
		shape.Variant = "mixed"
		devs = append(devs, Deviation{
			Code: CodeStructVariantMixed, Severity: SeverityMed,
			File: shape.Path,
			Message: fmt.Sprintf("both variants hold work items: %d in Epic-* folders, "+
				"%d in flat IPs/Stories folders", epicItemTotal, flatItemCount),
			ProposedFix: "pick one variant and move the minority with project-structure-setup " +
				"(it repairs wikilinks); do not move files by hand",
		})
	case epicItemTotal > 0:
		shape.Variant = "epic-folder"
	case flatItemCount > 0:
		shape.Variant = "flat"
	default:
		shape.Variant = "empty"
	}

	// Epic folders must carry an epic note (README.md or <Epic>.md).
	names := make([]string, 0, len(epicDirs))
	for name := range epicDirs {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		dir := epicDirs[name]
		notePath, declared, noteDevs := resolveEpicNote(vaultRoot, dir, name, shape)
		devs = append(devs, noteDevs...)
		shape.Epics = append(shape.Epics, EpicInfo{
			Name:     name,
			Declared: declared,
			Dir:      relTo(vaultRoot, dir),
			Note:     notePath,
			HasNote:  notePath != "",
			ItemsLen: epicItemCount[name],
		})
	}

	devs = append(devs, checkEpicResolution(shape)...)
	return devs
}

// resolveEpicNote finds an epic folder's defining note, validates its type field, and
// returns the epic identifier the note declares.
func resolveEpicNote(vaultRoot, dir, epicName string, shape *ProjectShape) (string, string, []Deviation) {
	var devs []Deviation

	candidates := []string{
		filepath.Join(dir, "README.md"),
		filepath.Join(dir, epicName+".md"),
	}
	var found string
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			found = c
			break
		}
	}
	if found == "" {
		return "", "", append(devs, Deviation{
			Code: CodeStructEpicReadmeMissing, Severity: SeverityMed,
			File:        relTo(vaultRoot, dir),
			AutoFixable: true,
			Message:     fmt.Sprintf("epic folder %s has no README.md or %s.md", epicName, epicName),
			ProposedFix: "create README.md with type: epic frontmatter",
		})
	}

	rel := relTo(vaultRoot, found)
	fm := state.ParseFrontmatter(readFile(found))
	if fm == nil {
		return rel, "", append(devs, Deviation{
			Code: CodeFMBadTypeEpic, Severity: SeverityMed,
			File: rel, Field: "type", Value: "epic",
			Message:     "epic note has no frontmatter",
			ProposedFix: "add frontmatter with type: epic",
		})
	}

	declared := scalarString(fm["epic"])
	if t := scalarString(fm["type"]); !strings.EqualFold(t, "epic") {
		return rel, declared, append(devs, Deviation{
			Code: CodeFMBadTypeEpic, Severity: SeverityMed,
			File: rel, Field: "type", Value: "epic", AutoFixable: true,
			Message: fmt.Sprintf("epic note has type %q, expected epic", t),
			ProposedFix: "set type: epic (review project/epic/tags too if the note was " +
				"copied from the project main file)",
		})
	}
	return rel, declared, devs
}

// collectDirItems reads every note in a work-unit directory into shape.WorkItems and
// returns how many were real work items. dirEpic is the folder name for epic folders and
// empty for flat folders; it is only a fallback when the note omits epic:.
func collectDirItems(vaultRoot, dir, dirEpic string, shape *ProjectShape) (int, []Deviation) {
	var devs []Deviation
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, devs
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		if strings.EqualFold(e.Name(), "README.md") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	count := 0
	for _, n := range names {
		full := filepath.Join(dir, n)
		body := readFile(full)
		fm := state.ParseFrontmatter(body)
		if fm == nil {
			continue
		}
		itemType := strings.ToLower(scalarString(fm["type"]))
		if itemType != "implementation-plan" && itemType != "story" &&
			itemType != "sub-task" && itemType != "task" {
			continue
		}

		epic := scalarString(fm["epic"])
		if epic == "" || strings.EqualFold(epic, "null") || strings.EqualFold(epic, "none") || epic == "~" {
			epic = dirEpic
		}

		id := scalarString(fm["user-story"])
		if id == "" {
			id = strings.TrimSuffix(n, filepath.Ext(n))
		}

		shape.WorkItems = append(shape.WorkItems, WorkItem{
			ID:           id,
			File:         relTo(vaultRoot, full),
			Status:       state.NormalizeStatus(fm["status"]),
			Epic:         epic,
			Type:         itemType,
			Deliverables: extractDeliverables(body),
		})
		count++
	}
	return count, devs
}

// checkEpicResolution flags work items whose epic: value matches no epic folder or note.
// Only runs when the project actually uses epic folders, since the flat variant has no
// epic folders to resolve against.
func checkEpicResolution(shape *ProjectShape) []Deviation {
	var devs []Deviation
	if len(shape.Epics) == 0 {
		return devs
	}

	// Epic identity is looser than the folder name in practice: a folder may be
	// Epic-22-Vault-Tooling-Hardening while its notes all say epic: Epic-22, and
	// Epic-1-IPs may declare epic: Epic-1-Shared-Repo-Workflow. The note's own epic:
	// value is authoritative, so accept it, the folder name, the note basename, and the
	// shared Epic-N ordinal as equivalent identifiers.
	known := map[string]bool{}
	ordinals := map[string]bool{}
	for _, e := range shape.Epics {
		known[strings.ToLower(e.Name)] = true
		if e.Declared != "" {
			known[strings.ToLower(e.Declared)] = true
			if ord := epicOrdinal(e.Declared); ord != "" {
				ordinals[ord] = true
			}
		}
		if e.Note != "" {
			known[strings.ToLower(strings.TrimSuffix(filepath.Base(e.Note), ".md"))] = true
		}
		if ord := epicOrdinal(e.Name); ord != "" {
			ordinals[ord] = true
		}
	}

	for _, item := range shape.WorkItems {
		if item.Epic == "" {
			devs = append(devs, Deviation{
				Code: CodeFMEpicUnresolved, Severity: SeverityMed,
				File: item.File, Field: "epic",
				Message:     fmt.Sprintf("%s declares no epic in a project that uses epic folders", item.ID),
				ProposedFix: "set epic: to the owning epic folder name",
			})
			continue
		}
		if ord := epicOrdinal(item.Epic); ord != "" && ordinals[ord] {
			continue
		}
		if !known[strings.ToLower(item.Epic)] {
			devs = append(devs, Deviation{
				Code: CodeFMEpicUnresolved, Severity: SeverityMed,
				File: item.File, Field: "epic",
				Message: fmt.Sprintf("%s declares epic %q, which matches no epic folder or note",
					item.ID, item.Epic),
				ProposedFix: "correct epic: to an existing epic, or create that epic folder",
			})
		}
	}
	return devs
}
