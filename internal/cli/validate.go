package cli

import (
	"fmt"
	"os"

	"github.com/corypolicht/asi/internal/agentmodel"
	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/render"
	val "github.com/corypolicht/asi/internal/validate"
	"github.com/spf13/cobra"
)

var validateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Validate target and catalog files",
	Long:  "Performs integrity validation on frontmatter, agent-skill links, and category definitions.",
	Run: func(cmd *cobra.Command, args []string) {
		runValidate(cmd, args)
	},
}

func runValidate(cmd *cobra.Command, args []string) {
	catalogRoot, targetsRoot, _, err := resolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	var errors []string
	errors = append(errors, val.ValidateAgentSkillReferences(catalogRoot)...)
	errors = append(errors, val.ValidateCategoryAddons(catalogRoot)...)
	errors = append(errors, val.ValidateAgnostic(catalogRoot, targetsRoot)...)
	errors = append(errors, val.ValidateCatalogSources(catalogRoot)...)

	// Model identifiers are reported as warnings, never errors — see
	// warnCatalogModels for why this must not gate validation.
	warnCatalogModels(catalogRoot)

	if len(errors) > 0 {
		for _, e := range errors {
			fmt.Fprintf(os.Stderr, "[validate] ERROR: %s\n", e)
		}
		os.Exit(1)
	}
	fmt.Println("Validation completed successfully.")
}

// warnCatalogModels reports catalog model identifiers this machine's gateway
// does not currently recognize.
//
// This is deliberately a warning and never an error. The gateway model cache
// is a snapshot of what one machine is serving right now, whereas the catalog
// is shared across machines and CI: it legitimately references models that are
// absent from any single snapshot (the LocalMoEManager `localmoe-*` slots are
// only present while that backend is loaded, and Gemini/OpenAI model names
// never appear in the Claude gateway cache at all). Failing validation on that
// basis would make `asi validate` permanently red for a correct catalog.
//
// Only the claude target is checked, since it is the only one whose models the
// Claude gateway cache actually describes. Rejection of bad values happens in
// the setter path instead, where the user is typing the value right now.
func warnCatalogModels(catalogRoot string) {
	known := knownModels()
	if !known.CacheFound {
		return
	}

	c, err := catalog.Load(catalogRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[validate] WARN: load catalog for model check: %v\n", err)
		return
	}

	var unknown []string
	for _, a := range c.Agents {
		model, source := render.CatalogModel(a, "claude", catalogRoot)
		if model == "" {
			continue
		}
		if err := agentmodel.Validate(model, known); err != nil {
			unknown = append(unknown, fmt.Sprintf("%s -> %s (%s)", a.ID, model, source))
		}
	}
	if len(unknown) > 0 {
		fmt.Fprintf(os.Stderr, "[validate] WARN: %d agent(s) name a model this machine's gateway does not currently serve:\n", len(unknown))
		for _, u := range unknown {
			fmt.Fprintf(os.Stderr, "[validate]   %s\n", u)
		}
		fmt.Fprintln(os.Stderr, "[validate]   This is informational — such models may be served by another backend or machine.")
	}
}
