package agentauthoring

import (
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/catalog"
)

// These tests pin the rubric's behavior, not any particular implementation of it: each
// builds an AgentUnderTest by hand and asserts what the rule must report.

func ut(id string, rendered map[string]string, prose string) *AgentUnderTest {
	return &AgentUnderTest{
		ID:       id,
		Entry:    catalog.Agent{ID: id},
		BodyPath: "catalog/agents/" + id + ".md",
		Prose:    prose,
		BodyFM:   map[string]string{},
		Rendered: rendered,
	}
}

func withBodyFM(a *AgentUnderTest, fm map[string]string) *AgentUnderTest {
	a.BodyFM, a.HasBodyFM = fm, true
	return a
}

func findingFor(fs []Finding, field string) *Finding {
	for i := range fs {
		if fs[i].Field == field {
			return &fs[i]
		}
	}
	return nil
}

func countSeverity(fs []Finding, s Severity) int {
	n := 0
	for _, f := range fs {
		if f.Severity == s {
			n++
		}
	}
	return n
}

// ── frontmatter-drift ────────────────────────────────────────────────────

func TestFrontmatterDriftReportsMissingBlock(t *testing.T) {
	a := ut("demo", map[string]string{"name": "demo", "tools": "Read"}, "body")
	got := CheckFrontmatterDrift(a, &LintContext{})
	if len(got) != 1 {
		t.Fatalf("want 1 finding for a body with no frontmatter, got %d: %+v", len(got), got)
	}
	if got[0].Severity != SeverityMed {
		t.Errorf("want MED, got %s", got[0].Severity)
	}
}

func TestFrontmatterDriftReportsPerKeyDisagreement(t *testing.T) {
	a := withBodyFM(
		ut("demo", map[string]string{
			"name": "demo", "description": "rendered desc", "tools": "Read, Write, SendMessage",
		}, "body"),
		map[string]string{"name": "demo", "description": "stale desc", "tools": "Read, Write"},
	)
	got := CheckFrontmatterDrift(a, &LintContext{})
	if findingFor(got, "description") == nil {
		t.Error("want a finding on description")
	}
	if findingFor(got, "tools") == nil {
		t.Error("want a finding on tools (body is missing SendMessage)")
	}
	if f := findingFor(got, "name"); f != nil {
		t.Errorf("name agrees; want no finding, got %+v", f)
	}
}

func TestFrontmatterDriftReportsBodyOnlyModel(t *testing.T) {
	// The common real case: a body claims `model: sonnet` while nothing renders, so the
	// agent actually inherits the session model.
	a := withBodyFM(
		ut("demo", map[string]string{"name": "demo"}, "body"),
		map[string]string{"name": "demo", "model": "sonnet"},
	)
	f := findingFor(CheckFrontmatterDrift(a, &LintContext{}), "model")
	if f == nil {
		t.Fatal("want a finding for a body-only model key")
	}
	if !strings.Contains(strings.ToLower(f.Message), "does not render") {
		t.Errorf("message should say the key does not render, got %q", f.Message)
	}
}

func TestFrontmatterDriftSilentWhenMirrored(t *testing.T) {
	fm := map[string]string{"name": "demo", "description": "d", "model": "opus", "tools": "Read"}
	a := withBodyFM(ut("demo", fm, "body"), map[string]string{
		"name": "demo", "description": "d", "model": "opus", "tools": "Read",
	})
	if got := CheckFrontmatterDrift(a, &LintContext{}); len(got) != 0 {
		t.Errorf("a mirrored body must produce no findings, got %+v", got)
	}
}

// TestFrontmatterValueQuotingIsNotDrift pins the normalization that stopped 28 false
// positives: a YAML-quoted body value equals the same value rendered bare.
func TestFrontmatterValueQuotingIsNotDrift(t *testing.T) {
	a := withBodyFM(
		ut("demo", map[string]string{"description": "A description: with a colon."}, "body"),
		map[string]string{"description": `"A description: with a colon."`},
	)
	if got := CheckFrontmatterDrift(a, &LintContext{}); findingFor(got, "description") != nil {
		t.Errorf("YAML quoting is not drift, got %+v", got)
	}
}

// TestFrontmatterEscapedQuotesAreNotDrift covers a double-quoted YAML scalar whose inner
// quotes are escaped — the form sync-frontmatter emits for a description containing both a
// colon and a quoted phrase.
func TestFrontmatterEscapedQuotesAreNotDrift(t *testing.T) {
	a := withBodyFM(
		ut("demo", map[string]string{"description": `Answer "where is X defined" quickly.`}, "body"),
		map[string]string{"description": `"Answer \"where is X defined\" quickly."`},
	)
	if got := CheckFrontmatterDrift(a, &LintContext{}); findingFor(got, "description") != nil {
		t.Errorf("escaped inner quotes are not drift, got %+v", got)
	}
}

