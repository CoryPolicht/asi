package prmon

import (
	"github.com/corypolicht/asi/internal/giteaclient"
)

// GiteaReviewer adapts a *giteaclient.Client to prmon's ReviewerClient, mapping raw Gitea JSON into
// prmon domain types (Review, CommitStatusInfo). It embeds the client so every raw REST method
// (GetPR, ListOpenPRs, Compare, PostIssueComment, …) remains available directly on a *GiteaReviewer.
//
// These two adapters live here — not in internal/giteaclient — precisely so that giteaclient never
// imports internal/prmon: the client returns generic decoded JSON, and this prmon-side wrapper is
// the only thing that knows about prmon's Review / CommitStatusInfo domain types.
type GiteaReviewer struct {
	*giteaclient.Client
}

// NewGiteaReviewer builds a reviewer-aware Gitea client. The signature is preserved from the former
// NewGiteaClient so existing call sites need only a rename.
func NewGiteaReviewer(baseURL, user, token string, maxAttempts int, retryDelaySeconds float64) *GiteaReviewer {
	return &GiteaReviewer{Client: giteaclient.New(baseURL, user, token, maxAttempts, retryDelaySeconds)}
}

// ListPRReviews implements ReviewerClient.
func (c *GiteaReviewer) ListPRReviews(owner, repo string, number int) ([]Review, error) {
	raw, err := c.GetReviews(owner, repo, number)
	if err != nil {
		return nil, err
	}
	var reviews []Review
	for _, r := range raw {
		review := Review{}
		if state, ok := r["state"].(string); ok {
			review.State = state
		}
		if user, ok := r["user"].(map[string]interface{}); ok {
			if login, ok := user["login"].(string); ok {
				review.Author = login
			}
		}
		if commitID, ok := r["commit_id"].(string); ok {
			review.CommitID = commitID
		}
		reviews = append(reviews, review)
	}
	return reviews, nil
}

// ListBranchCommitStatuses implements ReviewerClient.
func (c *GiteaReviewer) ListBranchCommitStatuses(owner, repo, sha string) (CommitStatusInfo, error) {
	raw, err := c.GetBranchCommitStatuses(owner, repo, sha)
	if err != nil {
		return CommitStatusInfo{}, err
	}
	info := CommitStatusInfo{}
	if state, ok := raw["state"].(string); ok {
		info.State = state
	}
	if statuses, ok := raw["statuses"].([]interface{}); ok {
		info.TotalCount = len(statuses)
	}
	return info, nil
}
