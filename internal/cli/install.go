package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/install/agnostic"
	"github.com/corypolicht/asi/internal/install/overlay"
	"github.com/corypolicht/asi/internal/install/profile"
	"github.com/corypolicht/asi/internal/render"
	"github.com/corypolicht/asi/internal/runtime/store"
	"github.com/corypolicht/asi/internal/schedule"
	"github.com/corypolicht/asi/internal/track"
	"github.com/corypolicht/asi/internal/tui"
	val "github.com/corypolicht/asi/internal/validate"
	"github.com/spf13/cobra"
)

// installTargetAliases maps user-facing alias names to their canonical
// overlay target. Mirrors gateway.targetAliases for the install path.
var installTargetAliases = map[string]string{
	"antigravity": "gemini",
	"agy":         "gemini",
	"google":      "gemini",
	"gemini-cli":  "gemini",
	"anthropic":   "claude",
	"claude-code": "claude",
	"codex":       "openai",
	"codex-cli":   "openai",
}

// normalizeTargets resolves aliases and deduplicates a target list.
func normalizeTargets(targets []string) []string {
	seen := make(map[string]bool, len(targets))
	var out []string
	for _, t := range targets {
		canonical := strings.ToLower(strings.TrimSpace(t))
		if alias, ok := installTargetAliases[canonical]; ok {
			canonical = alias
		}
		if !seen[canonical] {
			seen[canonical] = true
			out = append(out, canonical)
		}
	}
	return out
}

var installCmd = &cobra.Command{
	Use:   "install [targets]",
	Short: "Install AI agent and skill assets",
	Long:  "Synchronizes catalog and copies agnostic/overlay files into user/workspace directories.",
	Run: func(cmd *cobra.Command, args []string) {
		runInstall(cmd, args)
	},
}

