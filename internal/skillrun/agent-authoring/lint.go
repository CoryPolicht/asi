// Package agentauthoring implements the native actions backing the agent-authoring skill:
//
//	asi run agent-authoring:lint              — read-only rubric checks over agent bodies
//	asi run agent-authoring:sync-frontmatter  — mirror body frontmatter onto what renders
//
// The mechanical half of the agent-authoring rubric lives here, in the binary, rather than
// in a sidecar script: a dispatched session gets the checks with the CLI it already has.
//
// The linter never re-derives the frontmatter precedence table (override -> modelHints).
// It renders each agent through render.RenderAgent and reads the result, so the "effective"
// value it compares against is by construction the value the installer would write.
package agentauthoring

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/render"
	"github.com/corypolicht/asi/internal/skillrun"
)

const skillID = "agent-authoring"

// renderTarget is the target whose rendered frontmatter defines "effective". Claude is the
// only target that receives both a model pin and a tools allowlist, so it is the one the
// body block mirrors.
const renderTarget = "claude"

func init() {
	skillrun.Register(skillID, "lint", HandleLint)
	skillrun.Register(skillID, "sync-frontmatter", HandleSyncFrontmatter)
}

// mirroredKeys are the frontmatter keys a master body block mirrors, in emit order.
var mirroredKeys = []string{"name", "description", "model", "tools"}

// ── Result model ─────────────────────────────────────────────────────────

// Severity ranks a finding. HIGH fails the lint; MED and INFO are reported only.
type Severity string

const (
	SeverityHigh Severity = "HIGH"
	SeverityMed  Severity = "MED"
	SeverityInfo Severity = "INFO"
)

// severityRank orders findings for output, most severe first.
func severityRank(s Severity) int {
	switch s {
	case SeverityHigh:
		return 0
	case SeverityMed:
		return 1
	default:
		return 2
	}
}

// Finding is one rubric violation against one agent.
type Finding struct {
	Agent    string   `json:"agent"`
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Field    string   `json:"field,omitempty"`
	Message  string   `json:"message"`
	Evidence string   `json:"evidence,omitempty"`
	Fix      string   `json:"fix,omitempty"`
}

// LintResult is the JSON document `asi run agent-authoring:lint` emits.
type LintResult struct {
	Findings []Finding      `json:"findings"`
	Counts   map[string]int `json:"counts"`
	Notes    []string       `json:"notes"`
}

// ── Inputs ───────────────────────────────────────────────────────────────

// LintArgs are the parsed inputs to the lint action.
type LintArgs struct {
	CatalogRoot  string
	Agents       []string // empty means every agent in the catalog
	GatewayCache string
	Format       string // "json" (default) or "text"
}

// AgentUnderTest is one agent's full picture: its catalog entry, its master body, the
// body's own (inert) frontmatter, and the frontmatter that actually renders.
type AgentUnderTest struct {
	ID        string
	Entry     catalog.Agent
	BodyPath  string
	Body      string            // full file text, frontmatter included
	Prose     string            // body with any frontmatter block stripped
	BodyFM    map[string]string // parsed body frontmatter; empty when HasBodyFM is false
	HasBodyFM bool
	Rendered  map[string]string // effective rendered frontmatter for renderTarget
}

// LintContext is the cross-agent knowledge a rule may need.
type LintContext struct {
	// KnownAgents is every agent id in the catalog, for cross-reference detection.
	KnownAgents map[string]bool
	// KnownSkills is every skill id. It disambiguates the ids that name both an agent and
	// a skill (`product-owner`): referring to the skill is fine, since a skill's content
	// is loadable, so only the agent sense is a dangling reference.
	KnownSkills map[string]bool
	// ModelContext maps a gateway model id to its context_length.
	ModelContext map[string]int
	// GatewayAvailable is false when the model cache could not be read. Rules that depend
	// on it must degrade to a note rather than a finding: the cache describes one machine's
	// current serving set, so it must never gate a catalog shared across machines and CI —
	// the same reason `asi validate` only warns about unrecognized model ids.
	GatewayAvailable bool
	// Notes collects degradation messages for the result document.
	Notes []string
}

