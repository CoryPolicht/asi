// Package state provides the deterministic umbrella state snapshot for the
// product-owner skill. It reads IP/story/task/project/tracker frontmatter
// across all member projects of an umbrella (defined in
// Projects/_Portfolio/umbrellas.yml) and emits a JSON-serialisable map:
// per-project per-epic status rollups, blocked chains, task inventory,
// and staleness signals. Frontmatter is the single source of truth; this
// package never writes to the vault.
package state

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// StatusValues understood by the vault status machine. This is the single
// shared work-unit status enum (VTH-12): the product-owner snapshot, the
// transition validator, and the vault-tooling actions all consume this set.
// project-audit maintains a separate project-level enum by design.
var StatusValues = []string{"backlog", "blocked", "deferred", "in-progress", "ready", "review", "done", "merged", "superseded"}

// AllowedTransitions is the vault status transition machine.
// done, merged, and superseded are terminal:
//   - superseded: a newer IP replaces this one under the same epic.
//   - merged: work landed via a merged PR; the note is kept as the record.
//   - done: reopening is a --force operation, not a normal transition.
//
// deferred parks work intentionally (entered from backlog/blocked/in-progress,
// exits back to backlog or out via superseded). ready marks work groomed and
// cleared to start (entered from backlog/blocked, exits to in-progress, back
// to backlog, or out via superseded).
var AllowedTransitions = map[string]map[string]bool{
	"backlog":     {"in-progress": true, "blocked": true, "ready": true, "deferred": true, "merged": true, "superseded": true},
	"blocked":     {"backlog": true, "in-progress": true, "ready": true, "deferred": true, "merged": true, "superseded": true},
	"deferred":    {"backlog": true, "superseded": true},
	"in-progress": {"review": true, "blocked": true, "backlog": true, "deferred": true, "merged": true, "superseded": true},
	"ready":       {"in-progress": true, "backlog": true, "superseded": true},
	"review":      {"done": true, "in-progress": true, "merged": true, "superseded": true},
	"done":        {}, // terminal
	"merged":      {}, // terminal
	"superseded":  {}, // terminal
}

var workUnitTypes = map[string]bool{
	"implementation-plan": true, "story": true, "sub-task": true, "task": true,
}

// workDirRe matches Epic-* story folders and flat IPs/Stories/SubTasks folders.
var workDirRe = regexp.MustCompile(`^(Epic-.+|IPs|Stories|Sub-?Tasks)$`)

// wikilinkRe matches [[name|alias]] or [[name#anchor]] wikilinks, capturing the name.
var wikilinkRe = regexp.MustCompile(`\[\[([^\]|#]+)(?:[|#][^\]]*)?\]\]`)

// --- Frontmatter Parsing ---

// ParseFrontmatter is a tolerant line-based YAML-ish frontmatter parser.
// It handles plain scalars, quoted scalars, simple block lists, and skips
// malformed multi-line blocks without failing (legacy story files contain
// broken YAML that PyYAML would reject).
func ParseFrontmatter(text string) map[string]any {
	stripped := strings.TrimLeft(text, "\xef\xbb\xbf") // strip BOM
	stripped = strings.TrimSpace(stripped)
	if !strings.HasPrefix(stripped, "---") {
		return nil
	}
	rest := stripped[3:]
	endIdx := strings.Index(rest, "\n---")
	if endIdx == -1 {
		return nil
	}

	fm := make(map[string]any)
	var currentListKey *string

	for _, raw := range strings.Split(rest[:endIdx], "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}

		// block-list items belonging to the previous key
		if strings.HasPrefix(trimmed, "- ") && currentListKey != nil {
			item := strings.TrimSpace(trimmed[2:])
			if existing, ok := fm[*currentListKey].([]any); ok {
				fm[*currentListKey] = append(existing, cleanScalar(item))
			}
			continue
		}

		if len(raw) > 0 && (raw[0] == ' ' || raw[0] == '\t') {
			// continuation of a multi-line scalar we don't model; skip
			continue
		}

		colonIdx := strings.Index(raw, ":")
		if colonIdx == -1 {
			currentListKey = nil
			continue
		}

		key := strings.TrimSpace(strings.ToLower(raw[:colonIdx]))
		value := strings.TrimSpace(raw[colonIdx+1:])

		if value == "" || isBlockScalar(value) {
			// could be a block list (next lines "- x") or block scalar (skipped)
			fm[key] = []any{}
			currentListKey = &key
			continue
		}

		currentListKey = nil
		fm[key] = cleanScalar(value)
	}

	return fm
}

