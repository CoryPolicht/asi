// Package overlay implements the Tier-2 (tool-specific) overlay install path.
//
// It resolves per-target install destinations, renders agents/skills from
// catalog metadata + overrides, and merges first-class harness addons
// (slash commands, hooks, MCP servers) into the target's settings.
package overlay

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/fsutil"
	"github.com/corypolicht/asi/internal/install/profile"
	"github.com/corypolicht/asi/internal/install/skillres"
	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/render"
	"github.com/corypolicht/asi/internal/track"

	"github.com/corypolicht/asi/internal/install/agnostic"
)

// Destination holds the agent and skill install directories for a single scope.
type Destination struct {
	Agents string
	Skills *string // nil means "skip skills"
}

// OverlayDestinations returns install destination path dicts for a target+scope combination.
// Each Destination has Agents (always set) and Skills (nil means skip).
// Errors when a "global" destination cannot be resolved (e.g. no home
// directory available) — callers must not silently fall back to a relative
// path.
func OverlayDestinations(target, scope string, repoRoot string) ([]Destination, error) {
	var destinations []Destination

	if scope == "local" || scope == "both" {
		d, err := destForTarget(target, repoRoot, false)
		if err != nil {
			return nil, err
		}
		destinations = append(destinations, d)
	}

	if scope == "global" || scope == "both" {
		d, err := destForTarget(target, "", true)
		if err != nil {
			return nil, err
		}
		destinations = append(destinations, d)
	}

	return destinations, nil
}

// destForTarget returns a single Destination for a (target, local, global) tuple.
func destForTarget(target string, repoRoot string, global bool) (Destination, error) {
	var base string
	switch target {
	case "claude":
		if global {
			home, err := homeDir()
			if err != nil {
				return Destination{}, err
			}
			base = home
		} else {
			base = repoRoot
		}
	case "copilot":
		if global {
			p := copilotUserPromptsOrPanic()
			return Destination{Agents: p, Skills: nil}, nil
		} else {
			base = repoRoot
		}
	case "openai":
		if global {
			home, err := homeDir()
			if err != nil {
				return Destination{}, err
			}
			base = home
		} else {
			base = repoRoot
		}
	case "gemini":
		if global {
			home, err := homeDir()
			if err != nil {
				return Destination{}, err
			}
			base = home
		} else {
			base = repoRoot
		}
	default:
		return Destination{}, fmt.Errorf("unsupported overlay target %q", target)
	}

	agents := filepath.Join(base, dotDir(target), "agents")
	var skills *string
	if target == "copilot" && global {
		// Copilot global: skip skills (user-level skills are not standardized)
		skills = nil
	} else if target == "openai" {
		// OpenAI/Codex reads skills from .agents/skills (agnostic tier)
		skills = nil
	} else {
		s := filepath.Join(base, dotDir(target), "skills")
		skills = &s
	}

	return Destination{Agents: agents, Skills: skills}, nil
}

// copilotUserPromptsOrPanic returns the OS-specific VS Code user prompts
// path (APPDATA on Windows, Application Support on darwin, ~/.config
// elsewhere — Python parity: install_dev_tools/utils.py). Panics on
// failure because global scope has no usable fallback destination.
func copilotUserPromptsOrPanic() string {
	p, err := fsutil.CopilotUserPromptsPath()
	if err != nil {
		panic(err.Error())
	}
	return p
}

// dotDir returns the dot-dir name for a target.
func dotDir(target string) string {
	switch target {
	case "claude":
		return ".claude"
	case "copilot":
		return ".github"
	case "openai":
		return ".codex"
	case "gemini":
		return ".gemini"
	default:
		return ""
	}
}

// Install performs a Tier-2 overlay install for a single target+scope.
//
// It renders agents and skills from catalog overrides, writes them to the
// per-target destinations, and merges first-class harness addons (slash
// commands, hooks, MCP servers) when categories are provided.
//
// Returns a slice of track.Asset describing every installed asset.
func Install(
	catalogRoot, targetsRoot, repoRoot string,
	scope, target string,
	domains, categories, agents, skills []string,
	dryRun bool,
) ([]track.Asset, error) {
	return InstallWithOptions(catalogRoot, targetsRoot, repoRoot, scope, target,
		domains, categories, agents, skills, dryRun, render.Options{})
}