// namedRule pairs a rule id with its implementation.
type namedRule struct {
	ID string
	Fn func(*AgentUnderTest, *LintContext) []Finding
}

// rules is the rubric's mechanical half, in report order. The judgment half (is the role
// sharp? is the output format actionable?) stays with the agent running the skill.
var rules = []namedRule{
	{"frontmatter-drift", CheckFrontmatterDrift},
	{"dangling-agent-reference", CheckDanglingAgentReference},
	{"model-fact", CheckModelFact},
	{"grant-vs-prose", CheckGrantVsProse},
	{"unreachable-skill", CheckUnreachableSkill},
}

// ── Entry point ──────────────────────────────────────────────────────────

// HandleLint is the skillrun entry point for `asi run agent-authoring:lint`. Read-only.
// It returns a non-nil error when any HIGH finding is present, so the action's exit code
// can gate a workflow.
func HandleLint(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := ParseLintArgs(args)
	if err != nil {
		return err
	}

	result, err := Lint(parsed)
	if err != nil {
		return err
	}

	switch parsed.Format {
	case "text":
		_, _ = fmt.Fprint(stdout, RenderText(result))
	default:
		encoded, encErr := json.MarshalIndent(result, "", "  ")
		if encErr != nil {
			return fmt.Errorf("serialize lint: %w", encErr)
		}
		_, _ = fmt.Fprintln(stdout, string(encoded))
	}

	if result.Counts[string(SeverityHigh)] > 0 {
		return fmt.Errorf("%d HIGH finding(s)", result.Counts[string(SeverityHigh)])
	}
	return nil
}

// ParseLintArgs parses the lint action's flags.
func ParseLintArgs(args []string) (*LintArgs, error) {
	out := &LintArgs{Format: "json"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--catalog-root", "--agent", "--gateway-cache", "--format":
			flag := args[i]
			if i+1 >= len(args) {
				return nil, fmt.Errorf("%s requires a value", flag)
			}
			i++
			switch flag {
			case "--catalog-root":
				out.CatalogRoot = args[i]
			case "--agent":
				out.Agents = append(out.Agents, args[i])
			case "--gateway-cache":
				out.GatewayCache = args[i]
			case "--format":
				out.Format = strings.ToLower(args[i])
			}
		default:
			return nil, fmt.Errorf("unknown flag %q (want --catalog-root, --agent, --gateway-cache, --format)", args[i])
		}
	}
	if out.Format != "json" && out.Format != "text" {
		return nil, fmt.Errorf("--format must be json or text, got %q", out.Format)
	}
	root, err := ResolveCatalogRoot(out.CatalogRoot)
	if err != nil {
		return nil, err
	}
	out.CatalogRoot = root
	if out.GatewayCache == "" {
		out.GatewayCache = DefaultGatewayCachePath()
	}
	return out, nil
}

// Lint loads the catalog, builds each agent's picture, and runs every rule.
func Lint(a *LintArgs) (*LintResult, error) {
	uts, ctx, err := LoadAgents(a)
	if err != nil {
		return nil, err
	}

	result := &LintResult{Findings: []Finding{}, Counts: map[string]int{}, Notes: []string{}}
	for _, ut := range uts {
		for _, rule := range rules {
			for _, f := range rule.Fn(ut, ctx) {
				f.Agent, f.Rule = ut.ID, rule.ID
				result.Findings = append(result.Findings, f)
			}
		}
	}
	result.Notes = append(result.Notes, ctx.Notes...)

	sort.SliceStable(result.Findings, func(i, j int) bool {
		fi, fj := result.Findings[i], result.Findings[j]
		if severityRank(fi.Severity) != severityRank(fj.Severity) {
			return severityRank(fi.Severity) < severityRank(fj.Severity)
		}
		if fi.Agent != fj.Agent {
			return fi.Agent < fj.Agent
		}
		return fi.Rule < fj.Rule
	})
	for _, f := range result.Findings {
		result.Counts[string(f.Severity)]++
	}
	result.Counts["total"] = len(result.Findings)
	return result, nil
}

