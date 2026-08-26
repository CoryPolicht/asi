package agentauthoring

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/render"
)

// SyncArgs are the parsed inputs to the sync-frontmatter action.
type SyncArgs struct {
	CatalogRoot string
	Agents      []string // empty means every body-backed agent
	Apply       bool     // false (default) prints the plan and writes nothing
	Format      string   // "json" (default) or "text"
}

// SyncChange is one body file's planned or applied frontmatter rewrite.
type SyncChange struct {
	Agent   string            `json:"agent"`
	Path    string            `json:"path"`
	Action  string            `json:"action"` // "insert" | "update" | "unchanged"
	Before  map[string]string `json:"before,omitempty"`
	After   map[string]string `json:"after"`
	Applied bool              `json:"applied"`
	// Contradiction is set when agents.json and the target override disagree about the
	// agent's capability. The rewrite still mirrors what renders, but the disagreement is
	// a capability decision for a human, not something to normalize away silently.
	Contradiction string `json:"contradiction,omitempty"`
}

// SyncResult is the JSON document `asi run agent-authoring:sync-frontmatter` emits.
type SyncResult struct {
	Changes []SyncChange   `json:"changes"`
	Counts  map[string]int `json:"counts"`
	Notes   []string       `json:"notes"`
}

// HandleSyncFrontmatter is the skillrun entry point for
// `asi run agent-authoring:sync-frontmatter`.
//
// It rewrites each master body's `---` block so it mirrors the frontmatter that actually
// renders for renderTarget — name, description, model, tools — inserting a block when the
// body has none and dropping keys the rendered output does not carry.
//
// This can never change an agent's behavior: the renderer discards the body block before
// assembly, so a correct run leaves `asi sync` byte-identical. That invariant is the point
// of the action, and it is what the skill's verification step checks.
//
// Without --apply the action is read-only and prints the plan.
func HandleSyncFrontmatter(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := ParseSyncArgs(args)
	if err != nil {
		return err
	}
	result, err := SyncFrontmatter(parsed)
	if err != nil {
		return err
	}

	switch parsed.Format {
	case "text":
		for _, c := range result.Changes {
			_, _ = fmt.Fprintf(stdout, "%-10s %-26s %s\n", c.Action, c.Agent, c.Path)
		}
		_, _ = fmt.Fprintf(stdout, "total %d insert %d update %d unchanged %d contradiction %d\n",
			result.Counts["total"], result.Counts["insert"], result.Counts["update"],
			result.Counts["unchanged"], result.Counts["contradiction"])
		for _, c := range result.Changes {
			if c.Contradiction != "" {
				_, _ = fmt.Fprintf(stdout, "contradiction: %s: %s\n", c.Agent, c.Contradiction)
			}
		}
		for _, n := range result.Notes {
			_, _ = fmt.Fprintf(stdout, "note: %s\n", n)
		}
	default:
		encoded, encErr := json.MarshalIndent(result, "", "  ")
		if encErr != nil {
			return fmt.Errorf("serialize sync: %w", encErr)
		}
		_, _ = fmt.Fprintln(stdout, string(encoded))
	}
	return nil
}

// ParseSyncArgs parses the sync-frontmatter action's flags.
func ParseSyncArgs(args []string) (*SyncArgs, error) {
	out := &SyncArgs{Format: "json"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--apply":
			out.Apply = true
		case "--catalog-root", "--agent", "--format":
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
			case "--format":
				out.Format = strings.ToLower(args[i])
			}
		default:
			return nil, fmt.Errorf("unknown flag %q (want --catalog-root, --agent, --apply, --format)", args[i])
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
	return out, nil
}

// SyncFrontmatter builds — and with Apply set, executes — the mirror plan.
func SyncFrontmatter(a *SyncArgs) (*SyncResult, error) {
	uts, ctx, err := LoadAgents(&LintArgs{
		CatalogRoot: a.CatalogRoot, Agents: a.Agents, GatewayCache: "", Format: "json",
	})
	if err != nil {
		return nil, err
	}

	result := &SyncResult{Changes: []SyncChange{}, Counts: map[string]int{}, Notes: []string{}}
	// LoadAgents' gateway note is irrelevant here: sync never reads model facts.
	for _, n := range ctx.Notes {
		if !strings.Contains(n, "gateway model cache") {
			result.Notes = append(result.Notes, n)
		}
	}

	for _, ut := range uts {
		desired := map[string]string{}
		for _, k := range mirroredKeys {
			if v := strings.TrimSpace(ut.Rendered[k]); v != "" {
				desired[k] = v
			}
		}

		change := SyncChange{Agent: ut.ID, Path: ut.BodyPath, After: desired}
		if ut.HasBodyFM {
			change.Before = ut.BodyFM
		}
		change.Contradiction = detectCapabilityContradiction(ut, a.CatalogRoot)

		switch {
		case !ut.HasBodyFM:
			change.Action = "insert"
		case mirrorsDesired(ut.BodyFM, desired):
			change.Action = "unchanged"
		default:
			change.Action = "update"
		}

		if a.Apply && change.Action != "unchanged" {
			rendered := renderBodyFile(desired, ut.Prose)
			if writeErr := os.WriteFile(ut.BodyPath, []byte(rendered), 0o644); writeErr != nil {
				return nil, fmt.Errorf("write %s: %w", ut.BodyPath, writeErr)
			}
			change.Applied = true
		}

		result.Changes = append(result.Changes, change)
		result.Counts[change.Action]++
		if change.Contradiction != "" {
			result.Counts["contradiction"]++
		}
	}
	result.Counts["total"] = len(result.Changes)
	return result, nil
}