// ── dangling-agent-reference ─────────────────────────────────────────────

func TestDanglingReferenceFlagsDefinitionalImport(t *testing.T) {
	ctx := &LintContext{KnownAgents: map[string]bool{"demo": true, "qwen-27b-heavy": true}}
	a := ut("demo", map[string]string{"description": "d"},
		"The same benchmark evidence that governs qwen-27b-heavy applies to this channel.")
	if n := countSeverity(CheckDanglingAgentReference(a, ctx), SeverityHigh); n != 1 {
		t.Fatalf("want exactly 1 HIGH for a contract import, got %d", n)
	}
}

// TestDanglingReferenceFlagsSameAsPhrasing keeps the most common import phrasing covered
// now that neither "same" nor " as " is diagnostic on its own.
func TestDanglingReferenceFlagsSameAsPhrasing(t *testing.T) {
	ctx := &LintContext{KnownAgents: map[string]bool{"demo": true, "qwen-27b-heavy": true}}
	a := ut("demo", map[string]string{"description": "d"},
		"You take the same work as `qwen-27b-heavy` when the local slots are saturated.")
	if n := countSeverity(CheckDanglingAgentReference(a, ctx), SeverityHigh); n != 1 {
		t.Errorf(`want 1 HIGH for "same work as X", got %d`, n)
	}
}

func TestDanglingReferenceAllowsRouting(t *testing.T) {
	ctx := &LintContext{KnownAgents: map[string]bool{"demo": true, "qwen-9b-fast": true}}
	a := ut("demo", map[string]string{"description": "d"},
		"Below 2 files, delegate to qwen-9b-fast.")
	if n := countSeverity(CheckDanglingAgentReference(a, ctx), SeverityHigh); n != 0 {
		t.Errorf("a routing reference must not be HIGH, got %d", n)
	}
}

func TestDanglingReferenceIgnoresSelfAndSubstrings(t *testing.T) {
	ctx := &LintContext{KnownAgents: map[string]bool{"explore": true, "local-explore": true}}
	a := ut("local-explore", map[string]string{"description": "d"},
		"You are local-explore. Same contract as before.")
	for _, f := range CheckDanglingAgentReference(a, ctx) {
		if strings.Contains(f.Message, `"local-explore"`) {
			t.Errorf("must not flag a self-reference: %+v", f)
		}
		if strings.Contains(f.Message, `"explore"`) {
			t.Errorf(`"explore" inside "local-explore" is not a whole-token hit: %+v`, f)
		}
	}
}

func TestDanglingReferenceScansDescription(t *testing.T) {
	ctx := &LintContext{KnownAgents: map[string]bool{"demo": true, "qwen-35b-workhorse": true}}
	a := ut("demo", map[string]string{
		"description": "Queueable overflow for the same scope band as qwen-35b-workhorse.",
	}, "Body prose with no references.")
	if findingFor(CheckDanglingAgentReference(a, ctx), "description") == nil {
		t.Fatal("the description is the parent's routing rule and must be scanned")
	}
}

// TestDanglingReferenceDoesNotFireOnOrdinaryProse guards the markers that produced false
// HIGHs: " as " matched "the code as written", "per " matched "capability per token".
func TestDanglingReferenceDoesNotFireOnOrdinaryProse(t *testing.T) {
	ctx := &LintContext{KnownAgents: map[string]bool{
		"demo": true, "architecture-reviewer": true, "qwen-35b-workhorse": true,
	}}
	for _, prose := range []string{
		"You operate on diffs — architectural concerns belong to `architecture-reviewer`; you focus on the code as written.",
		"The general-purpose default queue is `qwen-35b-workhorse`; you take the work needing the most capability per token.",
	} {
		a := ut("demo", map[string]string{"description": "d"}, prose)
		if n := countSeverity(CheckDanglingAgentReference(a, ctx), SeverityHigh); n != 0 {
			t.Errorf("ordinary prose must not be HIGH (%d): %q", n, prose)
		}
	}
}

// TestDanglingReferenceSkipsSkillSense covers an id that names both an agent and a skill.
func TestDanglingReferenceSkipsSkillSense(t *testing.T) {
	ctx := &LintContext{
		KnownAgents: map[string]bool{"demo": true, "product-owner": true},
		KnownSkills: map[string]bool{"product-owner": true},
	}
	a := ut("demo", map[string]string{"description": "d"},
		"Route vault status writes through the `product-owner` skill, as described in the contract.")
	if n := countSeverity(CheckDanglingAgentReference(a, ctx), SeverityHigh); n != 0 {
		t.Errorf("a skill reference is loadable and must not be HIGH, got %d", n)
	}
}

// ── model-fact ───────────────────────────────────────────────────────────

