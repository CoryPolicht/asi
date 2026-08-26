// Package giteaclient is a minimal, dependency-free Gitea REST wrapper. It was extracted from
// internal/prmon so both prmon and the native skill actions under internal/skillrun can share one
// client without an import cycle. It deliberately imports nothing from internal/prmon: the methods
// here return generic decoded JSON (maps/slices/primitives); the prmon-typed adapters
// (ListPRReviews, ListBranchCommitStatuses) that map into prmon's Review/CommitStatusInfo domain
// types stay in internal/prmon, layered on top of this client.
package giteaclient

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a minimal Gitea REST wrapper. Mirrors gitea_client.py:GiteaClient.
type Client struct {
	BaseURL           string
	User              string
	Token             string
	HTTPClient        *http.Client
	MaxAttempts       int
	RetryDelaySeconds float64
}

// New creates a Client with the given parameters.
func New(baseURL, user, token string, maxAttempts int, retryDelaySeconds float64) *Client {
	base := strings.TrimRight(baseURL, "/")
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	if !strings.HasSuffix(base, "/api/v1") {
		base = base + "/api/v1"
	}
	// Guard: MaxAttempts < 1 would skip the loop entirely, leaving lastErr nil
	// and producing a malformed terminal error.
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	return &Client{
		BaseURL:           base,
		User:              user,
		Token:             token,
		HTTPClient:        &http.Client{Timeout: 30 * time.Second},
		MaxAttempts:       maxAttempts,
		RetryDelaySeconds: retryDelaySeconds,
	}
}

// doRequest performs a Gitea API request with retry/backoff for transient errors and returns the
// raw response bytes plus status code. It is the shared core of giteaRequest (JSON) and
// giteaRequestText (text/plain). A caller-supplied Accept header selects the representation.
func (c *Client) doRequest(method, path, accept string, expected404 bool, body interface{}) ([]byte, int, error) {
	url := c.BaseURL + path

	// Marshal body once; rebuild reader per attempt so retries send the body.
	var rawBody []byte
	if body != nil {
		var err error
		rawBody, err = json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("gitea marshal body: %w", err)
		}
	}

	var lastErr error
	for attempt := 1; attempt <= c.MaxAttempts; attempt++ {
		var reqBody io.Reader
		if len(rawBody) > 0 {
			reqBody = strings.NewReader(string(rawBody))
		}
		req, err := http.NewRequest(method, url, reqBody)
		if err != nil {
			lastErr = fmt.Errorf("gitea request build: %w", err)
			if attempt < c.MaxAttempts {
				time.Sleep(time.Duration(c.RetryDelaySeconds*1000) * time.Millisecond)
			}
			continue
		}

		// HTTP Basic auth: admin:$GITEA_TOKEN (mirrors Python HTTPBasicAuth).
		req.SetBasicAuth(c.User, c.Token)
		req.Header.Set("Content-Type", "application/json")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("gitea network error: %w", err)
			if attempt < c.MaxAttempts {
				time.Sleep(time.Duration(c.RetryDelaySeconds*1000) * time.Millisecond)
			}
			continue
		}

		respBody, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("gitea read body: %w", err)
			if attempt < c.MaxAttempts {
				time.Sleep(time.Duration(c.RetryDelaySeconds*1000) * time.Millisecond)
			}
			continue
		}

		// Retry on transient errors (429, 5xx).
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("gitea HTTP %d", resp.StatusCode)
			if attempt < c.MaxAttempts {
				time.Sleep(time.Duration(c.RetryDelaySeconds*1000) * time.Millisecond)
			}
			continue
		}

		// 4xx → error (expected404 only suppresses ERROR log level, not the error).
		if resp.StatusCode >= 400 {
			if expected404 && resp.StatusCode == 404 {
				return nil, resp.StatusCode, nil
			}
			return nil, resp.StatusCode, fmt.Errorf("gitea HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}

		return respBody, resp.StatusCode, nil
	}

	return nil, 0, fmt.Errorf("gitea request failed after %d attempt(s): %s", c.MaxAttempts, lastErr)
}

