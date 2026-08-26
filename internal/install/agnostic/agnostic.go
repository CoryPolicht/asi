// Package agnostic implements the Tier-1 (tool-neutral) install path.
//
// It renders catalog entries to .agents/ trees and copies shared scripts
// and skill sidecar resources.
package agnostic

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/install/skillres"
	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/render"
	"github.com/corypolicht/asi/internal/track"
)

// _skillResourceIgnoredDirs is the shared sidecar ignore list. It lives in
// internal/install/skillres so the overlay path applies exactly the same rules.
var _skillResourceIgnoredDirs = skillres.IgnoredDirs

// ---------------------------------------------------------------------------
// AgnosticPaths — destination paths
// ---------------------------------------------------------------------------

// AgnosticPaths returns install destination paths for the agnostic tier.
//
// Scope "local" → repoRoot/.agents/{agents,skills}
// Scope "global" → ~/.agents/{agents,skills}
// Scope "both" → both
func AgnosticPaths(scope, repoRoot string) []map[string]string {
	destinations := []map[string]string{}
	if scope == "local" || scope == "both" {
		destinations = append(destinations, map[string]string{
			"agents": filepath.Join(repoRoot, ".agents", "agents"),
			"skills": filepath.Join(repoRoot, ".agents", "skills"),
		})
	}
	if scope == "global" || scope == "both" {
		home := os.Getenv("HOME")
		if home == "" {
			home = os.Getenv("USERPROFILE")
		}
		if home == "" {
			home = "/tmp/asi-home"
		}
		destinations = append(destinations, map[string]string{
			"agents": filepath.Join(home, ".agents", "agents"),
			"skills": filepath.Join(home, ".agents", "skills"),
		})
	}
	return destinations
}

// ---------------------------------------------------------------------------
// CopySharedScripts
// ---------------------------------------------------------------------------

// CopySharedScripts copies shared scripts from catalog/scripts/*.py to the
// workspace root. Only for local scope.
func CopySharedScripts(catalogRoot, repoRoot string, dryRun bool) ([]track.Asset, error) {
	scriptsDir := filepath.Join(catalogRoot, "scripts")
	info, err := os.Stat(scriptsDir)
	if err != nil || !info.IsDir() {
		return []track.Asset{}, nil
	}

	entries, err := os.ReadDir(scriptsDir)
	if err != nil {
		return nil, fmt.Errorf("agnostic: read scripts dir: %w", err)
	}

	var installed []track.Asset
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".py") {
			continue
		}
		src := filepath.Join(scriptsDir, entry.Name())
		dst := filepath.Join(repoRoot, entry.Name())
		if dryRun {
			msg.Info(fmt.Sprintf("[shared-script] %s -> %s", entry.Name(), dst))
			installed = append(installed, track.Asset{
				Type:   "shared-script",
				ID:     entry.Name(),
				Target: "agnostic",
				Path:   dst,
			})
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			msg.Warn(fmt.Sprintf("agnostic: skip script %s: %v", entry.Name(), err))
			continue
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return installed, fmt.Errorf("agnostic: copy script %s: %w", entry.Name(), err)
		}
		msg.Info(fmt.Sprintf("[shared-script] %s -> %s", entry.Name(), dst))
		installed = append(installed, track.Asset{
			Type:   "shared-script",
			ID:     entry.Name(),
			Target: "agnostic",
			Path:   dst,
		})
	}
	return installed, nil
}

// ---------------------------------------------------------------------------
// CopySkillResources
// ---------------------------------------------------------------------------

