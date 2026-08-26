// Package catalog loads and parses the ASI catalog (agents.json, skills.json,
// categories.json, schedules/, watchers/) into Go types.
package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Agent mirrors the shape of one entry in catalog/agents.json.
type Agent struct {
	ID             string                 `json:"id"`
	DisplayName    string                 `json:"displayName"`
	Description    string                 `json:"description"`
	Category       string                 `json:"category"`
	ProjectDomains []string               `json:"projectDomains"`
	Skills         []string               `json:"skills"`
	ModelHints     map[string]interface{} `json:"modelHints"`
	ToolMappings   map[string]interface{} `json:"toolMappings"`
	Runtime        map[string]interface{} `json:"runtime"`
	Filename       string                 `json:"filename,omitempty"`
}

// Skill mirrors the shape of one entry in catalog/skills.json.
// License, Compatibility, Metadata, and AllowedTools are the optional skill
// fields rendering honors (_SKILL_OPTIONAL_FIELDS in the Python installer).
type Skill struct {
	ID             string   `json:"id"`
	Description    string   `json:"description"`
	ProjectDomains []string `json:"projectDomains"`
	License        any      `json:"license,omitempty"`
	Compatibility  any      `json:"compatibility,omitempty"`
	Metadata       any      `json:"metadata,omitempty"`
	AllowedTools   any      `json:"allowed-tools,omitempty"`
}

// CategorySpec mirrors one entry in catalog/categories.json with defaults applied.
type CategorySpec struct {
	Name            string
	Description     string
	Fragment        string
	Agents          []string
	Skills          []string
	Hooks           []string
	SlashCommands   []string
	MCPServers      []string
	Watchers        []string
	ClaudeInjection bool
}

// Catalog is the complete loaded catalog.
type Catalog struct {
	Agents      []Agent
	Skills      []Skill
	Categories  map[string]CategorySpec // keyed by lowercase name
	ScheduleIDs []string
	WatcherIDs  []string
}

// Load reads agents.json, skills.json, categories.json, schedules/, and
// watchers/ from the given catalogRoot directory.
// Missing JSON files produce empty slices/maps (back-compat).
// Missing directories for schedules/watchers are silently skipped.
func Load(catalogRoot string) (*Catalog, error) {
	c := &Catalog{
		Categories: make(map[string]CategorySpec),
	}

	if err := c.loadAgents(catalogRoot); err != nil {
		return nil, err
	}
	if err := c.loadSkills(catalogRoot); err != nil {
		return nil, err
	}
	if err := c.loadCategories(catalogRoot); err != nil {
		return nil, err
	}
	c.loadScheduleIDs(catalogRoot)
	c.loadWatcherIDs(catalogRoot)
	return c, nil
}

func (c *Catalog) loadAgents(root string) error {
	path := filepath.Join(root, "agents.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("catalog: read agents.json: %w", err)
	}
	if err := json.Unmarshal(data, &c.Agents); err != nil {
		return fmt.Errorf("catalog: parse agents.json: %w", err)
	}
	// Ensure non-nil slices for nil projectDomains / skills.
	for i := range c.Agents {
		if c.Agents[i].ProjectDomains == nil {
			c.Agents[i].ProjectDomains = []string{}
		}
		if c.Agents[i].Skills == nil {
			c.Agents[i].Skills = []string{}
		}
	}
	return nil
}

func (c *Catalog) loadSkills(root string) error {
	path := filepath.Join(root, "skills.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("catalog: read skills.json: %w", err)
	}
	if err := json.Unmarshal(data, &c.Skills); err != nil {
		return fmt.Errorf("catalog: parse skills.json: %w", err)
	}
	for i := range c.Skills {
		if c.Skills[i].ProjectDomains == nil {
			c.Skills[i].ProjectDomains = []string{}
		}
	}
	return nil
}