func isBlockScalar(v string) bool {
	switch v {
	case "|", ">", "|-", ">-":
		return true
	default:
		return false
	}
}

// cleanScalar parses the deliberately small flow-scalar subset used by vault notes.
func cleanScalar(value string) any {
	v := strings.TrimSpace(value)
	// Quoted scalar — strip quotes, preserve content verbatim
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') ||
		(v[0] == '\'' && v[len(v)-1] == '\'')) {
		return v[1 : len(v)-1]
	}
	// Null
	if strings.EqualFold(v, "null") || v == "~" {
		return nil
	}
	// Flow sequence [a, b]
	if len(v) >= 2 && v[0] == '[' && v[len(v)-1] == ']' {
		body := strings.TrimSpace(v[1 : len(v)-1])
		if body == "" {
			return []any{}
		}
		items := strings.Split(body, ",")
		result := make([]any, 0, len(items))
		for _, item := range items {
			result = append(result, cleanScalar(strings.TrimSpace(item)))
		}
		return result
	}
	return v
}

// NormalizeStatus maps various status strings to the canonical set.
func NormalizeStatus(value any) string {
	s := strings.ToLower(strings.TrimSpace(valueToString(value)))
	switch s {
	case "in progress", "inprogress", "in_progress", "wip", "work-in-progress":
		return "in-progress"
	case "complete", "completed":
		return "done"
	case "planned", "todo", "to-do":
		return "backlog"
	default:
		return s
	}
}

func valueToString(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	default:
		return fmt.Sprintf("%v", s)
	}
}

// ProjectRefMatches matches a project: frontmatter value (plain or wikilink)
// to a member name (case-insensitive).
func ProjectRefMatches(value any, members []string) string {
	if value == nil {
		return ""
	}
	raw := strings.TrimSpace(valueToString(value))
	if m := wikilinkRe.FindStringSubmatch(raw); m != nil {
		raw = strings.TrimSpace(m[1])
	}
	// Last path segment
	raw = filepath.Base(raw)
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	for _, member := range members {
		if lower == strings.ToLower(member) {
			return member
		}
	}
	return ""
}

// --- Umbrella Config ---

// UmbrellaConfig holds the parsed configuration for a single umbrella.
type UmbrellaConfig struct {
	Members       []string
	ParallelGroup string
	DisplayName   string
}

// loadUmbrellaFile parses the full umbrellas.yml and returns all entries.
func loadUmbrellaFile(vaultRoot string) (map[string]*UmbrellaConfig, error) {
	fullPath := filepath.Join(vaultRoot, "Projects", "_Portfolio", "umbrellas.yml")
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("umbrella config not found: %s", fullPath)
	}

	inMembers := false
	entries := make(map[string]*UmbrellaConfig)
	var current *string // pointer so we can check nil

	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.SplitN(raw, "#", 2)[0]
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		body := strings.TrimSpace(line)

		if indent == 2 && strings.HasSuffix(body, ":") && body != "umbrellas:" {
			name := body[:len(body)-1]
			current = &name
			entries[name] = &UmbrellaConfig{
				Members:     []string{},
				DisplayName: name,
			}
			inMembers = false
		} else if current != nil && body == "members:" {
			inMembers = true
		} else if current != nil && inMembers && strings.HasPrefix(body, "- ") {
			entries[*current].Members = append(entries[*current].Members, strings.TrimSpace(body[2:]))
		} else if current != nil && strings.Contains(body, ":") && !strings.HasPrefix(body, "- ") {
			inMembers = false
			if colon := strings.Index(body, ":"); colon >= 0 {
				key := strings.TrimSpace(body[:colon])
				val := strings.TrimSpace(body[colon+1:])
				if (key == "parallel_group" || key == "display_name") && val != "" {
					uc := entries[*current]
					if key == "parallel_group" {
						uc.ParallelGroup = val
					} else {
						uc.DisplayName = val
					}
				}
			}
		}
	}

	return entries, nil
}

