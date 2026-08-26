package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/asihome"

	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/gateway"
	"github.com/spf13/cobra"
)

var (
	gatewayModel   string
	gatewayNoProbe bool
	gatewayUrl     string
	gatewayHarness string
)

var gatewayCmd = &cobra.Command{
	Use:   "gateway [on|off|status|refresh] [targets]",
	Short: "Manage the AI Gateway configurations",
	Long:  "Configures proxy and provider settings for Claude, Codex, Antigravity, and GitHub Copilot.",
	Run: func(cmd *cobra.Command, args []string) {
		if len(args) == 0 {
			_ = cmd.Help()
			os.Exit(1)
		}

		actionStr := strings.ToLower(args[0])
		var action gateway.TargetAction
		switch actionStr {
		case "on":
			action = gateway.ActionOn
		case "off":
			action = gateway.ActionOff
		case "status":
			action = gateway.ActionStatus
		case "refresh":
			action = gateway.ActionRefresh
		default:
			fmt.Fprintf(os.Stderr, "Error: invalid action %q. Valid: on, off, status, refresh\n", args[0])
			os.Exit(1)
		}

		targetInput := targets
		if strings.TrimSpace(targetInput) == "" {
			targetInput = gatewayHarness
		}
		gatewayTargets := parseGatewayTargets(args[1:], targetInput)

		// Harnesses declared in ~/.asi/gateway/*.json extend the built-in set
		// without a rebuild. A bad spec is reported and skipped rather than
		// taking the whole command down.
		registry, problems := gateway.RegistryWithUserSpecs(filepath.Join(asihome.Home(), "gateway"))
		for _, problem := range problems {
			fmt.Fprintf(os.Stderr, "WARN: %v\n", problem)
		}

		// Machine-local gateway settings (e.g. the profile-key custom headers)
		// ride along from ~/.asi/config.json; a load failure just means none.
		claudeHeaders := ""
		if cfg, err := config.Load(config.Path()); err == nil {
			claudeHeaders = cfg.Gateway.ClaudeCustomHeaders
		}

		opts := gateway.RunOpts{
			Model:                 gatewayModel,
			NoProbe:               gatewayNoProbe,
			GatewayURL:            gatewayUrl,
			DryRun:                dryRun, // global dryRun flag
			Action:                action,
			Targets:               gatewayTargets,
			Registry:              registry,
			GatewayProfileHeaders: claudeHeaders,
		}

		os.Exit(gateway.Run(opts))
	},
}

func init() {
	gatewayCmd.Flags().StringVar(&gatewayModel, "model", "", "Model name for Codex provider")
	gatewayCmd.Flags().BoolVar(&gatewayNoProbe, "no-probe", false, "Do not probe endpoints to verify status")
	gatewayCmd.Flags().StringVar(&gatewayUrl, "url", "", "Override default gateway URL")
	gatewayCmd.Flags().StringVar(&gatewayUrl, "gateway-url", "", "Alias for --url")
	gatewayCmd.Flags().StringVar(&gatewayHarness, "harness", "", "Alias for --targets")
}

func parseGatewayTargets(positional []string, configured string) []string {
	raw := make([]string, 0, len(positional)+1)
	if strings.TrimSpace(configured) != "" {
		raw = append(raw, configured)
	}
	raw = append(raw, positional...)

	parsed := make([]string, 0, len(raw))
	for _, target := range raw {
		for _, item := range strings.Split(target, ",") {
			if clean := strings.TrimSpace(item); clean != "" {
				parsed = append(parsed, clean)
			}
		}
	}
	return parsed
}