// LoadAgents builds an AgentUnderTest per selected agent plus the shared LintContext.
func LoadAgents(a *LintArgs) ([]*AgentUnderTest, *LintContext, error) {
	cat, err := catalog.Load(a.CatalogRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("load catalog %s: %w", a.CatalogRoot, err)
	}

	ctx := &LintContext{
		KnownAgents:  map[string]bool{},
		KnownSkills:  map[string]bool{},
		ModelContext: map[string]int{},
		Notes:        []string{},
	}
	for _, entry := range cat.Agents {
		ctx.KnownAgents[entry.ID] = true
	}
	for _, s := range cat.Skills {
		ctx.KnownSkills[s.ID] = true
	}
	if idx, gerr := LoadGatewayModels(a.GatewayCache); gerr == nil {
		ctx.ModelContext, ctx.GatewayAvailable = idx, true
	} else {
		ctx.Notes = append(ctx.Notes, fmt.Sprintf(
			"gateway model cache unreadable (%s): model-fact checks were skipped, not failed", gerr))
	}

	wanted := map[string]bool{}
	for _, id := range a.Agents {
		wanted[id] = true
	}

	var out []*AgentUnderTest
	for _, entry := range cat.Agents {
		if len(wanted) > 0 && !wanted[entry.ID] {
			continue
		}
		ut, buildErr := buildAgentUnderTest(entry, a.CatalogRoot)
		if buildErr != nil {
			ctx.Notes = append(ctx.Notes, fmt.Sprintf("%s: %s", entry.ID, buildErr))
			continue
		}
		out = append(out, ut)
	}
	if len(wanted) > 0 {
		seen := map[string]bool{}
		for _, ut := range out {
			seen[ut.ID] = true
		}
		for id := range wanted {
			if !seen[id] {
				return nil, nil, fmt.Errorf("no agent %q in catalog %s", id, a.CatalogRoot)
			}
		}
	}
	return out, ctx, nil
}

// buildAgentUnderTest reads an agent's master body and renders it to capture the effective
// frontmatter. An agent with no master body file is skipped by the caller: its body is
// generated wholesale by render.generatedAgentBody, so there is no authored prose to lint.
func buildAgentUnderTest(entry catalog.Agent, catalogRoot string) (*AgentUnderTest, error) {
	bodyPath := filepath.Join(catalogRoot, "agents", entry.ID+".md")
	data, err := os.ReadFile(bodyPath)
	if err != nil {
		return nil, fmt.Errorf("no master body at %s (body is generated; nothing to lint)", bodyPath)
	}
	body := string(data)

	ut := &AgentUnderTest{
		ID:       entry.ID,
		Entry:    entry,
		BodyPath: bodyPath,
		Body:     body,
		BodyFM:   map[string]string{},
		Rendered: map[string]string{},
	}
	if block := render.ExtractFrontmatterBlock(body); block != "" {
		ut.BodyFM, ut.HasBodyFM = render.LoadFrontmatterFields(block), true
	}
	ut.Prose = proseAfterFrontmatter(body)

	content, _, rerr := render.RenderAgent(entry, renderTarget, catalogRoot, nil)
	if rerr != nil {
		return nil, fmt.Errorf("render for %s: %w", renderTarget, rerr)
	}
	ut.Rendered = render.LoadFrontmatterFields(render.ExtractFrontmatterBlock(content))
	return ut, nil
}

