package cli

import (
	"fmt"
	"os"

	"github.com/corypolicht/asi/internal/track"
	"github.com/corypolicht/asi/internal/tui"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show install status and drift report",
	Long:  "Compares local installed assets against manifest files and outputs drift anomalies.",
	Run: func(cmd *cobra.Command, args []string) {
		runStatus(cmd, args)
	},
}

func runStatus(cmd *cobra.Command, args []string) {
	_, _, repoRoot, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	var scopePtr *string
	if scope != "" {
		scopePtr = &scope
	}

	report := track.BuildStatusReport(repoRoot, scopePtr)
	tui.RenderStatusReport(report)

	// Append installed schedules
	activeScopes := []string{"local", "global"}
	switch scope {
	case "local":
		activeScopes = []string{"local"}
	case "global":
		activeScopes = []string{"global"}
	}

	for _, s := range activeScopes {
		manifest, err := track.LoadManifest(repoRoot, s)
		if err == nil && manifest != nil {
			schedules := track.InstalledSchedules(manifest)
			tui.RenderInstalledSchedules(schedules, s)
		}
	}
}
