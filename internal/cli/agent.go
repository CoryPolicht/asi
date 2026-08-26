package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/corypolicht/asi/internal/agentmodel"
	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/render"
	"github.com/corypolicht/asi/internal/tui"
)

var (
	// assumeYes skips the confirmation prompt on globally-scoped model changes.
	assumeYes bool
	// forceModel accepts a model the gateway cache does not list. The cache
	// only describes what this machine serves right now, so legitimate values
	// (another backend's models, a slot that is not loaded) can be absent.
	forceModel bool
)

// checkModel validates a model unless --force was passed, in which case an
// unrecognized value is downgraded to a warning.
func checkModel(model string, known agentmodel.ModelSet) error {
	err := agentmodel.Validate(model, known)
	if err == nil {
		return nil
	}
	if forceModel {
		fmt.Fprintf(os.Stderr, "WARN: %v (accepted via --force)\n", err)
		return nil
	}
	return fmt.Errorf("%w\n\nIf this model is valid but not served by this machine right now, re-run with --force", err)
}

var agentCmd = &cobra.Command{
	Use:   "agent [set-model|unset-model|set-global-model|list-models|show-model]",
	Short: "Manage machine-local per-agent model overrides",
	Long: "Set which model each agent renders with on this machine.\n\n" +
		"Overrides are stored in ~/.asi/config.json and are never committed to the\n" +
		"catalog, so one machine can run an agent on a different model than the\n" +
		"catalog default. They take effect on the next `asi install` or `asi sync`.",
}

var agentSetModelCmd = &cobra.Command{
	Use:   "set-model [agent-id] [model]",
	Short: "Pin one agent to a model (no args: interactive picker)",
	Run:   runAgentSetModel,
}

var agentUnsetModelCmd = &cobra.Command{
	Use:   "unset-model [agent-id]",
	Short: "Remove one agent's local model pin",
	Run:   runAgentUnsetModel,
}

var agentSetGlobalModelCmd = &cobra.Command{
	Use:   "set-global-model [model]",
	Short: "Apply a model to every agent not individually pinned or excluded",
	Run:   runAgentSetGlobalModel,
}

var agentListModelsCmd = &cobra.Command{
	Use:   "list-models",
	Short: "Show every agent's effective model and where it came from",
	Run:   runAgentListModels,
}

var agentShowModelCmd = &cobra.Command{
	Use:   "show-model [agent-id]",
	Short: "Show one agent's effective model and where it came from",
	Run:   runAgentShowModel,
}

func init() {
	agentSetGlobalModelCmd.Flags().BoolVar(&assumeYes, "yes", false, "Skip the confirmation prompt")
	agentSetModelCmd.Flags().BoolVar(&forceModel, "force", false, "Accept a model the gateway cache does not list")
	agentSetGlobalModelCmd.Flags().BoolVar(&forceModel, "force", false, "Accept a model the gateway cache does not list")
	agentCmd.AddCommand(agentSetModelCmd)
	agentCmd.AddCommand(agentUnsetModelCmd)
	agentCmd.AddCommand(agentSetGlobalModelCmd)
	agentCmd.AddCommand(agentListModelsCmd)
	agentCmd.AddCommand(agentShowModelCmd)
	RootCmd.AddCommand(agentCmd)
}

// agentModelContext bundles the state every subcommand needs.
type agentModelContext struct {
	catalogRoot string
	agents      []catalog.Agent
	cfg         config.Config
	known       agentmodel.ModelSet
}

func loadAgentModelContext() (*agentModelContext, error) {
	catalogRoot, _, _, err := resolvePaths()
	if err != nil {
		return nil, err
	}
	c, err := catalog.Load(catalogRoot)
	if err != nil {
		return nil, fmt.Errorf("load catalog: %w", err)
	}
	cfg, err := config.Load("")
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	agents := append([]catalog.Agent(nil), c.Agents...)
	sort.Slice(agents, func(i, j int) bool { return agents[i].ID < agents[j].ID })

	return &agentModelContext{
		catalogRoot: catalogRoot,
		agents:      agents,
		cfg:         cfg,
		known:       knownModels(),
	}, nil
}

