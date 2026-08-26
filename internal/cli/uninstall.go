package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/install/profile"
	"github.com/corypolicht/asi/internal/runtime/service"
	"github.com/corypolicht/asi/internal/runtime/store"
	"github.com/corypolicht/asi/internal/schedule"
	"github.com/corypolicht/asi/internal/track"
	"github.com/corypolicht/asi/internal/tui"
)

type serviceRegistrar struct{}

func (serviceRegistrar) Register() int {
	return service.Register("", nil)
}

func (serviceRegistrar) Unregister() int {
	return service.Unregister(nil)
}

var uninstallCmd = &cobra.Command{
	Use:   "uninstall [targets]",
	Short: "Remove tracked installed assets",
	Long:  "Uninstalls package files from workspaces and cleans up manifest entries.",
	Run: func(cmd *cobra.Command, args []string) {
		runUninstall(cmd, args)
	},
}

func runUninstall(cmd *cobra.Command, args []string) {
	_, _, repoRoot, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	// Parse scope
	activeScope := scope
	if activeScope == "" {
		if nonInteractive {
			activeScope = "local"
		} else {
			options := []tui.Option{
				{Value: "local", Description: "install into the current repository"},
				{Value: "global", Description: "install into your user profile"},
				{Value: "both", Description: "install both local and global"},
				{Value: "profile:<name>", Description: "install into a named profile directory"},
			}
			activeScope = tui.PromptSelectOne("Scope", options, "local")
		}
	}

	// Profile scope: resolve the profile path for manifest tracking.
	var uninstallRepoRoot string
	if profile.ValidateScope(activeScope) {
		_, uninstallRepoRoot = profile.ResolveProfilePath(activeScope)
	} else {
		uninstallRepoRoot = repoRoot
	}

	// Resolve targets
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
		targetsList = []string{"all"}
	}

	// Normalize aliases (e.g. "antigravity" → "gemini").
	targetsList = normalizeTargets(targetsList)

	// Normalize filters
	var skillIDs []string
	if skills != "" {
		skillIDs = strings.Split(skills, ",")
	}
	var agentIDs []string
	if agents != "" {
		agentIDs = strings.Split(agents, ",")
	}

	// Capture schedule entries BEFORE uninstalling (since manifest files are deleted on full uninstall)
	var activeScopes []string
	if activeScope == "both" {
		activeScopes = []string{"local", "global"}
	} else {
		activeScopes = []string{activeScope}
	}

	type scopeSchedules struct {
		scope   string
		entries []schedule.ScheduleEntry
	}
	var scheduled []scopeSchedules

	for _, sc := range activeScopes {
		manifest, err := track.LoadManifest(uninstallRepoRoot, sc)
		if err == nil && manifest != nil {
			schedules := track.InstalledSchedules(manifest)
			if len(schedules) > 0 {
				var entries []schedule.ScheduleEntry
				for _, entry := range schedules {
					entries = append(entries, schedule.ScheduleEntry{
						Type:      entry.Type,
						ID:        entry.ID,
						StorePath: entry.Path,
						TaskName:  fmt.Sprintf("%s-%s", schedule.DaemonTaskName, entry.ID),
					})
				}
				scheduled = append(scheduled, scopeSchedules{scope: sc, entries: entries})
			}
		}
	}

	// Run uninstall
	removed, planned := track.UninstallTrackedAssets(uninstallRepoRoot, activeScope, targetsList, dryRun, skillIDs, agentIDs)

	if dryRun {
		fmt.Printf("[dry-run] Would uninstall %d assets (planned: %d)\n", removed, planned)
	} else {
		fmt.Printf("Uninstalled %d assets successfully.\n", removed)
	}

	// Uninstall schedules
	storeDir := store.DefaultStoreDir()
	for _, scSched := range scheduled {
		removedSched, err := schedule.UninstallCatalogSchedules(storeDir, scSched.entries, dryRun, serviceRegistrar{})
		if err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: failed to uninstall schedules for scope %s: %v\n", scSched.scope, err)
		} else if len(removedSched) > 0 {
			fmt.Printf("Removed %d schedule(s) for scope %s.\n", len(removedSched), scSched.scope)
		}
	}

	fmt.Println("Uninstall completed.")
}
