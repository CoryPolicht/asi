package cli

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/schedule"
)

var watchCmd = &cobra.Command{
	Use:                "watch",
	Short:              "Watch files or directories for changes",
	DisableFlagParsing: true,
	Run: func(cmd *cobra.Command, args []string) {
		os.Exit(schedule.WatchCmd(args))
	},
}
