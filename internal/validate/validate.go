// Package validate provides validation helpers for dev-tools target files.
//
// Ported from installer/install_dev_tools/validation.py. Each function mirrors
// the Python semantics: one error string per problem collected before return.
package validate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Agent mirrors the minimal fields needed by ValidateTarget.
type Agent struct {
	ID          string
	DisplayName string
	Skills      []string
}

// Skill mirrors the minimal fields needed by ValidateTarget.
type Skill struct {
	ID string
}

// nameRegex validates agent/skill identifiers: lowercase alphanumeric + hyphens.
var nameRegex = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// toolAgentIDs are internal tool agents whose body files are consumed directly
// by dev-tools (e.g. qwen-implement/run.py reads catalog/agents/<id>.md as a
// fallback system prompt). They are deliberately NOT registered in agents.json.
var toolAgentIDs = map[string]struct{}{
	"code-reviewer":      {},
	"qwen-35b-workhorse": {},
	"correction-miner":   {},
}

// ---------------------------------------------------------------------------
// Frontmatter & config validators
// ---------------------------------------------------------------------------

// ValidateFrontmatter checks that text contains valid YAML frontmatter.
//
// Validity rules (all must hold):
//   - Content starts with "---".
//   - A closing "---" delimiter is present (multiline match).
//   - A "name:" field with a non-empty value exists.
//   - A "description:" field with a non-empty value exists.
//
// Ported from the PowerShell Test-Frontmatter function.
func ValidateFrontmatter(text string) bool {
	if !strings.HasPrefix(text, "---") {
		return false
	}

	block := extractFrontmatterBlock(text)
	if block == "" {
		return false
	}

	name := extractScalarField(block, "name")
	if name == "" || len(name) > 64 || !nameRegex.MatchString(name) {
		return false
	}

	description := extractScalarField(block, "description")
	if description == "" || len(description) > 1024 {
		return false
	}

	compat := extractScalarField(block, "compatibility")
	if compat != "" && (len(compat) > 500) {
		return false
	}

	return true
}

// ValidateOpenAIAgentConfig checks that text contains a valid Codex custom-agent
// TOML config.
func ValidateOpenAIAgentConfig(text string) bool {
	data, err := parseSimpleTOML(text)
	if err != nil {
		return false
	}

	name := strings.TrimSpace(strVal(data["name"]))
	if name == "" || len(name) > 64 || !nameRegex.MatchString(name) {
		return false
	}

	description := strings.TrimSpace(strVal(data["description"]))
	if description == "" || len(description) > 1024 {
		return false
	}

	instructions := strings.TrimSpace(strVal(data["developer_instructions"]))
	return instructions != ""
}

// ---------------------------------------------------------------------------
// Target validation
// ---------------------------------------------------------------------------

