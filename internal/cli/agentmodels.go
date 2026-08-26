package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/agentmodel"
	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/gateway"
	"github.com/corypolicht/asi/internal/render"
)

// gatewayCachePath returns the Claude gateway model cache path
// (~/.claude/cache/gateway-models.json), which is the source of truth for
// which model identifiers are valid on this machine.
func gatewayCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return gateway.NewPaths(home).ClaudeGatewayCache()
}

// knownModels loads the valid model set, reporting parse failures as warnings
// rather than hard errors so a corrupt cache never blocks an install.
func knownModels() agentmodel.ModelSet {
	set, err := agentmodel.KnownModels(gatewayCachePath())
	if err != nil {
		fmt.Fprintf(os.Stderr, "[asi] WARN: %v; model validation limited to builtin aliases\n", err)
	}
	return set
}

// catalogAgentIDs returns every agent ID in the catalog, sorted.
func catalogAgentIDs(catalogRoot string) ([]string, error) {
	c, err := catalog.Load(catalogRoot)
	if err != nil {
		return nil, fmt.Errorf("load catalog: %w", err)
	}
	ids := make([]string, 0, len(c.Agents))
	for _, a := range c.Agents {
		ids = append(ids, a.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

// buildRenderOptions assembles the out-of-catalog model override layer from
// the persisted config plus the ephemeral --agent-model/--agent-model-all
// flags, and validates every value before it reaches the renderer.
//
// Unknown agent IDs are a warning, not an error: the catalog can legitimately
// differ from a stale config (an agent removed upstream should not wedge every
// subsequent install).
func buildRenderOptions(catalogRoot string) (render.Options, error) {
	cfg, err := config.Load("")
	if err != nil {
		return render.Options{}, fmt.Errorf("load config: %w", err)
	}

	ephemeral, err := agentmodel.ParsePairs(agentModel)
	if err != nil {
		return render.Options{}, err
	}

	ids, err := catalogAgentIDs(catalogRoot)
	if err != nil {
		return render.Options{}, err
	}
	known := knownModels()

	for id, m := range ephemeral {
		if err := checkModel(m, known); err != nil {
			return render.Options{}, fmt.Errorf("--agent-model %s: %w", id, err)
		}
		if !containsString(ids, id) {
			fmt.Fprintf(os.Stderr, "[asi] WARN: --agent-model names unknown agent %q\n", id)
		}
	}
	if strings.TrimSpace(agentModelAll) != "" {
		if err := checkModel(agentModelAll, known); err != nil {
			return render.Options{}, fmt.Errorf("--agent-model-all: %w", err)
		}
	}
	for id, m := range cfg.AgentModels.Agents {
		if err := agentmodel.Validate(m, known); err != nil {
			fmt.Fprintf(os.Stderr, "[asi] WARN: config pins agent %q to an unrecognized model: %v\n", id, err)
		}
		if !containsString(ids, id) {
			fmt.Fprintf(os.Stderr, "[asi] WARN: config pins unknown agent %q\n", id)
		}
	}

	overrides := agentmodel.BuildOverrides(cfg.AgentModels, ephemeral, agentModelAll, ids)
	if len(overrides) > 0 {
		fmt.Printf("[asi] model overrides active for %d agent(s)\n", len(overrides))
	}
	return render.Options{ModelOverrides: overrides}, nil
}

func containsString(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}

// effectiveModel reports the model an agent will render with and where that
// value came from, consulting the local layer first and then — via the
// renderer's own precedence — the catalog.
func effectiveModel(a catalog.Agent, target, catalogRoot string, am config.AgentModels, ephemeral map[string]string) (model, source string) {
	if m, src, ok := agentmodel.Resolve(a.ID, am, ephemeral); ok {
		return m, src
	}
	// render.Agent is a type alias for catalog.Agent, so this needs no adapter.
	if m, src := render.CatalogModel(a, target, catalogRoot); m != "" {
		return m, src
	}
	return "(inherits session model)", render.CatalogModelSourceNone
}
