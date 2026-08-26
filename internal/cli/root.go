package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/corypolicht/asi/internal/skillrun"
	"github.com/spf13/cobra"
)

var (
	// Version is the embedded version string, set at build time via -ldflags.
	Version = "dev"

	// Global options
	dryRun             bool
	debug              bool
	suppressLiveOutput bool

	// Root-level options (primarily for legacy flag compat)
	scope            string
	targets          string
	categories       string
	domains          string
	skills           string
	agents           string
	source           string
	skipSync         bool
	syncOnly         bool
	uninstall        bool
	status           bool
	nonInteractive   bool
	setRemote        string
	setBranch        string
	validate         bool
	showConfig       bool
	list             bool
	useTargets       bool
	prune            bool
	force            bool
	installSchedules bool
	scheduleFilter   string
	agentModel       string
	agentModelAll    string
	configureModels  bool
)

var RootCmd = &cobra.Command{
	Use:   "asi",
	Short: "Agent Skill Installer",
	Long:  "Cross-tool packaging system for AI agent and skill assets.",
	Run: func(cmd *cobra.Command, args []string) {
		// If legacy flags are used without a subcommand, route them.
		if routeLegacyFlags(cmd) {
			return
		}
		// Otherwise, print help.
		_ = cmd.Help()
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() {
	if err := RootCmd.Execute(); err != nil {
		var exitErr *skillrun.ExitError
		if errors.As(err, &exitErr) {
			// A skill action chose its own exit code and already printed any
			// diagnostics; exit silently. Code 0 is success.
			if exitErr.Code > 0 {
				os.Exit(exitErr.Code)
			}
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	// Suppress Cobra's auto-generated "completion" subcommand — not needed for asi.
	RootCmd.CompletionOptions.DisableDefaultCmd = true
	RootCmd.Version = Version

	// Global flags
	RootCmd.PersistentFlags().BoolVar(&dryRun, "dry-run", false, "Print operations without writing files")
	RootCmd.PersistentFlags().BoolVar(&debug, "debug", false, "Print verbose debug output")
	RootCmd.PersistentFlags().BoolVar(&suppressLiveOutput, "suppress-live-output", false, "Suppress live console logging details")

	// Root/Legacy flags
	RootCmd.PersistentFlags().StringVar(&scope, "scope", "", "Installation scope: local, global, both, or profile:<name>")
	RootCmd.PersistentFlags().StringVar(&targets, "targets", "", "Comma-separated list of targets (e.g. claude,copilot)")
	RootCmd.PersistentFlags().StringVar(&categories, "category", "", "Comma-separated optional instruction categories")
	RootCmd.PersistentFlags().StringVar(&categories, "type", "", "Alias for --category")
	RootCmd.PersistentFlags().StringVar(&domains, "domain", "", "Comma-separated project domains to filter")
	RootCmd.PersistentFlags().StringVar(&skills, "skill", "", "Comma-separated skill IDs")
	RootCmd.PersistentFlags().StringVar(&agents, "agent", "", "Comma-separated agent IDs")
	RootCmd.PersistentFlags().StringVar(&source, "source", "", "Install source: local or remote")
	RootCmd.PersistentFlags().BoolVar(&skipSync, "skip-sync", false, "Skip the sync step before install")
	RootCmd.PersistentFlags().BoolVar(&syncOnly, "sync-only", false, "Refresh generated targets only")
	RootCmd.PersistentFlags().BoolVar(&uninstall, "uninstall", false, "Remove tracked installed assets")
	RootCmd.PersistentFlags().BoolVar(&status, "status", false, "Show install status from manifest files")
	RootCmd.PersistentFlags().BoolVar(&nonInteractive, "non-interactive", false, "Error on missing args instead of prompting")
	RootCmd.PersistentFlags().StringVar(&setRemote, "set-remote", "", "Set remote repository URL in config")
	RootCmd.PersistentFlags().StringVar(&setBranch, "set-branch", "", "Set remote branch in config")
	RootCmd.PersistentFlags().BoolVar(&validate, "validate", false, "Validate target files against catalog")
	RootCmd.PersistentFlags().BoolVar(&showConfig, "show-config", false, "Print current installer configuration")
	RootCmd.PersistentFlags().BoolVar(&list, "list", false, "Print available categories, agents, and skills")
	RootCmd.PersistentFlags().BoolVar(&useTargets, "use-targets", false, "Use pre-generated target files")
	RootCmd.PersistentFlags().BoolVar(&prune, "prune", false, "Remove tracked files no longer in catalog")
	RootCmd.PersistentFlags().BoolVar(&force, "force", false, "Overwrite user-edited settings blocks")
	RootCmd.PersistentFlags().BoolVar(&force, "overwrite-local", false, "Alias for --force")
	RootCmd.PersistentFlags().BoolVar(&installSchedules, "install-schedules", false, "Also install catalog schedules")
	RootCmd.PersistentFlags().StringVar(&scheduleFilter, "schedule-filter", "", "Comma-separated schedule ids to install")
	RootCmd.PersistentFlags().StringVar(&agentModel, "agent-model", "", "Ephemeral per-agent model overrides for this run (e.g. explore=sonnet,code-reviewer=opus)")
	RootCmd.PersistentFlags().StringVar(&agentModelAll, "agent-model-all", "", "Ephemeral model override applied to every agent for this run (honors agent_models.exclude)")
	RootCmd.PersistentFlags().BoolVar(&configureModels, "configure-models", false, "Prompt to pick per-agent model overrides before installing")

	// Add subcommands
	RootCmd.AddCommand(installCmd)
	RootCmd.AddCommand(prMonitorCmd)
	RootCmd.AddCommand(uninstallCmd)
	RootCmd.AddCommand(syncCmd)
	RootCmd.AddCommand(statusCmd)
	RootCmd.AddCommand(listCmd)
	RootCmd.AddCommand(validateCmd)
	RootCmd.AddCommand(configCmd)
	RootCmd.AddCommand(watchCmd)
	RootCmd.AddCommand(daemonCmd)
	RootCmd.AddCommand(gatewayCmd)
	RootCmd.AddCommand(scheduleCmd)
	RootCmd.AddCommand(qwenImplementCmd)
	RootCmd.AddCommand(weztermStatusCmd)
	RootCmd.AddCommand(updateCmd)
	RootCmd.AddCommand(linkDocsCmd)
}

func routeLegacyFlags(cmd *cobra.Command) bool {
	var warned bool
	warnDeprecation := func(oldFlag, newCmd string) {
		if !warned {
			fmt.Fprintf(os.Stderr, "[deprecation] --%s is deprecated and will be removed in a future release. Use 'asi %s' instead.\n", oldFlag, newCmd)
			warned = true
		}
	}

	if syncOnly {
		warnDeprecation("sync-only", "sync")
		runSync(cmd, nil)
		return true
	}
	if uninstall {
		warnDeprecation("uninstall", "uninstall")
		runUninstall(cmd, nil)
		return true
	}
	if status {
		warnDeprecation("status", "status")
		runStatus(cmd, nil)
		return true
	}
	if list {
		warnDeprecation("list", "list")
		runList(cmd, nil)
		return true
	}
	if showConfig {
		warnDeprecation("show-config", "config show")
		runConfigShow(cmd, nil)
		return true
	}
	if setRemote != "" {
		warnDeprecation("set-remote", "config set-remote")
		runConfigSetRemote(cmd, []string{setRemote})
		return true
	}
	if setBranch != "" {
		warnDeprecation("set-branch", "config set-branch")
		runConfigSetBranch(cmd, []string{setBranch})
		return true
	}
	if validate {
		warnDeprecation("validate", "validate")
		runValidate(cmd, nil)
		return true
	}

	// If scope or targets is provided without a subcommand, treat it as install.
	if scope != "" || targets != "" || categories != "" || domains != "" || skills != "" || agents != "" || installSchedules {
		runInstall(cmd, nil)
		return true
	}

	return false
}