// --- Snapshot Building ---

// EpicData holds aggregated data for a single epic.
type EpicData struct {
	Items  []map[string]any
	Counts map[string]int
	Total  int
	Done   int
}

// ProjectData holds aggregated data for a single project.
type ProjectData struct {
	Name        string
	Exists      bool
	Frontmatter map[string]string
	Epics       map[string]*EpicData
	Trackers    []map[string]string
	Blocked     []map[string]any
}

// TaskData holds task data aggregated by category.
type TaskData struct {
	Work           []map[string]string
	Inbox          []map[string]string
	CompletedCount int
}

// Snapshot is the top-level snapshot emitted by BuildSnapshot.
type Snapshot struct {
	Umbrella    string
	DisplayName string
	Generated   string
	Members     []string
	Projects    map[string]*ProjectData
	Tasks       *TaskData
}

// findMarkdownFiles recursively finds .md files, excluding README.md.
func findMarkdownFiles(dir string) ([]string, error) {
	var result []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		fullPath := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			files, err := findMarkdownFiles(fullPath)
			if err != nil {
				continue
			}
			result = append(result, files...)
		} else {
			lower := strings.ToLower(entry.Name())
			if strings.HasSuffix(lower, ".md") && !strings.EqualFold(entry.Name(), "README.md") {
				result = append(result, fullPath)
			}
		}
	}
	return result, nil
}

// findWorkUnits returns work-unit file paths under Epic-* folders within a project directory.
func findWorkUnits(projectDir string) ([]string, error) {
	var units []string
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if !workDirRe.MatchString(entry.Name()) {
			continue
		}
		childPath := filepath.Join(projectDir, entry.Name())
		files, err := findMarkdownFiles(childPath)
		if err != nil {
			continue
		}
		units = append(units, files...)
	}
	sort.Strings(units)
	return units, nil
}

