package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/corypolicht/asi/internal/skillrun"
	"github.com/spf13/cobra"
	// Skill action packages register their actions via init(). Add a blank import here as each
	// native skill lands, so `asi run` sees them.
	_ "github.com/corypolicht/asi/internal/skillrun/agent-authoring"
	_ "github.com/corypolicht/asi/internal/skillrun/gitea-pr-review-collaboration"
	_ "github.com/corypolicht/asi/internal/skillrun/product-owner-report"
	_ "github.com/corypolicht/asi/internal/skillrun/project-audit"
	_ "github.com/corypolicht/asi/internal/skillrun/work-tasks"
)

var runListActions bool

var runCmd = &cobra.Command{
	Use:   "run <skill-id>[:<action>] [args...]",
	Short: "Run a native (compiled-in) skill action",
	Long: "Dispatches a native skill action registered in internal/skillrun. A skill with a single " +
		"action may be invoked as `asi run <skill-id>`; one with several requires `<skill-id>:<action>`. " +
		"Arguments after the selector are forwarded to the action. Use --list to enumerate actions.",
	// Do not treat flags after the selector as run's own flags — forward them to the action.
	DisableFlagParsing: false,
	// An action's ExitError carries its own code and its own diagnostics; suppress cobra's
	// "Error:" line and usage dump so the process exits cleanly with that code alone.
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runRun(cmd, args)
	},
}

func init() {
	runCmd.Flags().BoolVar(&runListActions, "list", false, "List registered skill actions and exit")
	// Stop parsing run's flags at the first positional so action flags (e.g. --body-file) forward
	// through instead of erroring as unknown flags to `asi run`.
	runCmd.Flags().SetInterspersed(false)
	RootCmd.AddCommand(runCmd)
}

func runRun(cmd *cobra.Command, args []string) error {
	if runListActions {
		entries := skillrun.List()
		if len(entries) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No skill actions registered.")
			return nil
		}
		for _, e := range entries {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s:%s\n", e.SkillID, e.Action)
		}
		return nil
	}

	if len(args) == 0 {
		return fmt.Errorf("run requires a <skill-id>[:<action>] argument (or --list)")
	}

	target := args[0]
	forwarded := args[1:]

	skillID, action, err := parseSelector(target)
	if err != nil {
		return err
	}

	if err := skillrun.Dispatch(skillID, action, forwarded, cmd.InOrStdin(), cmd.OutOrStdout()); err != nil {
		var exitErr *skillrun.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.Code <= 0 {
				return nil // the action signalled success with an explicit code
			}
			// Unwrapped on purpose: Execute() reads the code and exits silently —
			// the handler already printed its diagnostics.
			return exitErr
		}
		return fmt.Errorf("run %s: %w", target, err)
	}
	return nil
}

// parseSelector splits a <skill-id>[:<action>] selector into its parts. Only the first colon is
// significant, so an action name may itself contain colons (e.g. "foo:bar:baz" -> "foo", "bar:baz").
func parseSelector(target string) (skillID, action string, err error) {
	skillID = target
	if i := strings.IndexByte(target, ':'); i >= 0 {
		skillID, action = target[:i], target[i+1:]
	}
	if skillID == "" {
		return "", "", fmt.Errorf("run: empty skill id in %q", target)
	}
	return skillID, action, nil
}