// InstallWithOptions is Install with an out-of-catalog render override layer
// (currently per-agent model overrides) applied on top.
func InstallWithOptions(
	catalogRoot, targetsRoot, repoRoot string,
	scope, target string,
	domains, categories, agents, skills []string,
	dryRun bool,
	renderOpts render.Options,
) ([]track.Asset, error) {
	destinations, err := OverlayDestinations(target, scope, repoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve overlay destinations for target %q scope %q: %w", target, scope, err)
	}

	// Load catalog indexes.
	agentIndex, err := loadAgentIndex(catalogRoot)
	if err != nil {
		// Missing agents.json is non-fatal — warn and continue with empty.
		msg.Warn(fmt.Sprintf("unable to read agents.json: %v", err))
		agentIndex = make(map[string]catalog.Agent)
	}
	skillIndex, err := loadSkillIndex(catalogRoot)
	if err != nil {
		msg.Warn(fmt.Sprintf("unable to read skills.json: %v", err))
		skillIndex = make(map[string]catalog.Skill)
	}

	fullAgentIDs := make(map[string]bool, len(agentIndex))
	for k := range agentIndex {
		fullAgentIDs[k] = true
	}
	fullSkillIDs := make(map[string]bool, len(skillIndex))
	for k := range skillIndex {
		fullSkillIDs[k] = true
	}

	// Apply domain filter.
	if len(domains) > 0 {
		agentIndex = filterByDomains(agentIndex, domains)
		skillIndex = filterBySkills(skillIndex, domains)
		msg.Info(fmt.Sprintf("domain filter (%s): %d agents, %d skills match", target, len(agentIndex), len(skillIndex)))
	}

	// Apply category filter.
	if len(categories) > 0 {
		categorySpecs, err := loadCategories(catalogRoot)
		if err != nil {
			msg.Warn(fmt.Sprintf("unable to load categories: %v", err))
		} else {
			selected := selectedSpecs(categorySpecs, categories)
			agentIndex = filterByCategories(agentIndex, selected, "agents")
			skillIndex = filterBySkillsByCategories(skillIndex, selected)
			msg.Info(fmt.Sprintf("category filter (%s): %d agents, %d skills match", target, len(agentIndex), len(skillIndex)))
		}
	}

	// Apply agent ID filter.
	if len(agents) > 0 {
		agentSet := make(map[string]bool, len(agents))
		for _, a := range agents {
			agentSet[a] = true
		}
		filtered := make(map[string]catalog.Agent, len(agentIndex))
		for k, v := range agentIndex {
			if agentSet[k] {
				filtered[k] = v
			}
		}
		agentIndex = filtered
		msg.Info(fmt.Sprintf("agent filter (%s): %d agents, %d skills match", target, len(agentIndex), len(skillIndex)))
	}

	// Apply skill ID filter.
	if len(skills) > 0 {
		skillSet := make(map[string]bool, len(skills))
		for _, s := range skills {
			skillSet[s] = true
		}
		filteredSkills := make(map[string]catalog.Skill, len(skillIndex))
		for k, v := range skillIndex {
			if skillSet[k] {
				filteredSkills[k] = v
			}
		}
		skillIndex = filteredSkills
		msg.Info(fmt.Sprintf("skill filter (%s): %d agents, %d skills match", target, len(agentIndex), len(skillIndex)))
	}

	// Build Copilot displayName→id mapping.
	var copilotNameToID map[string]string
	if target == "copilot" {
		copilotNameToID, _ = loadCopilotDisplayNameToID(catalogRoot)
	}

	// Build filename→id reverse mapping for agents with filename override.
	filenameToID := make(map[string]string)
	for aid, agent := range agentIndex {
		if fn := agent.Filename; fn != "" {
			filenameToID[fn] = aid
		}
	}

	// Determine install-all flags.
	overridesAgentsDir := filepath.Join(catalogRoot, "overrides", target, "agents")
	overridesSkillsDir := filepath.Join(catalogRoot, "overrides", target, "skills")
	installAllAgents := dirHasAllMD(overridesAgentsDir)
	installAllSkills := dirHasAllMD(overridesSkillsDir)

	var allAssets []track.Asset
	var writeErrs []error

	for _, dest := range destinations {
		// --- agents ---
		if installAllAgents {
			for aid := range agentIndex {
				agent := agentIndex[aid]
				filename := agentFilename(agent, target)
				content, _ := renderAgent(agent, target, catalogRoot, categories, renderOpts)
				dst := filepath.Join(dest.Agents, filename)
				if err := writeFile(dst, content, dryRun); err != nil {
					writeErrs = append(writeErrs, err)
				}
				allAssets = append(allAssets, track.Asset{
					Type:   "agent",
					ID:     aid,
					Target: target,
					Path:   dst,
				})
				if !dryRun {
					msg.Info(fmt.Sprintf("%s [agent] %s -> %s", target, filename, dst))
				} else {
					msg.Info(fmt.Sprintf("[dry-run] %s [agent] %s -> %s", target, filename, dst))
				}
			}
		} else if _, err := os.Stat(overridesAgentsDir); err == nil {
			entries, _ := os.ReadDir(overridesAgentsDir)
			for _, entry := range entries {
				if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
					continue
				}
				stem := strings.TrimSuffix(entry.Name(), ".md")
				var assetID string
				if target == "copilot" {
					assetID = copilotNameToID[stem]
					if assetID == "" {
						assetID = stem
					}
				} else {
					// Check filename override first, then fall back to id match.
					if id, ok := filenameToID[stem]; ok {
						assetID = id
					} else {
						assetID = stem
					}
				}

				agent := agentIndex[assetID]
				if agent.ID == "" {
					if fullAgentIDs[assetID] {
						// Filtered out — skip silently.
						continue
					}
					msg.Warn(fmt.Sprintf("override references unknown agent %q for target %q", assetID, target))
					continue
				}

				content, filename := renderAgent(agent, target, catalogRoot, categories, renderOpts)
				dst := filepath.Join(dest.Agents, filename)
				if err := writeFile(dst, content, dryRun); err != nil {
					writeErrs = append(writeErrs, err)
				}
				allAssets = append(allAssets, track.Asset{
					Type:   "agent",
					ID:     assetID,
					Target: target,
					Path:   dst,
				})
				if !dryRun {
					msg.Info(fmt.Sprintf("%s [agent] %s -> %s", target, filename, dst))
				} else {
					msg.Info(fmt.Sprintf("[dry-run] %s [agent] %s -> %s", target, filename, dst))
				}
			}
		}

		// --- skills ---
		if dest.Skills == nil {
			if target == "openai" {
				msg.Info("Skipping OpenAI/Codex overlay skills; Codex reads skills from .agents/skills.")
			} else {
				msg.Warn("Skipping global Copilot skills install; user-level skills are not standardized.")
			}
			continue
		}

		if installAllSkills {
			for sid := range skillIndex {
				skill := skillIndex[sid]
				dstDir := filepath.Join(*dest.Skills, sid)
				skillContent := renderSkill(skill, target, catalogRoot, categories)
				dst := filepath.Join(dstDir, "SKILL.md")
				if err := writeFile(dst, skillContent, dryRun); err != nil {
					writeErrs = append(writeErrs, err)
				}
				allAssets = append(allAssets, track.Asset{
					Type:   "skill",
					ID:     sid,
					Target: target,
					Path:   dst,
				})
				// Copy skill resources.
				resources, resErrs := copySkillResources(catalogRoot, sid, dstDir, dryRun, target)
				allAssets = append(allAssets, resources...)
				writeErrs = append(writeErrs, resErrs...)
				if !dryRun {
					msg.Info(fmt.Sprintf("%s [skill] %s -> %s", target, sid, dstDir))
				} else {
					msg.Info(fmt.Sprintf("[dry-run] %s [skill] %s -> %s", target, sid, dstDir))
				}
			}
		} else if _, err := os.Stat(overridesSkillsDir); err == nil {
			entries, _ := os.ReadDir(overridesSkillsDir)
			for _, entry := range entries {
				if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
					continue
				}
				skillID := strings.TrimSuffix(entry.Name(), ".md")
				skill := skillIndex[skillID]
				if skill.ID == "" {
					if fullSkillIDs[skillID] {
						continue
					}
					msg.Warn(fmt.Sprintf("override references unknown skill %q for target %q", skillID, target))
					continue
				}

				dstDir := filepath.Join(*dest.Skills, skillID)
				skillContent := renderSkill(skill, target, catalogRoot, categories)
				dst := filepath.Join(dstDir, "SKILL.md")
				if err := writeFile(dst, skillContent, dryRun); err != nil {
					writeErrs = append(writeErrs, err)
				}
				allAssets = append(allAssets, track.Asset{
					Type:   "skill",
					ID:     skillID,
					Target: target,
					Path:   dst,
				})
				resources, resErrs := copySkillResources(catalogRoot, skillID, dstDir, dryRun, target)
				allAssets = append(allAssets, resources...)
				writeErrs = append(writeErrs, resErrs...)
				if !dryRun {
					msg.Info(fmt.Sprintf("%s [skill] %s -> %s", target, skillID, dstDir))
				} else {
					msg.Info(fmt.Sprintf("[dry-run] %s [skill] %s -> %s", target, skillID, dstDir))
				}
			}
		}
	}

	// First-class harness addons (per-target).
	if len(categories) > 0 {
		categorySpecs, err := loadCategories(catalogRoot)
		if err != nil {
			msg.Warn(fmt.Sprintf("unable to load categories for addons: %v", err))
		} else {
			selected := selectedSpecs(categorySpecs, categories)

			// Slash commands: claude only.
			if target == "claude" {
				commandIDs := unionIDs(selected, "slash_commands")
				if len(commandIDs) > 0 {
					cmdAssets, err := agnostic.InstallSlashCommands(catalogRoot, repoRoot, scope, commandIDs, dryRun)
					if err != nil {
						msg.Warn(fmt.Sprintf("slash command install failed: %v", err))
					} else {
						allAssets = append(allAssets, cmdAssets...)
					}
				}
			}

			// Hooks: claude only.
			if target == "claude" {
				hookIDs := unionIDs(selected, "hooks")
				if len(hookIDs) > 0 {
					hookAssets, err := InstallHooks(catalogRoot, repoRoot, scope, hookIDs, dryRun)
					if err != nil {
						msg.Warn(fmt.Sprintf("hook install failed: %v", err))
					} else {
						allAssets = append(allAssets, hookAssets...)
					}
				}
			}

			// MCP servers: claude + gemini.
			if target == "claude" || target == "gemini" {
				mcpIDs := unionIDs(selected, "mcp_servers")
				if len(mcpIDs) > 0 {
					mcpAssets, err := InstallMCPServers(catalogRoot, repoRoot, scope, target, mcpIDs, dryRun, false, nil)
					if err != nil {
						msg.Warn(fmt.Sprintf("MCP install failed: %v", err))
					} else {
						allAssets = append(allAssets, mcpAssets...)
					}
				}
			}
		}
	}

	if len(writeErrs) > 0 {
		return allAssets, fmt.Errorf("%d file write(s) failed during overlay install: %w", len(writeErrs), errors.Join(writeErrs...))
	}
	return allAssets, nil
}

