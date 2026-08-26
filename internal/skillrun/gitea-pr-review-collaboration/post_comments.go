package giteaprreview

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/corypolicht/asi/internal/giteaclient"
)

// runPostComments is the `post-comments` action handler: it posts a single comment to a PR/issue.
// The body is read from --body-file (use "-" for stdin) or, if that flag is absent, from stdin.
// Mirrors post_comments.py's single-PR mode (bulk --from-json is out of scope for the pilot).
func runPostComments(args []string, stdin io.Reader, stdout io.Writer) error {
	var prRef, repoFlag, hostFlag, bodyFile string
	dryRun := false
	var positional []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--body-file":
			if i+1 < len(args) {
				bodyFile = args[i+1]
				i++
			}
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
		case "--dry-run":
			dryRun = true
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) > 0 {
		prRef = positional[0]
	}
	if prRef == "" {
		return fmt.Errorf("post-comments: a PR reference is required (URL, owner/repo#N, or bare number)")
	}

	host, repo, number, err := resolvePR(prRef, hostFlag, repoFlag)
	if err != nil {
		return err
	}
	owner, repoName, err := splitRepo(repo)
	if err != nil {
		return err
	}

	body, err := readBody(bodyFile, stdin)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("post-comments: body is empty (pass --body-file PATH or pipe a body on stdin)")
	}

	if dryRun {
		first := ""
		if lines := strings.SplitN(body, "\n", 2); len(lines) > 0 {
			first = lines[0]
		}
		_, err = fmt.Fprintf(stdout, "DRY-RUN POST %s/api/v1/repos/%s/issues/%d/comments  (%d chars; first line: %s)\n",
			host, repo, number, len(body), orDefault(first, "(empty)"))
		return err
	}

	token := os.Getenv("GITEA_TOKEN")
	if token == "" {
		return fmt.Errorf("post-comments: GITEA_TOKEN environment variable is not set")
	}
	client := giteaclient.New(host, "admin", token, 3, 0.5)

	result, err := client.PostIssueComment(owner, repoName, number, body)
	if err != nil {
		return fmt.Errorf("post comment to PR #%d on %s: %w", number, repo, err)
	}
	id := "?"
	htmlURL := ""
	if result != nil {
		if v, ok := result["id"].(float64); ok {
			id = strconvI(int64(v))
		}
		if u, ok := result["html_url"].(string); ok {
			htmlURL = u
		}
	}
	_, err = fmt.Fprintf(stdout, "PR #%d on %s: posted comment id %s  (%s)\n", number, repo, id, htmlURL)
	return err
}

// readBody reads a comment body from bodyFile ("-" or "" means stdin) or from stdin.
func readBody(bodyFile string, stdin io.Reader) (string, error) {
	if bodyFile != "" && bodyFile != "-" {
		data, err := os.ReadFile(bodyFile)
		if err != nil {
			return "", fmt.Errorf("read body file %q: %w", bodyFile, err)
		}
		return string(data), nil
	}
	data, err := io.ReadAll(stdin)
	if err != nil {
		return "", fmt.Errorf("read body from stdin: %w", err)
	}
	return string(data), nil
}

// gitOrigin returns (host, owner/repo) parsed from `git remote get-url origin`, or ok=false.
// Mirrors review_pr.py:parse_origin / post_comments.py:parse_origin.
func gitOrigin() (host, repo string, ok bool) {
	out, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", "", false
	}
	url := strings.TrimSpace(string(out))
	if m := originHTTPRE.FindStringSubmatch(url); m != nil {
		return m[1], m[2], true
	}
	if m := originSSHRE.FindStringSubmatch(url); m != nil {
		return m[1], m[2], true
	}
	return "", "", false
}
