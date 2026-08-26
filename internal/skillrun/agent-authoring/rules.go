package agentauthoring

import (
	"fmt"
	"sort"
	"strings"
)

// Rubric checks that compare an agent's authored body against its catalog entry.
//
// Every check in this file is mechanical: it reports what is verifiably inconsistent and
// never judges whether the prose is any good. Judgment stays with the agent running the
// agent-authoring skill.

// normalizeFMValue makes two frontmatter values comparable. A body may YAML-quote a value
// (`description: "…"`) where renderFrontmatter emits it bare, and that difference is not
// drift. render.CatalogModel strips quotes the same way for the same reason.
//
// A double-quoted YAML scalar also escapes any inner quote, so the escapes are undone too
// — otherwise a description containing a quoted phrase reports as drift forever.
func normalizeFMValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) {
		inner := v[1 : len(v)-1]
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		return strings.ReplaceAll(inner, `\\`, `\`)
	}
	return strings.Trim(v, `"'`)
}

// grantsTool reports whether a comma-separated tools allowlist contains an exact entry.
func grantsTool(tools, name string) bool {
	for _, part := range strings.Split(tools, ",") {
		if strings.TrimSpace(part) == name {
			return true
		}
	}
	return false
}

// bodyNames reports whether text refers to id as a whole token, so that "explore" inside
// "local-explore" is not a hit.
func bodyNames(text, id string) bool {
	return wholeTokenRe(id).MatchString(text)
}

// truncateRunes shortens s to at most n runes, appending an ellipsis when it cuts.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// CheckFrontmatterDrift reports where the master body's inert `---` block disagrees with
// the frontmatter that actually renders.
//
// Why it matters: render.normalizeMarkdownBody strips the body's block and rebuilds
// frontmatter from agents.json plus catalog/overrides/{target}/agents/. A body block is
// therefore documentation, not configuration — and documentation that silently disagrees
// with the installed agent is worse than none.
//
// Reports one MED finding per differing key among name, description, model, tools; a body
// with no block at all yields a single MED finding naming every key it should mirror.
func CheckFrontmatterDrift(ut *AgentUnderTest, _ *LintContext) []Finding {
	if ut == nil {
		return nil
	}
	const fix = "run `asi run agent-authoring:sync-frontmatter --apply`"

	if !ut.HasBodyFM {
		present := make([]string, 0, len(mirroredKeys))
		for _, k := range mirroredKeys {
			if strings.TrimSpace(ut.Rendered[k]) != "" {
				present = append(present, k)
			}
		}
		sort.Strings(present)
		return []Finding{{
			Severity: SeverityMed,
			Message: fmt.Sprintf(
				"master body carries no frontmatter block; it should mirror the rendered keys: %s",
				strings.Join(present, ", ")),
			Fix: fix,
		}}
	}

	var findings []Finding
	for _, key := range mirroredKeys {
		bRaw, okB := ut.BodyFM[key]
		rRaw, okR := ut.Rendered[key]
		b, r := normalizeFMValue(bRaw), normalizeFMValue(rRaw)
		evidence := fmt.Sprintf("body=%q rendered=%q", b, r)

		switch {
		case okB && okR && b != r:
			findings = append(findings, Finding{
				Severity: SeverityMed, Field: key,
				Message:  fmt.Sprintf("body frontmatter `%s` disagrees with what renders", key),
				Evidence: evidence, Fix: fix,
			})
		case okR && !okB:
			findings = append(findings, Finding{
				Severity: SeverityMed, Field: key,
				Message:  fmt.Sprintf("body frontmatter is missing `%s`, which renders", key),
				Evidence: evidence, Fix: fix,
			})
		case okB && !okR:
			findings = append(findings, Finding{
				Severity: SeverityMed, Field: key,
				Message: fmt.Sprintf(
					"body frontmatter declares `%s`, which does not render (the agent inherits the session value)", key),
				Evidence: evidence, Fix: fix,
			})
		}
	}
	return findings
}

// restrictionClaims are the phrases a body uses to assert it cannot mutate anything.
var restrictionClaims = []string{
	"read-only", "read only", "report-only", "report only",
	"never edit", "never edits", "never write", "no write", "you have no write",
}

// mutatingTools are the grants that make a restriction claim unenforceable.
var mutatingTools = []string{"Write", "Edit", "Bash"}

// CheckGrantVsProse reports a body that claims a restriction its tool grant does not
// enforce.
//
// Why it matters: the tools allowlist is the only thing that actually stops an agent. A
// body asserting "read-only" while holding Bash is describing an intention, not a
// boundary — and the agent can satisfy the letter of the prose while writing through a
// shell redirection. The giveaway is a body that then has to forbid specific workarounds,
// a list that can never be complete.
func CheckGrantVsProse(ut *AgentUnderTest, _ *LintContext) []Finding {
	if ut == nil {
		return nil
	}
	var granted []string
	for _, m := range mutatingTools {
		if grantsTool(ut.Rendered["tools"], m) {
			granted = append(granted, m)
		}
	}
	if len(granted) == 0 {
		return nil
	}

	lines := strings.Split(ut.Prose, "\n")
	lower := strings.ToLower(ut.Prose)

	var findings []Finding
	seen := map[string]bool{}
	for _, claim := range restrictionClaims {
		if seen[claim] || !strings.Contains(lower, claim) {
			continue
		}
		seen[claim] = true

		evidence := ""
		for _, l := range lines {
			if strings.Contains(strings.ToLower(l), claim) {
				evidence = truncateRunes(strings.TrimSpace(l), 160)
				break
			}
		}
		findings = append(findings, Finding{
			Severity: SeverityMed,
			Message: fmt.Sprintf("body claims %q but the tool grant includes %s",
				claim, strings.Join(granted, ", ")),
			Evidence: evidence,
			Fix:      "drop the mutating tool from the grant, or restate the claim as an enforceable rule (name the exact commands the agent may run)",
		})
	}
	return findings
}

// CheckUnreachableSkill reports a declared skill the agent can never invoke.
//
// Why it matters: agents.json `skills[]` only reaches an agent through
// render.generatedAgentBody, the fallback used when no master body file exists. Every
// agent with an authored body therefore never sees its declared skills — and invoking one
// needs the Skill tool in the grant.
//
// A bare declaration is NOT reported. Across this catalog `skills[]` is association
// metadata — it drives `asi list` and the generated fallback body — and flagging all 114
// declarations would bury the finding that matters. The actionable defect is narrower: the
// body tells the agent to use a skill it has no way to invoke. So this reports MED only
// when the body names a declared skill and `Skill` is absent from the grant.
func CheckUnreachableSkill(ut *AgentUnderTest, _ *LintContext) []Finding {
	if ut == nil || len(ut.Entry.Skills) == 0 || grantsTool(ut.Rendered["tools"], "Skill") {
		return nil
	}
	skills := make([]string, len(ut.Entry.Skills))
	copy(skills, ut.Entry.Skills)
	sort.Strings(skills)

	var findings []Finding
	for _, skill := range skills {
		if !bodyNames(ut.Prose, skill) {
			continue // an undocumented declaration is metadata, not a broken instruction
		}
		findings = append(findings, Finding{
			Severity: SeverityMed,
			Field:    skill,
			Message: fmt.Sprintf(
				"the body directs the agent to skill %q, but `Skill` is not in its tool grant and `skills[]` never reaches a body-backed agent (it only feeds the generated fallback body)", skill),
			Fix: "grant `Skill`, or inline the guidance the body relies on",
		})
	}
	return findings
}