// InstallWithProfileDest performs a profile-scoped overlay install using the
// provided pre-resolved agent and skill paths. It filters agents and skills
// against the keep-list so only explicitly listed entries are installed.
func InstallWithProfileDest(
	catalogRoot, targetsRoot, repoRoot string,
	agentsPath, skillsPath string,
	domains, categories []string,
	agentsList, skillsList []string,
	dryRun bool,
	pkList []profile.ProfileEntry,
) ([]track.Asset, error) {
	return InstallWithProfileDestOptions(catalogRoot, targetsRoot, repoRoot,
		agentsPath, skillsPath, domains, categories, agentsList, skillsList,
		dryRun, pkList, render.Options{})
}

// InstallWithProfileDestOptions is InstallWithProfileDest with an
// out-of-catalog render override layer applied on top.
func InstallWithProfileDestOptions(
	catalogRoot, targetsRoot, repoRoot string,
	agentsPath, skillsPath string,
	domains, categories []string,
	agentsList, skillsList []string,
	dryRun bool,
	pkList []profile.ProfileEntry,
	renderOpts render.Options,
) ([]track.Asset, error) {
	var allAssets []track.Asset
	var writeErrs []error

	agentIndex, err := loadAgentIndex(catalogRoot)
	if err != nil {
		return nil, fmt.Errorf("load agents.json: %w", err)
	}

	skillIndex, err := loadSkillIndex(catalogRoot)
	if err != nil {
		return nil, fmt.Errorf("load skills.json: %w", err)
	}

	// Build the set of entries to install from the keep-list.
	type installTarget struct {
		agent   *catalog.Agent
		skill   *catalog.Skill
		isAgent bool
	}

	// inKeepList checks whether id+type is present in the profile entry list.
	inKeepList := func(id, typ string) bool {
		for _, e := range pkList {
			if e.ID == id && e.Type == typ {
				return true
			}
		}
		return false
	}

	var targets []installTarget
	for _, agent := range agentIndex {
		if inKeepList(agent.ID, "agent") {
			targets = append(targets, installTarget{agent: &agent, isAgent: true})
		}
	}
	for _, skill := range skillIndex {
		if inKeepList(skill.ID, "skill") {
			targets = append(targets, installTarget{skill: &skill, isAgent: false})
		}
	}

	// Deduplicate against explicit CLI lists.
	for _, id := range agentsList {
		agent := agentIndex[id]
		if agent.ID != "" && inKeepList(id, "agent") {
			targets = append(targets, installTarget{agent: &agent, isAgent: true})
		}
	}
	for _, id := range skillsList {
		skill := skillIndex[id]
		if skill.ID != "" && inKeepList(id, "skill") {
			targets = append(targets, installTarget{skill: &skill, isAgent: false})
		}
	}

	for _, t := range targets {
		if t.isAgent {
			agent := *t.agent
			filename := agentFilename(agent, "claude")
			content, _ := renderAgent(agent, "claude", catalogRoot, categories, renderOpts)
			dst := filepath.Join(agentsPath, filename)
			if err := writeFile(dst, content, dryRun); err != nil {
				writeErrs = append(writeErrs, err)
			}
			allAssets = append(allAssets, track.Asset{
				Type:   "agent",
				ID:     agent.ID,
				Target: "claude",
				Path:   dst,
			})
			if !dryRun {
				msg.Info(fmt.Sprintf("claude [agent] %s -> %s", agent.ID, dst))
			} else {
				msg.Info(fmt.Sprintf("[dry-run] claude [agent] %s -> %s", agent.ID, dst))
			}
		} else {
			skill := *t.skill
			dstDir := filepath.Join(skillsPath, skill.ID)
			skillContent := renderSkill(skill, "claude", catalogRoot, categories)
			dst := filepath.Join(dstDir, "SKILL.md")
			if err := writeFile(dst, skillContent, dryRun); err != nil {
				writeErrs = append(writeErrs, err)
			}
			allAssets = append(allAssets, track.Asset{
				Type:   "skill",
				ID:     skill.ID,
				Target: "claude",
				Path:   dst,
			})
			resources, resErrs := copySkillResources(catalogRoot, skill.ID, dstDir, dryRun, "claude")
			allAssets = append(allAssets, resources...)
			writeErrs = append(writeErrs, resErrs...)
			if !dryRun {
				msg.Info(fmt.Sprintf("claude [skill] %s -> %s", skill.ID, dstDir))
			} else {
				msg.Info(fmt.Sprintf("[dry-run] claude [skill] %s -> %s", skill.ID, dstDir))
			}
		}
	}

	if len(writeErrs) > 0 {
		return allAssets, fmt.Errorf("%d file write(s) failed during profile overlay install: %w", len(writeErrs), errors.Join(writeErrs...))
	}
	return allAssets, nil
}

