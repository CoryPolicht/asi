// Package sections provides the marker-bounded generated-section engine for the
// product-owner skill.  It discovers po: marker blocks in vault notes, detects
// drift (hand edits or staleness vs frontmatter), and regenerates section
// content deterministically from a [state.Snapshot] via five renderers.
//
// Marker grammar:
//
//	<!-- po:begin section=<type> umbrella=<U> [project=<Name>] hash=sha256:<12hex> generated=<ISO> -->
//	...generated markdown...
//	<!-- po:end section=<type> -->
package sections

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/corypolicht/asi/internal/skillrun/product-owner/state"
)

// ---------------------------------------------------------------- constants

// SectionTypes lists the valid marker section types.
var SectionTypes = []string{
	"epic-table",
	"status-block",
	"tracker-state",
	"portfolio-rollup",
	"dependencies",
}

// ExcludedDirs are directory names skipped during file discovery.
var ExcludedDirs = map[string]bool{
	".git": true, ".obsidian": true, ".trash": true, "DnD": true,
	"node_modules": true,
}

// StatusEmoji maps status strings to their display labels with emoji.
var StatusEmoji = map[string]string{
	"done":        "✅ Done",
	"merged":      "\U0001f500 Merged",
	"in-progress": "\U0001f7e1 In Progress",
	"review":      "\U0001f7e3 Review",
	"blocked":     "\U0001f534 Blocked",
	"backlog":     "\U0001f535 Backlog",
	"ready":       "\U0001f7e2 Ready",
	"deferred":    "⏸️ Deferred",
	"superseded":  "↩️ Superseded",
}

