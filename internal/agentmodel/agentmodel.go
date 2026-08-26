// Package agentmodel resolves the machine-local agent model override layer and
// validates model identifiers against the Claude gateway model cache.
//
// The layer sits above the catalog: an agent's model is chosen from, in order,
// an ephemeral CLI flag, the per-agent config pin, the global config pin, and
// finally whatever the catalog itself specifies (override frontmatter, then
// modelHints). This package owns tiers 0-1; the catalog tiers stay in
// internal/render.
package agentmodel

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/config"
)

// Source names which tier supplied a resolved model.
const (
	SourceFlag    = "flag"
	SourceAgents  = "config.agents"
	SourceGlobal  = "config.global"
	SourceCatalog = "catalog"
)

// BuiltinAliases are the model aliases the Claude Code harness understands
// without consulting the gateway.
var BuiltinAliases = []string{"sonnet", "opus", "haiku", "inherit"}

// Resolve returns the locally-overridden model for one agent, plus which tier
// supplied it. ok is false when no local tier applies and the caller should
// fall through to the catalog.
func Resolve(agentID string, am config.AgentModels, ephemeral map[string]string) (model string, source string, ok bool) {
	if m, hit := ephemeral[agentID]; hit && strings.TrimSpace(m) != "" {
		return strings.TrimSpace(m), SourceFlag, true
	}
	if m, hit := am.Agents[agentID]; hit && strings.TrimSpace(m) != "" {
		return strings.TrimSpace(m), SourceAgents, true
	}
	if g := strings.TrimSpace(am.Global); g != "" && !isExcluded(agentID, am.Exclude) {
		return g, SourceGlobal, true
	}
	return "", SourceCatalog, false
}

func isExcluded(agentID string, exclude []string) bool {
	for _, e := range exclude {
		if strings.EqualFold(strings.TrimSpace(e), agentID) {
			return true
		}
	}
	return false
}

// BuildOverrides flattens the local layer into an agentID -> model map covering
// the supplied agent IDs. Agents with no local override are simply absent, so
// render falls through to catalog behavior for them.
//
// globalAll, when non-empty, acts as an ephemeral global override (the
// --agent-model-all flag) and outranks the persisted config global while still
// honoring Exclude and losing to per-agent pins.
func BuildOverrides(am config.AgentModels, ephemeral map[string]string, globalAll string, agentIDs []string) map[string]string {
	effective := am
	if g := strings.TrimSpace(globalAll); g != "" {
		effective.Global = g
	}

	out := make(map[string]string, len(agentIDs))
	for _, id := range agentIDs {
		if m, _, ok := Resolve(id, effective, ephemeral); ok {
			out[id] = m
		}
	}
	return out
}

// ParsePairs parses a comma-separated "id=model,id2=model2" flag value.
func ParsePairs(raw string) (map[string]string, error) {
	out := map[string]string{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, model, found := strings.Cut(part, "=")
		id = strings.TrimSpace(id)
		model = strings.TrimSpace(model)
		if !found || id == "" || model == "" {
			return nil, fmt.Errorf("invalid --agent-model entry %q: expected <agent-id>=<model>", part)
		}
		out[id] = model
	}
	return out, nil
}

// minSubstringMatch is the shortest value allowed to resolve by substring
// against a gateway model ID. It keeps "qwen" working without letting a
// one-character typo match everything.
const minSubstringMatch = 3

// ModelSet is the set of model identifiers considered valid on this machine.
type ModelSet struct {
	// Aliases are the harness builtins, matched exactly.
	Aliases []string
	// GatewayIDs come from the gateway model cache, matched exactly or by
	// substring.
	GatewayIDs []string
	// CacheFound reports whether the gateway cache was readable. When false,
	// callers should degrade to warn-only rather than rejecting values.
	CacheFound bool
}

// KnownModels reads model IDs from the Claude gateway model cache
// (~/.claude/cache/gateway-models.json). A missing cache is not an error: it
// returns the builtin aliases with CacheFound=false so callers can degrade to
// warn-only (CI has no such cache).
func KnownModels(gatewayCachePath string) (ModelSet, error) {
	set := ModelSet{Aliases: append([]string(nil), BuiltinAliases...)}

	data, err := os.ReadFile(gatewayCachePath)
	if err != nil {
		return set, nil
	}

	var cache struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		return set, fmt.Errorf("parse gateway model cache %s: %w", gatewayCachePath, err)
	}
	for _, m := range cache.Models {
		if id := strings.TrimSpace(m.ID); id != "" {
			set.GatewayIDs = append(set.GatewayIDs, id)
		}
	}
	set.CacheFound = true
	return set, nil
}

// Validate reports whether model is a recognizable model identifier.
//
// Accepted forms, after stripping any trailing "[...]" context suffix
// (e.g. "opus[1m]"):
//   - a builtin alias, matched exactly (sonnet/opus/haiku/inherit)
//   - an exact gateway model ID
//   - a case-insensitive substring (>= 3 chars) of a gateway model ID, which is
//     what makes the bare "qwen" already used across the catalog resolve
//     against IDs like "lm-qwen/qwen3.8-27b"
//
// When the gateway cache was not found, only aliases can be checked, so any
// non-alias value is accepted rather than wrongly rejected.
func Validate(model string, set ModelSet) error {
	bare := StripContextSuffix(model)
	if bare == "" {
		return fmt.Errorf("model must be non-empty")
	}
	lower := strings.ToLower(bare)

	for _, a := range set.Aliases {
		if strings.EqualFold(a, bare) {
			return nil
		}
	}
	for _, id := range set.GatewayIDs {
		idl := strings.ToLower(id)
		if idl == lower || (len(lower) >= minSubstringMatch && strings.Contains(idl, lower)) {
			return nil
		}
	}
	if !set.CacheFound {
		return nil
	}
	return fmt.Errorf("unknown model %q; known models: %s", model, strings.Join(set.Candidates(), ", "))
}

// StripContextSuffix removes a trailing "[...]" context-window suffix.
func StripContextSuffix(model string) string {
	model = strings.TrimSpace(model)
	if i := strings.Index(model, "["); i > 0 && strings.HasSuffix(model, "]") {
		return model[:i]
	}
	return model
}

// Candidates returns every accepted model identifier, sorted and de-duplicated,
// for error messages and interactive pickers.
func (s ModelSet) Candidates() []string {
	all := append(append([]string(nil), s.Aliases...), s.GatewayIDs...)
	seen := make(map[string]bool, len(all))
	out := make([]string, 0, len(all))
	for _, k := range all {
		if k = strings.TrimSpace(k); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