// ValidateTarget validates a single target directory against the catalog.
//
// For each agent and skill the function checks:
//   - The generated file/directory exists.
//   - The file passes ValidateFrontmatter (or ValidateOpenAIAgentConfig for
//     openai target).
//
// All errors are collected before returning so callers receive a complete list.
func ValidateTarget(target string, agents []Agent, skills []Skill, targetsRoot string) []string {
	var errors []string

	targetDir := filepath.Join(targetsRoot, target)
	agentsDir := filepath.Join(targetDir, "agents")
	skillsDir := filepath.Join(targetDir, "skills")

	if _, err := os.Stat(targetDir); os.IsNotExist(err) {
		return []string{fmt.Sprintf("Missing target output folder: %s", targetDir)}
	}

	if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
		errors = append(errors, fmt.Sprintf("Missing agents folder: %s", agentsDir))
	}
	if _, err := os.Stat(skillsDir); os.IsNotExist(err) {
		errors = append(errors, fmt.Sprintf("Missing skills folder: %s", skillsDir))
	}

	// Agent files -----------------------------------------------------------
	expectedAgentFiles := make(map[string]bool)
	if _, err := os.Stat(agentsDir); err == nil {
		for _, a := range agents {
			var fname string
			switch target {
			case "copilot":
				fname = a.DisplayName + ".agent.md"
			case "openai":
				fname = a.ID + ".toml"
			default:
				fname = a.ID + ".md"
			}
			expectedAgentFiles[fname] = true

			path := filepath.Join(agentsDir, fname)
			if _, err := os.Stat(path); os.IsNotExist(err) {
				errors = append(errors, fmt.Sprintf("Missing generated agent file: %s", path))
				continue
			}

			content, err := os.ReadFile(path)
			if err != nil {
				errors = append(errors, fmt.Sprintf("Cannot read agent file: %s", path))
				continue
			}

			if target == "openai" {
				if !ValidateOpenAIAgentConfig(string(content)) {
					errors = append(errors, fmt.Sprintf("Invalid Codex custom agent config: %s", path))
				}
			} else {
				if !ValidateFrontmatter(string(content)) {
					errors = append(errors, fmt.Sprintf("Invalid frontmatter in agent file: %s", path))
				}
			}
		}

		// Extra agent files ---------------------------------------------------
		if entries, err := os.ReadDir(agentsDir); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				basename := entry.Name()
				if target == "openai" {
					if !expectedAgentFiles[basename] {
						errors = append(errors, fmt.Sprintf("Extra generated agent file: %s", filepath.Join(agentsDir, basename)))
					}
				} else if strings.HasSuffix(basename, ".md") && !expectedAgentFiles[basename] {
					errors = append(errors, fmt.Sprintf("Extra generated agent file: %s", filepath.Join(agentsDir, basename)))
				}
			}
		}
	}

	// Skill files -----------------------------------------------------------
	expectedSkillDirs := make(map[string]bool)
	if _, err := os.Stat(skillsDir); err == nil {
		for _, s := range skills {
			expectedSkillDirs[s.ID] = true
			path := filepath.Join(skillsDir, s.ID, "SKILL.md")
			if _, err := os.Stat(path); os.IsNotExist(err) {
				errors = append(errors, fmt.Sprintf("Missing generated skill file: %s", path))
				continue
			}

			content, err := os.ReadFile(path)
			if err != nil {
				errors = append(errors, fmt.Sprintf("Cannot read skill file: %s", path))
				continue
			}

			if !ValidateFrontmatter(string(content)) {
				errors = append(errors, fmt.Sprintf("Invalid frontmatter in skill file: %s", path))
			}
		}

		// Extra skill directories ---------------------------------------------
		if entries, err := os.ReadDir(skillsDir); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				if !expectedSkillDirs[entry.Name()] {
					errors = append(errors, fmt.Sprintf("Extra generated skill folder: %s", filepath.Join(skillsDir, entry.Name())))
				}
			}
		}
	}

	return errors
}

// ---------------------------------------------------------------------------
// Category addon validation
// ---------------------------------------------------------------------------

// ValidateCategoryAddons validates that every id reference in categories.json
// resolves against the catalog sources.
//
// Checks agents, skills, hooks, slashCommands, and mcpServers entries in each
// category against their respective sources. A missing or malformed
// categories.json is reported as a single error.
func ValidateCategoryAddons(catalogRoot string) []string {
	var errors []string

	categoriesPath := filepath.Join(catalogRoot, "categories.json")
	data, err := os.ReadFile(categoriesPath)
	if err != nil {
		return errors // no categories.json → nothing to validate
	}

	var categories []map[string]interface{}
	if err := json.Unmarshal(data, &categories); err != nil {
		return []string{fmt.Sprintf("%s: invalid JSON (%s)", categoriesPath, err.Error())}
	}

	if len(categories) == 0 {
		return errors
	}

	agentIDs := loadIDSet(filepath.Join(catalogRoot, "agents.json"))
	skillIDs := loadIDSet(filepath.Join(catalogRoot, "skills.json"))

	for _, entry := range categories {
		name := strVal(entry["name"])
		if name == "" {
			name = "<unknown>"
		}

		for _, agentID := range sliceStr(entry, "agents") {
			if _, ok := agentIDs[agentID]; !ok {
				errors = append(errors,
					fmt.Sprintf("category '%s' references missing agent id '%s'", name, agentID))
			}
		}
		for _, skillID := range sliceStr(entry, "skills") {
			if _, ok := skillIDs[skillID]; !ok {
				errors = append(errors,
					fmt.Sprintf("category '%s' references missing skill id '%s'", name, skillID))
			}
		}
		for _, hookID := range sliceStr(entry, "hooks") {
			hookPath := filepath.Join(catalogRoot, "hooks", hookID+".json")
			if _, err := os.Stat(hookPath); os.IsNotExist(err) {
				errors = append(errors,
					fmt.Sprintf("category '%s' references missing hook config: catalog/hooks/%s.json", name, hookID))
			}
		}
		for _, cmdID := range sliceStr(entry, "slashCommands") {
			cmdPath := filepath.Join(catalogRoot, "commands", cmdID+".md")
			if _, err := os.Stat(cmdPath); os.IsNotExist(err) {
				errors = append(errors,
					fmt.Sprintf("category '%s' references missing slash command: catalog/commands/%s.md", name, cmdID))
			}
		}
		for _, mcpID := range sliceStr(entry, "mcpServers") {
			mcpPath := filepath.Join(catalogRoot, "mcp", mcpID+".json")
			if _, err := os.Stat(mcpPath); os.IsNotExist(err) {
				errors = append(errors,
					fmt.Sprintf("category '%s' references missing MCP config: catalog/mcp/%s.json", name, mcpID))
			}
		}
	}

	return errors
}

