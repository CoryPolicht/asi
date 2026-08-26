package catalog

import (
	"strings"
)

// FilterByDomains returns entries whose projectDomains overlap with any
// requested domain. Matching is case-insensitive.
// Empty domains list returns entries unchanged.
func FilterByDomains(entries []Agent, domains []string) []Agent {
	if len(domains) == 0 {
		return entries
	}
	normalized := make(map[string]bool, len(domains))
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		normalized[strings.ToLower(d)] = true
	}
	out := make([]Agent, 0, len(entries))
	for _, e := range entries {
		for _, pd := range e.ProjectDomains {
			if normalized[strings.ToLower(pd)] {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

// FilterBySkills returns entries whose ID is in skillIDs.
// Matching is case-sensitive. Entries without an ID are silently skipped.
func FilterBySkills(entries []Skill, skillIDs []string) []Skill {
	if len(skillIDs) == 0 {
		return entries
	}
	idSet := make(map[string]bool, len(skillIDs))
	for _, id := range skillIDs {
		idSet[id] = true
	}
	out := make([]Skill, 0, len(entries))
	for _, e := range entries {
		if idSet[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

// FilterByAgents returns entries whose ID is in agentIDs.
// Matching is case-sensitive. Entries without an ID are silently skipped.
func FilterByAgents(entries []Agent, agentIDs []string) []Agent {
	if len(agentIDs) == 0 {
		return entries
	}
	idSet := make(map[string]bool, len(agentIDs))
	for _, id := range agentIDs {
		idSet[id] = true
	}
	out := make([]Agent, 0, len(entries))
	for _, e := range entries {
		if idSet[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

// FilterByCategories returns entries whose ID appears in the union of field
// across all given specs.
//
// field must be one of "agents", "skills", "hooks", "slash_commands",
// "mcp_servers", "watchers". An unknown field panics.
//
// If no specs are provided, entries are returned unchanged.
// If selected specs list no members for the field, entries are returned
// unchanged (neutral for this asset type).
func FilterByCategories[T Agent | Skill](entries []T, specs []CategorySpec, field string) []T {
	if len(specs) == 0 {
		return entries
	}

	allowed := UnionIDs(specs, field)
	if len(allowed) == 0 {
		return entries
	}

	out := make([]T, 0, len(entries))
	for _, e := range entries {
		var id string
		switch v := any(e).(type) {
		case Agent:
			id = v.ID
		case Skill:
			id = v.ID
		}
		if id != "" && allowed[id] {
			out = append(out, e)
		}
	}
	return out
}

// CollectKnownDomains returns the set of all unique projectDomains across entries.
func CollectKnownDomains(entries []Agent) map[string]bool {
	out := make(map[string]bool)
	for _, e := range entries {
		for _, pd := range e.ProjectDomains {
			out[pd] = true
		}
	}
	return out
}

// FindUnknownDomains returns requested domains (case-preserved) that don't
// match any known domain (case-insensitive).
func FindUnknownDomains(requested []string, known []string) []string {
	knownLower := make(map[string]bool, len(known))
	for _, k := range known {
		knownLower[strings.ToLower(k)] = true
	}
	var unknown []string
	for _, d := range requested {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if !knownLower[strings.ToLower(d)] {
			unknown = append(unknown, d)
		}
	}
	return unknown
}

// NormalizeIDs parses a comma-separated string of IDs into a deduplicated,
// trimmed list. Empty and blank entries are skipped.
// Order is preserved; duplicates are removed (first occurrence kept).
func NormalizeIDs(raw string) []string {
	if raw == "" {
		return nil
	}
	ids := strings.Split(raw, ",")
	seen := make(map[string]bool, len(ids))
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
