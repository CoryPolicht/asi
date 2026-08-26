package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/runtime/daemon"
	"github.com/corypolicht/asi/internal/runtime/service"
	"github.com/corypolicht/asi/internal/runtime/store"
)

var (
	daemonSettingsPath string
	daemonVerbose      bool
	daemonConfirm      bool
)

var daemonCmd = &cobra.Command{
	Use:   "daemon [run|register|unregister|status|migrate]",
	Short: "Manage the background daemon",
	Long:  "Runs or manages the background scheduling daemon for periodic agent checks.",
	Run: func(cmd *cobra.Command, args []string) {
		if len(args) == 0 {
			_ = cmd.Help()
			os.Exit(1)
		}

		sub := strings.ToLower(args[0])
		switch sub {
		case "run":
			var sp *string
			if daemonSettingsPath != "" {
				sp = &daemonSettingsPath
			}
			settings, err := store.LoadSettings(sp)
			if err != nil {
				// Fallback to default settings
				settings = map[string]any{
					"claude": map[string]any{
						"bin":             "claude",
						"extra_args_base": []any{"-p"},
					},
					"planner": map[string]any{
						"model":               "",
						"timeout_seconds":     60,
						"max_attempts":        3,
						"retry_delay_seconds": 5,
					},
					"defaults": map[string]any{
						"agent":            "qwen-35b-workhorse",
						"model":            "lm-qwen/qwen3.6-35b-a3b",
						"kind":             "daily",
						"at":               "08:00",
						"interval_minutes": 60,
						"start_hour":       8,
						"end_hour":         19,
						"days":             []any{"Mon", "Tue", "Wed", "Thu", "Fri"},
					},
					"logging": map[string]any{
						"level":       "INFO",
						"dir":         "logs",
						"retain_days": 14,
					},
				}
			}

			cfg := daemon.Config{
				StateDir: "", // uses default ~/.asi
				StoreDir: store.DefaultStoreDir(),
				Settings: settings,
			}
			os.Exit(daemon.RunForever(context.Background(), cfg))

		case "register":
			rc := service.Register("", nil)
			if wrc := service.RegisterWatchdog(nil); wrc != 0 {
				fmt.Fprintf(os.Stderr, "Warning: watchdog registration failed (exit %d)\n", wrc)
			}
			os.Exit(rc)

		case "unregister":
			rc := service.Unregister(nil)
			service.UnregisterWatchdog(nil)
			os.Exit(rc)

		case "status":
			st := service.Status(nil)
			fmt.Printf("asi-daemon: %s\n", st)
			if st == "running" || st == "registered" {
				os.Exit(0)
			}
			os.Exit(1)

		case "migrate":
			os.Exit(daemon.Migrate(!daemonConfirm, daemonVerbose))

		default:
			fmt.Fprintf(os.Stderr, "Error: unknown daemon subcommand: %q\n", args[0])
			os.Exit(1)
		}
	},
}

func init() {
	daemonCmd.Flags().StringVar(&daemonSettingsPath, "settings", "", "Path to scheduler settings.json")
	daemonCmd.Flags().BoolVar(&daemonVerbose, "verbose", false, "Verbose migration output")
	daemonCmd.Flags().BoolVar(&daemonConfirm, "confirm", false, "Confirm execution for daemon migrate (default dry-run)")
}
