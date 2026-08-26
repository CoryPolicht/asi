package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/corypolicht/asi/internal/render"
	"github.com/spf13/cobra"
)

var syncCmd = &cobra.Command{
	Use:   "sync [targets]",
	Short: "Refresh generated overlay files",
	Long:  "Synchronizes catalog items and outputs cached target markdown files under targets/.",
	Run: func(cmd *cobra.Command, args []string) {
		runSync(cmd, args)
	},
}

func runSync(cmd *cobra.Command, args []string) {
	catalogRoot, _, _, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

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
		// Default to agnostic if interactive/non-interactive matches
		targetsList = []string{"agnostic"}
	}

	// Normalize aliases (e.g. "antigravity" → "gemini").
	targetsList = normalizeTargets(targetsList)

	var categoriesList []string
	if categories != "" {
		categoriesList = strings.Split(categories, ",")
	}

	renderOpts, err := buildRenderOptions(catalogRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	err = render.SyncTargetsWithOptions(catalogRoot, targetsList, categoriesList, dryRun, renderOpts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: sync failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Sync completed successfully.")
}