func runInstall(cmd *cobra.Command, args []string) {
	startTime := time.Now()
	catalogRoot, targetsRoot, repoRoot, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	// 1. Resolve Targets
	var targetsList []string
	if len(args) > 0 {
		for _, arg := range args {
			for _, sub := range strings.Split(arg, ",") {
				if clean := strings.TrimSpace(sub); clean != "" {
					targetsList = append(targetsList, clean)
				}
			}
		}
	} else if targets != "" {
		targetsList = strings.Split(targets, ",")
	} else {
		if nonInteractive {
			// Standalone --install-schedules does not require targets
			if installSchedules && !syncOnly {
				targetsList = []string{}
			} else {
				targetsList = []string{"agnostic"}
			}
		} else {
			options := []tui.Option{
				{Value: "agnostic", Description: "Vendor-neutral .agents/ path (always included)"},
				{Value: "claude", Description: "Claude-specific .claude/ overlays"},
				{Value: "copilot", Description: "GitHub Copilot .github/ overlays"},
				{Value: "openai", Description: "OpenAI Codex .codex/agents overlay"},
				{Value: "gemini", Description: "Gemini/Antigravity .gemini/ overlays"},
			}
			targetsList = tui.PromptSelectMany("Targets", options, []string{"agnostic"})
		}
	}

	// Normalize aliases (e.g. "antigravity" → "gemini") before downstream
	// consumers that only understand canonical target names.
	targetsList = normalizeTargets(targetsList)

	// Codex has two complementary install surfaces: custom subagents under
	// .codex/agents and skills under .agents/skills. Selecting the Codex target
	// must therefore include the agnostic tier automatically; otherwise an
	// explicit `install --targets openai` silently omits every skill.
	if containsTarget(targetsList, "openai") && !containsTarget(targetsList, "agnostic") {
		targetsList = append([]string{"agnostic"}, targetsList...)
	}

	// 2. Resolve Scope
	activeScope := scope
	if activeScope == "" {
		if nonInteractive {
			activeScope = "local"
		} else {
			options := []tui.Option{
				{Value: "local", Description: "install into the current repository"},
				{Value: "global", Description: "install into your user profile"},
				{Value: "both", Description: "install both local and global"},
			}
			activeScope = tui.PromptSelectOne("Scope", options, "local")
		}
	}

	var categoriesList []string
	if categories != "" {
		categoriesList = strings.Split(categories, ",")
	}
	var domainsList []string
	if domains != "" {
		domainsList = strings.Split(domains, ",")
	}
	var skillsList []string
	if skills != "" {
		skillsList = strings.Split(skills, ",")
	}
	var agentsList []string
	if agents != "" {
		agentsList = strings.Split(agents, ",")
	}

	installSource := source
	if installSource == "" {
		installSource = "local"
	}

	// Step A0: resolve the machine-local model override layer once, so sync
	// and every scope's overlay install render with identical models.
	if configureModels {
		if nonInteractive {
			fmt.Fprintln(os.Stderr, "ERROR: --configure-models requires an interactive terminal")
			os.Exit(1)
		}
		ctx, err := loadAgentModelContext()
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
		runModelPicker(ctx)
	}
	renderOpts, err := buildRenderOptions(catalogRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	// Step A: Sync targets if not skipped
	if !skipSync && !useTargets && len(targetsList) > 0 {
		var syncTargets []string
		for _, t := range targetsList {
			if t != "agnostic" {
				syncTargets = append(syncTargets, t)
			}
		}
		if len(syncTargets) > 0 {
			err := render.SyncTargetsWithOptions(catalogRoot, syncTargets, categoriesList, dryRun, renderOpts)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ERROR: sync failed: %v\n", err)
				os.Exit(1)
			}
		}
	}

	// Step B: Validate if requested
	if validate {
		cat, err := catalog.Load(catalogRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to load catalog: %v\n", err)
			os.Exit(1)
		}
		var vAgents []val.Agent
		for _, a := range cat.Agents {
			vAgents = append(vAgents, val.Agent{
				ID:          a.ID,
				DisplayName: a.DisplayName,
				Skills:      a.Skills,
			})
		}
		var vSkills []val.Skill
		for _, s := range cat.Skills {
			vSkills = append(vSkills, val.Skill{
				ID: s.ID,
			})
		}
		var valErrors []string
		valErrors = append(valErrors, val.ValidateAgentSkillReferences(catalogRoot)...)
		for _, t := range targetsList {
			valErrors = append(valErrors, val.ValidateTarget(t, vAgents, vSkills, targetsRoot)...)
		}
		if len(valErrors) > 0 {
			for _, e := range valErrors {
				fmt.Fprintf(os.Stderr, "[validate] ERROR: %s\n", e)
			}
			os.Exit(1)
		}
	}

	// Step C: Run Installation
	var allInstalledAssets []track.Asset // accumulated across scopes, for the final summary only
	var warnings []string

	scopesToInstall := []string{activeScope}
	if activeScope == "both" {
		scopesToInstall = []string{"local", "global"}
	}

	// Profile scope: force claude target, skip agnostic tier, apply keep-list filter.
	isProfileScope := profile.ValidateScope(activeScope)
	var profileKeepList []profile.ProfileEntry
	var profileBase string
	// The ORIGINAL "profile:<name>" string. activeScope is overwritten with the
	// bare "profile" below, and ProfileOverlayDest re-validates the "profile:"
	// prefix — passing the overwritten value returned ("", ""), so the install
	// silently targeted empty paths.
	var profileScope string
	if isProfileScope {
		profileScope = activeScope
		profileKeepList = profile.LoadKeepList()
		// Fail closed. LoadKeepList yields nil for an unset ASI_HOME, a missing
		// file, or malformed JSON; proceeding would install the ENTIRE catalog
		// over a deliberately slim profile, which is the exact outcome this
		// scope exists to prevent. Refuse instead.
		if len(profileKeepList) == 0 {
			fmt.Fprintf(os.Stderr,
				"ERROR: scope %q requires a keep-list, and none was loaded.\n"+
					"Set ASI_HOME and create $ASI_HOME/profile-keep-list.json\n"+
					"(reference copy: catalog/profiles/qwen-slim.json).\n"+
					"Refusing to install the full catalog into a slim profile.\n",
				profileScope)
			os.Exit(1)
		}
		// Only claude target is valid for profile scope.
		// Filter targets to claude only, replace scope with resolved path.
		_, profileBase = profile.ResolveProfilePath(activeScope)
		targetsList = []string{"claude"}
		activeScope = "profile"
		scopesToInstall = []string{"profile"}
	}

	for _, sc := range scopesToInstall {
		// installedAssets is reset per scope iteration so each scope's
		// manifest write and orphan prune see only that scope's assets
		// (a "both" install must not leak local-scope paths into the
		// global manifest, or vice versa).
		var installedAssets []track.Asset

		// Profile scope: use profile-specific overlay destination and
		// apply keep-list filtering.  Agnostic tier is skipped — profiles
		// are scoped to the tool's .claude/ directory only.
		if sc == "profile" {
			agentsPath, skillsPath := profile.ProfileOverlayDest(profileScope)
			pkList := profileKeepList

			overlayAssets, err := overlay.InstallWithProfileDestOptions(
				catalogRoot,
				targetsRoot,
				repoRoot,
				agentsPath,
				skillsPath,
				domainsList,
				categoriesList,
				agentsList,
				skillsList,
				dryRun,
				pkList,
				renderOpts,
			)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ERROR: profile install failed: %v\n", err)
				os.Exit(1)
			}
			installedAssets = append(installedAssets, overlayAssets...)
		} else {
			// install agnostic if targeted
			hasAgnostic := false
			for _, t := range targetsList {
				if t == "agnostic" {
					hasAgnostic = true
					break
				}
			}
			if hasAgnostic {
				agnosticAssets, err := agnostic.Install(agnostic.InstallOptions{
					CatalogRoot: catalogRoot,
					RepoRoot:    repoRoot,
					Scope:       sc,
					Categories:  categoriesList,
					Domains:     domainsList,
					Agents:      agentsList,
					Skills:      skillsList,
					DryRun:      dryRun,
					UseTargets:  useTargets,
				})
				if err != nil {
					fmt.Fprintf(os.Stderr, "ERROR: agnostic install failed: %v\n", err)
					os.Exit(1)
				}
				installedAssets = append(installedAssets, agnosticAssets...)
			}

			// install overlays
			for _, t := range targetsList {
				if t == "agnostic" {
					continue
				}
				overlayAssets, err := overlay.InstallWithOptions(
					catalogRoot,
					targetsRoot,
					repoRoot,
					sc,
					t,
					domainsList,
					categoriesList,
					agentsList,
					skillsList,
					dryRun,
					renderOpts,
				)
				if err != nil {
					fmt.Fprintf(os.Stderr, "ERROR: target %s install failed: %v\n", t, err)
					os.Exit(1)
				}
				installedAssets = append(installedAssets, overlayAssets...)
			}
		}

		// install schedules
		if installSchedules {
			var sf []string
			if scheduleFilter != "" {
				sf = strings.Split(scheduleFilter, ",")
			}
			storeDir := store.DefaultStoreDir()
			scheduleEntries, err := schedule.InstallCatalogSchedules(catalogRoot, storeDir, dryRun, serviceRegistrar{}, sf)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ERROR: schedule install failed: %v\n", err)
				os.Exit(1)
			}
			for _, entry := range scheduleEntries {
				installedAssets = append(installedAssets, track.Asset{
					Type:   entry.Type,
					ID:     entry.ID,
					Target: "",
					Path:   entry.StorePath,
					Claim: map[string]any{
						"task_name": entry.TaskName,
					},
				})
			}
		}

		// Resolve manifestRoot early so the prune step can use it.
		manifestRoot := repoRoot
		if sc == "profile" {
			manifestRoot = profileBase
		}

		// Prune orphans if requested
		if prune {
			// prunedAssets collects (type,id) keys of assets being pruned so
			// the cascade-schedule path can check deps before the manifest is
			// mutated.  Scoped per-iteration but that is fine — schedules
			// are in a user-level store so later scopes see already-deleted
			// files and become no-ops.
			var prunedAssets map[string]bool
			if !dryRun {
				prunedAssets = make(map[string]bool)
			}
			prunedCount, plannedCount := track.PruneOrphans(manifestRoot, &sc, installedAssets, dryRun, prunedAssets)
			if dryRun {
				fmt.Printf("[dry-run] Would prune %d orphaned files (planned: %d)\n", prunedCount, plannedCount)
			} else if prunedCount > 0 {
				fmt.Printf("Pruned %d orphaned files.\n", prunedCount)
			}
			// Cascade: remove installed schedules whose dependencies are all
			// covered by the pruned asset set (or the schedule is gone from
			// the catalog).
			cascaded := schedule.CascadePruneSchedules(store.DefaultStoreDir(), catalogRoot, prunedAssets, dryRun, serviceRegistrar{})
			if cascaded > 0 {
				if dryRun {
					fmt.Printf("[dry-run] Would cascade-prune %d schedule(s)\n", cascaded)
				} else {
					fmt.Printf("Cascade-pruned %d schedule(s) whose dependencies are gone.\n", cascaded)
				}
			}
		}

		// Write manifests
		if !dryRun {
			err := track.WriteManifests(manifestRoot, sc, installSource, installedAssets)
			if err != nil {
				fmt.Fprintf(os.Stderr, "ERROR: failed to write manifest for scope %s: %v\n", sc, err)
				os.Exit(1)
			}
		}

		allInstalledAssets = append(allInstalledAssets, installedAssets...)
	}

	duration := time.Since(startTime).Seconds()
	tui.RenderInstallSummary(
		allInstalledAssets,
		activeScope,
		installSource,
		targetsList,
		dryRun,
		duration,
		warnings,
	)
}

func containsTarget(targets []string, wanted string) bool {
	for _, target := range targets {
		if strings.EqualFold(strings.TrimSpace(target), wanted) {
			return true
		}
	}
	return false
}