// CopySkillResources copies non-SKILL.md sidecar resources from
// catalog/skills/{skillID}/ into destDir.
func CopySkillResources(catalogRoot, skillID, destDir string, dryRun bool, targetName string) ([]track.Asset, error) {
	sourceDir := filepath.Join(catalogRoot, "skills", skillID)
	info, err := os.Stat(sourceDir)
	if err != nil || !info.IsDir() {
		return []track.Asset{}, nil
	}

	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("agnostic: read skill dir %s: %w", sourceDir, err)
	}

	var installed []track.Asset
	for _, entry := range entries {
		if entry.Name() == "SKILL.md" {
			continue
		}
		if entry.IsDir() && _skillResourceIgnoredDirs[entry.Name()] {
			continue
		}

		sourcePath := filepath.Join(sourceDir, entry.Name())
		targetPath := filepath.Join(destDir, entry.Name())

		// Record as a single asset per sidecar entry (dir or file).
		installed = append(installed, track.Asset{
			Type:   "skill-resource",
			ID:     skillID,
			Target: targetName,
			Path:   targetPath,
		})

		if dryRun {
			msg.Info(fmt.Sprintf("[skill-resource] %s -> %s", entry.Name(), targetPath))
			continue
		}

		if entry.IsDir() {
			if err := copyTreeIgnore(sourcePath, targetPath, _skillResourceIgnoredDirs); err != nil {
				return installed, fmt.Errorf("agnostic: copy skill resource dir %s: %w", entry.Name(), err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return installed, fmt.Errorf("agnostic: create skill resource dir %s: %w", filepath.Dir(targetPath), err)
			}
			data, err := os.ReadFile(sourcePath)
			if err != nil {
				return installed, fmt.Errorf("agnostic: read skill resource %s: %w", sourcePath, err)
			}
			if err := os.WriteFile(targetPath, data, 0o644); err != nil {
				return installed, fmt.Errorf("agnostic: write skill resource %s: %w", targetPath, err)
			}
		}
	}
	return installed, nil
}

// copyTreeIgnore recursively copies src into dst, skipping dirs in ignore.
func copyTreeIgnore(src, dst string, ignore map[string]bool) error {
	return skillres.CopyTree(src, dst, ignore)
}

// ---------------------------------------------------------------------------
// Install — main entry point
// ---------------------------------------------------------------------------

// InstallOptions configures an agnostic install run.
type InstallOptions struct {
	CatalogRoot string
	RepoRoot    string
	Scope       string
	Categories  []string
	Domains     []string
	Agents      []string
	Skills      []string
	DryRun      bool
	UseTargets  bool
}