// contains checks if a string slice contains a value.
func contains(s []string, v string) bool {
	for _, item := range s {
		if item == v {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- regexes

var (
	_beginRe       = regexp.MustCompile(`<!--\s*po:begin\s+(?P<attrs>[^>]*?)\s*-->`)
	endReTpl       = `<!--\s*po:end\s+section=%s\s*-->`
	_attrRe        = regexp.MustCompile(`([\w][\w-]*)=((?:sha256:)?[\w.\-:+]+)`)
	_markerStartRe = regexp.MustCompile(`<!--\s*po:begin\b`)
	// _inlineCodeRe removed: Go RE2 does not support named backreferences
	// (?P=fence). maskInlineCode was rewritten as character-by-character parsing.
)

// ---------------------------------------------------------------- render types

// BlockAttrs holds the parsed attributes from a po:begin marker.
type BlockAttrs struct {
	Section    string
	Umbrella   string
	Project    string
	StoredHash string
	Generated  string
	BeginSpan  [2]int
	EndSpan    [2]int
}

// ParseBlockResult represents the outcome of parsing a single marker block.
type ParseBlockResult struct {
	Attrs   BlockAttrs
	Content string
	Error   string // non-nil on malformed markers
}

// DriftResult describes a single block's drift state.
type DriftResult struct {
	File        string
	Section     string
	Project     string
	HandEdited  bool
	Stale       bool
	CurrentHash string
	StoredHash  string
	Fresh       string
	Current     string
}

// BlockReport describes the action taken (or refused) for a block during rebuild.
type BlockReport struct {
	File    string
	Section string
	Action  string
}

// AnalyzeResult holds both results and errors from analysis.
type AnalyzeResult struct {
	Results []DriftResult
	Errors  []ParseBlockResult
}

// ---------------------------------------------------------------- helpers

// StatusLabel returns the emoji-prefixed status label for display.
func StatusLabel(status string) string {
	if label, ok := StatusEmoji[status]; ok {
		return label
	}
	return status
}

// NormalizeForHash returns a canonical form for hash comparison: stripped
// trailing whitespace per line, CRLF normalized to LF, leading/trailing
// blank lines removed. Callers do NOT guarantee LF-only input, so we
// explicitly strip trailing \r from each line after splitting on \n.
func NormalizeForHash(content string) string {
	lines := strings.Split(content, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t\r")
	}
	// Strip leading blank lines
	start := 0
	for start < len(lines) && lines[start] == "" {
		start++
	}
	// Strip trailing blank lines
	end := len(lines)
	for end > start && lines[end-1] == "" {
		end--
	}
	if start >= end {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

// ContentHash computes the 12-char hex content hash of normalized text.
func ContentHash(content string) string {
	norm := NormalizeForHash(content)
	h := sha256.Sum256([]byte(norm))
	return fmt.Sprintf("%x", h[:])[0:12]
}

// MaskMarkdownCode replaces fenced and inline code blocks with spaces while
// preserving character offsets, preventing false-positive marker detection.
func MaskMarkdownCode(text string) string {
	var masked strings.Builder
	lines := strings.Split(text, "\n")
	var inFence bool
	var fenceChar byte

	for i, line := range lines {
		// strings.Split consumes the separators, so re-emit them: this function
		// guarantees byte-for-byte offset parity with text, and ParseBlocks slices the
		// unmasked text using indices found in the masked copy.
		if i > 0 {
			masked.WriteByte('\n')
		}

		stripped := strings.TrimSpace(line)
		var opener byte
		if len(stripped) >= 3 {
			switch stripped[0] {
			case '`':
				opener = '`'
			case '~':
				opener = '~'
			}
		}

		if inFence {
			// Check if closing fence matches
			if opener != 0 && len(stripped) >= 3 && stripped[0] == fenceChar {
				// Check it's a closing fence (3+ same chars, nothing else on line except whitespace)
				closingMatch := true
				for i := 3; i < len(stripped); i++ {
					if stripped[i] != fenceChar {
						closingMatch = false
						break
					}
				}
				if closingMatch {
					inFence = false
				}
			}
			// Mask the line preserving line break
			masked.WriteString(maskLinePreserveNewline(line))
			continue
		}

		if opener != 0 {
			// Opening fence
			inFence = true
			fenceChar = opener
			masked.WriteString(maskLinePreserveNewline(line))
			continue
		}

		// Mask inline code spans
		masked.WriteString(maskInlineCode(line))
	}

	return masked.String()
}

func maskLinePreserveNewline(line string) string {
	var b strings.Builder
	for _, ch := range line {
		if ch == '\n' || ch == '\r' {
			b.WriteString(string(ch))
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func maskInlineCode(line string) string {
	// Find all inline code spans (``+ ... ``+) and replace their content with spaces
	result := make([]byte, len(line))
	copy(result, line)

	// Count consecutive fence characters at a position
	countFence := func(pos int, ch byte) int {
		c := 0
		for pos+c < len(line) && line[pos+c] == ch {
			c++
		}
		return c
	}

	pos := 0
	for pos < len(line) {
		ch := line[pos]
		if ch != '`' && ch != '~' {
			pos++
			continue
		}

		openCnt := countFence(pos, ch)
		if openCnt < 2 {
			pos++
			continue
		}

		// Scan for matching closing fence
		closeStart := pos + openCnt
		closeCnt := countFence(closeStart, ch)
		if closeCnt != openCnt {
			// No matching fence — skip past opening fence
			pos++
			continue
		}

		// Mask everything between the fences (preserve line-endings)
		for m := pos + openCnt; m < closeStart; m++ {
			if result[m] != '\n' && result[m] != '\r' {
				result[m] = ' '
			}
		}
		pos = closeStart + closeCnt
	}

	return string(result)
}

// ---------------------------------------------------------------- sort helpers

func epicSortKey(name string) (float64, string) {
	// Extract numeric part from "Epic-2-Core" → 2.0, "Epic-1" → 1.0, etc.
	i := strings.Index(name, "Epic-")
	if i == -1 {
		i = strings.Index(strings.ToLower(name), "epic")
		if i == -1 {
			return 999.0, name
		}
	}
	numPart := name[i+5:]
	// Strip trailing text after the number
	numStr := ""
	for _, ch := range numPart {
		if ch >= '0' && ch <= '9' || ch == '.' {
			numStr += string(ch)
		} else {
			break
		}
	}
	if numStr == "" {
		return 999.0, name
	}
	parts := strings.Split(numStr, ".")
	intPart, _ := strconv.Atoi(parts[0])
	f := float64(intPart)
	if len(parts) > 1 {
		dec, _ := strconv.Atoi(parts[1])
		f += float64(dec) / 10
	}
	return f, name
}

func epicPct(done, total int) string {
	if total == 0 {
		return "0%"
	}
	p := roundInt(float64(done) * 100.0 / float64(total))
	return fmt.Sprintf("%d%%", p)
}

func roundInt(f float64) int {
	i := int(f)
	if f-float64(i) >= 0.5 {
		i++
	}
	return i
}

// ---------------------------------------------------------------- renderers

// RenderEpicTable renders the epic-table section for a project.
func RenderEpicTable(snap *state.Snapshot, project string) string {
	proj := snap.Projects[project]
	if proj == nil || !proj.Exists {
		return fmt.Sprintf("_Project `%s` not found in vault._", project)
	}

	lines := []string{
		"| Epic | Status | Stories | Done | Progress |",
		"|---|---|---|---|---|",
	}

	// Sort epic keys
	epicKeys := make([]string, 0, len(proj.Epics))
	for k := range proj.Epics {
		epicKeys = append(epicKeys, k)
	}
	sort.Slice(epicKeys, func(i, j int) bool {
		ki, _ := epicSortKey(epicKeys[i])
		kj, _ := epicSortKey(epicKeys[j])
		if ki != kj {
			return ki < kj
		}
		return epicKeys[i] < epicKeys[j]
	})

	for _, epic := range epicKeys {
		e := proj.Epics[epic]
		st := epicStatusFromCounts(e.Counts, e.Total, e.Done)
		lines = append(lines, fmt.Sprintf(
			"| %s | %s | %d | %d | %s |",
			epic, StatusLabel(st), e.Total, e.Done, epicPct(e.Done, e.Total),
		))
	}

	if len(lines) == 2 {
		lines = append(lines, "| _no work units found_ | — | 0 | 0 | 0% |")
	}

	return strings.Join(lines, "\n")
}

func epicStatusFromCounts(counts map[string]int, total, done int) string {
	if total == 0 {
		return "backlog"
	}
	if done == total {
		return "done"
	}
	if counts["in-progress"] > 0 || counts["review"] > 0 {
		return "in-progress"
	}
	if counts["blocked"] > 0 {
		return "blocked"
	}
	return "backlog"
}

// RenderStatusBlock renders the status-block section for a project.
func RenderStatusBlock(snap *state.Snapshot, project string) string {
	proj := snap.Projects[project]
	if proj == nil || !proj.Exists {
		return fmt.Sprintf("_Project `%s` not found in vault._", project)
	}

	fm := proj.Frontmatter
	st := fm["status"]
	if st == "" {
		st = "unknown"
	}
	updated := fm["updated"]
	if updated == "" {
		updated = "n/a"
	}

	lines := []string{
		fmt.Sprintf("**Project status:** %s (frontmatter, updated %s)", StatusLabel(st), updated),
		"",
	}

	// Sort epics
	epicKeys := sortedEpicKeys(proj.Epics)
	for _, epic := range epicKeys {
		e := proj.Epics[epic]
		st := epicStatusFromCounts(e.Counts, e.Total, e.Done)
		countParts := make([]string, 0)
		countKeys := sortedStringKeys(e.Counts)
		for _, k := range countKeys {
			countParts = append(countParts, fmt.Sprintf("%s: %d", k, e.Counts[k]))
		}
		counts := strings.Join(countParts, ", ")
		lines = append(lines, fmt.Sprintf(
			"- **%s** — %s (%d/%d done; %s)",
			epic, StatusLabel(st), e.Done, e.Total, counts,
		))
	}

	// Collect open tasks
	var openTasks []map[string]string
	for range []string{"work", "inbox"} {
		for _, t := range snap.Tasks.Inbox {
			if t["project"] == project {
				openTasks = append(openTasks, t)
			}
		}
	}
	for _, t := range snap.Tasks.Work {
		if t["project"] == project {
			openTasks = append(openTasks, t)
		}
	}

	lines = append(lines, "")
	if len(openTasks) > 0 {
		// Sort by name
		sort.Slice(openTasks, func(i, j int) bool {
			return openTasks[i]["name"] < openTasks[j]["name"]
		})
		lines = append(lines, "**Open tasks:**")
		for _, t := range openTasks {
			file := strings.TrimSuffix(t["file"], ".md")
			file = html.EscapeString(file)
			lines = append(lines, fmt.Sprintf(
				"- [[%s|%s]] — %s",
				file, t["name"], StatusLabel(t["status"]),
			))
		}
	} else {
		lines = append(lines, "**Open tasks:** none")
	}

	return strings.Join(lines, "\n")
}

func sortedEpicKeys(epics map[string]*state.EpicData) []string {
	keys := make([]string, 0, len(epics))
	for k := range epics {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ki, _ := epicSortKey(keys[i])
		kj, _ := epicSortKey(keys[j])
		if ki != kj {
			return ki < kj
		}
		return keys[i] < keys[j]
	})
	return keys
}

func sortedStringKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// RenderTrackerState renders the tracker-state section for a project.
func RenderTrackerState(snap *state.Snapshot, project string) string {
	proj := snap.Projects[project]
	if proj == nil || !proj.Exists {
		return fmt.Sprintf("_Project `%s` not found in vault._", project)
	}

	lines := []string{}

	// Phase trackers
	var phaseTrackers []map[string]string
	for _, t := range proj.Trackers {
		if strings.HasPrefix(strings.ToLower(t["name"]), "phase-") {
			phaseTrackers = append(phaseTrackers, t)
		}
	}
	if len(phaseTrackers) > 0 {
		sort.Slice(phaseTrackers, func(i, j int) bool {
			ki, _ := epicSortKey(strings.TrimPrefix(phaseTrackers[i]["name"], "Phase"))
			kj, _ := epicSortKey(strings.TrimPrefix(phaseTrackers[j]["name"], "Phase"))
			if ki != kj {
				return ki < kj
			}
			return phaseTrackers[i]["name"] < phaseTrackers[j]["name"]
		})
		lines = append(lines, "| Phase tracker | Status |")
		lines = append(lines, "|---|---|")
		for _, t := range phaseTrackers {
			lines = append(lines, fmt.Sprintf(
				"| [[%s]] | %s |",
				t["name"], StatusLabel(t["status"]),
			))
		}
		lines = append(lines, "")
	}

	lines = append(lines, RenderEpicTable(snap, project))
	return strings.Join(lines, "\n")
}

// RenderPortfolioRollup renders the portfolio-rollup section.
func RenderPortfolioRollup(snap *state.Snapshot, _project string) string {
	lines := []string{
		"| Project | Status | Priority | Work units (done/total) | Open tasks |",
		"|---|---|---|---|---|",
	}

	for _, name := range snap.Members {
		proj := snap.Projects[name]
		if !proj.Exists {
			lines = append(lines, fmt.Sprintf("| %s | _missing_ | — | — | — |", name))
			continue
		}

		fm := proj.Frontmatter
		done := 0
		total := 0
		for _, e := range proj.Epics {
			done += e.Done
			total += e.Total
		}

		openTasks := 0
		for _, t := range snap.Tasks.Work {
			if t["project"] == name {
				openTasks++
			}
		}
		for _, t := range snap.Tasks.Inbox {
			if t["project"] == name {
				openTasks++
			}
		}

		priority := fm["priority"]
		if priority == "" {
			priority = "—"
		}

		lines = append(lines, fmt.Sprintf(
			"| [[%s]] | %s | %s | %d/%d (%s) | %d |",
			name, StatusLabel(fm["status"]), priority,
			done, total, epicPct(done, total), openTasks,
		))
	}

	return strings.Join(lines, "\n")
}

// RenderDependencies renders the dependencies section for all member projects.
func RenderDependencies(snap *state.Snapshot, _project string, vaultRoot string) string {
	var lines []string

	for _, name := range snap.Members {
		mainPath := fmt.Sprintf("%s/Projects/%s/%s.md", vaultRoot, name, name)
		section, _ := extractDependenciesSection(mainPath)
		lines = append(lines, fmt.Sprintf("### %s", name))
		lines = append(lines, "")
		if section != "" {
			lines = append(lines, section)
		} else {
			lines = append(lines, "_No `## Dependencies` section declared._")
		}
		lines = append(lines, "")
	}

	result := strings.Join(lines, "\n")
	return strings.TrimRight(result, "\n")
}

// extractDependenciesSection reads a project main file and extracts its
// ## Dependencies section body (content between ## Dependencies and next ## heading).
func extractDependenciesSection(mainFilePath string) (string, error) {
	data, err := os.ReadFile(mainFilePath)
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")

	// Find ## Dependencies header (at start of line)
	idx := findHeading(text, "Dependencies")
	if idx == -1 {
		return "", nil
	}

	// Find body: everything until next ## heading or end of file
	bodyStart := idx
	// Skip past the header line
	for bodyStart < len(text) && text[bodyStart] != '\n' {
		bodyStart++
	}
	bodyStart++ // skip newline

	bodyEnd := len(text)
	// Find next ## heading
	for i := bodyStart; i < len(text); i++ {
		if i+2 < len(text) && text[i] == '\n' && i+3 < len(text) && text[i+1] == '#' && text[i+2] == '#' {
			bodyEnd = i + 1
			break
		}
	}

	body := text[bodyStart:bodyEnd]
	// Strip trailing whitespace per line
	stripped := ""
	for _, line := range strings.Split(body, "\n") {
		stripped += strings.TrimRight(line, " \t") + "\n"
	}
	stripped = strings.TrimRight(stripped, "\n")

	return stripped, nil
}

func findHeading(text, name string) int {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.EqualFold(trimmed, "## "+name) {
			// Calculate byte offset
			offset := 0
			for j := 0; j < i; j++ {
				offset += len(lines[j]) + 1 // +1 for \n
			}
			return offset
		}
	}
	return -1
}

// ---------------------------------------------------------------- discovery

// DiscoverFiles finds all vault markdown files containing "po:begin" markers,
// excluding files in excluded directories and masking code spans.
func DiscoverFiles(vaultRoot string) ([]string, error) {
	var hits []string

	err := filepath.Walk(vaultRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil // skip problematic dirs
		}

		rel, err := filepath.Rel(vaultRoot, path)
		if err != nil {
			return nil
		}

		// Check excluded dirs
		parts := strings.Split(filepath.ToSlash(rel), string(filepath.Separator))
		for _, part := range parts[:len(parts)-1] { // skip filename
			if ExcludedDirs[part] {
				return filepath.SkipDir
			}
		}

		// Only process .md files
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(path), ".md") {
			return nil
		}

		// Read file
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(data)

		// Check masked
		masked := MaskMarkdownCode(text)
		if strings.Contains(masked, "po:begin") {
			rel, err := filepath.Rel(vaultRoot, path)
			if err == nil {
				hits = append(hits, filepath.ToSlash(rel))
			}
		}

		return nil
	})

	sort.Strings(hits)
	return hits, err
}

// ---------------------------------------------------------------- block parsing

// ParseBlocks finds marker blocks in text and returns parsed results with
// errors for malformed markers. Each result has either Attrs+Content or Error.
func ParseBlocks(text, fileLabel string) []ParseBlockResult {
	var blocks []ParseBlockResult
	masked := MaskMarkdownCode(text)
	matchedStarts := make(map[int]bool)

	// Find begin markers
	for _, match := range _beginRe.FindAllStringSubmatchIndex(masked, -1) {
		start := match[0]
		matchedStarts[start] = true

		// Extract attrs group — match[2:4] are start/end of {attrs}
		attrsStart := match[2]
		attrsEnd := match[3]
		attrsText := masked[attrsStart:attrsEnd]

		// Parse attributes
		attrMap := make(map[string]string)
		for _, am := range _attrRe.FindAllStringSubmatchIndex(attrsText, -1) {
			// FindAllStringSubmatchIndex lays out pairs as [whole, group1, group2, ...],
			// so the capture groups start at index 2 — not at index 1, which is the end
			// of the whole match and produced an inverted slice range.
			key := attrsText[am[2]:am[3]]
			val := attrsText[am[4]:am[5]]
			attrMap[key] = val
		}

		section := attrMap["section"]
		if !contains(SectionTypes, section) {
			blocks = append(blocks, ParseBlockResult{
				Error: fmt.Sprintf("MALFORMED po:begin: unknown section type '%s'", section),
			})
			continue
		}

		// Find matching end marker
		endRe := regexp.MustCompile(fmt.Sprintf(endReTpl, regexp.QuoteMeta(section)))
		endM := endRe.FindStringSubmatchIndex(masked[match[1]:])
		if endM != nil {
			endM[0] += match[1]
			endM[1] += match[1]
		}
		if endM == nil {
			blocks = append(blocks, ParseBlockResult{
				Error: fmt.Sprintf("missing po:end for section=%s", section),
			})
			continue
		}

		hash := strings.TrimPrefix(attrMap["hash"], "sha256:")

		blocks = append(blocks, ParseBlockResult{
			Attrs: BlockAttrs{
				Section:    section,
				Umbrella:   attrMap["umbrella"],
				Project:    attrMap["project"],
				StoredHash: hash,
				Generated:  attrMap["generated"],
				BeginSpan:  [2]int{match[0], match[1]},
				EndSpan:    [2]int{endM[0], endM[1]},
			},
			Content: text[match[1]:endM[0]],
		})
	}

	// Check for unmatched begin markers
	for _, m := range _markerStartRe.FindAllStringIndex(masked, -1) {
		if !matchedStarts[m[0]] {
			blocks = append(blocks, ParseBlockResult{
				Error: "MALFORMED po:begin marker",
			})
		}
	}

	return blocks
}

// ---------------------------------------------------------------- analysis

// Analyze scans the vault for marker blocks and returns drift results and errors.
func Analyze(vaultRoot, umbrella string) (*AnalyzeResult, error) {
	fileLabels, err := DiscoverFiles(vaultRoot)
	if err != nil {
		return nil, err
	}

	snap, err := state.BuildSnapshot(vaultRoot, umbrella)
	if err != nil {
		return nil, err
	}

	result := &AnalyzeResult{
		Results: []DriftResult{},
		Errors:  []ParseBlockResult{},
	}

	for _, fileLabel := range fileLabels {
		fullPath := filepath.Join(vaultRoot, fileLabel)
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		text := string(data)

		for _, block := range ParseBlocks(text, fileLabel) {
			if block.Error != "" {
				result.Errors = append(result.Errors, block)
				continue
			}

			currentHash := ContentHash(block.Content)
			handEdited := block.Attrs.StoredHash != "" && block.Attrs.StoredHash != currentHash

			// Generate fresh content
			fresh := renderSection(block.Attrs.Section, snap, block.Attrs.Project, vaultRoot)

			stale := NormalizeForHash(fresh) != NormalizeForHash(block.Content)

			result.Results = append(result.Results, DriftResult{
				File:        fileLabel,
				Section:     block.Attrs.Section,
				Project:     block.Attrs.Project,
				HandEdited:  handEdited,
				Stale:       stale,
				CurrentHash: currentHash,
				StoredHash:  block.Attrs.StoredHash,
				Fresh:       fresh,
				Current:     block.Content,
			})
		}
	}

	return result, nil
}

// renderSection dispatches to the appropriate renderer for a section type.
func renderSection(section string, snap *state.Snapshot, project, vaultRoot string) string {
	switch section {
	case "epic-table":
		return RenderEpicTable(snap, project)
	case "status-block":
		return RenderStatusBlock(snap, project)
	case "tracker-state":
		return RenderTrackerState(snap, project)
	case "portfolio-rollup":
		return RenderPortfolioRollup(snap, project)
	case "dependencies":
		return RenderDependencies(snap, project, vaultRoot)
	default:
		return ""
	}
}

// ---------------------------------------------------------------- rebuild

// RebuildFileText re-renders all blocks in a file. Returns the new text (LF),
// per-block reports, and whether a hand-edited block was refused.
func RebuildFileText(vaultRoot, fileLabel, umbrella string, force bool) (string, []BlockReport, bool) {
	fullPath := filepath.Join(vaultRoot, fileLabel)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return "", nil, false
	}
	text := string(data)

	snap, err := state.BuildSnapshot(vaultRoot, umbrella)
	if err != nil {
		return "", nil, false
	}

	blocks := ParseBlocks(text, fileLabel)
	var reports []BlockReport
	refused := false

	// Rebuild from end so spans stay valid
	for i := len(blocks) - 1; i >= 0; i-- {
		block := blocks[i]
		if block.Error != "" {
			continue
		}

		currentHash := ContentHash(block.Content)
		handEdited := block.Attrs.StoredHash != "" && block.Attrs.StoredHash != currentHash

		if handEdited && !force {
			reports = append(reports, BlockReport{
				File:    fileLabel,
				Section: block.Attrs.Section,
				Action:  "REFUSED (hand-edited; use --force)",
			})
			refused = true
			continue
		}

		fresh := renderSection(block.Attrs.Section, snap, block.Attrs.Project, vaultRoot)
		changed := NormalizeForHash(fresh) != NormalizeForHash(block.Content)
		newHash := ContentHash(fresh)
		today := time.Now().Format("2006-01-02")
		generated := block.Attrs.Generated
		if changed || generated == "" {
			generated = today
		}

		attrs := fmt.Sprintf("section=%s umbrella=%s", block.Attrs.Section, block.Attrs.Umbrella)
		if block.Attrs.Project != "" {
			attrs += fmt.Sprintf(" project=%s", block.Attrs.Project)
		}
		attrs += fmt.Sprintf(" hash=sha256:%s generated=%s", newHash, generated)

		beginLine := fmt.Sprintf("<!-- po:begin %s -->", attrs)
		endLine := fmt.Sprintf("<!-- po:end section=%s -->", block.Attrs.Section)
		replacement := beginLine + "\n\n" + fresh + "\n\n" + endLine

		// Rebuild text
		before := text[:block.Attrs.BeginSpan[0]]
		after := text[block.Attrs.EndSpan[1]:]
		text = before + replacement + after

		action := "unchanged"
		if changed {
			action = "updated"
		}
		reports = append(reports, BlockReport{
			File:    fileLabel,
			Section: block.Attrs.Section,
			Action:  action,
		})
	}

	return text, reports, refused
}

// WritePreservingEOL writes new text to a file, preserving the original line-ending style.
// Returns true if the file was actually written.
func WritePreservingEOL(filePath, newTextLF string) bool {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false
	}

	original := string(data)
	usesCRLF := strings.Count(original, "\r\n") > strings.Count(original, "\n")-strings.Count(original, "\r\n")
	out := newTextLF
	if usesCRLF {
		out = strings.ReplaceAll(newTextLF, "\n", "\r\n")
	}

	if out == original {
		return false
	}

	return os.WriteFile(filePath, []byte(out), 0644) == nil
}

// ---------------------------------------------------------------- CLI

// CheckMode handles --check and --diff modes. Returns exit code.
func CheckMode(vaultRoot, umbrella string, showDiff bool, format string) int {
	result, err := Analyze(vaultRoot, umbrella)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}

	// Collect drift
	var drift []DriftResult
	for _, r := range result.Results {
		if r.HandEdited || r.Stale {
			drift = append(drift, r)
		}
	}

	if showDiff {
		for _, r := range drift {
			fmt.Printf("--- %s :: section=%s (hand_edited=%v, stale=%v)\n",
				r.File, r.Section, r.HandEdited, r.Stale)
			// Print unified diff
			curLines := strings.Split(NormalizeForHash(r.Current), "\n")
			freshLines := strings.Split(NormalizeForHash(r.Fresh), "\n")
			for _, line := range unifiedDiff(curLines, freshLines, "current", "fresh") {
				fmt.Println(line)
			}
			fmt.Println()
		}
	} else if format == "json" {
		// Simplified JSON output (no json import dependency)
		fmt.Print(`{`)
		fmt.Printf(`"blocks":%d,`, len(result.Results))
		fmt.Print(`"drift":[`)
		for i, d := range drift {
			if i > 0 {
				fmt.Print(",")
			}
			fmt.Print(`{"file":"` + d.File + `","section":"` + d.Section + `","project":"` + d.Project + `","hand_edited":` + strconv.FormatBool(d.HandEdited) + `,"stale":` + strconv.FormatBool(d.Stale) + `}`)
		}
		fmt.Print(`],`)
		fmt.Print(`"errors":[`)
		for i, e := range result.Errors {
			if i > 0 {
				fmt.Print(",")
			}
			fmt.Print(`{"file":"` + e.Error + `"}`)
		}
		fmt.Println(`}`)
	} else {
		fmt.Printf("Scanned %d generated section(s).\n", len(result.Results))
		for _, e := range result.Errors {
			fmt.Printf("  ERROR %s: %s\n", fileLabelForError(e), e.Error)
		}
		if len(drift) == 0 && len(result.Errors) == 0 {
			fmt.Println("In sync -- no drift.")
		}
		for _, r := range drift {
			kind := "HAND-EDITED"
			if !r.HandEdited {
				kind = "stale"
			}
			fmt.Printf("  %s: %s :: section=%s\n", kind, r.File, r.Section)
		}
	}

	if len(drift) > 0 || len(result.Errors) > 0 {
		return 1
	}
	return 0
}