// mirrorsDesired reports whether a body block already carries exactly the desired keys and
// values, comparing through normalizeFMValue so YAML quoting is not treated as a change.
func mirrorsDesired(body, desired map[string]string) bool {
	for _, k := range mirroredKeys {
		bRaw, okB := body[k]
		dRaw, okD := desired[k]
		if okB != okD {
			return false
		}
		if okB && normalizeFMValue(bRaw) != normalizeFMValue(dRaw) {
			return false
		}
	}
	return true
}

// renderBodyFile assembles a master body file from the mirrored frontmatter and the prose
// below it. Prose is written back verbatim — this function is why proseAfterFrontmatter
// must never drop a line.
func renderBodyFile(fields map[string]string, prose string) string {
	var sb strings.Builder
	sb.WriteString("---\n")
	for _, k := range mirroredKeys {
		if v, ok := fields[k]; ok {
			fmt.Fprintf(&sb, "%s: %s\n", k, quoteYAMLScalar(v))
		}
	}
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(prose))
	sb.WriteString("\n")
	return sb.String()
}

// yamlNeedsQuotingPrefix lists the leading runes that make a plain YAML scalar ambiguous.
const yamlNeedsQuotingPrefix = "\"'{}[]>|&*#%@`!,?-"

// quoteYAMLScalar emits v as a valid YAML scalar: bare when unambiguous, double-quoted
// with escapes otherwise. A description containing ": " would otherwise parse as a mapping.
//
// Any embedded quote or backslash also forces quoting. A plain YAML scalar may legally
// contain them, but normalizeFMValue trims stray quote characters off an unquoted value
// when comparing, so `has "quotes"` emitted bare would come back as `has "quotes` and
// report as permanent drift. Quoting keeps the value round-trippable.
func quoteYAMLScalar(v string) string {
	needsQuote := v == "" ||
		strings.Contains(v, ": ") ||
		strings.HasSuffix(v, ":") ||
		strings.Contains(v, "\n") ||
		strings.Contains(v, " #") ||
		strings.ContainsAny(v, `"\`) ||
		v != strings.TrimSpace(v) ||
		strings.ContainsRune(yamlNeedsQuotingPrefix, rune(firstByte(v)))
	if !needsQuote {
		return v
	}
	escaped := strings.ReplaceAll(v, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// firstByte returns the first byte of s, or 0 for the empty string.
func firstByte(s string) byte {
	if s == "" {
		return 0
	}
	return s[0]
}

// detectCapabilityContradiction reports when a target override and agents.json disagree
// about a mutating tool. Mirroring the rendered value would paper over a real disagreement
// about what the agent may do, so the caller surfaces it instead.
//
// The detection is general: it compares the override's tools against toolMappings for any
// of Write/Edit/Bash that exactly one side grants. It is not keyed to particular agents.
func detectCapabilityContradiction(ut *AgentUnderTest, catalogRoot string) string {
	overridePath := filepath.Join(catalogRoot, "overrides", renderTarget, "agents", ut.ID+".md")
	data, err := os.ReadFile(overridePath)
	if err != nil {
		return ""
	}
	overrideTools := render.LoadFrontmatterFields(render.ExtractFrontmatterBlock(string(data)))["tools"]
	if strings.TrimSpace(overrideTools) == "" {
		return ""
	}
	jsonTools := ""
	if ut.Entry.ToolMappings != nil {
		if t, ok := ut.Entry.ToolMappings["claudeTools"]; ok {
			jsonTools = fmt.Sprint(t)
		}
	}
	if strings.TrimSpace(jsonTools) == "" {
		return ""
	}

	var parts []string
	for _, tool := range mutatingTools {
		inOverride := grantsTool(overrideTools, tool)
		inJSON := grantsTool(jsonTools, tool)
		switch {
		case inOverride && !inJSON:
			parts = append(parts, fmt.Sprintf("%s granted by override but withheld by agents.json", tool))
		case inJSON && !inOverride:
			parts = append(parts, fmt.Sprintf("%s granted by agents.json but withheld by override", tool))
		}
	}
	return strings.Join(parts, "; ")
}