func (c *Catalog) loadCategories(root string) error {
	path := filepath.Join(root, "categories.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("catalog: read categories.json: %w", err)
	}

	var rawList []json.RawMessage
	if err := json.Unmarshal(data, &rawList); err != nil {
		return fmt.Errorf("catalog: parse categories.json: %w", err)
	}

	for idx, raw := range rawList {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return fmt.Errorf("catalog: categories.json[%d]: %w", idx, err)
		}

		// name (required)
		nameRaw, ok := obj["name"]
		if !ok {
			return fmt.Errorf("catalog: categories.json[%d]: missing name", idx)
		}
		var name string
		if err := json.Unmarshal(nameRaw, &name); err != nil {
			return fmt.Errorf("catalog: categories.json[%d]: name: %w", idx, err)
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("catalog: categories.json[%d]: name must be non-empty", idx)
		}
		nameLower := strings.ToLower(name)

		if _, dup := c.Categories[nameLower]; dup {
			return fmt.Errorf("catalog: categories.json[%d]: duplicate name %q", idx, name)
		}

		// description (required)
		descRaw, ok := obj["description"]
		if !ok {
			return fmt.Errorf("catalog: categories.json[%d]: missing description", idx)
		}
		var desc string
		if err := json.Unmarshal(descRaw, &desc); err != nil {
			return fmt.Errorf("catalog: categories.json[%d]: description: %w", idx, err)
		}
		desc = strings.TrimSpace(desc)
		if desc == "" {
			return fmt.Errorf("catalog: categories.json[%d]: description must be non-empty", idx)
		}

		// fragment (optional) — empty string means absent.
		var fragment string
		if fragRaw, ok := obj["fragment"]; ok {
			var f string
			if err := json.Unmarshal(fragRaw, &f); err != nil {
				return fmt.Errorf("catalog: categories.json[%d]: fragment: %w", idx, err)
			}
			fragment = strings.TrimSpace(f)
		}

		// coerceIDList unmarshals a JSON array of strings, stripping blanks.
		coerceIDList := func(key string) ([]string, error) {
			raw, ok := obj[key]
			if !ok {
				return nil, nil
			}
			var items []string
			if err := json.Unmarshal(raw, &items); err != nil {
				// Could be a non-string element — try raw array.
				var rawItems []json.RawMessage
				if err2 := json.Unmarshal(raw, &rawItems); err2 != nil {
					return nil, fmt.Errorf("categories.json[%d] field %q: %w", idx, key, err)
				}
				out := make([]string, 0, len(rawItems))
				for ri, rr := range rawItems {
					var s string
					if err := json.Unmarshal(rr, &s); err != nil {
						return nil, fmt.Errorf(
							"categories.json[%d] field %q entry %d: must be string, got %s",
							idx, key, ri, kindOf(rr),
						)
					}
					s = strings.TrimSpace(s)
					if s != "" {
						out = append(out, s)
					}
				}
				return out, nil
			}
			// Already unmarshaled as []string — filter blanks.
			var out []string
			for _, s := range items {
				s = strings.TrimSpace(s)
				if s != "" {
					out = append(out, s)
				}
			}
			return out, nil
		}

		agents, err := coerceIDList("agents")
		if err != nil {
			return err
		}
		skills, err := coerceIDList("skills")
		if err != nil {
			return err
		}
		hooks, err := coerceIDList("hooks")
		if err != nil {
			return err
		}
		slashCmds, err := coerceIDList("slashCommands")
		if err != nil {
			return err
		}
		mcpServers, err := coerceIDList("mcpServers")
		if err != nil {
			return err
		}
		watchers, err := coerceIDList("watchers")
		if err != nil {
			return err
		}

		// claudeInjection: explicit bool wins; otherwise false when any addon
		// (hooks/slashCommands/mcpServers/watchers) is non-empty; true otherwise.
		claudeInj, err := ResolveClaudeInjection(fromRawMap(obj))
		if err != nil {
			return fmt.Errorf("catalog: categories.json[%d]: %w", idx, err)
		}

		c.Categories[nameLower] = CategorySpec{
			Name:            nameLower,
			Description:     desc,
			Fragment:        fragment,
			Agents:          agents,
			Skills:          skills,
			Hooks:           hooks,
			SlashCommands:   slashCmds,
			MCPServers:      mcpServers,
			Watchers:        watchers,
			ClaudeInjection: claudeInj,
		}
	}
	return nil
}

func (c *Catalog) loadScheduleIDs(root string) {
	dir := filepath.Join(root, "schedules")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // missing dir → skip
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			c.ScheduleIDs = append(c.ScheduleIDs, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
}

func (c *Catalog) loadWatcherIDs(root string) {
	dir := filepath.Join(root, "watchers")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			c.WatcherIDs = append(c.WatcherIDs, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
}

// fromRawMap converts map[string]json.RawMessage to map[string]interface{}
// by unmarshaling each value.
func fromRawMap(m map[string]json.RawMessage) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		var val interface{}
		if err := json.Unmarshal(v, &val); err != nil {
			val = v // preserve raw on error
		}
		out[k] = val
	}
	return out
}

// kindOf returns a short description of a json.RawMessage's JSON type.
func kindOf(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if len(s) == 0 {
		return "empty"
	}
	switch s[0] {
	case '"':
		return "string"
	case '{':
		return "object"
	case '[':
		return "array"
	case 't', 'f':
		return "bool"
	case 'n':
		return "null"
	default:
		return "number"
	}
}