func TestModelFactFlagsWrongWindow(t *testing.T) {
	ctx := &LintContext{
		GatewayAvailable: true,
		ModelContext:     map[string]int{"desktop-lm-meta/muse-glimmer": 99072},
	}
	a := ut("demo", map[string]string{"model": "lm-meta/muse-glimmer", "description": "d"},
		"Context window is ~131k tokens, roughly half the other slots.")
	if n := countSeverity(CheckModelFact(a, ctx), SeverityHigh); n != 1 {
		t.Fatalf("want 1 HIGH for a 131k claim against a 99072 window, got %d", n)
	}
}

func TestModelFactAcceptsCorrectWindow(t *testing.T) {
	ctx := &LintContext{
		GatewayAvailable: true,
		ModelContext:     map[string]int{"desktop-lm-meta/muse-glimmer": 99072},
	}
	a := ut("demo", map[string]string{"model": "lm-meta/muse-glimmer", "description": "d"},
		"Your context window is 99,072 tokens (~99k).")
	if got := CheckModelFact(a, ctx); len(got) != 0 {
		t.Errorf("a correct window must produce no findings, got %+v", got)
	}
}

func TestModelFactSkipsWhenGatewayUnavailable(t *testing.T) {
	ctx := &LintContext{GatewayAvailable: false}
	a := ut("demo", map[string]string{"model": "lm-meta/muse-glimmer", "description": "d"},
		"Context window is ~131k tokens.")
	if got := CheckModelFact(a, ctx); len(got) != 0 {
		t.Errorf("an unreadable cache must never produce findings, got %+v", got)
	}
}

func TestModelFactSkipsUnknownPin(t *testing.T) {
	// A slot alias, or a model another backend serves, is legitimately absent.
	ctx := &LintContext{GatewayAvailable: true, ModelContext: map[string]int{"other": 1000}}
	a := ut("demo", map[string]string{"model": "qwen-heavy", "description": "d"},
		"Context window is ~230k tokens.")
	if got := CheckModelFact(a, ctx); len(got) != 0 {
		t.Errorf("an unknown pin must produce no findings, got %+v", got)
	}
}

// ── grant-vs-prose ───────────────────────────────────────────────────────

func TestGrantVsProseFlagsUnenforcedReadOnly(t *testing.T) {
	a := ut("demo", map[string]string{"tools": "Read, Bash, Glob, Grep, SendMessage"},
		"Read-only. You never write, edit, or commit anything.")
	got := CheckGrantVsProse(a, &LintContext{})
	if len(got) == 0 {
		t.Fatal(`want a finding: "read-only" prose with Bash granted`)
	}
	if !strings.Contains(got[0].Message, "Bash") {
		t.Errorf("message should name the granting tool, got %q", got[0].Message)
	}
}

func TestGrantVsProseSilentWhenGrantMatches(t *testing.T) {
	a := ut("demo", map[string]string{"tools": "Read, Glob, Grep, SendMessage"},
		"Read-only. You never write, edit, or commit anything.")
	if got := CheckGrantVsProse(a, &LintContext{}); len(got) != 0 {
		t.Errorf("a genuinely read-only grant must produce no findings, got %+v", got)
	}
}

func TestGrantVsProseSilentWithoutClaim(t *testing.T) {
	a := ut("demo", map[string]string{"tools": "Read, Write, Edit, Bash"},
		"You implement changes against a committed contract.")
	if got := CheckGrantVsProse(a, &LintContext{}); len(got) != 0 {
		t.Errorf("no restriction claim means no finding, got %+v", got)
	}
}

// ── unreachable-skill ────────────────────────────────────────────────────

func TestUnreachableSkillFlagsSkillTheBodyDirectsTo(t *testing.T) {
	a := ut("demo", map[string]string{"tools": "Read, Bash, Glob, Grep, SendMessage"},
		"Apply the security-review skill before reporting.")
	a.Entry.Skills = []string{"security-review"}
	got := CheckUnreachableSkill(a, &LintContext{})
	if len(got) != 1 {
		t.Fatalf("want 1 finding: the body directs to a skill it cannot invoke, got %+v", got)
	}
	if got[0].Field != "security-review" {
		t.Errorf("Field should name the skill, got %q", got[0].Field)
	}
}

func TestUnreachableSkillIgnoresBareDeclaration(t *testing.T) {
	// skills[] is association metadata across this catalog (it drives `asi list` and the
	// generated fallback body). A declaration the body never mentions is not a defect.
	a := ut("demo", map[string]string{"tools": "Read, Bash"}, "Body that never names a skill.")
	a.Entry.Skills = []string{"security-review"}
	if got := CheckUnreachableSkill(a, &LintContext{}); len(got) != 0 {
		t.Errorf("a bare declaration must not be reported, got %+v", got)
	}
}