func fileLabelForError(e ParseBlockResult) string {
	// ParseBlockResult may not have a file field from inline errors; return placeholder
	return "?"
}

func unifiedDiff(a, b []string, labelA, labelB string) []string {
	var diff []string
	for i := 0; i < len(a) || i < len(b); i++ {
		if i >= len(a) {
			diff = append(diff, "+ "+b[i])
		} else if i >= len(b) {
			diff = append(diff, "- "+a[i])
		} else if a[i] != b[i] {
			diff = append(diff, "- "+a[i])
			diff = append(diff, "+ "+b[i])
		}
	}
	return diff
}

// RenderMode handles --render mode. Returns exit code.
func RenderMode(vaultRoot, umbrella string, apply, force bool, fileLabels []string) int {
	// Build snapshot once
	_, err := state.BuildSnapshot(vaultRoot, umbrella)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}

	anyRefused := false
	anyChanges := false

	for _, fileLabel := range fileLabels {
		newText, reports, refused := RebuildFileText(vaultRoot, fileLabel, umbrella, force)
		anyRefused = anyRefused || refused
		for _, r := range reports {
			fmt.Printf("  %s: %s :: section=%s\n", r.Action, r.File, r.Section)
			if r.Action == "updated" {
				anyChanges = true
			}
		}
		if anyChanges && apply {
			WritePreservingEOL(filepath.Join(vaultRoot, fileLabel), newText)
		}
	}

	if !apply {
		if anyChanges {
			fmt.Println("(dry-run -- pass --apply to write)")
		} else {
			fmt.Println("Nothing to update (dry-run).")
		}
	}

	if anyRefused {
		return 1
	}
	return 0
}

