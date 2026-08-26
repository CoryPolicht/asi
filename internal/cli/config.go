package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/config"
	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config [show|set-remote|set-branch|set-catalog-source|set-catalog-dir|set-claude-custom-headers|set-agent-model|set-global-agent-model|set-agent-model-exclude|set-dev-root|set-vault-path|set-output-dir|set-include-codesight|set-skip-repos]",
	Short: "Manage remote repo, catalog location, agent model, and link-docs configuration",
	Long:  "Configures the remote source repository, branch, catalog location, machine-local agent model overrides, and link-docs settings.",
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Print current installer configuration",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigShow(cmd, args)
	},
}

var configSetRemoteCmd = &cobra.Command{
	Use:   "set-remote [url]",
	Short: "Set remote repository URL in config",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetRemote(cmd, args)
	},
}

var configSetBranchCmd = &cobra.Command{
	Use:   "set-branch [branch]",
	Short: "Set remote branch in config",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetBranch(cmd, args)
	},
}

var configSetCatalogSourceCmd = &cobra.Command{
	Use:   "set-catalog-source [local|remote]",
	Short: "Set catalog resolution source in config",
	Long:  "Set to 'remote' to sync the catalog from the configured remote repo on every run (update without rebuild). Default is 'local'.",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetCatalogSource(cmd, args)
	},
}

var configSetCatalogDirCmd = &cobra.Command{
	Use:   "set-catalog-dir [path]",
	Short: "Set an explicit local catalog directory override in config",
	Long:  "When set, this path takes precedence over every other catalog resolution rung. Pass an empty string to clear it.",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetCatalogDir(cmd, args)
	},
}

var configSetDevRootCmd = &cobra.Command{
	Use:   "set-dev-root [path]",
	Short: "Set the development workspace root for link-docs",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetDevRoot(cmd, args)
	},
}

var configSetVaultPathCmd = &cobra.Command{
	Use:   "set-vault-path [path]",
	Short: "Set the Obsidian vault path for link-docs",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetVaultPath(cmd, args)
	},
}

var configSetOutputDirCmd = &cobra.Command{
	Use:   "set-output-dir [dir]",
	Short: "Set the output directory for link-docs generated files",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetOutputDir(cmd, args)
	},
}

var configSetIncludeCodesightCmd = &cobra.Command{
	Use:   "set-include-codesight [true/false]",
	Short: "Set whether link-docs includes .codesight wiki files",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetIncludeCodesight(cmd, args)
	},
}

var configSetSkipReposCmd = &cobra.Command{
	Use:   "set-skip-repos [repo1,repo2,...]",
	Short: "Set comma-separated list of repos to skip for link-docs",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetSkipRepos(cmd, args)
	},
}

var configSetClaudeCustomHeadersCmd = &cobra.Command{
	Use:   "set-claude-custom-headers [headers]",
	Short: "Set headers `asi gateway on claude` writes to ANTHROPIC_CUSTOM_HEADERS",
	Long: "Machine-local, secret-bearing setting: newline-separated \"Name: Value\" pairs applied to Claude " +
		"settings when gateway mode is enabled and scrubbed when disabled — e.g. the llm-proxy machine-profile " +
		"key (\"x-api-key: <MAIN_MACHINE_CLIENT_KEY>\") that unlocks profile-gated backends. Never hand-add these " +
		"to settings.json: with the gateway off they would be sent to api.anthropic.com directly. " +
		"Pass an empty string to clear.",
	Run: func(cmd *cobra.Command, args []string) {
		runConfigSetClaudeCustomHeaders(cmd, args)
	},
}

func runConfigSetClaudeCustomHeaders(cmd *cobra.Command, args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Error: set-claude-custom-headers requires a value (\"\" to clear)")
		os.Exit(1)
	}
	path, err := config.SetGatewayClaudeCustomHeaders(args[0], config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set gateway claude custom headers: %v\n", err)
		os.Exit(1)
	}
	if args[0] == "" {
		fmt.Printf("Cleared gateway.claude_custom_headers in %s (run `asi gateway on claude` or `off` to scrub the live setting)\n", path)
	} else {
		fmt.Printf("Updated gateway.claude_custom_headers in %s (run `asi gateway on claude` to apply)\n", path)
	}
}