// CollectProject gathers all state for one project. BuildSnapshot calls it per umbrella
// member; it is exported so single-project consumers (e.g. the project-audit skill) can
// reach it without an umbrella, since not every project is an umbrella member.
func CollectProject(vaultRoot, name string) *ProjectData {
	projDir := filepath.Join(vaultRoot, "Projects", name)
	result := &ProjectData{
		Name:        name,
		Exists:      statProjectDir(projDir),
		Frontmatter: make(map[string]string),
		Epics:       make(map[string]*EpicData),
		Trackers:    []map[string]string{},
		Blocked:     []map[string]any{},
	}

	if !result.Exists {
		return result
	}

	// Read project main file
	mainPath := filepath.Join(projDir, name+".md")
	if statProjectFile(mainPath) {
		content := readFileContent(mainPath)
		fm := ParseFrontmatter(content)
		result.Frontmatter = map[string]string{
			"status":   NormalizeStatus(fm["status"]),
			"priority": valueToString(fm["priority"]),
			"updated":  valueToString(fm["updated"]),
		}
	}

	// Collect work units
	units, err := findWorkUnits(projDir)
	if err != nil {
		return result
	}

	for _, unitPath := range units {
		fm := ParseFrontmatter(readFileContent(unitPath))
		if fm == nil {
			continue
		}
		ftype := strings.ToLower(strings.TrimSpace(valueToString(fm["type"])))
		status := NormalizeStatus(fm["status"])
		if !workUnitTypes[ftype] && !contains(StatusValues, status) {
			continue
		}

		epicRaw := strings.TrimSpace(valueToString(fm["epic"]))
		// Fallback to parent directory name if epic is empty/null
		epic := epicRaw
		if strings.EqualFold(epicRaw, "") || strings.EqualFold(epicRaw, "null") ||
			strings.EqualFold(epicRaw, "none") || epicRaw == "~" {
			epic = filepath.Base(filepath.Dir(unitPath))
		}

		items, ok := fm["precedence"].([]any)
		superseded := false
		if ok {
			tags := ""
			for _, tag := range items {
				tags += valueToString(tag)
			}
			superseded = strings.Contains(strings.ToLower(tags), "superseded") ||
				fm["superseded_by"] != nil || status == "superseded"
		} else {
			superseded = strings.Contains(strings.ToLower(valueToString(fm["tags"])), "superseded") ||
				fm["superseded_by"] != nil || status == "superseded"
		}

		id := valueToString(fm["user-story"])
		if id == "" {
			id = trimExt(filepath.Base(unitPath))
		}

		item := map[string]any{
			"file":       toRelative(vaultRoot, unitPath),
			"id":         id,
			"status":     status,
			"superseded": superseded,
		}

		epicData, ok := result.Epics[epic]
		if !ok {
			epicData = &EpicData{Items: []map[string]any{}, Counts: map[string]int{}}
			result.Epics[epic] = epicData
		}
		epicData.Items = append(epicData.Items, item)

		if status == "blocked" {
			precItems, _ := fm["precedence"].([]any)
			prec := precItems
			if prec == nil {
				prec = []any{fm["precedence"]}
			}
			result.Blocked = append(result.Blocked, map[string]any{
				"id":         id,
				"file":       toRelative(vaultRoot, unitPath),
				"precedence": prec,
			})
		}
	}

	// Compute epic aggregates
	for _, epic := range result.Epics {
		live := make([]map[string]any, 0, len(epic.Items))
		for _, i := range epic.Items {
			if !i["superseded"].(bool) {
				live = append(live, i)
			}
		}
		epic.Total = len(live)
		epic.Done = 0
		epic.Counts = make(map[string]int)
		for _, i := range live {
			if i["status"] == "done" {
				epic.Done++
			}
			st := i["status"].(string)
			epic.Counts[st]++
		}
	}

	// Collect trackers
	trackersDir := filepath.Join(projDir, "Trackers")
	if statProjectDir(trackersDir) {
		files, err := findMarkdownFiles(trackersDir)
		if err == nil {
			for _, f := range files {
				fm := ParseFrontmatter(readFileContent(f))
				result.Trackers = append(result.Trackers, map[string]string{
					"file":   toRelative(vaultRoot, f),
					"name":   trimExt(filepath.Base(f)),
					"status": NormalizeStatus(fm["status"]),
				})
			}
		}
	}

	return result
}

