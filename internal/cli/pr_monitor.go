package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/prmon"
)

var (
	prMonConfig   string
	prMonSettings string
	prMonRepo     string
	prMonPR       string
)

var prMonitorCmd = &cobra.Command{
	Use:   "pr-monitor",
	Short: "Run the scheduled Gitea PR monitor loop",
	Run: func(cmd *cobra.Command, args []string) {
		// Deterministic Gitea identity: every child process (git, headless
		// claude, curl) inherits the pr-monitor channel; the shell-profile
		// selector resolves it to agent-pr-monitor without model action.
		_ = os.Setenv("GITEA_AGENT_CHANNEL", "pr-monitor")

		opts := prmon.OrchestratorOptions{
			ConfigPath:   prMonConfig,
			SettingsPath: prMonSettings,
			RepoFilter:   prMonRepo,
			PRFilter:     prMonPR,
			DryRun:       dryRun,
			Debug:        debug,
		}

		err := prmon.Run(opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error running pr-monitor: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	prMonitorCmd.Flags().StringVar(&prMonConfig, "config", "", "Override repos.json config file path")
	prMonitorCmd.Flags().StringVar(&prMonSettings, "settings", "", "Override settings.json file path")
	prMonitorCmd.Flags().StringVar(&prMonRepo, "repo", "", "Process only this repo name from the config")
	prMonitorCmd.Flags().StringVar(&prMonPR, "pr", "", "Process only one PR (owner/repo#N)")
}
