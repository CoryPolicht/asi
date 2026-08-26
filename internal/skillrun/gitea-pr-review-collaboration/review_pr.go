// Package giteaprreview is the native Go port of the gitea-pr-review-collaboration skill's
// review_pr.py and post_comments.py scripts, dispatched via `asi run
// gitea-pr-review-collaboration:{review-pr,post-comments}`. It registers its actions with
// internal/skillrun on init and uses internal/giteaclient for all Gitea REST calls — no external
// Python interpreter, no subprocess.
package giteaprreview

import (
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/corypolicht/asi/internal/giteaclient"
	"github.com/corypolicht/asi/internal/skillrun"
)

const (
	skillID = "gitea-pr-review-collaboration"

	// Fixed defaults, matching review_pr.py's argparse defaults.
	defaultMaxFileLines    = 800
	defaultMaxChangedFiles = 15
)

func init() {
	skillrun.Register(skillID, "review-pr", runReviewPR)
	skillrun.Register(skillID, "post-comments", runPostComments)
}

// runReviewPR is the `review-pr` action handler: it resolves the PR from args, bundles its review
// context, and writes the markdown to stdout. Read-only.
func runReviewPR(args []string, _ io.Reader, stdout io.Writer) error {
	var prRef, repoFlag, hostFlag string
	positional := []string{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--repo":
			if i+1 < len(args) {
				repoFlag = args[i+1]
				i++
			}
		case "--host":
			if i+1 < len(args) {
				hostFlag = args[i+1]
				i++
			}
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) > 0 {
		prRef = positional[0]
	}
	if prRef == "" {
		return fmt.Errorf("review-pr: a PR reference is required (URL, owner/repo#N, or bare number)")
	}

	host, repoFull, number, err := resolvePR(prRef, hostFlag, repoFlag)
	if err != nil {
		return err
	}
	owner, repo, err := splitRepo(repoFull)
	if err != nil {
		return err
	}

	token := os.Getenv("GITEA_TOKEN")
	if token == "" {
		return fmt.Errorf("review-pr: GITEA_TOKEN environment variable is not set")
	}
	client := giteaclient.New(host, "admin", token, 3, 0.5)

	bundle, err := BundlePR(client, owner, repo, number)
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, bundle+"\n")
	return err
}

// BundlePR fetches a PR's metadata, diff, commits, reviews, comments, changed files, cited files,
// and current file state, and renders them into a single markdown review bundle. Read-only. Uses
// the review_pr.py fixed defaults (max-file-lines=800, max-changed-files=15).
func BundlePR(client *giteaclient.Client, owner, repo string, number int) (string, error) {
	pr, err := client.GetPR(owner, repo, number)
	if err != nil {
		return "", fmt.Errorf("fetch PR: %w", err)
	}
	if pr == nil {
		return "", fmt.Errorf("PR #%d not found in %s/%s", number, owner, repo)
	}

	diff, err := client.GetPRDiff(owner, repo, number)
	if err != nil {
		return "", fmt.Errorf("fetch diff: %w", err)
	}
	files, err := client.GetPRFiles(owner, repo, number)
	if err != nil {
		return "", fmt.Errorf("fetch files: %w", err)
	}
	reviews, err := client.GetReviews(owner, repo, number)
	if err != nil {
		return "", fmt.Errorf("fetch reviews: %w", err)
	}
	comments, err := client.GetComments(owner, repo, number)
	if err != nil {
		return "", fmt.Errorf("fetch comments: %w", err)
	}
	commits, err := client.GetPRCommits(owner, repo, number)
	if err != nil {
		return "", fmt.Errorf("fetch commits: %w", err)
	}

	// Cited files: extract candidates from the PR body, resolve against the base tree, fetch content.
	citedResolved := map[string]string{} // cited -> resolved path ("" = unresolved)
	citedContents := map[string]string{}
	var citedOrder []string
	body, _ := pr["body"].(string)
	baseSHA := nestedString(pr, "base", "sha")
	if cited := extractCitedPaths(body); len(cited) > 0 && baseSHA != "" {
		treeEntries, err := client.GetTree(owner, repo, baseSHA)
		if err != nil {
			return "", fmt.Errorf("fetch tree: %w", err)
		}
		tree := blobPaths(treeEntries)
		resolved := resolveCited(cited, tree)
		for _, c := range cited {
			citedOrder = append(citedOrder, c)
			r := resolved[c]
			citedResolved[c] = r
			if r != "" {
				content, ferr := client.GetRawFile(owner, repo, baseSHA, r)
				if ferr != nil {
					return "", fmt.Errorf("fetch cited file %q: %w", r, ferr)
				}
				citedContents[c] = content
			}
		}
	}

	// Current state of changed files (only when the change set is small enough).
	changedState := map[string]string{}
	var changedOrder []string
	if len(files) > 0 && len(files) <= defaultMaxChangedFiles {
		headSHA := nestedString(pr, "head", "sha")
		for _, f := range files {
			fname, _ := f["filename"].(string)
			if fname == "" || f["status"] == "removed" {
				continue
			}
			content, ferr := client.GetRawFile(owner, repo, headSHA, fname)
			if ferr != nil {
				return "", fmt.Errorf("fetch changed file %q: %w", fname, ferr)
			}
			if content != "" {
				changedState[fname] = content
				changedOrder = append(changedOrder, fname)
			}
		}
	}

	return renderReviewBundle(reviewBundle{
		pr:            pr,
		diff:          diff,
		commits:       commits,
		reviews:       reviews,
		comments:      comments,
		files:         files,
		citedOrder:    citedOrder,
		citedResolved: citedResolved,
		citedContents: citedContents,
		changedOrder:  changedOrder,
		changedState:  changedState,
		maxFileLines:  defaultMaxFileLines,
	}), nil
}