func (c *agentModelContext) findAgent(id string) (catalog.Agent, bool) {
	for _, a := range c.agents {
		if a.ID == id {
			return a, true
		}
	}
	return catalog.Agent{}, false
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(1)
}

func runAgentSetModel(cmd *cobra.Command, args []string) {
	ctx, err := loadAgentModelContext()
	if err != nil {
		fail(err)
	}

	if len(args) == 0 {
		if nonInteractive {
			fail(fmt.Errorf("set-model requires <agent-id> <model> in non-interactive mode"))
		}
		runModelPicker(ctx)
		return
	}
	if len(args) != 2 {
		fail(fmt.Errorf("usage: asi agent set-model <agent-id> <model>"))
	}

	agentID, model := args[0], args[1]
	if _, ok := ctx.findAgent(agentID); !ok {
		fail(fmt.Errorf("unknown agent %q; run `asi agent list-models` to see available agents", agentID))
	}
	if err := checkModel(model, ctx.known); err != nil {
		fail(err)
	}

	path, err := config.SetAgentModel(agentID, model, "")
	if err != nil {
		fail(err)
	}
	fmt.Printf("Pinned %s to %s (%s)\n", agentID, model, path)
	fmt.Println("Run `asi install` or `asi sync` to regenerate the agent file.")
}

func runAgentUnsetModel(cmd *cobra.Command, args []string) {
	if len(args) != 1 {
		fail(fmt.Errorf("usage: asi agent unset-model <agent-id>"))
	}
	path, err := config.UnsetAgentModel(args[0], "")
	if err != nil {
		fail(err)
	}
	fmt.Printf("Removed the local model pin for %s (%s)\n", args[0], path)
}

func runAgentSetGlobalModel(cmd *cobra.Command, args []string) {
	if len(args) != 1 {
		fail(fmt.Errorf("usage: asi agent set-global-model <model>   (pass \"\" to clear)"))
	}
	model := args[0]

	ctx, err := loadAgentModelContext()
	if err != nil {
		fail(err)
	}

	if strings.TrimSpace(model) == "" {
		path, err := config.SetGlobalAgentModel("", "")
		if err != nil {
			fail(err)
		}
		fmt.Printf("Cleared the global model override (%s)\n", path)
		return
	}
	if err := checkModel(model, ctx.known); err != nil {
		fail(err)
	}

	// A global override is blunt: show exactly which agents it moves, and call
	// out any currently pinned to a local model, since reassigning those to a
	// frontier model breaks local dispatch.
	affected := affectedByGlobal(ctx, model)
	if len(affected) == 0 {
		fmt.Println("No agents would change; every agent is individually pinned or excluded.")
	} else {
		fmt.Printf("Setting the global model to %q changes %d agent(s):\n\n", model, len(affected))
		for _, line := range affected {
			fmt.Println("  " + line)
		}
		fmt.Println()
	}

	if !assumeYes && !nonInteractive && len(affected) > 0 {
		if !confirm("Apply this global override?") {
			fmt.Println("Aborted; nothing was changed.")
			return
		}
	}

	path, err := config.SetGlobalAgentModel(model, "")
	if err != nil {
		fail(err)
	}
	fmt.Printf("Global model override set to %s (%s)\n", model, path)
	fmt.Println("Exclude agents from it with `asi config set-agent-model-exclude <id,id>`.")
}

// affectedByGlobal describes each agent whose effective model the proposed
// global override would change.
func affectedByGlobal(ctx *agentModelContext, model string) []string {
	proposed := ctx.cfg.AgentModels
	proposed.Global = model

	var out []string
	for _, a := range ctx.agents {
		before, _ := effectiveModel(a, "claude", ctx.catalogRoot, ctx.cfg.AgentModels, nil)
		after, source := effectiveModel(a, "claude", ctx.catalogRoot, proposed, nil)
		if before == after || source != agentmodel.SourceGlobal {
			continue
		}
		line := fmt.Sprintf("%-28s %s -> %s", a.ID, before, after)
		if isLocalModel(before) {
			line += "   [WARN: currently a local model]"
		}
		out = append(out, line)
	}
	return out
}

// isLocalModel reports whether a model value names the local LM fleet, which a
// blanket frontier override would silently disable.
func isLocalModel(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "qwen") || strings.Contains(m, "gemma") || strings.HasPrefix(m, "lm-")
}

