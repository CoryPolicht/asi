package agentauthoring

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Rubric checks about what an agent's body asserts: references it cannot resolve, and
// model facts it states from memory.

// definitionalMarkers are phrases that assert one agent's rules come from another. They
// are specific on purpose: bare " as ", "see " and "per " were tried and produced false
// HIGHs on ordinary prose ("the code as written", "capability per token").
var definitionalMarkers = []string{
	"applies to", "governs", "contract as", "scope band as",
	"as described in", "as defined in", "carried over from",
}

// benignMarkers mean the sentence hands work elsewhere (routing) or distinguishes this
// agent from another (contrast). Neither makes the agent's behavior depend on text it
// cannot read.
var benignMarkers = []string{
	"delegate to", "route to", "belongs on", "belong to", "belongs to",
	"instead", "hand off", "cheaper", "surface ", "use the", "that is", "edits",
	"is the right", "distinct from", "as opposed to", "not to be confused", "rather than",
}

// CheckDanglingAgentReference reports a body that names another agent.
//
// Why it matters: a subagent's context is its own system prompt plus the Agent tool's
// prompt — nothing else. It cannot read a sibling agent's body. So the two ways a body can
// name a peer are not equivalent:
//
//   - Routing reference (fine, INFO): the peer is a destination the *parent* acts on.
//     "Below 2 files, delegate to qwen-9b-fast." Nothing needs to be resolved for the
//     agent to follow its own instructions.
//   - Definitional reference (broken, HIGH): the body imports part of its own contract
//     from the peer. "Same bounded-dispatch contract as qwen-27b-heavy." At runtime this
//     resolves to nothing, and the agent operates without the contract it claims to have.
//
// Scans Prose and Rendered["description"] — the description is the parent's routing rule,
// and an unresolvable reference there fails for a different reader.
//
// Two filters keep precision usable on this catalog: the id must read as an identifier
// (backticked, or hyphenated) so ids that are also common words like "explore" do not match
// ordinary prose, and an id that names both an agent and a skill is skipped when the
// sentence says "skill", since skill content is loadable and pointing at it is legitimate.
func CheckDanglingAgentReference(ut *AgentUnderTest, ctx *LintContext) []Finding {
	if ut == nil || ctx == nil {
		return nil
	}
	corpus := []struct{ label, text string }{
		{"body", ut.Prose},
		{"description", ut.Rendered["description"]},
	}

	findings := []Finding{}
	for _, part := range corpus {
		if part.text == "" {
			continue
		}
		sentences := strings.FieldsFunc(part.text, func(r rune) bool {
			return r == '.' || r == '!' || r == '?' || r == '\n'
		})
		for _, frag := range sentences {
			sentence := strings.TrimSpace(frag)
			if sentence == "" {
				continue
			}
			lower := strings.ToLower(sentence)

			hasBenign := containsAny(lower, benignMarkers)
			hasDefinitional := containsAny(lower, definitionalMarkers)
			// "same … as" is the most common import phrasing ("the same contract as X",
			// "the same work as X"), but neither half is diagnostic alone.
			if strings.Contains(lower, "same") && strings.Contains(lower, " as ") {
				hasDefinitional = true
			}

			for id := range ctx.KnownAgents {
				if id == ut.ID || !wholeTokenRe(id).MatchString(sentence) {
					continue
				}
				// Require the id to read as an identifier, not as ordinary prose: either
				// code-formatted, or hyphenated. Without this, agent ids that are also
				// common words ("explore") match every sentence using the verb.
				if !strings.Contains(id, "-") && !strings.Contains(sentence, "`"+id+"`") {
					continue
				}
				// An id naming both an agent and a skill (`product-owner`) is not a
				// dangling reference when the sentence means the skill.
				if ctx.KnownSkills[id] && strings.Contains(lower, "skill") {
					continue
				}

				var severity Severity
				var message string
				switch {
				case hasBenign:
					severity = SeverityInfo
					message = fmt.Sprintf("routing or contrast reference to %q — the parent can act on this, no change needed", id)
				case hasDefinitional:
					severity = SeverityHigh
					message = fmt.Sprintf("body imports part of its own contract from %q, which it cannot read at runtime", id)
				default:
					severity = SeverityInfo
					message = fmt.Sprintf("unclassified reference to %q — confirm the agent can act on this without reading %s", id, id)
				}
				findings = append(findings, Finding{
					Severity: severity,
					Field:    part.label,
					Message:  message,
					Evidence: truncateRunes(sentence, 200),
					Fix:      "state the requirement inline, or keep the name only as a routing destination",
				})
			}
		}
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Field != findings[j].Field {
			return findings[i].Field < findings[j].Field
		}
		if findings[i].Evidence != findings[j].Evidence {
			return findings[i].Evidence < findings[j].Evidence
		}
		return findings[i].Message < findings[j].Message
	})
	return findings
}

