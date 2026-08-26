// Package render implements the content assembly pipeline for the ASI installer.
//
// Each generated file is assembled from three sources in priority order:
//  1. resolved body — catalog/resolved/{target}/... if present
//  2. master body — catalog/agents/{id}.md or catalog/skills/{id}/SKILL.md
//  3. generated fallback — synthetic body from metadata
//
// Frontmatter comes from catalog/overrides/{target}/... else derived from
// agents.json toolMappings.
package render

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/track"
)

// --- Data types ---

// Agent and Skill are the catalog registry types (single source of truth in
// internal/catalog); render works directly on them per the port contract.
type Agent = catalog.Agent

// Skill aliases catalog.Skill; see Agent.
type Skill = catalog.Skill

// Catalog and Asset types have been removed to eliminate duplication.
// Use catalog.Catalog (internal/catalog) for the full catalog model,
// and track.Asset (internal/track) for installed-asset records.

// --- Frontmatter helpers ---

// _extractFrontmatterBlock returns the YAML block between --- delimiters, or nil.
func extractFrontmatterBlock(text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.Join(lines[1:i], "\n")
		}
	}
	return ""
}

// ExtractFrontmatterBlock returns the YAML block between the leading --- delimiters of
// text, or "" when text carries no frontmatter.
//
// It exists so tooling that needs to read an agent's *effective* frontmatter (e.g. the
// agent-authoring lint) can parse RenderAgent's output with LoadFrontmatterFields instead
// of re-deriving the override/modelHints precedence itself - the same reason CatalogModel
// is exported.
func ExtractFrontmatterBlock(text string) string {
	return extractFrontmatterBlock(text)
}

// loadFrontmatterFields parses a YAML frontmatter block into key-value pairs.
func LoadFrontmatterFields(block string) map[string]string {
	fields := make(map[string]string)
	lines := strings.Split(block, "\n")
	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}
		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) || !strings.Contains(line, ":") {
			i++
			continue
		}
		colon := strings.Index(line, ":")
		key := strings.TrimSpace(line[:colon])
		rawValue := strings.TrimSpace(line[colon+1:])
		// Check for block scalar indicators
		if rawValue == ">" || rawValue == ">-" || rawValue == "|" || rawValue == "|-" {
			// YAML block scalar -- consume indented continuation lines
			blockLines := []string{}
			i++
			for i < len(lines) {
				nextLine := lines[i]
				if strings.HasPrefix(nextLine, " ") || strings.HasPrefix(nextLine, "\t") || strings.TrimSpace(nextLine) == "" {
					blockLines = append(blockLines, nextLine)
					i++
				} else {
					break
				}
			}
			// Strip common leading indentation (YAML block scalar rule)
			minIndent := -1
			for _, bl := range blockLines {
				if strings.TrimSpace(bl) == "" {
					continue
				}
				indent := 0
				for _, ch := range bl {
					if ch == ' ' || ch == '\t' {
						indent++
					} else {
						break
					}
				}
				if minIndent == -1 || indent < minIndent {
					minIndent = indent
				}
			}
			for j, bl := range blockLines {
				if minIndent > 0 && len(bl) > minIndent {
					blockLines[j] = bl[minIndent:]
				}
			}
			joined := strings.Join(blockLines, "\n")
			switch rawValue {
			case ">":
				joined = strings.TrimSpace(joined)
				joined = strings.ReplaceAll(joined, "\n", " ")
			case ">-":
				joined = strings.TrimSpace(joined)
				joined = strings.ReplaceAll(joined, "\n", " ")
			case "|":
				joined = strings.TrimRight(joined, "\n")
			case "|-":
				joined = strings.TrimRight(joined, "\n")
			}
			fields[key] = joined
			continue
		} else if rawValue != "" {
			fields[key] = rawValue
			i++
			continue
		}
		// Multi-line block value (empty rawValue)
		blockLines := []string{}
		i++
		for i < len(lines) {
			nextLine := lines[i]
			if strings.HasPrefix(nextLine, " ") || strings.HasPrefix(nextLine, "\t") || strings.TrimSpace(nextLine) == "" {
				blockLines = append(blockLines, nextLine)
				i++
			} else {
				break
			}
		}
		fields[key] = strings.Join(blockLines, "\n")
	}
	return fields
}