// --- helpers ---

func loadAgentIndex(catalogRoot string) (map[string]catalog.Agent, error) {
	path := filepath.Join(catalogRoot, "agents.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	index := make(map[string]catalog.Agent, len(raw))
	for _, item := range raw {
		var agent catalog.Agent
		if err := json.Unmarshal(item, &agent); err != nil {
			msg.Warn(fmt.Sprintf("dropping malformed agents.json entry: %v", err))
			continue
		}
		if agent.ID != "" {
			index[agent.ID] = agent
		}
	}
	return index, nil
}

func loadSkillIndex(catalogRoot string) (map[string]catalog.Skill, error) {
	path := filepath.Join(catalogRoot, "skills.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	index := make(map[string]catalog.Skill, len(raw))
	for _, item := range raw {
		var skill catalog.Skill
		if err := json.Unmarshal(item, &skill); err != nil {
			msg.Warn(fmt.Sprintf("dropping malformed skills.json entry: %v", err))
			continue
		}
		if skill.ID != "" {
			index[skill.ID] = skill
		}
	}
	return index, nil
}

func loadCopilotDisplayNameToID(catalogRoot string) (map[string]string, error) {
	path := filepath.Join(catalogRoot, "agents.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	mapping := make(map[string]string)
	for _, item := range raw {
		var agent catalog.Agent
		if err := json.Unmarshal(item, &agent); err != nil {
			continue
		}
		if agent.DisplayName != "" && agent.ID != "" {
			mapping[agent.DisplayName] = agent.ID
		}
	}
	return mapping, nil
}

func agentFilename(agent catalog.Agent, target string) string {
	// Codex custom subagents are discovered from standalone TOML files under
	// .codex/agents. Keep this target-specific extension authoritative even if
	// a legacy catalog filename override is present.
	if target == "openai" {
		return agent.ID + ".toml"
	}
	if fn := agent.Filename; fn != "" {
		return fn
	}
	if target == "copilot" {
		return agent.DisplayName + ".agent.md"
	}
	return agent.ID + ".md"
}

func renderAgent(agent catalog.Agent, target string, catalogRoot string, categories []string, opts render.Options) (string, string) {
	// Render agent content: resolved body > master body.
	// Frontmatter from the override layer > overrides > toolMappings.
	content, _, _ := render.RenderAgentWithOptions(agent, target, catalogRoot, categories, opts)
	filename := agentFilename(agent, target)
	return content, filename
}

func renderSkill(skill catalog.Skill, target string, catalogRoot string, categories []string) string {
	content, _ := render.RenderSkill(skill, target, catalogRoot, categories)
	return content
}

func copySkillResources(catalogRoot, skillID, dstDir string, dryRun bool, target string) ([]track.Asset, []error) {
	var assets []track.Asset
	var errs []error
	srcDir := filepath.Join(catalogRoot, "skills", skillID)
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return assets, errs
	}
	for _, entry := range entries {
		if entry.Name() == "SKILL.md" {
			continue
		}
		if entry.IsDir() && skillres.IgnoredDirs[entry.Name()] {
			continue
		}
		src := filepath.Join(srcDir, entry.Name())
		dst := filepath.Join(dstDir, entry.Name())

		// One asset per top-level sidecar entry, directory or file. A
		// directory asset stands for its whole subtree; internal/track
		// resolves it that way for status and uninstall.
		assets = append(assets, track.Asset{
			Type:   "skill-resource",
			ID:     skillID,
			Target: target,
			Path:   dst,
		})

		if dryRun {
			continue
		}

		if entry.IsDir() {
			if err := skillres.CopyTree(src, dst, skillres.IgnoredDirs); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err := writeFile(dst, readFile(src), dryRun); err != nil {
			errs = append(errs, err)
		}
	}
	return assets, errs
}

func filterByDomains(agents map[string]catalog.Agent, domains []string) map[string]catalog.Agent {
	domainSet := make(map[string]bool, len(domains))
	for _, d := range domains {
		domainSet[d] = true
	}
	result := make(map[string]catalog.Agent)
	for k, a := range agents {
		for _, d := range a.ProjectDomains {
			if domainSet[d] {
				result[k] = a
				break
			}
		}
	}
	return result
}

func filterBySkills(skills map[string]catalog.Skill, domains []string) map[string]catalog.Skill {
	domainSet := make(map[string]bool, len(domains))
	for _, d := range domains {
		domainSet[d] = true
	}
	result := make(map[string]catalog.Skill)
	for k, s := range skills {
		for _, d := range s.ProjectDomains {
			if domainSet[d] {
				result[k] = s
				break
			}
		}
	}
	return result
}

func filterByCategories(agents map[string]catalog.Agent, specs []catalog.CategorySpec, _ string) map[string]catalog.Agent {
	// Build set of included agent IDs from selected categories.
	include := make(map[string]bool)
	for _, spec := range specs {
		for _, id := range spec.Agents {
			include[id] = true
		}
	}
	// Neutral specs (empty agents list) pass through — don't filter.
	if len(specs) > 0 {
		allNeutral := true
		for _, spec := range specs {
			if len(spec.Agents) > 0 {
				allNeutral = false
				break
			}
		}
		if allNeutral {
			return agents // pass-through
		}
	}
	result := make(map[string]catalog.Agent)
	for k, a := range agents {
		if include[k] {
			result[k] = a
		}
	}
	return result
}

func filterBySkillsByCategories(skills map[string]catalog.Skill, specs []catalog.CategorySpec) map[string]catalog.Skill {
	include := make(map[string]bool)
	for _, spec := range specs {
		for _, id := range spec.Skills {
			include[id] = true
		}
	}
	if len(specs) > 0 {
		allNeutral := true
		for _, spec := range specs {
			if len(spec.Skills) > 0 {
				allNeutral = false
				break
			}
		}
		if allNeutral {
			return skills
		}
	}
	result := make(map[string]catalog.Skill)
	for k, s := range skills {
		if include[k] {
			result[k] = s
		}
	}
	return result
}

func loadCategories(catalogRoot string) ([]catalog.CategorySpec, error) {
	path := filepath.Join(catalogRoot, "categories.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var specs []catalog.CategorySpec
	if err := json.Unmarshal(data, &specs); err != nil {
		return nil, err
	}
	return specs, nil
}

func selectedSpecs(specs []catalog.CategorySpec, categories []string) []catalog.CategorySpec {
	set := make(map[string]bool, len(categories))
	for _, c := range categories {
		set[c] = true
	}
	var result []catalog.CategorySpec
	for _, s := range specs {
		if set[s.Name] {
			result = append(result, s)
		}
	}
	return result
}

func unionIDs(specs []catalog.CategorySpec, field string) []string {
	seen := make(map[string]bool)
	var ids []string
	for _, s := range specs {
		switch field {
		case "slash_commands":
			for _, id := range s.SlashCommands {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		case "hooks":
			for _, id := range s.Hooks {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		case "mcp_servers":
			for _, id := range s.MCPServers {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
	}
	return ids
}

// writeFile writes content to path, warning and returning a non-nil error
// on failure so callers can surface a non-zero exit code for a run that
// reported success but silently dropped files.
func writeFile(path, content string, dryRun bool) error {
	if dryRun {
		msg.Info(fmt.Sprintf("[dry-run] write %s", path))
		return nil
	}
	if err := backupExisting(path, content); err != nil {
		// A failed backup should never block the install itself — warn and
		// proceed, same as any other best-effort safety net.
		msg.Warn(fmt.Sprintf("backup before overwrite failed for %s: %v (continuing without backup)", path, err))
	}
	if err := fsutil.EnsureDir(filepath.Dir(path), false); err != nil {
		werr := fmt.Errorf("ensure dir %s: %w", filepath.Dir(path), err)
		msg.Warn(werr.Error())
		return werr
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		werr := fmt.Errorf("write %s: %w", path, err)
		msg.Warn(werr.Error())
		return werr
	}
	return nil
}

// backupExisting preserves a file's current content, as a timestamped
// sibling, before writeFile overwrites it with different content.
//
// This is the safety net the global ~/.claude/ scope otherwise lacks
// entirely — it has no version control of its own, so a bad render (like
// the devToolsRoot bug that silently replaced every agent's real body
// with a generic fallback template) was only recoverable here because a
// git-tracked mirror happened to exist by coincidence. Backups are
// per-file and never pruned automatically; that's a deliberate scope cut
// for a first pass, not an oversight — see the "no automatic cleanup"
// note on the corresponding task.
//
// No-ops (returns nil) when the destination doesn't exist yet (nothing to
// preserve) or already holds identical content (nothing changed).
func backupExisting(path, newContent string) error {
	existing, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if string(existing) == newContent {
		return nil
	}
	backupPath := fmt.Sprintf("%s.asi-backup-%s", path, time.Now().Format("20060102-150405"))
	return os.WriteFile(backupPath, existing, 0o644)
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func dirHasAllMD(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "_all.md"))
	return err == nil
}

// homeDir resolves the current user's home directory from HOME (or
// USERPROFILE on Windows). It errors rather than returning "" when neither
// is set, because callers join the result into a "global" destination path
// — filepath.Join("", ...) silently collapses to a relative path under cwd,
// which would install "global" assets into whatever directory the process
// happens to be run from.
func homeDir() (string, error) {
	if home := os.Getenv("HOME"); home != "" {
		return home, nil
	}
	if home := os.Getenv("USERPROFILE"); home != "" {
		return home, nil
	}
	return "", fmt.Errorf("cannot resolve home directory: HOME and USERPROFILE are both unset")
}