func runConfigShow(cmd *cobra.Command, args []string) {
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}
	fmt.Printf("config_file=%s\n", config.Path())
	fmt.Printf("remote.url=%s\n", cfg.Remote.URL)
	fmt.Printf("remote.branch=%s\n", cfg.Remote.Branch)
	fmt.Printf("cache_dir=%s\n", cfg.CacheDir)
	fmt.Printf("cache_dir_expanded=%s\n", config.ExpandedCacheDir(cfg))
	fmt.Printf("catalog.source=%s\n", cfg.Catalog.Source)
	fmt.Printf("catalog.dir=%s\n", cfg.Catalog.Dir)
	fmt.Printf("catalog.dir_expanded=%s\n", config.ExpandedCatalogDir(cfg))
	fmt.Printf("agent_models.global=%s\n", cfg.AgentModels.Global)
	fmt.Printf("agent_models.exclude=%s\n", strings.Join(cfg.AgentModels.Exclude, ","))
	for _, id := range sortedKeys(cfg.AgentModels.Agents) {
		fmt.Printf("agent_models.agents.%s=%s\n", id, cfg.AgentModels.Agents[id])
	}
	// Secret-bearing — show presence only.
	if cfg.Gateway.ClaudeCustomHeaders != "" {
		fmt.Printf("gateway.claude_custom_headers=<set>\n")
	} else {
		fmt.Printf("gateway.claude_custom_headers=\n")
	}
	fmt.Printf("link_docs.dev_root=%s\n", cfg.LinkDocs.DevRoot)
	fmt.Printf("link_docs.vault_path=%s\n", cfg.LinkDocs.VaultPath)
	fmt.Printf("link_docs.output_dir=%s\n", cfg.LinkDocs.OutputDir)
	fmt.Printf("link_docs.extensions=%s\n", strings.Join(cfg.LinkDocs.Extensions, ","))
	fmt.Printf("link_docs.include_codesight=%v\n", cfg.LinkDocs.IncludeCodesight)
	fmt.Printf("link_docs.skip_repos=%s\n", strings.Join(cfg.LinkDocs.SkipRepos, ","))
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func runConfigSetRemote(cmd *cobra.Command, args []string) {
	if len(args) == 0 || args[0] == "" {
		fmt.Fprintln(os.Stderr, "Error: set-remote requires a non-empty URL value")
		os.Exit(1)
	}
	path, err := config.SetRemoteURL(args[0], config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set remote URL: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated remote.url in %s\n", path)
}

func runConfigSetBranch(cmd *cobra.Command, args []string) {
	if len(args) == 0 || args[0] == "" {
		fmt.Fprintln(os.Stderr, "Error: set-branch requires a non-empty branch value")
		os.Exit(1)
	}
	path, err := config.SetRemoteBranch(args[0], config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set remote branch: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated remote.branch in %s\n", path)
}

func runConfigSetCatalogSource(cmd *cobra.Command, args []string) {
	if len(args) == 0 || args[0] == "" {
		fmt.Fprintln(os.Stderr, "Error: set-catalog-source requires a value: local or remote")
		os.Exit(1)
	}
	path, err := config.SetCatalogSource(args[0], config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set catalog source: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated catalog.source in %s\n", path)
}

func runConfigSetCatalogDir(cmd *cobra.Command, args []string) {
	var dir string
	if len(args) > 0 {
		dir = args[0]
	}
	path, err := config.SetCatalogDir(dir, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set catalog dir: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated catalog.dir in %s\n", path)
}

func runConfigSetDevRoot(cmd *cobra.Command, args []string) {
	var val string
	if len(args) > 0 {
		val = args[0]
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}
	cfg.LinkDocs.DevRoot = val
	path, err := config.Save(cfg, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set dev_root: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated link_docs.dev_root in %s\n", path)
}

func runConfigSetVaultPath(cmd *cobra.Command, args []string) {
	var val string
	if len(args) > 0 {
		val = args[0]
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}
	cfg.LinkDocs.VaultPath = val
	path, err := config.Save(cfg, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set vault_path: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated link_docs.vault_path in %s\n", path)
}

func runConfigSetOutputDir(cmd *cobra.Command, args []string) {
	var val string
	if len(args) > 0 {
		val = args[0]
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}
	cfg.LinkDocs.OutputDir = val
	path, err := config.Save(cfg, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set output_dir: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated link_docs.output_dir in %s\n", path)
}

func runConfigSetIncludeCodesight(cmd *cobra.Command, args []string) {
	var val bool
	if len(args) > 0 {
		val = strings.ToLower(args[0]) == "true"
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}
	cfg.LinkDocs.IncludeCodesight = val
	path, err := config.Save(cfg, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set include_codesight: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated link_docs.include_codesight in %s\n", path)
}

func runConfigSetSkipRepos(cmd *cobra.Command, args []string) {
	var repos []string
	if len(args) > 0 {
		repos = strings.Split(args[0], ",")
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}
	cfg.LinkDocs.SkipRepos = repos
	path, err := config.Save(cfg, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set skip_repos: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated link_docs.skip_repos in %s\n", path)
}

var configSetAgentModelCmd = &cobra.Command{
	Use:   "set-agent-model [agent-id] [model]",
	Short: "Pin one agent to a model in the machine-local override layer",
	Run:   runConfigSetAgentModel,
}

var configSetGlobalAgentModelCmd = &cobra.Command{
	Use:   "set-global-agent-model [model]",
	Short: "Set the model applied to every agent not pinned or excluded (\"\" clears)",
	Run:   runConfigSetGlobalAgentModel,
}

var configSetAgentModelExcludeCmd = &cobra.Command{
	Use:   "set-agent-model-exclude [id,id,...]",
	Short: "Replace the agent IDs the global model override must never touch",
	Run:   runConfigSetAgentModelExclude,
}

func runConfigSetAgentModel(cmd *cobra.Command, args []string) {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "ERROR: usage: asi config set-agent-model <agent-id> <model>")
		os.Exit(1)
	}
	if err := checkModel(args[1], knownModels()); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}
	path, err := config.SetAgentModel(args[0], args[1], config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set agent model: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated agent_models.agents[%s] in %s\n", args[0], path)
}

func runConfigSetGlobalAgentModel(cmd *cobra.Command, args []string) {
	var model string
	if len(args) > 0 {
		model = args[0]
	}
	if strings.TrimSpace(model) != "" {
		if err := checkModel(model, knownModels()); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
	}
	path, err := config.SetGlobalAgentModel(model, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set global agent model: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated agent_models.global in %s\n", path)
	if strings.TrimSpace(model) != "" {
		fmt.Println("Review the blast radius with `asi agent list-models`.")
	}
}

func runConfigSetAgentModelExclude(cmd *cobra.Command, args []string) {
	var ids []string
	if len(args) > 0 {
		ids = strings.Split(args[0], ",")
	}
	path, err := config.SetAgentModelExclude(ids, config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed to set agent model exclude list: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Updated agent_models.exclude in %s\n", path)
}

func init() {
	configCmd.AddCommand(configShowCmd)
	configCmd.AddCommand(configSetRemoteCmd)
	configCmd.AddCommand(configSetBranchCmd)
	configCmd.AddCommand(configSetCatalogSourceCmd)
	configCmd.AddCommand(configSetCatalogDirCmd)
	configCmd.AddCommand(configSetClaudeCustomHeadersCmd)
	configSetAgentModelCmd.Flags().BoolVar(&forceModel, "force", false, "Accept a model the gateway cache does not list")
	configSetGlobalAgentModelCmd.Flags().BoolVar(&forceModel, "force", false, "Accept a model the gateway cache does not list")
	configCmd.AddCommand(configSetAgentModelCmd)
	configCmd.AddCommand(configSetGlobalAgentModelCmd)
	configCmd.AddCommand(configSetAgentModelExcludeCmd)
	configCmd.AddCommand(configSetDevRootCmd)
	configCmd.AddCommand(configSetVaultPathCmd)
	configCmd.AddCommand(configSetOutputDirCmd)
	configCmd.AddCommand(configSetIncludeCodesightCmd)
	configCmd.AddCommand(configSetSkipReposCmd)
}