// ---------------------------------------------------------------------------
// Agent-skill reference validation
// ---------------------------------------------------------------------------

// ValidateAgentSkillReferences validates that every agent skills reference
// exists in skills.json.
//
// Agent entries may declare skills as either a single string or a list of
// strings. Missing referenced skill ids are catalog drift.
func ValidateAgentSkillReferences(catalogRoot string) []string {
	agents := loadCatalogEntries(filepath.Join(catalogRoot, "agents.json"))
	skillIDs := loadIDSet(filepath.Join(catalogRoot, "skills.json"))

	var errors []string
	for _, agent := range agents {
		agentID := strings.TrimSpace(strVal(agent["id"]))
		if agentID == "" {
			agentID = "<unknown>"
		}

		rawSkills := agent["skills"]
		var refs []string
		switch v := rawSkills.(type) {
		case string:
			refs = []string{v}
		case []interface{}:
			for _, item := range v {
				refs = append(refs, strings.TrimSpace(strVal(item)))
			}
		case nil:
			// No skills key present — valid, same as empty list
			refs = nil
		default:
			errors = append(errors,
				fmt.Sprintf("agent '%s' has invalid skills field; expected string or list", agentID))
			continue
		}

		for _, ref := range refs {
			if _, known := skillIDs[ref]; ref != "" && !known {
				errors = append(errors,
					fmt.Sprintf("agent '%s' references missing skill id '%s'", agentID, ref))
			}
		}
	}

	return errors
}

// ---------------------------------------------------------------------------
// Agnostic install validation
// ---------------------------------------------------------------------------

