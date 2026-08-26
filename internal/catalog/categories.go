package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SelectedSpecs resolves user-supplied category names (case-insensitive) to specs.
// Selection order is preserved. Blank entries are skipped. Duplicates are
// deduplicated (first occurrence wins). Unknown names return an error.
func SelectedSpecs(specs map[string]CategorySpec, selected []string) ([]CategorySpec, error) {
	result := make([]CategorySpec, 0, len(selected))
	seen := make(map[string]bool, len(selected))
	for _, raw := range selected {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[strings.ToLower(raw)] {
			continue
		}
		s, ok := specs[strings.ToLower(raw)]
		if !ok {
			return nil, fmt.Errorf("catalog: unknown category: %q", raw)
		}
		result = append(result, s)
		seen[strings.ToLower(raw)] = true
	}
	return result, nil
}

// _validUnionFields lists the CategorySpec fields that UnionIDs supports.
var _validUnionFields = map[string]bool{
	"agents":         true,
	"skills":         true,
	"hooks":          true,
	"slash_commands": true,
	"mcp_servers":    true,
	"watchers":       true,
}

// UnionIDs returns the union of field across all given specs.
// field must name a CategorySpec attribute holding a slice of ids.
func UnionIDs(specs []CategorySpec, field string) map[string]bool {
	if !_validUnionFields[field] {
		panic(fmt.Sprintf("catalog: unknown union field %q; valid: agents, skills, hooks, slash_commands, mcp_servers, watchers", field))
	}
	out := make(map[string]bool)
	for _, spec := range specs {
		switch field {
		case "agents":
			for _, id := range spec.Agents {
				out[id] = true
			}
		case "skills":
			for _, id := range spec.Skills {
				out[id] = true
			}
		case "hooks":
			for _, id := range spec.Hooks {
				out[id] = true
			}
		case "slash_commands":
			for _, id := range spec.SlashCommands {
				out[id] = true
			}
		case "mcp_servers":
			for _, id := range spec.MCPServers {
				out[id] = true
			}
		case "watchers":
			for _, id := range spec.Watchers {
				out[id] = true
			}
		}
	}
	return out
}

// _addonKeys lists the JSON keys that count as "addons" for the
// claudeInjection default rule.
var _addonKeys = []string{"hooks", "slashCommands", "mcpServers", "watchers"}

// ResolveClaudeInjection computes the resolved claudeInjection boolean for a
// raw category entry (as a map[string]interface{} map).
//
// Rules:
//   - Explicit claudeInjection (must be bool) wins.
//   - Otherwise: false when any addon (hooks/slashCommands/mcpServers/watchers)
//     is non-empty; true otherwise.
func ResolveClaudeInjection(raw map[string]interface{}) (bool, error) {
	if val, ok := raw["claudeInjection"]; ok {
		b, ok := val.(bool)
		if !ok {
			return false, fmt.Errorf("catalog: category claudeInjection must be bool; got %T", val)
		}
		return b, nil
	}
	for _, key := range _addonKeys {
		items, ok := raw[key]
		if !ok {
			continue
		}
		strs, ok := items.([]interface{})
		if !ok {
			continue
		}
		for _, it := range strs {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				return false, nil
			}
		}
	}
	return true, nil
}

// ShouldInjectForTarget returns whether the category fragment block should be
// injected for the given target.
//
// Non-Claude targets always inject (they have no hook/MCP equivalent).
// Claude injects iff at least one selected spec has ClaudeInjection=true,
// or no specs are selected (caller passes empty category block).
func ShouldInjectForTarget(target string, specs []CategorySpec) bool {
	if target != "claude" {
		return true
	}
	if len(specs) == 0 {
		return true
	}
	for _, spec := range specs {
		if spec.ClaudeInjection {
			return true
		}
	}
	return false
}

// LoadCategories loads and validates categories.json from catalogRoot.
// Returns a map keyed by lowercase category name. Returns empty map when
// the file is absent.
func LoadCategories(catalogRoot string) (map[string]CategorySpec, error) {
	path := filepath.Join(catalogRoot, "categories.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return make(map[string]CategorySpec), nil
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: read categories.json: %w", err)
	}

	var rawList []json.RawMessage
	if err := json.Unmarshal(data, &rawList); err != nil {
		return nil, fmt.Errorf("catalog: parse categories.json: %w", err)
	}

	specs := make(map[string]CategorySpec, len(rawList))
	for idx, raw := range rawList {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, fmt.Errorf("catalog: categories.json[%d]: %w", idx, err)
		}

		nameRaw, ok := obj["name"]
		if !ok {
			return nil, fmt.Errorf("catalog: categories.json[%d]: missing name", idx)
		}
		var name string
		if err := json.Unmarshal(nameRaw, &name); err != nil {
			return nil, fmt.Errorf("catalog: categories.json[%d]: name: %w", idx, err)
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("catalog: categories.json[%d]: name must be non-empty", idx)
		}
		nameLower := strings.ToLower(name)

		if _, dup := specs[nameLower]; dup {
			return nil, fmt.Errorf("catalog: categories.json[%d]: duplicate name %q", idx, name)
		}

		descRaw, ok := obj["description"]
		if !ok {
			return nil, fmt.Errorf("catalog: categories.json[%d]: missing description", idx)
		}
		var desc string
		if err := json.Unmarshal(descRaw, &desc); err != nil {
			return nil, fmt.Errorf("catalog: categories.json[%d]: description: %w", idx, err)
		}
		desc = strings.TrimSpace(desc)
		if desc == "" {
			return nil, fmt.Errorf("catalog: categories.json[%d]: description must be non-empty", idx)
		}

		// fragment (optional) — empty string means absent.
		var fragment string
		if fragRaw, ok := obj["fragment"]; ok {
			var f string
			if err := json.Unmarshal(fragRaw, &f); err != nil {
				return nil, fmt.Errorf("catalog: categories.json[%d]: fragment: %w", idx, err)
			}
			fragment = strings.TrimSpace(f)
		}

		coerceIDList := func(key string) ([]string, error) {
			raw, ok := obj[key]
			if !ok {
				return nil, nil
			}
			var items []string
			if err := json.Unmarshal(raw, &items); err != nil {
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
			return nil, err
		}
		skills, err := coerceIDList("skills")
		if err != nil {
			return nil, err
		}
		hooks, err := coerceIDList("hooks")
		if err != nil {
			return nil, err
		}
		slashCmds, err := coerceIDList("slashCommands")
		if err != nil {
			return nil, err
		}
		mcpServers, err := coerceIDList("mcpServers")
		if err != nil {
			return nil, err
		}
		watchers, err := coerceIDList("watchers")
		if err != nil {
			return nil, err
		}

		claudeInj, err := ResolveClaudeInjection(fromRawMap(obj))
		if err != nil {
			return nil, fmt.Errorf("catalog: categories.json[%d]: %w", idx, err)
		}

		specs[nameLower] = CategorySpec{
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
	return specs, nil
}
