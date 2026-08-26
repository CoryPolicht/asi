package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/schedule"
	"github.com/corypolicht/asi/internal/tui"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List catalog contents",
	Long:  "Displays available agents, skills, and categories defined in the catalog.",
	Run: func(cmd *cobra.Command, args []string) {
		runList(cmd, args)
	},
}

func runList(cmd *cobra.Command, args []string) {
	catalogRoot, _, _, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	listing, err := catalog.BuildListing(catalogRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to build catalog listing: %v\n", err)
		os.Exit(1)
	}

	tui.RenderCatalogListing(listing)

	// Append schedules table
	schedules, err := schedule.ListCatalogSchedules(catalogRoot)
	if err == nil && len(schedules) > 0 {
		tui.RenderScheduleTable(schedules)
	}
}