// ---------------------------------------------------------------- report operation

// BuildReportInput builds the deterministic, read-only v1 report input envelope.
func BuildReportInput(vaultRoot, umbrella string) (map[string]interface{}, error) {
	snap, err := state.BuildSnapshot(vaultRoot, umbrella)
	if err != nil {
		return nil, err
	}

	analysis, err := Analyze(vaultRoot, umbrella)
	if err != nil {
		return nil, err
	}

	// Drift evidence
	var drift []map[string]interface{}
	for _, row := range analysis.Results {
		if row.HandEdited || row.Stale {
			drift = append(drift, map[string]interface{}{
				"file":        row.File,
				"section":     row.Section,
				"project":     row.Project,
				"hand_edited": row.HandEdited,
				"stale":       row.Stale,
			})
		}
	}

	driftEvidence := map[string]interface{}{
		"blocks_scanned": len(analysis.Results),
		"findings":       drift,
		"errors":         analysis.Errors,
	}

	// Source hashes
	umbrellasPath := fmt.Sprintf("%s/Projects/_Portfolio/umbrellas.yml", vaultRoot)
	prioritiesPath := fmt.Sprintf("%s/Projects/_Portfolio/priorities.md", vaultRoot)

	sourceHashes := map[string]interface{}{
		"umbrellas": map[string]interface{}{
			"path":   "Projects/_Portfolio/umbrellas.yml",
			"sha256": fileHash(umbrellasPath),
		},
		"priorities": map[string]interface{}{
			"path":   "Projects/_Portfolio/priorities.md",
			"sha256": fileHash(prioritiesPath),
		},
	}

	return map[string]interface{}{
		"operation": "product-owner-report",
		"version":   "v1",
		"umbrella":  umbrella,
		"read_only": true,
		"snapshot":  snap,
		"drift":     driftEvidence,
		"evidence": map[string]interface{}{
			"snapshot_hash": jsonHash(snap),
			"drift_hash":    jsonHash(driftEvidence),
			"source_hashes": sourceHashes,
		},
	}, nil
}

func jsonHash(value interface{}) string {
	// Serialize as sorted JSON for hashing
	data, err := jsonEncodeSorted(value)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h[:])
}

func fileHash(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h[:])
}

// jsonEncodeSorted serializes v to canonical JSON (sorted keys, no trailing newline).
func jsonEncodeSorted(v interface{}) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