func contains(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

// collectTasks aggregates task data across Work/Inbox/Completed categories.
func collectTasks(vaultRoot string, members []string) *TaskData {
	out := &TaskData{Work: []map[string]string{}, Inbox: []map[string]string{}}

	categories := [][2]string{
		{"Work", "work"},
		{"Inbox", "inbox"},
	}

	for _, cat := range categories {
		folder := filepath.Join(vaultRoot, "Tasks", cat[0])
		if !statProjectDir(folder) {
			continue
		}
		files, err := findMarkdownFiles(folder)
		if err != nil {
			continue
		}
		for _, f := range files {
			fm := ParseFrontmatter(readFileContent(f))
			project := ProjectRefMatches(fm["project"], members)
			if project == "" {
				continue
			}
			entry := map[string]string{
				"file":     toRelative(vaultRoot, f),
				"name":     trimExt(filepath.Base(f)),
				"project":  project,
				"status":   NormalizeStatus(fm["status"]),
				"priority": valueToString(fm["priority"]),
				"created":  valueToString(fm["created"]),
			}
			if cat[0] == "Work" {
				out.Work = append(out.Work, entry)
			} else {
				out.Inbox = append(out.Inbox, entry)
			}
		}
	}

	// Completed tasks
	completedDir := filepath.Join(vaultRoot, "Tasks", "Completed")
	if statProjectDir(completedDir) {
		files, err := findMarkdownFiles(completedDir)
		if err == nil {
			for _, f := range files {
				fm := ParseFrontmatter(readFileContent(f))
				project := ProjectRefMatches(fm["project"], members)
				if project == "" {
					continue
				}
				out.CompletedCount++
			}
		}
	}

	return out
}

// BuildSnapshot builds a complete snapshot for the given umbrella.
func BuildSnapshot(vaultRoot, umbrella string) (*Snapshot, error) {
	entries, err := loadUmbrellaFile(vaultRoot)
	if err != nil {
		return nil, err
	}

	cfg, ok := entries[umbrella]
	if !ok {
		found := make([]string, 0, len(entries))
		for k := range entries {
			found = append(found, k)
		}
		sort.Strings(found)
		return nil, fmt.Errorf("umbrella '%s' not defined (found: %v)", umbrella, found)
	}

	members := cfg.Members
	projects := make(map[string]*ProjectData)
	for _, name := range members {
		projects[name] = CollectProject(vaultRoot, name)
	}

	return &Snapshot{
		Umbrella:    umbrella,
		DisplayName: cfg.DisplayName,
		Generated:   time.Now().Format("2006-01-02"),
		Members:     members,
		Projects:    projects,
		Tasks:       collectTasks(vaultRoot, members),
	}, nil
}

// FindUmbrellasFor returns the umbrella keys whose member list contains project, sorted.
// Single-project consumers use it to discover whether umbrella-scoped machinery (generated
// sections, snapshots) applies at all; a project in no umbrella yields an empty slice.
func FindUmbrellasFor(vaultRoot, project string) []string {
	entries, err := loadUmbrellaFile(vaultRoot)
	if err != nil {
		return nil
	}
	var out []string
	for key, cfg := range entries {
		if cfg == nil {
			continue
		}
		if contains(cfg.Members, project) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

// ValidateTransition checks whether a status transition is allowed by the machine.
func ValidateTransition(filePath, newStatus string) (bool, string) {
	if !statProjectFile(filePath) {
		return false, fmt.Sprintf("file not found: %s", filePath)
	}

	new := NormalizeStatus(newStatus)
	if !contains(StatusValues, new) {
		return false, fmt.Sprintf("'%s' is not a valid status %v", newStatus, StatusValues)
	}

	fm := ParseFrontmatter(readFileContent(filePath))
	current := NormalizeStatus(fm["status"])

	if _, ok := AllowedTransitions[current]; !ok {
		return false, fmt.Sprintf("current status '%s' is not in the status machine", current)
	}

	if new == current {
		return true, fmt.Sprintf("no-op: already '%s'", current)
	}

	if AllowedTransitions[current][new] {
		note := ""
		if current == "review" && (new == "done" || new == "superseded") {
			note = " (HUMAN GATE: requires explicit user confirmation in conversation)"
		}
		return true, fmt.Sprintf("%s -> %s is allowed%s", current, new, note)
	}

	valid := make([]string, 0)
	for v := range AllowedTransitions[current] {
		valid = append(valid, v)
	}
	sort.Strings(valid)
	msg := fmt.Sprintf("%s -> %s is NOT allowed; ", current, new)
	if len(valid) == 0 {
		msg += fmt.Sprintf("valid from '%s': none (terminal)", current)
	} else {
		msg += fmt.Sprintf("valid from '%s': %v", current, valid)
	}
	return false, msg
}

// --- Helpers ---

func readFileContent(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func statProjectDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func statProjectFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

func toRelative(vaultRoot, absPath string) string {
	rel, err := filepath.Rel(vaultRoot, absPath)
	if err != nil {
		return absPath
	}
	return strings.ReplaceAll(rel, "\\", "/")
}

func trimExt(name string) string {
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		return name[:idx]
	}
	return name
}
