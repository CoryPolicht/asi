package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/wezterm"
)

var weztermStatusCmd = &cobra.Command{
	Use:   "wezterm-status <state>",
	Short: "Emit a WezTerm SetUserVar=agent_status OSC sequence to the controlling terminal",
	Long: "Writes an OSC 1337 SetUserVar=agent_status escape sequence directly to the " +
		"controlling terminal (CONOUT$/`/dev/tty`), for use as a Claude Code hook command " +
		"so ~/.wezterm.lua's status bar reflects real state transitions instead of " +
		"screen-scraping heuristics. Valid states: IDLE, PROCESSING, WAITING_FOR_USER, SUCCESS, ERROR.",
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		if err := wezterm.EmitStatus(args[0]); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
	},
}