// giteaRequest performs a Gitea API request and decodes the JSON response.
// Mirrors gitea_client.py:_req().
func (c *Client) giteaRequest(method, path string, expected404 bool, body interface{}) (interface{}, error) {
	respBody, status, err := c.doRequest(method, path, "application/json", expected404, body)
	if err != nil {
		return nil, err
	}
	// 204 No Content, an expected 404, or an empty body → nil.
	if status == 204 || status == 404 || len(respBody) == 0 {
		return nil, nil
	}
	var result interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("gitea unmarshal: %w", err)
	}
	return result, nil
}

// giteaRequestText performs a Gitea API request and returns the raw body as text (e.g. a `.diff`
// or a raw file). An expected 404 returns ("", nil). Added for the skill-action port (PR diffs,
// raw file content) which need the unparsed representation.
func (c *Client) giteaRequestText(method, path string, expected404 bool) (string, error) {
	respBody, status, err := c.doRequest(method, path, "text/plain", expected404, nil)
	if err != nil {
		return "", err
	}
	if status == 404 {
		return "", nil
	}
	return string(respBody), nil
}

// ListOpenPRs fetches open PRs with pagination. Mirrors gitea_client.py:list_open_prs().
func (c *Client) ListOpenPRs(owner, repo string, maxCount int) ([]map[string]interface{}, error) {
	var allPRs []map[string]interface{}
	page := 1
	for {
		path := fmt.Sprintf("/repos/%s/%s/pulls?state=open&page=%d&limit=50", owner, repo, page)
		result, err := c.giteaRequest("GET", path, false, nil)
		if err != nil {
			return allPRs, err
		}
		if result == nil {
			break
		}
		batch, ok := result.([]interface{})
		if !ok {
			break
		}
		for _, item := range batch {
			m, ok := item.(map[string]interface{})
			if ok {
				allPRs = append(allPRs, m)
			}
		}
		if len(batch) < 50 || len(allPRs) >= maxCount {
			break
		}
		page++
	}
	if len(allPRs) > maxCount {
		allPRs = allPRs[:maxCount]
	}
	return allPRs, nil
}

// GetPR fetches a single PR. Mirrors gitea_client.py:get_pr().
func (c *Client) GetPR(owner, repo string, number int) (map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d", owner, repo, number)
	result, err := c.giteaRequest("GET", path, false, nil)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	m, ok := result.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("gitea GetPR: unexpected type %T", result)
	}
	return m, nil
}

// GetReviews fetches PR reviews. Mirrors gitea_client.py:list_pr_reviews().
func (c *Client) GetReviews(owner, repo string, number int) ([]map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/reviews", owner, repo, number)
	return c.getList(path)
}

// GetComments fetches PR issue comments. Mirrors gitea_client.py:list_pr_comments().
func (c *Client) GetComments(owner, repo string, number int) ([]map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/comments", owner, repo, number)
	return c.getList(path)
}

// GetBranchCommitStatuses fetches CI status for a commit. Mirrors gitea_client.py:list_pr_commit_statuses().
func (c *Client) GetBranchCommitStatuses(owner, repo, sha string) (map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/commits/%s/status", owner, repo, sha)
	result, err := c.giteaRequest("GET", path, false, nil)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return map[string]interface{}{}, nil
	}
	m, ok := result.(map[string]interface{})
	if !ok {
		return map[string]interface{}{}, nil
	}
	return m, nil
}

// MergePR merges a PR. Mirrors gitea_client.py:merge_pr().
func (c *Client) MergePR(owner, repo string, number int, strategy string) (interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", owner, repo, number)
	return c.giteaRequest("POST", path, false, map[string]string{"Do": strategy})
}

// PostIssueComment posts a comment to a PR. Mirrors gitea_client.py:post_issue_comment().
func (c *Client) PostIssueComment(owner, repo string, number int, body string) (map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/comments", owner, repo, number)
	result, err := c.giteaRequest("POST", path, false, map[string]string{"body": body})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	m, ok := result.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("gitea PostIssueComment: unexpected type %T", result)
	}
	return m, nil
}

// ListBranches fetches all branches with pagination. Mirrors gitea_client.py:list_branches().
func (c *Client) ListBranches(owner, repo string) ([]map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/branches", owner, repo)
	return c.getPaginated(path, 0)
}