// proseAfterFrontmatter returns everything after a body's closing `---` delimiter line.
//
// It mirrors render.stripFrontmatter's line-based scan deliberately. An earlier
// substring-based version dropped the first prose line, and because sync-frontmatter
// rebuilds a file as frontmatter + Prose, that silently deleted each agent's opening role
// sentence. Any change here must keep TestProseKeepsFirstLine green.
func proseAfterFrontmatter(body string) string {
	lines := strings.Split(body, "\n")
	if len(lines) < 2 || strings.TrimSpace(lines[0]) != "---" {
		return strings.TrimSpace(body)
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
		}
	}
	return strings.TrimSpace(body)
}

// ── Gateway model cache ──────────────────────────────────────────────────

// DefaultGatewayCachePath is where Claude Code writes the gateway's served-model snapshot.
func DefaultGatewayCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "cache", "gateway-models.json")
}

// LoadGatewayModels reads the gateway cache into a model-id -> context_length index.
func LoadGatewayModels(path string) (map[string]int, error) {
	if path == "" {
		return nil, fmt.Errorf("no gateway cache path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Models []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	index := make(map[string]int, len(doc.Models))
	for _, m := range doc.Models {
		if m.ID != "" && m.ContextLength > 0 {
			index[m.ID] = m.ContextLength
		}
	}
	if len(index) == 0 {
		return nil, fmt.Errorf("no models with a context_length in %s", path)
	}
	return index, nil
}

// LookupModelContext resolves a catalog model pin against the gateway index. The cache
// prefixes ids by backend (`desktop-lm-meta/muse-glimmer` for a `lm-meta/muse-glimmer`
// pin) and may append a context suffix (`modelstudio-qwen3.8-max[1m]`), so an exact miss
// falls back to substring matching — the same tolerance the model-setter validation uses.
func LookupModelContext(index map[string]int, pin string) (int, bool) {
	pin = strings.TrimSpace(pin)
	if pin == "" {
		return 0, false
	}
	if n, ok := index[pin]; ok {
		return n, true
	}
	for id, n := range index {
		if strings.Contains(id, pin) {
			return n, true
		}
	}
	return 0, false
}

// ── Catalog root ─────────────────────────────────────────────────────────

// ResolveCatalogRoot returns an explicit --catalog-root when given, else walks up from the
// working directory looking for catalog/agents.json. This mirrors the dev-loop fallback in
// internal/cli/paths.go; the action deliberately does not import internal/cli.
func ResolveCatalogRoot(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(filepath.Join(explicit, "agents.json")); err != nil {
			return "", fmt.Errorf("--catalog-root %s has no agents.json", explicit)
		}
		return explicit, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, "catalog")
		if _, statErr := os.Stat(filepath.Join(candidate, "agents.json")); statErr == nil {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no catalog/agents.json found from the working directory upward; pass --catalog-root")
		}
		dir = parent
	}
}

// ── Text output ──────────────────────────────────────────────────────────

// RenderText formats a LintResult for a terminal.
func RenderText(r *LintResult) string {
	var sb strings.Builder
	if len(r.Findings) == 0 {
		sb.WriteString("agent-authoring lint: no findings\n")
	}
	for _, f := range r.Findings {
		fmt.Fprintf(&sb, "%-4s %-26s %-26s %s\n", f.Severity, f.Agent, f.Rule, f.Message)
		if f.Evidence != "" {
			fmt.Fprintf(&sb, "       evidence: %s\n", f.Evidence)
		}
		if f.Fix != "" {
			fmt.Fprintf(&sb, "       fix:      %s\n", f.Fix)
		}
	}
	fmt.Fprintf(&sb, "\n%d finding(s): %d HIGH, %d MED, %d INFO\n",
		r.Counts["total"], r.Counts[string(SeverityHigh)], r.Counts[string(SeverityMed)], r.Counts[string(SeverityInfo)])
	for _, n := range r.Notes {
		fmt.Fprintf(&sb, "note: %s\n", n)
	}
	return sb.String()
}
