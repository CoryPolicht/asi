package giteaprreview

import (
	"fmt"
	"strings"
)

// reviewBundle is the fully-fetched input to renderReviewBundle.
type reviewBundle struct {
	pr            map[string]interface{}
	diff          string
	commits       []map[string]interface{}
	reviews       []map[string]interface{}
	comments      []map[string]interface{}
	files         []map[string]interface{}
	citedOrder    []string
	citedResolved map[string]string
	citedContents map[string]string
	changedOrder  []string
	changedState  map[string]string
	maxFileLines  int
}

// renderReviewBundle renders the full PR review markdown bundle. Mirrors review_pr.py:render.
func renderReviewBundle(b reviewBundle) string {
	var sb strings.Builder
	w := func(s string) { sb.WriteString(s); sb.WriteByte('\n') }
	pr := b.pr

	// Section 1: metadata.
	w(fmt.Sprintf("# Gitea PR Review Bundle <-- PR #%s", numberField(pr)))
	w("")
	w(fmt.Sprintf("**URL**: %s", strField(pr, "html_url")))
	w(fmt.Sprintf("**Title**: %s", strField(pr, "title")))
	w(fmt.Sprintf("**Author**: %s", loginOf(pr, "user")))
	w(fmt.Sprintf("**State**: %s", strFieldOr(pr, "state", "?")))
	if boolField(pr, "draft") {
		w("  <-- **Draft**: True")
	}
	if v, ok := pr["mergeable"]; ok {
		w(fmt.Sprintf("  <-- **Mergeable**: %v", v))
	}
	if v, ok := pr["merged"]; ok {
		w(fmt.Sprintf("  <-- **Merged**: %v", v))
	}
	w(fmt.Sprintf("**Base**: `%s` (%s)", nestedOr(pr, "base", "ref", "?"), short7(nestedString(pr, "base", "sha"))))
	w(fmt.Sprintf("**Head**: `%s` (%s)", nestedOr(pr, "head", "ref", "?"), short7(nestedString(pr, "head", "sha"))))
	w("")
	w(fmt.Sprintf("**Stats**: +%s / -%s / %s comments", numOr(pr, "additions"), numOr(pr, "deletions"), numOr(pr, "comments")))
	w("")

	// Section 2: description.
	body := strings.TrimSpace(strField(pr, "body"))
	w("## PR Description")
	w("")
	if body != "" {
		w(body)
	} else {
		w("(no body)")
	}
	w("")

	// Section 3: commits.
	w("## Commits")
	w("")
	if len(b.commits) > 0 {
		for _, c := range b.commits {
			sha := short7(strField(c, "sha"))
			commit, _ := c["commit"].(map[string]interface{})
			msg := firstLine(strField(commit, "message"))
			author := "?"
			if a, ok := commit["author"].(map[string]interface{}); ok {
				if n, ok := a["name"].(string); ok && n != "" {
					author = n
				}
			}
			w(fmt.Sprintf("- `%s` %s (%s)", sha, msg, author))
		}
	} else {
		w("(no commits)")
	}
	w("")

	// Section 4: changed files.
	w("## Changed Files")
	w("")
	if len(b.files) > 0 {
		w("| Status | File | +/- |")
		w("|--------|------|-----|")
		for _, f := range b.files {
			w(fmt.Sprintf("| %s | `%s` | +%s / -%s |",
				strFieldOr(f, "status", "?"), strFieldOr(f, "filename", "?"), numOr(f, "additions"), numOr(f, "deletions")))
		}
	} else {
		w("(no changed files)")
	}
	w("")

	// Section 5: existing reviews.
	w("## Existing Reviews")
	w("")
	if len(b.reviews) > 0 {
		for i, r := range b.reviews {
			w(fmt.Sprintf("### Review #%d by %s (%s)", i+1, loginOf(r, "user"), strFieldOr(r, "state", "?")))
			w("")
			rbody := strings.TrimSpace(strField(r, "body"))
			w(orDefault(rbody, "(no body)"))
			w("")
		}
	} else {
		w("(no reviews)")
		w("")
	}

	// Section 6: issue comments.
	w("## Issue Comments")
	w("")
	if len(b.comments) > 0 {
		for i, c := range b.comments {
			w(fmt.Sprintf("### Comment #%d by %s", i+1, loginOf(c, "user")))
			w("")
			cbody := strings.TrimSpace(strField(c, "body"))
			w(orDefault(cbody, "(no body)"))
			w("")
		}
	} else {
		w("(no comments)")
		w("")
	}

	// Section 7: full diff.
	w("## Full Diff")
	w("")
	w("```diff")
	w(b.diff)
	w("```")
	w("")

	// Section 8: cited files.
	w("## Cited Files")
	w("")
	var unresolved []string
	for _, p := range b.citedOrder {
		resolved := b.citedResolved[p]
		if resolved == "" {
			unresolved = append(unresolved, p)
			w(fmt.Sprintf("- ~~`%s`~~ **(unresolved)**", p))
			continue
		}
		content := b.citedContents[p]
		if content != "" {
			trunc, _ := truncateLines(content, b.maxFileLines)
			w(fmt.Sprintf("- `%s` --> `%s`", p, resolved))
			w("")
			w("```" + fenceLangFor(resolved))
			w(trunc)
			w("```")
			w("")
		} else {
			w(fmt.Sprintf("- `%s` --> `%s` **(empty)**", p, resolved))
		}
	}
	if len(unresolved) > 0 {
		w("")
		w(fmt.Sprintf("**Unresolved citations**: %s", strings.Join(unresolved, ", ")))
	}
	w("")

	// Section 9: current state of changed files.
	if len(b.changedOrder) > 0 {
		w("## Current State of Changed Files")
		w("")
		for _, p := range b.changedOrder {
			trunc, _ := truncateLines(b.changedState[p], b.maxFileLines)
			w(fmt.Sprintf("### `%s`", p))
			w("")
			w("```" + fenceLangFor(p))
			w(trunc)
			w("```")
			w("")
		}
	}

	return strings.TrimRight(sb.String(), "\n")
}