// ── Cited-path extraction ──────────────────────────────────────────────────

var (
	wikilinkRE = regexp.MustCompile(`\[\[([^\]]+)\]\]`)
	backtickRE = regexp.MustCompile("`([^`]+)`")
)

var docExtensions = map[string]bool{
	".md": true, ".txt": true, ".adoc": true, ".rst": true, ".org": true, ".wiki": true,
}

// extractCitedPaths returns ordered, de-duplicated candidate paths cited in a PR body: wikilink
// targets ([[path|display]] -> path) and backticked strings that look like paths (contain "/" or
// end in a doc extension). Mirrors review_pr.py:extract_cited_paths.
func extractCitedPaths(body string) []string {
	seen := map[string]bool{}
	var out []string

	for _, m := range wikilinkRE.FindAllStringSubmatch(body, -1) {
		target := strings.TrimSpace(strings.SplitN(m[1], "|", 2)[0])
		if target != "" && !seen[target] {
			seen[target] = true
			out = append(out, target)
		}
	}
	for _, m := range backtickRE.FindAllStringSubmatch(body, -1) {
		s := strings.TrimSpace(m[1])
		hasDocExt := false
		for ext := range docExtensions {
			if strings.HasSuffix(strings.ToLower(s), ext) {
				hasDocExt = true
				break
			}
		}
		if strings.Contains(s, "/") || hasDocExt {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// resolveCited maps each cited string to a tree path (or "" if unresolved), using review_pr.py's
// five-tier order: exact, exact+.md, basename, basename+.md, stem. Each tree path is used at most
// once. Deterministic given the same tree (first tree entry wins per key).
func resolveCited(cited, tree []string) map[string]string {
	byExact := map[string]string{}
	byBasename := map[string]string{}
	byBasenameMD := map[string]string{}
	byStem := map[string]string{}
	for _, p := range tree {
		base := path.Base(p)
		putIfAbsent(byExact, strings.ToLower(p), p)
		putIfAbsent(byBasename, strings.ToLower(base), p)
		putIfAbsent(byBasenameMD, strings.ToLower(base+".md"), p)
		putIfAbsent(byStem, strings.ToLower(stem(base)), p)
	}

	out := map[string]string{}
	used := map[string]bool{}
	for _, c := range cited {
		candidates := []string{
			byExact[strings.ToLower(c)],
			byExact[strings.ToLower(c+".md")],
			byBasename[strings.ToLower(path.Base(c))],
			byBasenameMD[strings.ToLower(path.Base(c)+".md")],
			byStem[strings.ToLower(stem(path.Base(c)))],
		}
		resolved := ""
		for _, cand := range candidates {
			if cand != "" && !used[cand] {
				resolved = cand
				break
			}
		}
		if resolved != "" {
			used[resolved] = true
		}
		out[c] = resolved
	}
	return out
}

// ── Formatting helpers ─────────────────────────────────────────────────────

// truncateLines truncates text to at most maxLines, appending a marker; returns (text, truncated).
func truncateLines(text string, maxLines int) (string, bool) {
	lines := strings.Split(text, "\n")
	if len(lines) <= maxLines {
		return text, false
	}
	head := lines[:maxLines]
	count := len(lines) - maxLines
	return strings.Join(head, "\n") + fmt.Sprintf("\n... [truncated, %d more lines]", count), true
}

var langMap = map[string]string{
	".md": "markdown", ".py": "python", ".ts": "typescript", ".tsx": "tsx", ".js": "javascript",
	".jsx": "jsx", ".go": "go", ".rs": "rust", ".java": "java", ".cs": "csharp", ".rb": "ruby",
	".sh": "bash", ".ps1": "powershell", ".yml": "yaml", ".yaml": "yaml", ".json": "json",
	".toml": "toml", ".html": "html", ".css": "css", ".sql": "sql",
}

// fenceLangFor returns a syntax-highlight language for a path's extension, or "" if unknown.
func fenceLangFor(p string) string {
	dot := strings.LastIndexByte(path.Base(p), '.')
	if dot < 0 {
		return ""
	}
	return langMap[strings.ToLower(path.Base(p)[dot:])]
}

// ── small utilities ────────────────────────────────────────────────────────

func putIfAbsent(m map[string]string, k, v string) {
	if _, ok := m[k]; !ok {
		m[k] = v
	}
}

func stem(base string) string {
	if dot := strings.LastIndexByte(base, '.'); dot > 0 {
		return base[:dot]
	}
	return base
}

// blobPaths extracts the "path" of every blob entry from a git-tree response.
func blobPaths(entries []map[string]interface{}) []string {
	var out []string
	for _, e := range entries {
		if e["type"] == "blob" {
			if p, ok := e["path"].(string); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

// nestedString safely reads pr[k1][k2] as a string.
func nestedString(m map[string]interface{}, k1, k2 string) string {
	if inner, ok := m[k1].(map[string]interface{}); ok {
		if s, ok := inner[k2].(string); ok {
			return s
		}
	}
	return ""
}

// splitRepo splits "owner/repo" into its two parts.
func splitRepo(full string) (owner, repo string, err error) {
	full = strings.Trim(full, "/")
	i := strings.IndexByte(full, '/')
	if i <= 0 || i == len(full)-1 {
		return "", "", fmt.Errorf("expected owner/repo, got %q", full)
	}
	return full[:i], full[i+1:], nil
}

// ── PR-ref resolution (ported from review_pr.py parse_pr_arg / parse_origin) ─

var (
	prURLRE   = regexp.MustCompile(`^https?://([^/]+)(/.+?)/pulls/(\d+)/?$`)
	ownerRepoNumRE = regexp.MustCompile(`^([^/]+/[^#!]+)[#!](\d+)$`)
	originHTTPRE   = regexp.MustCompile(`^https?://([^/]+)/(.+?)(?:\.git)?/?$`)
	originSSHRE    = regexp.MustCompile(`^git@([^:]+):(.+?)(?:\.git)?/?$`)
)

// resolvePR determines (host, owner/repo, number) from a PR reference plus optional host/repo
// overrides, falling back to the local git origin. The host is returned with an https scheme.
func resolvePR(prRef, hostFlag, repoFlag string) (host, repo string, number int, err error) {
	prRef = strings.TrimSpace(prRef)
	var numStr string
	if m := prURLRE.FindStringSubmatch(prRef); m != nil {
		host, repo, numStr = m[1], strings.TrimLeft(m[2], "/"), m[3]
	} else if m := ownerRepoNumRE.FindStringSubmatch(prRef); m != nil {
		repo, numStr = m[1], m[2]
	} else if isDigits(prRef) {
		numStr = prRef
	} else {
		return "", "", 0, fmt.Errorf("unrecognized PR reference %q (use a URL, owner/repo#N, or bare number)", prRef)
	}

	if hostFlag != "" {
		host = hostFlag
	}
	if repoFlag != "" {
		repo = repoFlag
	}
	if host == "" || repo == "" {
		if oHost, oRepo, ok := gitOrigin(); ok {
			if host == "" {
				host = oHost
			}
			if repo == "" {
				repo = oRepo
			}
		}
	}
	if host == "" || repo == "" {
		return "", "", 0, fmt.Errorf("cannot determine host/repo; pass --host and --repo, or run inside a git checkout")
	}
	if numStr == "" {
		return "", "", 0, fmt.Errorf("no PR number provided")
	}
	number, err = strconv.Atoi(numStr)
	if err != nil {
		return "", "", 0, fmt.Errorf("invalid PR number %q", numStr)
	}
	if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "https://" + host
	}
	return host, repo, number, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