// Install renders catalog entries to .agents/ trees per scope.
// Returns installed asset records.
func Install(opts InstallOptions) ([]track.Asset, error) {
	catalogRoot := opts.CatalogRoot
	repoRoot := opts.RepoRoot
	scope := opts.Scope
	domains := opts.Domains
	categories := opts.Categories
	agentIDs := opts.Agents
	skillIDs := opts.Skills
	dryRun := opts.DryRun
	useTargets := opts.UseTargets

	// Check catalog root exists.
	catalogInfo, err := os.Stat(catalogRoot)
	if err != nil || !catalogInfo.IsDir() {
		msg.Warn(fmt.Sprintf("catalog directory not found: %s", catalogRoot))
		return []track.Asset{}, nil
	}

	// Read agents.json.
	agentsPath := filepath.Join(catalogRoot, "agents.json")
	agentsData, err := os.ReadFile(agentsPath)
	if os.IsNotExist(err) {
		msg.Warn(fmt.Sprintf("catalog file not found: %s", agentsPath))
		return []track.Asset{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agnostic: read agents.json: %w", err)
	}
	var agents []catalog.Agent
	if err := json.Unmarshal(agentsData, &agents); err != nil {
		return nil, fmt.Errorf("agnostic: parse agents.json: %w", err)
	}

	// Read skills.json.
	skillsPath := filepath.Join(catalogRoot, "skills.json")
	skillsData, err := os.ReadFile(skillsPath)
	if os.IsNotExist(err) {
		msg.Warn(fmt.Sprintf("catalog file not found: %s", skillsPath))
		return []track.Asset{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agnostic: read skills.json: %w", err)
	}
	var skills []catalog.Skill
	if err := json.Unmarshal(skillsData, &skills); err != nil {
		return nil, fmt.Errorf("agnostic: parse skills.json: %w", err)
	}

	// Snapshot the full catalog's agent IDs so the agent-ID filter below can
	// report unknown IDs even after the domain/category narrowing.
	knownAgentIDs := make(map[string]bool, len(agents))
	for _, a := range agents {
		knownAgentIDs[a.ID] = true
	}

	// Apply skill ID filter first (before domain/category).
	if len(skillIDs) > 0 {
		skillSet := make(map[string]bool, len(skillIDs))
		for _, sid := range skillIDs {
			skillSet[sid] = true
		}
		var filteredSkills []catalog.Skill
		for _, s := range skills {
			if skillSet[s.ID] {
				filteredSkills = append(filteredSkills, s)
			}
		}
		skills = filteredSkills

		// Couple agents to the selected skills unless an explicit agent list is
		// present, in which case the agent-ID filter owns agent selection.
		if len(agentIDs) == 0 {
			var filteredAgents []catalog.Agent
			for _, a := range agents {
				for _, sid := range a.Skills {
					if skillSet[sid] {
						filteredAgents = append(filteredAgents, a)
						break
					}
				}
			}
			agents = filteredAgents
		}
		msg.Info(fmt.Sprintf("skill filter: %d agents, %d skills match", len(agents), len(skills)))
	}

	// Apply domain filter.
	if len(domains) > 0 {
		agents = filterByDomains(agents, domains)
		skills = filterByDomainsSkills(skills, domains)
		msg.Info(fmt.Sprintf("domain filter: %d agents, %d skills match", len(agents), len(skills)))
	}

	// Resolve category specs.
	var categorySpecs []catalog.CategorySpec
	if len(categories) > 0 {
		catMap, err := catalog.LoadCategories(catalogRoot)
		if err != nil {
			return nil, fmt.Errorf("agnostic: load categories: %w", err)
		}
		categorySpecs, _ = catalog.SelectedSpecs(catMap, categories)
	}

	// Apply category filter.
	if len(categorySpecs) > 0 {
		agents = filterByCategoryAgents(agents, categorySpecs)
		skills = filterByCategorySkills(skills, categorySpecs)
		msg.Info(fmt.Sprintf("category filter: %d agents, %d skills match", len(agents), len(skills)))
	}

	// Apply the agent-ID filter last — it is the most specific selection, so it
	// narrows whatever the domain/category filters kept.
	if len(agentIDs) > 0 {
		for _, id := range agentIDs {
			if !knownAgentIDs[id] {
				msg.Warn(fmt.Sprintf("agent filter: unknown agent ID %q", id))
			}
		}
		agentSet := make(map[string]bool, len(agentIDs))
		for _, id := range agentIDs {
			agentSet[id] = true
		}
		var filteredAgents []catalog.Agent
		for _, a := range agents {
			if agentSet[a.ID] {
				filteredAgents = append(filteredAgents, a)
			}
		}
		agents = filteredAgents
		msg.Info(fmt.Sprintf("agent filter: %d agents match", len(agents)))

		// No explicit skill selection: install each selected agent's declared
		// skills instead (union, intersected with any earlier domain/category
		// narrowing).
		if len(skillIDs) == 0 {
			coupled := make(map[string]bool)
			for _, a := range agents {
				for _, sid := range a.Skills {
					coupled[sid] = true
				}
			}
			var coupledSkills []catalog.Skill
			for _, s := range skills {
				if coupled[s.ID] {
					coupledSkills = append(coupledSkills, s)
				}
			}
			skills = coupledSkills
			msg.Info(fmt.Sprintf("agent coupling: %d skills match", len(skills)))
		}
	}

	// An unfiltered run wipes the destination trees and rewrites them; any
	// filter layers a subset on top of what is already there.
	isFiltered := len(domains) > 0 || len(categorySpecs) > 0 || len(skillIDs) > 0 || len(agentIDs) > 0

	// Resolve destinations.
	destinations := AgnosticPaths(scope, repoRoot)

	// Build membership maps for category fragment injection.
	agentCategoryMap := make(map[string][]catalog.CategorySpec)
	skillCategoryMap := make(map[string][]catalog.CategorySpec)
	if len(categorySpecs) > 0 {
		agentIDs := make(map[string]bool)
		skillIDs := make(map[string]bool)
		for _, a := range agents {
			agentIDs[a.ID] = true
		}
		for _, s := range skills {
			skillIDs[s.ID] = true
		}
		for _, spec := range categorySpecs {
			for _, aid := range spec.Agents {
				if agentIDs[aid] {
					agentCategoryMap[aid] = append(agentCategoryMap[aid], spec)
				}
			}
			for _, sid := range spec.Skills {
				if skillIDs[sid] {
					skillCategoryMap[sid] = append(skillCategoryMap[sid], spec)
				}
			}
		}
	}

	// Resolve targets dir.
	targetsDir := filepath.Join(filepath.Dir(catalogRoot), "targets", "agnostic")

	// Track installed assets.
	var allInstalled []track.Asset

	for _, dest := range destinations {
		agentsDir := dest["agents"]
		skillsDir := dest["skills"]

		// Remove stale dirs for unfiltered runs.
		if !dryRun && !isFiltered {
			if _, err := os.Stat(agentsDir); err == nil {
				_ = os.RemoveAll(agentsDir)
			}
			if _, err := os.Stat(skillsDir); err == nil {
				_ = os.RemoveAll(skillsDir)
			}
		}

		// Install agents.
		for _, agent := range agents {
			aid := agent.ID
			agentSpecs := agentCategoryMap[aid]
			// RenderAgent performs category-fragment injection itself; pass
			// the per-agent selected category names through.
			var agentCategories []string
			for _, s := range agentSpecs {
				agentCategories = append(agentCategories, s.Name)
			}

			var content string
			if useTargets {
				src := filepath.Join(targetsDir, "agents", aid+".md")
				if data, err := os.ReadFile(src); err == nil {
					content = string(data)
				} else {
					content, _, _ = render.RenderAgent(agent, "agnostic", catalogRoot, agentCategories)
				}
			} else {
				content, _, _ = render.RenderAgent(agent, "agnostic", catalogRoot, agentCategories)
			}

			outPath := filepath.Join(agentsDir, aid+".md")
			if dryRun {
				msg.Info(fmt.Sprintf("[dry-run] agnostic [agent] %s -> %s", aid, outPath))
				allInstalled = append(allInstalled, track.Asset{
					Type:   "agent",
					ID:     aid,
					Target: "agnostic",
					Path:   outPath,
				})
				continue
			}
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return allInstalled, fmt.Errorf("agnostic: create agents dir: %w", err)
			}
			if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
				return allInstalled, fmt.Errorf("agnostic: write agent %s: %w", aid, err)
			}
			msg.Info(fmt.Sprintf("agnostic [agent] %s -> %s", aid, outPath))
			allInstalled = append(allInstalled, track.Asset{
				Type:   "agent",
				ID:     aid,
				Target: "agnostic",
				Path:   outPath,
			})
		}

		// Install skills.
		for _, skill := range skills {
			sid := skill.ID
			skillSpecs := skillCategoryMap[sid]
			// RenderSkill performs category-fragment injection itself; pass
			// the per-skill selected category names through.
			var skillCategories []string
			for _, s := range skillSpecs {
				skillCategories = append(skillCategories, s.Name)
			}

			outPath := filepath.Join(skillsDir, sid, "SKILL.md")
			copiedFromTargets := false

			if useTargets {
				srcDir := filepath.Join(targetsDir, "skills", sid)
				src := filepath.Join(srcDir, "SKILL.md")
				if _, err := os.Stat(src); err == nil {
					if !dryRun {
						if err := copyTreeIgnore(srcDir, filepath.Join(skillsDir, sid), _skillResourceIgnoredDirs); err != nil {
							return allInstalled, fmt.Errorf("agnostic: copy skill from targets: %w", err)
						}
					}
					// Record skill-resource assets from targets.
					entries, err := os.ReadDir(srcDir)
					if err == nil {
						for _, entry := range entries {
							if entry.Name() == "SKILL.md" {
								continue
							}
							if entry.IsDir() && _skillResourceIgnoredDirs[entry.Name()] {
								continue
							}
							allInstalled = append(allInstalled, track.Asset{
								Type:   "skill-resource",
								ID:     sid,
								Target: "agnostic",
								Path:   filepath.Join(skillsDir, sid, entry.Name()),
							})
						}
					}
					// Record the SKILL.md as a skill-typed asset (parity with non-use-targets path).
					allInstalled = append(allInstalled, track.Asset{
						Type:   "skill",
						ID:     sid,
						Target: "agnostic",
						Path:   outPath,
					})
					copiedFromTargets = true
				}
			}

			if !copiedFromTargets {
				content, err := render.RenderSkill(skill, "agnostic", catalogRoot, skillCategories)
				if err != nil {
					return allInstalled, fmt.Errorf("agnostic: render skill %s: %w", sid, err)
				}
				if dryRun {
					msg.Info(fmt.Sprintf("[dry-run] agnostic [skill] %s -> %s", sid, outPath))
				} else {
					if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
						return allInstalled, fmt.Errorf("agnostic: create skill dir %s: %w", filepath.Dir(outPath), err)
					}
					if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
						return allInstalled, fmt.Errorf("agnostic: write skill %s: %w", sid, err)
					}
					msg.Info(fmt.Sprintf("agnostic [skill] %s -> %s", sid, outPath))
				}
				allInstalled = append(allInstalled, track.Asset{
					Type:   "skill",
					ID:     sid,
					Target: "agnostic",
					Path:   outPath,
				})

				// Copy skill resources.
				resources, err := CopySkillResources(catalogRoot, sid, filepath.Join(skillsDir, sid), dryRun, "agnostic")
				if err != nil {
					return allInstalled, err
				}
				allInstalled = append(allInstalled, resources...)
			}
		}
	}

	// Install shared scripts (local scope only). An agent-driven install
	// (--agent with no --skill) places the selected agents plus their declared
	// skills, but not the workspace shared scripts, which back the
	// qwen-implement workflow rather than agent selection.
	agentOnly := len(agentIDs) > 0 && len(skillIDs) == 0
	if (scope == "local" || scope == "both") && !agentOnly {
		scripts, err := CopySharedScripts(catalogRoot, repoRoot, dryRun)
		if err != nil {
			return allInstalled, err
		}
		allInstalled = append(allInstalled, scripts...)
	}

	return allInstalled, nil
}