func confirm(prompt string) bool {
	fmt.Printf("%s [y/N]: ", prompt)
	var answer string
	if _, err := fmt.Scanln(&answer); err != nil {
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func runAgentListModels(cmd *cobra.Command, args []string) {
	ctx, err := loadAgentModelContext()
	if err != nil {
		fail(err)
	}

	if g := strings.TrimSpace(ctx.cfg.AgentModels.Global); g != "" {
		fmt.Printf("Global override: %s\n", g)
	}
	if len(ctx.cfg.AgentModels.Exclude) > 0 {
		fmt.Printf("Excluded from global: %s\n", strings.Join(ctx.cfg.AgentModels.Exclude, ", "))
	}
	fmt.Printf("\n%-28s %-32s %s\n", "AGENT", "EFFECTIVE MODEL", "SOURCE")
	for _, a := range ctx.agents {
		model, source := effectiveModel(a, "claude", ctx.catalogRoot, ctx.cfg.AgentModels, nil)
		fmt.Printf("%-28s %-32s %s\n", a.ID, model, source)
	}
}

func runAgentShowModel(cmd *cobra.Command, args []string) {
	if len(args) != 1 {
		fail(fmt.Errorf("usage: asi agent show-model <agent-id>"))
	}
	ctx, err := loadAgentModelContext()
	if err != nil {
		fail(err)
	}
	a, ok := ctx.findAgent(args[0])
	if !ok {
		fail(fmt.Errorf("unknown agent %q", args[0]))
	}

	model, source := effectiveModel(a, "claude", ctx.catalogRoot, ctx.cfg.AgentModels, nil)
	fmt.Printf("agent:            %s\n", a.ID)
	fmt.Printf("effective model:  %s\n", model)
	fmt.Printf("source:           %s\n", source)

	if catModel, catSource := ctx.catalogModel(a); catModel != "" {
		fmt.Printf("catalog default:  %s (%s)\n", catModel, catSource)
	} else {
		fmt.Printf("catalog default:  (none)\n")
	}
}

// catalogModel reports what the agent would render with if the local override
// layer were empty — i.e. the catalog default the local layer is masking.
func (c *agentModelContext) catalogModel(a catalog.Agent) (string, string) {
	return render.CatalogModel(a, "claude", c.catalogRoot)
}

// runModelPicker is the interactive path: choose agents, then a model each.
func runModelPicker(ctx *agentModelContext) {
	options := make([]tui.Option, 0, len(ctx.agents))
	for _, a := range ctx.agents {
		model, source := effectiveModel(a, "claude", ctx.catalogRoot, ctx.cfg.AgentModels, nil)
		options = append(options, tui.Option{
			Value:       a.ID,
			Description: fmt.Sprintf("currently %s via %s", model, source),
		})
	}

	selected := tui.PromptSelectMany("Select agents to override", options, nil)
	if len(selected) == 0 {
		fmt.Println("No agents selected; nothing changed.")
		return
	}

	modelOptions := make([]tui.Option, 0)
	for _, m := range ctx.known.Candidates() {
		modelOptions = append(modelOptions, tui.Option{Value: m})
	}
	modelOptions = append(modelOptions, tui.Option{Value: "", Description: "clear this agent's pin"})

	for _, agentID := range selected {
		choice := tui.PromptSelectOne(fmt.Sprintf("Model for %s", agentID), modelOptions, "")
		var (
			path string
			err  error
		)
		if strings.TrimSpace(choice) == "" {
			path, err = config.UnsetAgentModel(agentID, "")
		} else {
			if err := checkModel(choice, ctx.known); err != nil {
				fmt.Fprintf(os.Stderr, "  skipped %s: %v\n", agentID, err)
				continue
			}
			path, err = config.SetAgentModel(agentID, choice, "")
		}
		if err != nil {
			fail(err)
		}
		fmt.Printf("  %s -> %s\n", agentID, choiceLabel(choice))
		_ = path
	}
	fmt.Println("\nRun `asi install` or `asi sync` to regenerate the agent files.")
}

func choiceLabel(choice string) string {
	if strings.TrimSpace(choice) == "" {
		return "(pin cleared)"
	}
	return choice
}