// ValidateAgnostic validates agnostic install output if the .agents directory
// exists.
//
// The agnostic (Tier-1) installer writes files to a .agents/ sibling of the
// catalog root. If absent, returns an empty list.
func ValidateAgnostic(catalogRoot string, targetsRoot string) []string {
	_ = targetsRoot // reserved for future use

	agnosticDir := filepath.Join(filepath.Dir(catalogRoot), ".agents")
	if _, err := os.Stat(agnosticDir); os.IsNotExist(err) {
		return nil
	}

	agents := loadCatalogEntries(filepath.Join(catalogRoot, "agents.json"))
	skills := loadCatalogEntries(filepath.Join(catalogRoot, "skills.json"))

	agentsDir := filepath.Join(agnosticDir, "agents")
	skillsDir := filepath.Join(agnosticDir, "skills")
	var errors []string

	if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
		errors = append(errors, fmt.Sprintf("Missing agnostic agents folder: %s", agentsDir))
	} else {
		expectedAgentFiles := make(map[string]bool)
		for _, a := range agents {
			id := strings.TrimSpace(strVal(a["id"]))
			if id != "" {
				expectedAgentFiles[id+".md"] = true
			}
		}
		for fname := range expectedAgentFiles {
			path := filepath.Join(agentsDir, fname)
			if _, err := os.Stat(path); os.IsNotExist(err) {
				errors = append(errors, fmt.Sprintf("Missing agnostic agent file: %s", path))
				continue
			}
			content, err := os.ReadFile(path)
			if err != nil {
				errors = append(errors, fmt.Sprintf("Cannot read agnostic agent file: %s", path))
				continue
			}
			if !ValidateFrontmatter(string(content)) {
				errors = append(errors, fmt.Sprintf("Invalid frontmatter in agnostic agent file: %s", path))
			}
		}
		if entries, err := os.ReadDir(agentsDir); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				if strings.HasSuffix(entry.Name(), ".md") && !expectedAgentFiles[entry.Name()] {
					errors = append(errors, fmt.Sprintf("Extra agnostic agent file: %s", filepath.Join(agentsDir, entry.Name())))
				}
			}
		}
	}

	if _, err := os.Stat(skillsDir); os.IsNotExist(err) {
		errors = append(errors, fmt.Sprintf("Missing agnostic skills folder: %s", skillsDir))
	} else {
		expectedSkillDirs := make(map[string]bool)
		for _, s := range skills {
			id := strings.TrimSpace(strVal(s["id"]))
			if id != "" {
				expectedSkillDirs[id] = true
			}
		}
		for sid := range expectedSkillDirs {
			path := filepath.Join(skillsDir, sid, "SKILL.md")
			if _, err := os.Stat(path); os.IsNotExist(err) {
				errors = append(errors, fmt.Sprintf("Missing agnostic skill file: %s", path))
				continue
			}
			content, err := os.ReadFile(path)
			if err != nil {
				errors = append(errors, fmt.Sprintf("Cannot read agnostic skill file: %s", path))
				continue
			}
			if !ValidateFrontmatter(string(content)) {
				errors = append(errors, fmt.Sprintf("Invalid frontmatter in agnostic skill file: %s", path))
			}
		}
		if entries, err := os.ReadDir(skillsDir); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				if !expectedSkillDirs[entry.Name()] {
					errors = append(errors, fmt.Sprintf("Extra agnostic skill folder: %s", filepath.Join(skillsDir, entry.Name())))
				}
			}
		}
	}

	return errors
}

// ---------------------------------------------------------------------------
// Catalog source validation
// ---------------------------------------------------------------------------

// ValidateCatalogSources validates that catalog source bodies and the registries
// agree.
//
// Detects two classes of drift:
//   - Orphan body: a file under catalog/agents/ or catalog/skills/ with no
//     matching id in the registry.
//   - Missing body: a registry id with no corresponding source body.
//
// Internal tool agents (toolAgentIDs) are exempt from the agent orphan check.
func ValidateCatalogSources(catalogRoot string) []string {
	var errors []string

	agentsPath := filepath.Join(catalogRoot, "agents.json")
	agentIDs := loadIDSet(agentsPath)

	agentsSrc := filepath.Join(catalogRoot, "agents")
	if info, err := os.Stat(agentsSrc); err == nil && info.IsDir() {
		if entries, err := os.ReadDir(agentsSrc); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
					id := strings.TrimSuffix(entry.Name(), ".md")
					if _, registered := agentIDs[id]; !registered {
						if _, isTool := toolAgentIDs[id]; !isTool {
							errors = append(errors,
								fmt.Sprintf("orphan body catalog/agents/%s.md has no entry in agents.json (register it or remove the file)", id))
						}
					}
				}
			}
		}
	}
	for id := range agentIDs {
		bodyPath := filepath.Join(agentsSrc, id+".md")
		if _, err := os.Stat(bodyPath); os.IsNotExist(err) {
			errors = append(errors,
				fmt.Sprintf("agents.json id '%s' has no body file catalog/agents/%s.md", id, id))
		}
	}

	skillsPath := filepath.Join(catalogRoot, "skills.json")
	skillIDs := loadIDSet(skillsPath)

	skillsSrc := filepath.Join(catalogRoot, "skills")
	if info, err := os.Stat(skillsSrc); err == nil && info.IsDir() {
		if entries, err := os.ReadDir(skillsSrc); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					id := entry.Name()
					if _, registered := skillIDs[id]; !registered {
						errors = append(errors,
							fmt.Sprintf("orphan directory catalog/skills/%s/ has no entry in skills.json (register it or remove the directory)", id))
					}
				}
			}
		}
	}
	for id := range skillIDs {
		skillDir := filepath.Join(skillsSrc, id)
		if info, err := os.Stat(skillDir); os.IsNotExist(err) || !info.IsDir() {
			errors = append(errors,
				fmt.Sprintf("skills.json id '%s' has no body directory catalog/skills/%s/", id, id))
		}
	}

	return errors
}