// ---------------------------------------------------------------------------
// Local filter helpers — work on pre-filtered slices
// ---------------------------------------------------------------------------

// filterByDomains mirrors catalog.FilterByDomains but for []catalog.Agent.
func filterByDomains(agents []catalog.Agent, domains []string) []catalog.Agent {
	if len(domains) == 0 {
		return agents
	}
	normalized := make(map[string]bool, len(domains))
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		normalized[strings.ToLower(d)] = true
	}
	out := make([]catalog.Agent, 0, len(agents))
	for _, e := range agents {
		for _, pd := range e.ProjectDomains {
			if normalized[strings.ToLower(pd)] {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

// filterByDomainsSkills mirrors the domain filter but for []catalog.Skill.
func filterByDomainsSkills(skills []catalog.Skill, domains []string) []catalog.Skill {
	if len(domains) == 0 {
		return skills
	}
	normalized := make(map[string]bool, len(domains))
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		normalized[strings.ToLower(d)] = true
	}
	out := make([]catalog.Skill, 0, len(skills))
	for _, e := range skills {
		for _, pd := range e.ProjectDomains {
			if normalized[strings.ToLower(pd)] {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

// filterByCategoryAgents filters agents by membership in the category spec maps.
func filterByCategoryAgents(agents []catalog.Agent, specs []catalog.CategorySpec) []catalog.Agent {
	allowed := catalog.UnionIDs(specs, "agents")
	if len(allowed) == 0 {
		return agents
	}
	out := make([]catalog.Agent, 0, len(agents))
	for _, a := range agents {
		if allowed[a.ID] {
			out = append(out, a)
		}
	}
	return out
}

// filterByCategorySkills filters skills by membership in the category spec maps.
func filterByCategorySkills(skills []catalog.Skill, specs []catalog.CategorySpec) []catalog.Skill {
	allowed := catalog.UnionIDs(specs, "skills")
	if len(allowed) == 0 {
		return skills
	}
	out := make([]catalog.Skill, 0, len(skills))
	for _, s := range skills {
		if allowed[s.ID] {
			out = append(out, s)
		}
	}
	return out
}