// renderFrontmatter produces a YAML frontmatter block from a map of fields.
func renderFrontmatter(fields map[string]any) string {
	var sb strings.Builder
	sb.WriteString("---\n")
	// Sort keys for determinism
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := fields[k]
		switch val := v.(type) {
		case string:
			// Mirror the Python _render_frontmatter: scalars are emitted raw
			// (no quoting); multi-line strings become a bare key followed by
			// the raw lines.
			if strings.Contains(val, "\n") {
				sb.WriteString(k + ":\n")
				for _, line := range strings.Split(val, "\n") {
					sb.WriteString(line + "\n")
				}
			} else {
				fmt.Fprintf(&sb, "%s: %s\n", k, val)
			}
		case []string:
			sb.WriteString(k + ": " + JSONEncodeStringArray(val) + "\n")
		case []any:
			sb.WriteString(k + ": " + jsonEncodeSlice(val) + "\n")
		case map[string]any:
			sb.WriteString(k + ": " + jsonEncodeMap(val) + "\n")
		case any:
			if val != nil {
				sb.WriteString(k + ": " + jsonEncodeAny(val) + "\n")
			}
		}
	}
	sb.WriteString("---")
	return sb.String()
}

// jsonEncodeStringArray renders a PowerShell-style string array for frontmatter.
func JSONEncodeStringArray(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	var parts []string
	for _, item := range items {
		escaped := strings.ReplaceAll(item, "\\", "\\\\")
		escaped = strings.ReplaceAll(escaped, "'", "''")
		parts = append(parts, "'"+escaped+"'")
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// jsonEncodeSlice renders a Go []any as JSON.
func jsonEncodeSlice(v []any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// jsonEncodeMap renders a Go map[string]any as JSON.
func jsonEncodeMap(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// jsonEncodeAny renders a scalar value as a JSON string.
func jsonEncodeAny(v any) string {
	s := fmt.Sprintf("%v", v)
	b, _ := json.Marshal(s)
	return string(b)
}

// --- Body helpers ---

const _openaiDefaultModel = "gpt-5"

// quoteTOMLString formats v as a string and returns a valid TOML basic string
// literal. It mirrors the Python _quote_toml_string which uses json.dumps:
// json.Marshal escapes ", \, and control characters identically.
func quoteTOMLString(v any) string {
	b, err := json.Marshal(fmt.Sprintf("%v", v))
	if err != nil {
		// Should never happen for a formatted string.
		return `""`
	}
	// json.Marshal wraps in double quotes; strip them for TOML interpolation.
	return string(b[1 : len(b)-1])
}

func normalizeMarkdownBody(text string) string {
	stripped := stripFrontmatter(text)
	stripped = strings.TrimSpace(stripped)
	if stripped == "" {
		return ""
	}
	return stripped + "\n"
}

func stripFrontmatter(text string) string {
	if strings.HasPrefix(text, "---") {
		lines := strings.Split(text, "\n")
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				rest := strings.Join(lines[i+1:], "\n")
				// Strip leading newline
				rest = strings.TrimPrefix(rest, "\n")
				return rest
			}
		}
	}
	return text
}

// agentFilename returns the output filename for an agent on a given target.
func agentFilename(a Agent, target string) string {
	switch target {
	case "copilot":
		return a.DisplayName + ".agent.md"
	case "openai":
		return a.ID + ".toml"
	case "agnostic":
		return a.ID + ".md"
	}
	if a.Filename != "" {
		return a.Filename
	}
	return a.ID + ".md"
}

// agentSourceFilename returns the source filename used for resolved-body lookup.
func agentSourceFilename(a Agent, target string) string {
	if target == "copilot" {
		return a.DisplayName + ".md"
	}
	return a.ID + ".md"
}

// loadAgentBody returns the normalized body for an agent.
func loadAgentBody(a Agent, target string, catalogRoot string) string {
	// Check resolved body first
	resolvedPath := filepath.Join(catalogRoot, "resolved", target, "agents", agentSourceFilename(a, target))
	if data, err := os.ReadFile(resolvedPath); err == nil {
		return normalizeMarkdownBody(string(data))
	}

	// Fall back to master body
	masterPath := filepath.Join(catalogRoot, "agents", a.ID+".md")
	if data, err := os.ReadFile(masterPath); err == nil {
		return normalizeMarkdownBody(string(data))
	}

	// Generated fallback
	return generatedAgentBody(a)
}

// loadAgentTrailingNotes returns any target-specific trailing notes.
func loadAgentTrailingNotes(a Agent, target string, catalogRoot string) string {
	// If resolved body exists, no trailing notes
	resolvedPath := filepath.Join(catalogRoot, "resolved", target, "agents", agentSourceFilename(a, target))
	if _, err := os.Stat(resolvedPath); err == nil {
		return ""
	}

	if target == "openai" {
		return generatedOpenAINotes()
	}
	if target == "gemini" {
		return generatedGeminiNotes()
	}
	return ""
}

// generatedAgentBody produces a synthetic agent body.
func generatedAgentBody(a Agent) string {
	displayName := a.DisplayName
	if displayName == "" {
		displayName = a.ID
	}
	domains := joinStrings(a.ProjectDomains, ", ")
	if domains == "" {
		domains = "General"
	}
	skills := joinStrings(a.Skills, ", ")
	if skills == "" {
		skills = "None listed"
	}
	return fmt.Sprintf(`You are the %s agent.

## Focus

%s

## Project Domains

%s

## Recommended Skills

%s

## Operating Pattern

1. Collect context from relevant architecture, ADR, and standards documents.
2. Identify constraints and dependencies before proposing changes.
3. Prefer minimal, testable changes with explicit validation steps.
4. Document assumptions and compatibility caveats when they exist.
`, displayName, a.Description, domains, skills)
}

// generatedOpenAINotes returns the default Codex target notes.
func generatedOpenAINotes() string {
	return `## Codex Target Notes

1. Prefer concrete implementation details over generic planning language.
2. Keep validation explicit and scoped to the files you changed.
3. Call out generated-file implications before editing targets.
`
}

// generatedGeminiNotes returns the default Gemini notes.
func generatedGeminiNotes() string {
	return `## Gemini Notes

- Generated profile for Gemini CLI-style workflows.
- Validate runtime feature parity before production use.
`
}

// masterSkillPaths returns the canonical master skill file paths.
func masterSkillPaths(skillID string, catalogRoot string) []string {
	return []string{
		filepath.Join(catalogRoot, "skills", skillID, "SKILL.md"),
		filepath.Join(catalogRoot, "skills", skillID+".md"),
	}
}

// loadSkillBody returns the normalized body for a skill.
func loadSkillBody(s Skill, target string, catalogRoot string) string {
	// Check resolved body first
	resolvedPath := filepath.Join(catalogRoot, "resolved", target, "skills", s.ID+".md")
	if data, err := os.ReadFile(resolvedPath); err == nil {
		return normalizeMarkdownBody(string(data))
	}

	// Check master paths
	for _, p := range masterSkillPaths(s.ID, catalogRoot) {
		if data, err := os.ReadFile(p); err == nil {
			return normalizeMarkdownBody(string(data))
		}
	}

	return generatedSkillBody(s)
}

// generatedSkillBody produces a synthetic skill body.
func generatedSkillBody(s Skill) string {
	domains := joinStrings(s.ProjectDomains, ", ")
	if domains == "" {
		domains = "General"
	}
	return fmt.Sprintf(`# %s

## Purpose

%s

## Applies To

%s

## Workflow

1. Confirm request intent and boundaries.
2. Gather only the required context and constraints.
3. Apply repeatable steps aligned to project standards.
4. Validate outputs with targeted checks before completion.
`, s.ID, s.Description, domains)
}

// --- Content composition ---

// composeRenderedContent assembles frontmatter, category block, body, and trailing notes.
func composeRenderedContent(frontmatter, categoryBlock, body, trailingNotes string) string {
	var sections []string
	sections = append(sections, strings.TrimRight(frontmatter, "\n"))
	if strings.TrimSpace(categoryBlock) != "" {
		sections = append(sections, strings.TrimSpace(categoryBlock))
	}
	if strings.TrimSpace(body) != "" {
		sections = append(sections, strings.TrimSpace(body))
	}
	if strings.TrimSpace(trailingNotes) != "" {
		sections = append(sections, strings.TrimSpace(trailingNotes))
	}
	return strings.Join(sections, "\n\n") + "\n"
}

// composeOpenAIDeveloperInstructions assembles category block + body + trailing notes for OpenAI.
func composeOpenAIDeveloperInstructions(categoryBlock, body, trailingNotes string) string {
	var sections []string
	if strings.TrimSpace(categoryBlock) != "" {
		sections = append(sections, strings.TrimSpace(categoryBlock))
	}
	if strings.TrimSpace(body) != "" {
		sections = append(sections, strings.TrimSpace(body))
	}
	if strings.TrimSpace(trailingNotes) != "" {
		sections = append(sections, strings.TrimSpace(trailingNotes))
	}
	result := strings.Join(sections, "\n\n")
	if result == "" {
		return "\n"
	}
	return result + "\n"
}

// selectedCatalogSpecs resolves the requested category ids against the
// catalog's resolved category map (claudeInjection defaults already applied).
func selectedCatalogSpecs(catalogRoot string, categories []string) []catalog.CategorySpec {
	specs, err := catalog.LoadCategories(catalogRoot)
	if err != nil {
		return nil
	}
	var selected []catalog.CategorySpec
	for _, id := range categories {
		if s, ok := specs[strings.ToLower(id)]; ok {
			selected = append(selected, s)
		}
	}
	return selected
}

// renderCategoryBlock renders the concatenated category fragments.
func renderCategoryBlock(root string, categories []string) string {
	if len(categories) == 0 {
		return ""
	}
	var rendered []string
	for _, spec := range selectedCatalogSpecs(root, categories) {
		if spec.Fragment == "" {
			continue
		}
		fragmentPath := filepath.Join(root, spec.Fragment)
		data, err := os.ReadFile(fragmentPath)
		if err != nil {
			continue
		}
		fragment := normalizeMarkdownBody(string(data))
		if fragment != "" {
			rendered = append(rendered, strings.TrimRight(fragment, "\n"))
		}
	}
	if len(rendered) == 0 {
		return ""
	}
	return strings.Join(rendered, "\n\n") + "\n"
}

// renderCategoryBlockForTarget is the target-aware variant; injection rules
// (incl. the claudeInjection resolved default) come from internal/catalog.
func renderCategoryBlockForTarget(root string, categories []string, target string) string {
	if len(categories) == 0 {
		return ""
	}
	selected := selectedCatalogSpecs(root, categories)
	if !catalog.ShouldInjectForTarget(target, selected) {
		return ""
	}
	return renderCategoryBlock(root, categories)
}

// --- Skill resource copying ---

var skillResourceIgnoredDirs = map[string]bool{
	".mypy_cache":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
	"__pycache__":   true,
	"node_modules":  true,
}

// CopySkillResources copies non-SKILL sidecar resources for a skill.
func CopySkillResources(skillID, root, destDir, target string, dryRun bool) ([]track.Asset, error) {
	sourceDir := filepath.Join(root, "skills", skillID)
	info, err := os.Stat(sourceDir)
	if err != nil || !info.IsDir() {
		return nil, nil
	}

	var installed []track.Asset
	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.Name() == "SKILL.md" {
			continue
		}
		if entry.IsDir() && skillResourceIgnoredDirs[entry.Name()] {
			continue
		}

		sourcePath := filepath.Join(sourceDir, entry.Name())
		targetPath := filepath.Join(destDir, entry.Name())

		// Mirror the Python installer: a sidecar directory is recorded as a
		// single installed asset (its contents are copied recursively below).
		installed = append(installed, track.Asset{
			Type:   "skill-resource",
			ID:     skillID,
			Target: target,
			Path:   targetPath,
		})

		if dryRun {
			continue
		}

		if entry.IsDir() {
			if err := copyTree(sourcePath, targetPath, nil); err != nil {
				return nil, err
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
				return nil, err
			}
			data, err := os.ReadFile(sourcePath)
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(targetPath, data, 0644); err != nil {
				return nil, err
			}
		}
	}
	return installed, nil
}

// copyTree copies a directory tree, skipping ignored dirs.
func copyTree(src, dst string, ignored map[string]bool) error {
	if ignored == nil {
		ignored = skillResourceIgnoredDirs
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	for _, entry := range entries {
		if ignored[entry.Name()] {
			continue
		}
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyTree(srcPath, dstPath, ignored); err != nil {
				return err
			}
		} else {
			data, err := os.ReadFile(srcPath)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(dstPath, data, 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

// --- Skill field normalization ---

var skillFieldAliases = map[string]string{
	"allowedTools": "allowed-tools",
}

func normalizeSkillFields(fields map[string]string) map[string]string {
	normalized := make(map[string]string, len(fields))
	for k, v := range fields {
		if alias, ok := skillFieldAliases[k]; ok {
			normalized[alias] = v
		} else {
			normalized[k] = v
		}
	}
	return normalized
}

// normalizeAllowedTools converts the common YAML list form used by catalog
// skills into the Agent Skills spec's space-separated string form. The field
// is capability metadata (not a security boundary), but preserving it lets
// compatible hosts make better skill/tool selection decisions.
func normalizeAllowedTools(value string) string {
	var tools []string
	for _, line := range strings.Split(value, "\n") {
		item := strings.TrimSpace(line)
		item = strings.TrimPrefix(item, "-")
		item = strings.TrimSpace(item)
		item = strings.Trim(item, "\"'")
		if item != "" {
			tools = append(tools, item)
		}
	}
	if len(tools) > 0 {
		return strings.Join(tools, " ")
	}
	return strings.TrimSpace(strings.Trim(value, "\"'"))
}

func loadSkillAllowedTools(s Skill, target string, catalogRoot string) string {
	resolvedPath := filepath.Join(catalogRoot, "resolved", target, "skills", s.ID+".md")
	paths := []string{resolvedPath}
	paths = append(paths, masterSkillPaths(s.ID, catalogRoot)...)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		block := extractFrontmatterBlock(string(data))
		if block == "" {
			continue
		}
		if value := LoadFrontmatterFields(block)["allowed-tools"]; value != "" {
			return normalizeAllowedTools(value)
		}
	}
	return ""
}

var skillOptionalFields = []string{
	"license",
	"compatibility",
	"metadata",
	"allowed-tools",
}

// --- Public API ---

// Options carries render-time inputs that come from outside the catalog.
//
// The zero value reproduces pure-catalog behavior, so callers that have no
// local layer to apply can keep using RenderAgent.
type Options struct {
	// ModelOverrides maps an agent ID to a model that outranks every catalog
	// source (override frontmatter and modelHints alike). It is populated by
	// the CLI from the machine-local override layer plus any --agent-model
	// flags; see internal/agentmodel.
	ModelOverrides map[string]string
}

// Catalog model sources, as reported by CatalogModel.
const (
	CatalogModelSourceOverride   = "catalog.override"
	CatalogModelSourceModelHints = "catalog.modelHints"
	CatalogModelSourceNone       = "none"
)

// CatalogModel reports the model an agent would render with from catalog
// sources alone, and which source supplied it. It exists so tooling that
// explains an agent's effective model (e.g. `asi agent show-model`) reuses the
// renderer's own precedence instead of re-deriving it.
func CatalogModel(a Agent, target string, root string) (model string, source string) {
	overridePath := filepath.Join(root, "overrides", target, "agents", agentSourceFilename(a, target))
	if data, err := os.ReadFile(overridePath); err == nil {
		if block := extractFrontmatterBlock(string(data)); block != "" {
			fields := LoadFrontmatterFields(block)
			key := "model"
			if target == "gemini" {
				key = "modelHint"
			}
			if m, ok := fields[key]; ok {
				// Frontmatter values may be YAML-quoted (model: "gpt-5").
				if v := strings.Trim(strings.TrimSpace(m), `"'`); v != "" {
					return v, CatalogModelSourceOverride
				}
			}
		}
	}
	if a.ModelHints != nil {
		if m, ok := a.ModelHints[target]; ok {
			if s := strings.TrimSpace(fmt.Sprint(m)); s != "" {
				return s, CatalogModelSourceModelHints
			}
		}
	}
	return "", CatalogModelSourceNone
}

// RenderAgent produces the rendered content and filename for an agent on a
// target, using catalog sources only.
func RenderAgent(a Agent, target string, root string, categories []string) (string, string, error) {
	return RenderAgentWithOptions(a, target, root, categories, Options{})
}

// RenderAgentWithOptions is RenderAgent with an out-of-catalog override layer
// applied on top.
func RenderAgentWithOptions(a Agent, target string, root string, categories []string, opts Options) (string, string, error) {
	fields := map[string]any{
		"name":        a.ID,
		"description": a.Description,
	}

	// Load override frontmatter
	overridePath := filepath.Join(root, "overrides", target, "agents", agentSourceFilename(a, target))
	overrideFields := LoadFrontmatterFields("")
	if data, err := os.ReadFile(overridePath); err == nil {
		block := extractFrontmatterBlock(string(data))
		if block != "" {
			overrideFields = LoadFrontmatterFields(block)
		}
	}

	selectedCategories := categories
	if selectedCategories == nil {
		selectedCategories = []string{}
	}
	categoryBlock := renderCategoryBlockForTarget(root, selectedCategories, target)

	if target == "openai" {
		content, _, _ := renderOpenAIAgentConfig(a, root, target, overrideFields, categoryBlock, opts)
		return content, agentFilename(a, target), nil
	}

	// Model selection, highest priority first: the out-of-catalog override
	// layer, then target-specific override frontmatter, then modelHints.
	if model, ok := opts.ModelOverrides[a.ID]; ok && strings.TrimSpace(model) != "" {
		if target == "gemini" {
			fields["modelHint"] = strings.TrimSpace(model)
		} else {
			fields["model"] = strings.TrimSpace(model)
		}
	} else if model, ok := overrideFields["model"]; ok {
		fields["model"] = model
	} else if a.ModelHints != nil {
		switch target {
		case "claude":
			if m, ok := a.ModelHints["claude"]; ok {
				fields["model"] = fmt.Sprint(m)
			}
		case "gemini":
			if m, ok := a.ModelHints["gemini"]; ok {
				fields["modelHint"] = fmt.Sprint(m)
			}
		}
	}

	if target == "claude" {
		if tools, ok := overrideFields["tools"]; ok {
			fields["tools"] = tools
		} else if a.ToolMappings != nil {
			if t, ok := a.ToolMappings["claudeTools"]; ok {
				fields["tools"] = t
			}
		}
	}
	if target == "copilot" {
		if tools, ok := overrideFields["tools"]; ok {
			fields["tools"] = tools
		} else if a.ToolMappings != nil {
			if t, ok := a.ToolMappings["copilotTools"]; ok {
				switch tv := t.(type) {
				case string:
					fields["tools"] = JSONEncodeStringArray(strings.Split(tv, ", "))
				case []any:
					items := make([]string, 0, len(tv))
					for _, it := range tv {
						items = append(items, fmt.Sprint(it))
					}
					fields["tools"] = JSONEncodeStringArray(items)
				}
			}
		}
	}
	if target == "gemini" {
		// Do not let the catalog's modelHint clobber the override layer, which
		// already wrote fields["modelHint"] above.
		if _, overridden := opts.ModelOverrides[a.ID]; !overridden {
			if mh, ok := overrideFields["modelHint"]; ok {
				fields["modelHint"] = mh
			}
		}
	}

	if len(a.Runtime) > 0 {
		fields["runtime"] = a.Runtime
	}

	body := loadAgentBody(a, target, root)
	trailingNotes := loadAgentTrailingNotes(a, target, root)

	content := composeRenderedContent(
		renderFrontmatter(fields),
		categoryBlock,
		body,
		trailingNotes,
	)
	return content, agentFilename(a, target), nil
}

// renderOpenAIAgentConfig produces a TOML config for the OpenAI target.
func renderOpenAIAgentConfig(a Agent, root, target string, overrideFields map[string]string, categoryBlock string, opts Options) (string, string, error) {
	// Extract model
	model := _openaiDefaultModel
	if mh := a.ModelHints; mh != nil {
		if m, ok := mh["openai"]; ok {
			model = fmt.Sprint(m)
		}
	}
	// Override takes priority
	if m, ok := overrideFields["model"]; ok {
		model = m
	} else if m, ok := overrideFields["modelHint"]; ok {
		model = m
	}
	// The out-of-catalog override layer outranks every catalog source.
	if m, ok := opts.ModelOverrides[a.ID]; ok && strings.TrimSpace(m) != "" {
		model = strings.TrimSpace(m)
	}

	// Developer instructions
	body := loadAgentBody(a, "openai", root)
	trailingNotes := loadAgentTrailingNotes(a, "openai", root)
	developerInstructions := composeOpenAIDeveloperInstructions(categoryBlock, body, trailingNotes)

	var sb strings.Builder
	sb.WriteString("name = \"" + quoteTOMLString(a.ID) + "\"\n")
	sb.WriteString("description = \"" + quoteTOMLString(a.Description) + "\"\n")
	if model != "" {
		sb.WriteString("model = \"" + quoteTOMLString(model) + "\"\n")
	}
	displayName := strings.TrimSpace(a.DisplayName)
	if displayName != "" && displayName != a.ID && isValidOpenAINickname(displayName) {
		sb.WriteString("nickname_candidates = [\"" + quoteTOMLString(displayName) + "\"]\n")
	}
	if m, ok := overrideFields["model_reasoning_effort"]; ok {
		sb.WriteString("model_reasoning_effort = \"" + quoteTOMLString(m) + "\"\n")
	}
	if m, ok := overrideFields["sandbox_mode"]; ok {
		sb.WriteString("sandbox_mode = \"" + quoteTOMLString(m) + "\"\n")
	}
	sb.WriteString("developer_instructions = \"" + quoteTOMLString(developerInstructions) + "\"")
	return sb.String(), agentFilename(a, target), nil
}

// isValidOpenAINickname checks the allowed character set for OpenAI nickname.
func isValidOpenAINickname(value string) bool {
	for _, r := range value {
		if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != ' ' && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return len(value) > 0
}

// RenderSkill produces the rendered content for a skill on a target.
func RenderSkill(s Skill, target string, root string, categories []string) (string, error) {
	fields := map[string]any{
		"name":        s.ID,
		"description": s.Description,
	}

	// Add optional fields
	for _, key := range skillOptionalFields {
		switch key {
		case "license":
			if s.License != nil {
				fields["license"] = s.License
			}
		case "compatibility":
			if s.Compatibility != nil {
				fields["compatibility"] = s.Compatibility
			}
		case "metadata":
			if s.Metadata != nil {
				fields["metadata"] = s.Metadata
			}
		case "allowed-tools":
			if s.AllowedTools != nil {
				fields["allowed-tools"] = s.AllowedTools
			}
		}
	}
	if allowedTools := loadSkillAllowedTools(s, target, root); allowedTools != "" {
		fields["allowed-tools"] = allowedTools
	}

	// Load override
	overridePath := filepath.Join(root, "overrides", target, "skills", s.ID+".md")
	overrideFields := make(map[string]string)
	if data, err := os.ReadFile(overridePath); err == nil {
		block := extractFrontmatterBlock(string(data))
		if block != "" {
			overrideFields = normalizeSkillFields(LoadFrontmatterFields(block))
		}
	}
	for _, key := range skillOptionalFields {
		if v, ok := overrideFields[key]; ok {
			if key == "allowed-tools" {
				fields[key] = normalizeAllowedTools(v)
			} else {
				fields[key] = v
			}
		}
	}

	selectedCategories := categories
	if selectedCategories == nil {
		selectedCategories = []string{}
	}
	categoryBlock := renderCategoryBlockForTarget(root, selectedCategories, target)
	body := loadSkillBody(s, target, root)

	content := composeRenderedContent(
		renderFrontmatter(fields),
		categoryBlock,
		body,
		"",
	)
	return content, nil
}

// SyncTarget generates target assets for the given target using catalog
// sources only.
func SyncTarget(target string, agents []Agent, skills []Skill, root string, categories []string, dryRun bool) error {
	return SyncTargetWithOptions(target, agents, skills, root, categories, dryRun, Options{})
}

// SyncTargetWithOptions is SyncTarget with an out-of-catalog override layer
// applied on top.
func SyncTargetWithOptions(target string, agents []Agent, skills []Skill, root string, categories []string, dryRun bool, opts Options) error {
	if agents == nil && skills == nil {
		c, err := catalog.Load(root)
		if err != nil {
			return fmt.Errorf("load catalog: %w", err)
		}
		agents, skills = c.Agents, c.Skills
	}
	targetDir := filepath.Join(root, "targets", target)
	agentsDir := filepath.Join(targetDir, "agents")
	skillsDir := filepath.Join(targetDir, "skills")
	selectedCategories := categories
	if selectedCategories == nil {
		selectedCategories = []string{}
	}

	if !dryRun {
		if _, err := os.Stat(agentsDir); err == nil {
			_ = os.RemoveAll(agentsDir)
		}
		if _, err := os.Stat(skillsDir); err == nil {
			_ = os.RemoveAll(skillsDir)
		}
		if err := os.MkdirAll(agentsDir, 0755); err != nil {
			return err
		}
		if err := os.MkdirAll(skillsDir, 0755); err != nil {
			return err
		}
	} else {
		fmt.Printf("[dry-run] sync target %s\n", target)
	}

	// Warn on duplicate DisplayNames (copilot filenames are DisplayName-based).
	nameMap := make(map[string][]string, len(agents))
	for _, a := range agents {
		if a.DisplayName != "" {
			nameMap[a.DisplayName] = append(nameMap[a.DisplayName], a.ID)
		}
	}
	for name, ids := range nameMap {
		if len(ids) > 1 {
			fmt.Printf("[WARN] duplicate DisplayName %q for agents: %s\n", name, strings.Join(ids, ", "))
		}
	}

	for _, agent := range agents {
		content, filename, err := RenderAgentWithOptions(agent, target, root, selectedCategories, opts)
		if err != nil {
			return fmt.Errorf("render agent %s: %w", agent.ID, err)
		}
		if dryRun {
			fmt.Printf("[dry-run] write %s\n", filepath.Join(agentsDir, filename))
			continue
		}
		if err := os.WriteFile(filepath.Join(agentsDir, filename), []byte(content), 0644); err != nil {
			return fmt.Errorf("write agent %s: %w", filename, err)
		}
	}

	for _, skill := range skills {
		skillDir := filepath.Join(skillsDir, skill.ID)
		if dryRun {
			fmt.Printf("[dry-run] write %s\n", filepath.Join(skillDir, "SKILL.md"))
			continue
		}
		if _, err := os.Stat(skillDir); err == nil {
			_ = os.RemoveAll(skillDir)
		}
		if err := os.MkdirAll(skillDir, 0755); err != nil {
			return err
		}
		content, err := RenderSkill(skill, target, root, selectedCategories)
		if err != nil {
			return fmt.Errorf("render skill %s: %w", skill.ID, err)
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0644); err != nil {
			return err
		}
		_, err = CopySkillResources(skill.ID, root, skillDir, target, false)
		if err != nil {
			return err
		}
	}
	return nil
}

// SyncTargets generates target assets in-process for the selected targets
// using catalog sources only.
func SyncTargets(root string, targets, categories []string, dryRun bool) error {
	return SyncTargetsWithOptions(root, targets, categories, dryRun, Options{})
}

// SyncTargetsWithOptions is SyncTargets with an out-of-catalog override layer
// applied on top.
func SyncTargetsWithOptions(root string, targets, categories []string, dryRun bool, opts Options) error {
	normalizedTargets, err := normalizeTargets(targets)
	if err != nil {
		return err
	}
	normalizedCategories := normalizeCategories(categories)

	catalogRoot := root
	agentsPath := filepath.Join(catalogRoot, "agents.json")
	skillsPath := filepath.Join(catalogRoot, "skills.json")

	if _, err := os.Stat(agentsPath); os.IsNotExist(err) {
		return fmt.Errorf("missing catalog file: %s", agentsPath)
	}
	if _, err := os.Stat(skillsPath); os.IsNotExist(err) {
		return fmt.Errorf("missing catalog file: %s", skillsPath)
	}

	data, err := os.ReadFile(agentsPath)
	if err != nil {
		return err
	}
	var agents []Agent
	if err := json.Unmarshal(data, &agents); err != nil {
		return err
	}

	data, err = os.ReadFile(skillsPath)
	if err != nil {
		return err
	}
	var skills []Skill
	if err := json.Unmarshal(data, &skills); err != nil {
		return err
	}

	for _, target := range normalizedTargets {
		if err := SyncTargetWithOptions(target, agents, skills, root, normalizedCategories, dryRun, opts); err != nil {
			return err
		}
	}
	return nil
}

// RunSync is a thin wrapper around SyncTargets for CLI entry points.
func RunSync(targets []string, root string, categories []string, dryRun bool) error {
	return SyncTargets(root, targets, categories, dryRun)
}

// RunSyncWithOptions is RunSync with an out-of-catalog override layer applied.
func RunSyncWithOptions(targets []string, root string, categories []string, dryRun bool, opts Options) error {
	return SyncTargetsWithOptions(root, targets, categories, dryRun, opts)
}

// --- Normalization helpers ---

var _targets = []string{"claude", "copilot", "openai", "gemini", "agnostic"}

func normalizeTargets(targets []string) ([]string, error) {
	if len(targets) == 0 {
		return append([]string{}, _targets...), nil
	}
	requested := make([]string, 0, len(targets))
	for _, t := range targets {
		t = strings.TrimSpace(strings.ToLower(t))
		if t == "" {
			continue
		}
		requested = append(requested, t)
	}
	// Validate
	targetSet := make(map[string]bool, len(_targets))
	for _, t := range _targets {
		targetSet[t] = true
	}
	var unknown []string
	for _, t := range requested {
		if !targetSet[t] {
			unknown = append(unknown, t)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown targets: %s", joinStrings(unknown, ", "))
	}
	// Deduplicate preserving order
	var deduped []string
	seen := make(map[string]bool)
	for _, t := range requested {
		if seen[t] {
			continue
		}
		seen[t] = true
		deduped = append(deduped, t)
	}
	return deduped, nil
}

func normalizeCategories(categories []string) []string {
	if len(categories) == 0 {
		return nil
	}
	var deduped []string
	seen := make(map[string]bool)
	for _, c := range categories {
		norm := strings.TrimSpace(strings.ToLower(c))
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		deduped = append(deduped, norm)
	}
	return deduped
}

// --- Utility ---

func joinStrings(items []string, sep string) string {
	if len(items) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, s := range items {
		if i > 0 {
			sb.WriteString(sep)
		}
		sb.WriteString(s)
	}
	return sb.String()
}