// ── field accessors (tolerant of Gitea's JSON shape) ───────────────────────

func strField(m map[string]interface{}, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return s
}

func strFieldOr(m map[string]interface{}, k, def string) string {
	if s := strField(m, k); s != "" {
		return s
	}
	return def
}

func boolField(m map[string]interface{}, k string) bool {
	b, _ := m[k].(bool)
	return b
}

func loginOf(m map[string]interface{}, k string) string {
	if u, ok := m[k].(map[string]interface{}); ok {
		if l, ok := u["login"].(string); ok && l != "" {
			return l
		}
	}
	return "?"
}

// numberField renders pr["number"] (a JSON number decodes as float64) without a trailing ".0".
func numberField(m map[string]interface{}) string {
	switch v := m["number"].(type) {
	case float64:
		return strconvI(int64(v))
	case int:
		return strconvI(int64(v))
	default:
		return "?"
	}
}

// numOr renders a numeric field, or "?" when absent.
func numOr(m map[string]interface{}, k string) string {
	switch v := m[k].(type) {
	case float64:
		return strconvI(int64(v))
	case int:
		return strconvI(int64(v))
	default:
		return "?"
	}
}

func nestedOr(m map[string]interface{}, k1, k2, def string) string {
	if inner, ok := m[k1].(map[string]interface{}); ok {
		if s, ok := inner[k2].(string); ok && s != "" {
			return s
		}
	}
	return def
}

func short7(sha string) string {
	if len(sha) >= 7 {
		return sha[:7]
	}
	if sha == "" {
		return "?"
	}
	return sha
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func strconvI(n int64) string {
	return fmt.Sprintf("%d", n)
}