// Compare fetches the diff between two refs. Mirrors gitea_client.py:compare().
// A 404 is returned as an empty map (per Python: `_req(...) or {}`).
func (c *Client) Compare(owner, repo, base, head string) (map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/compare/%s...%s", owner, repo, base, head)
	result, err := c.giteaRequest("GET", path, true, nil)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return map[string]interface{}{}, nil
	}
	m, ok := result.(map[string]interface{})
	if !ok {
		return map[string]interface{}{}, nil
	}
	return m, nil
}

// GetBranch fetches a single branch. Mirrors gitea_client.py:get_branch().
func (c *Client) GetBranch(owner, repo, branch string) (map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/branches/%s", owner, repo, branch)
	result, err := c.giteaRequest("GET", path, false, nil)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	m, ok := result.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("gitea GetBranch: unexpected type %T", result)
	}
	return m, nil
}

// GetPRDiff returns the unified diff for a PR (the `.diff` representation). 404 → ("", nil).
func (c *Client) GetPRDiff(owner, repo string, number int) (string, error) {
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d.diff", owner, repo, number)
	return c.giteaRequestText("GET", path, true)
}

// GetPRFiles returns the changed-file entries for a PR, paginated.
func (c *Client) GetPRFiles(owner, repo string, number int) ([]map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/files", owner, repo, number)
	return c.getPaginated(path, 0)
}

// GetPRCommits returns the commits on a PR, paginated.
func (c *Client) GetPRCommits(owner, repo string, number int) ([]map[string]interface{}, error) {
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/commits", owner, repo, number)
	return c.getPaginated(path, 0)
}

// GetTree returns the recursive git tree at sha (blob/tree entries), paginated. Capped at 20 pages
// to bound the request on very large repos, matching the Python port's guard.
func (c *Client) GetTree(owner, repo, sha string) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	page := 1
	const maxPages = 20
	for page <= maxPages {
		path := fmt.Sprintf("/repos/%s/%s/git/trees/%s?recursive=true&page=%d&per_page=1000", owner, repo, sha, page)
		result, err := c.giteaRequest("GET", path, true, nil)
		if err != nil {
			return all, err
		}
		if result == nil {
			break
		}
		obj, ok := result.(map[string]interface{})
		if !ok {
			break
		}
		treeVal, ok := obj["tree"].([]interface{})
		if !ok {
			break
		}
		for _, item := range treeVal {
			if m, ok := item.(map[string]interface{}); ok {
				all = append(all, m)
			}
		}
		// Gitea reports truncation via a boolean; stop when not truncated or the page was short.
		truncated, _ := obj["truncated"].(bool)
		if !truncated || len(treeVal) == 0 {
			break
		}
		page++
	}
	return all, nil
}

// GetRawFile returns the raw text content of a file at ref. 404 → ("", nil).
func (c *Client) GetRawFile(owner, repo, ref, path string) (string, error) {
	apiPath := fmt.Sprintf("/repos/%s/%s/raw/%s?ref=%s", owner, repo, strings.TrimLeft(path, "/"), ref)
	return c.giteaRequestText("GET", apiPath, true)
}

// getList fetches a single (non-paginated) list endpoint, returning an empty slice on nil/mismatch.
func (c *Client) getList(path string) ([]map[string]interface{}, error) {
	result, err := c.giteaRequest("GET", path, false, nil)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return []map[string]interface{}{}, nil
	}
	batch, ok := result.([]interface{})
	if !ok {
		return []map[string]interface{}{}, nil
	}
	out := make([]map[string]interface{}, 0, len(batch))
	for _, item := range batch {
		if m, ok := item.(map[string]interface{}); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// getPaginated walks a list endpoint page by page (limit 50). maxCount 0 means unbounded.
func (c *Client) getPaginated(path string, maxCount int) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	page := 1
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for {
		p := fmt.Sprintf("%s%spage=%d&limit=50", path, sep, page)
		result, err := c.giteaRequest("GET", p, false, nil)
		if err != nil {
			return all, err
		}
		if result == nil {
			break
		}
		batch, ok := result.([]interface{})
		if !ok {
			break
		}
		for _, item := range batch {
			if m, ok := item.(map[string]interface{}); ok {
				all = append(all, m)
			}
		}
		if len(batch) < 50 || (maxCount > 0 && len(all) >= maxCount) {
			break
		}
		page++
	}
	return all, nil
}