func TestUnreachableSkillSilentWhenSkillToolGranted(t *testing.T) {
	a := ut("demo", map[string]string{"tools": "Read, Skill"},
		"Apply the security-review skill before reporting.")
	a.Entry.Skills = []string{"security-review"}
	if got := CheckUnreachableSkill(a, &LintContext{}); len(got) != 0 {
		t.Errorf("a granted Skill tool makes the reference reachable, got %+v", got)
	}
}

// ── prose extraction and file assembly ───────────────────────────────────

// TestProseKeepsFirstLine guards the bug that made sync-frontmatter delete every agent's
// opening role sentence: the extractor must return the prose whole, starting at the first
// line after the closing delimiter.
func TestProseKeepsFirstLine(t *testing.T) {
	body := "---\nname: demo\ntools: Read\n---\n\nYou are the **demo**: one sentence.\n\n## Rules\n\n1. Do the thing.\n"
	got := proseAfterFrontmatter(body)
	if !strings.HasPrefix(got, "You are the **demo**: one sentence.") {
		t.Fatalf("first prose line was dropped; got %q", got)
	}
	if !strings.Contains(got, "1. Do the thing.") {
		t.Errorf("tail of the body was lost; got %q", got)
	}
}

func TestProseWithoutFrontmatterIsWholeBody(t *testing.T) {
	body := "You are the **demo**.\n\n## Rules\n"
	if got := proseAfterFrontmatter(body); !strings.HasPrefix(got, "You are the **demo**.") {
		t.Errorf("a body with no frontmatter must come back whole; got %q", got)
	}
}

// TestRenderBodyFileRoundTrips is the content-loss guard on the write path: rebuilding a
// file and re-extracting its prose must return exactly what went in.
func TestRenderBodyFileRoundTrips(t *testing.T) {
	prose := "You are the **demo**: one sentence.\n\n## Rules\n\n1. Do the thing.\n2. Then stop."
	fields := map[string]string{
		"name": "demo", "description": `A demo: it says "hi".`, "tools": "Read, Bash",
	}
	rebuilt := renderBodyFile(fields, prose)
	if got := proseAfterFrontmatter(rebuilt); got != strings.TrimSpace(prose) {
		t.Errorf("prose did not round-trip.\n want: %q\n got:  %q", strings.TrimSpace(prose), got)
	}
	fm := parsedFM(t, rebuilt)
	if fm["description"] != `A demo: it says "hi".` {
		t.Errorf("description did not round-trip through quoting, got %q", fm["description"])
	}
	if fm["name"] != "demo" || fm["tools"] != "Read, Bash" {
		t.Errorf("plain scalars did not round-trip: %+v", fm)
	}
}

func TestQuoteYAMLScalar(t *testing.T) {
	cases := map[string]string{
		"plain value":             "plain value",
		"has: a colon":            `"has: a colon"`,
		`has "quotes"`:            `"has \"quotes\""`,
		`back\slash`:              `"back\\slash"`,
		"":                        `""`,
		"#leading hash":           `"#leading hash"`,
		"- leading dash":          `"- leading dash"`,
		"Read, Bash, SendMessage": "Read, Bash, SendMessage",
	}
	for in, want := range cases {
		if got := quoteYAMLScalar(in); got != want {
			t.Errorf("quoteYAMLScalar(%q) = %q, want %q", in, got, want)
		}
	}
}

// parsedFM reads back a rendered body's frontmatter through the same normalization the
// drift check uses, so the assertion tests the values rather than their YAML spelling.
func parsedFM(t *testing.T, body string) map[string]string {
	t.Helper()
	out := map[string]string{}
	lines := strings.Split(body, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		t.Fatalf("rebuilt body has no opening delimiter: %q", body)
	}
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = normalizeFMValue(v)
	}
	return out
}

// ── shared helpers ───────────────────────────────────────────────────────

func TestLookupModelContextMatchesBackendPrefix(t *testing.T) {
	index := map[string]int{"desktop-lm-meta/muse-glimmer": 99072, "modelstudio-qwen3.8-max[1m]": 1000000}
	if n, ok := LookupModelContext(index, "lm-meta/muse-glimmer"); !ok || n != 99072 {
		t.Errorf("backend-prefixed id should match: got %d, %v", n, ok)
	}
	if n, ok := LookupModelContext(index, "modelstudio-qwen3.8-max"); !ok || n != 1000000 {
		t.Errorf("context-suffixed id should match: got %d, %v", n, ok)
	}
	if _, ok := LookupModelContext(index, "nonexistent-model"); ok {
		t.Error("an absent pin must not resolve")
	}
}

func TestSyncArgsDefaultsToDryRun(t *testing.T) {
	a, err := ParseSyncArgs([]string{"--catalog-root", "."})
	if err == nil && a.Apply {
		t.Error("sync-frontmatter must not default to writing")
	}
}