// ---------------------------------------------------------------------------
// Internal helpers (mirrors Python module-level helpers)
// ---------------------------------------------------------------------------

func extractFrontmatterBlock(text string) string {
	if !strings.HasPrefix(text, "---") {
		return ""
	}
	rest := text[3:]
	// Find closing --- that is preceded by \r\n or \n (on its own line).
	idx := -1
	for i := 0; i <= len(rest)-6; i++ {
		if rest[i+3] == '-' && rest[i+4] == '-' && rest[i+5] == '-' {
			// Check that --- is preceded by \r\n or \n
			if rest[i+2] == '\n' {
				idx = i + 2
				break
			}
			if rest[i+1] == '\r' && rest[i+2] == '\n' {
				idx = i + 1
				break
			}
		}
	}
	if idx < 0 {
		return ""
	}
	return rest[:idx]
}

func extractScalarField(block, field string) string {
	lines := strings.Split(block, "\n")
	for _, line := range lines {
		// Match "field:" followed by optional spaces/tabs, then capture the rest
		prefix := field + ":"
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		rest := line[len(prefix):]
		// Skip optional leading spaces/tabs
		value := strings.TrimLeft(rest, " \t")
		if len(value) >= 2 && value[0] == value[len(value)-1] && (value[0] == '"' || value[0] == '\'') {
			value = value[1 : len(value)-1]
		}
		return strings.TrimSpace(value)
	}
	return ""
}

func loadIDSet(path string) map[string]struct{} {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var items []map[string]interface{}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil
	}
	idSet := make(map[string]struct{})
	for _, item := range items {
		if id, ok := item["id"].(string); ok && strings.TrimSpace(id) != "" {
			idSet[strings.TrimSpace(id)] = struct{}{}
		}
	}
	return idSet
}

func loadCatalogEntries(path string) []map[string]interface{} {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var items []map[string]interface{}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil
	}
	var result []map[string]interface{}
	for _, item := range items {
		if _, ok := item["id"].(string); ok {
			result = append(result, item)
		}
	}
	return result
}

// strVal extracts a string from an interface{} value.
func strVal(v interface{}) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case float64:
		return fmt.Sprintf("%v", s)
	case bool:
		return fmt.Sprintf("%v", s)
	default:
		return fmt.Sprintf("%v", s)
	}
}

// sliceStr extracts a []string from an interface{} value.
func sliceStr(m map[string]interface{}, key string) []string {
	raw, ok := m[key]
	if !ok {
		return nil
	}
	var result []string
	switch v := raw.(type) {
	case []interface{}:
		for _, item := range v {
			result = append(result, strVal(item))
		}
	case string:
		if v != "" {
			result = []string{v}
		}
	}
	return result
}

// parseSimpleTOML is a minimal TOML parser for Codex custom-agent configs.
// It handles string, boolean, integer values and [table] headers (skipped).
// It does NOT support arrays, inline tables, or multi-line strings.
func parseSimpleTOML(text string) (map[string]interface{}, error) {
	result := make(map[string]interface{})
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		// Expect "key = value"
		idx := strings.Index(line, "=")
		if idx < 0 {
			return nil, fmt.Errorf("invalid TOML line: %s", line)
		}
		key := strings.TrimSpace(line[:idx])
		valStr := strings.TrimSpace(line[idx+1:])
		value, err := parseTOMLValue(valStr)
		if err != nil {
			return nil, fmt.Errorf("invalid TOML value for %q: %w", key, err)
		}
		result[key] = value
	}
	return result, nil
}

func parseTOMLValue(s string) (interface{}, error) {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1], nil
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1], nil
	}
	if s == "true" {
		return true, nil
	}
	if s == "false" {
		return false, nil
	}
	// Try integer
	var i int64
	if _, err := fmt.Sscanf(s, "%d", &i); err == nil {
		return i, nil
	}
	return nil, fmt.Errorf("unparseable TOML value: %s", s)
}