// containsAny reports whether haystack contains any of the needles.
func containsAny(haystack string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

// contextClaimRe matches a stated context window: an optional tilde, a number with optional
// separators, an optional k/M magnitude, then a window noun.
var contextClaimRe = regexp.MustCompile(`(?i)(~?)([0-9][0-9,\.]*)\s*([kKmM])?\s*(?:tokens?|context|ctx|window)`)

// CheckModelFact reports a stated context window that the gateway contradicts.
//
// Why it matters: agent bodies assert model facts ("context window is ~131k tokens") that
// shape how the agent budgets its reads. Asserted from memory they go stale silently, and
// two agents pinned to the same model can end up contradicting each other.
//
// Skips entirely when the gateway cache is unreadable, and never fires on a pin the cache
// does not list — the cache is one machine's snapshot of what it serves right now, so it
// must not gate a catalog shared across machines and CI. That is the same reason
// `asi validate` only warns about unrecognized model ids.
func CheckModelFact(ut *AgentUnderTest, ctx *LintContext) []Finding {
	if ut == nil || ctx == nil || !ctx.GatewayAvailable {
		return nil
	}
	pin := ut.Rendered["model"]
	if pin == "" {
		return nil
	}
	actual, ok := LookupModelContext(ctx.ModelContext, pin)
	if !ok || actual <= 0 {
		return nil
	}

	seen := map[string]struct{}{}
	findings := []Finding{}
	for _, text := range []string{ut.Prose, ut.Rendered["description"]} {
		if text == "" {
			continue
		}
		for _, idx := range contextClaimRe.FindAllStringSubmatchIndex(text, -1) {
			if len(idx) < 8 {
				continue
			}
			start, end := idx[0], idx[1]
			matched := text[start:end]
			if _, dup := seen[matched]; dup {
				continue
			}
			seen[matched] = struct{}{}

			if idx[4] < 0 || idx[5] < 0 {
				continue
			}
			value, err := strconv.ParseFloat(strings.ReplaceAll(text[idx[4]:idx[5]], ",", ""), 64)
			if err != nil {
				continue
			}
			if idx[6] >= 0 && idx[7] >= 0 {
				switch strings.ToLower(text[idx[6]:idx[7]]) {
				case "k":
					value *= 1000
				case "m":
					value *= 1000000
				}
			}
			if value < 1000 {
				continue // not a window figure
			}
			if math.Abs(value-float64(actual))/float64(actual) <= 0.05 {
				continue
			}
			findings = append(findings, Finding{
				Severity: SeverityHigh,
				Message: fmt.Sprintf("body states a %s context window; the gateway reports %d for %q",
					matched, actual, pin),
				Evidence: evidenceAround(text, start, end, 80),
				Fix:      fmt.Sprintf("state %d tokens", actual),
			})
		}
	}
	return findings
}

// evidenceAround returns the match plus up to pad bytes on each side, expanded outward to
// rune boundaries so the quote never splits a multi-byte character.
func evidenceAround(text string, start, end, pad int) string {
	lo := start - pad
	if lo < 0 {
		lo = 0
	}
	for lo > 0 && !utf8RuneStart(text[lo]) {
		lo--
	}
	hi := end + pad
	if hi > len(text) {
		hi = len(text)
	}
	for hi < len(text) && !utf8RuneStart(text[hi]) {
		hi++
	}
	return strings.TrimSpace(text[lo:hi])
}

// utf8RuneStart reports whether b begins a UTF-8 rune (i.e. is not a continuation byte).
func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// wholeTokenRe returns a cached regexp matching id only as a whole token, so "explore"
// inside "local-explore" is not a hit.
func wholeTokenRe(id string) *regexp.Regexp {
	tokenReMu.Lock()
	defer tokenReMu.Unlock()
	if re, ok := tokenReCache[id]; ok {
		return re
	}
	re := regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(id) + `([^A-Za-z0-9_-]|$)`)
	tokenReCache[id] = re
	return re
}

var (
	tokenReMu    sync.Mutex
	tokenReCache = map[string]*regexp.Regexp{}
)
