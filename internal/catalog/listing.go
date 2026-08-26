package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CategorySummary is a lightweight view of a category for listing output.
type CategorySummary struct {
	Name        string
	Description string
	Fragment    *string
}

// AgentSummary is a lightweight view of an agent for listing output.
type AgentSummary struct {
	ID             string
	DisplayName    string
	ProjectDomains []string
	Skills         []string
}

// SkillSummary is a lightweight view of a skill for listing output.
type SkillSummary struct {
	ID             string
	Description    string
	ProjectDomains []string
}

// CommandSummary is a lightweight view of a slash command file.
type CommandSummary struct {
	ID   string
	Path string
}

// Listing is the assembled catalog listing.
type Listing struct {
	Categories []CategorySummary
	Agents     []AgentSummary
	Skills     []SkillSummary
	Commands   []CommandSummary
}

// BuildListing assembles a structured listing from the catalog at catalogRoot.
// Missing/unreadable files produce empty slices (never error).
func BuildListing(catalogRoot string) (Listing, error) {
	var listing Listing

	// Load categories.
	catsRaw, err := os.ReadFile(filepath.Join(catalogRoot, "categories.json"))
	if err == nil {
		var cats []map[string]json.RawMessage
		if err := json.Unmarshal(catsRaw, &cats); err == nil {
			for _, c := range cats {
				var cs CategorySummary
				if n, ok := c["name"]; ok {
					_ = json.Unmarshal(n, &cs.Name)
				}
				if d, ok := c["description"]; ok {
					_ = json.Unmarshal(d, &cs.Description)
				}
				if f, ok := c["fragment"]; ok {
					var frag string
					if json.Unmarshal(f, &frag) == nil && strings.TrimSpace(frag) != "" {
						cs.Fragment = &frag
					}
				}
				listing.Categories = append(listing.Categories, cs)
			}
		}
	}

	// Load agents.
	agentsRaw, err := os.ReadFile(filepath.Join(catalogRoot, "agents.json"))
	if err == nil {
		var agents []Agent
		if err := json.Unmarshal(agentsRaw, &agents); err == nil {
			for _, a := range agents {
				listing.Agents = append(listing.Agents, AgentSummary{
					ID:             a.ID,
					DisplayName:    a.DisplayName,
					ProjectDomains: a.ProjectDomains,
					Skills:         a.Skills,
				})
			}
		}
	}

	// Load skills.
	skillsRaw, err := os.ReadFile(filepath.Join(catalogRoot, "skills.json"))
	if err == nil {
		var skills []Skill
		if err := json.Unmarshal(skillsRaw, &skills); err == nil {
			for _, s := range skills {
				listing.Skills = append(listing.Skills, SkillSummary{
					ID:             s.ID,
					Description:    s.Description,
					ProjectDomains: s.ProjectDomains,
				})
			}
		}
	}

	// Load commands from commands/ directory.
	cmdDir := filepath.Join(catalogRoot, "commands")
	if entries, err := os.ReadDir(cmdDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				listing.Commands = append(listing.Commands, CommandSummary{
					ID:   strings.TrimSuffix(e.Name(), ".md"),
					Path: filepath.Join(cmdDir, e.Name()),
				})
			}
		}
	}

	return listing, nil
}

// RenderListingPlain renders the catalog listing as plain text with section headers.
func RenderListingPlain(listing Listing) string {
	return renderListing(listing, false)
}

// RenderListingPlainPlain renders the catalog listing as plain text (no color, alias).
func RenderListingPlainPlain(listing Listing) string {
	return renderListing(listing, false)
}

func renderListing(listing Listing, useColor bool) string {
	var sb strings.Builder
	bold := ""
	reset := ""
	if useColor {
		bold = "\033[1m"
		reset = "\033[0m"
	}

	// Categories
	sb.WriteString(bold + "=== Categories ===" + reset + "\n")
	if len(listing.Categories) == 0 {
		sb.WriteString("  (none defined)\n")
	} else {
		for _, c := range listing.Categories {
			fmt.Fprintf(&sb, "  %-20s %s\n", c.Name, c.Description)
		}
	}
	sb.WriteString("\n")

	// Agents
	sb.WriteString(bold + "=== Agents ===" + reset + "\n")
	if len(listing.Agents) == 0 {
		sb.WriteString("  (none defined)\n")
	} else {
		for _, a := range listing.Agents {
			domains := strings.Join(a.ProjectDomains, ", ")
			skills := strings.Join(a.Skills, ", ")
			fmt.Fprintf(&sb, "  %-28s domains: %s\n", a.ID, domains)
			if skills != "" {
				fmt.Fprintf(&sb, "  %-28s skills:   %s\n", "", skills)
			}
		}
	}
	sb.WriteString("\n")

	// Skills
	sb.WriteString(bold + "=== Skills ===" + reset + "\n")
	if len(listing.Skills) == 0 {
		sb.WriteString("  (none defined)\n")
	} else {
		for _, s := range listing.Skills {
			domains := strings.Join(s.ProjectDomains, ", ")
			fmt.Fprintf(&sb, "  %-32s %s\n", s.ID, s.Description)
			if domains != "" {
				fmt.Fprintf(&sb, "  %-32s domains: %s\n", "", domains)
			}
		}
	}
	sb.WriteString("\n")

	// Slash Commands
	sb.WriteString(bold + "=== Slash Commands ===" + reset + "\n")
	if len(listing.Commands) == 0 {
		sb.WriteString("  (none defined)\n")
	} else {
		for _, c := range listing.Commands {
			fmt.Fprintf(&sb, "  /%s\n", c.ID)
		}
	}

	return sb.String()
}
