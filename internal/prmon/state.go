package prmon

// Action represents the classification outcome.
type Action string

const (
	ActionReview          Action = "review"
	ActionAddressFeedback Action = "address_feedback"
	ActionMerge           Action = "merge"
	ActionSkip            Action = "skip"
)

// PRInfo holds the fields from a Gitea PR object needed for classification.
type PRInfo struct {
	Number            int
	HeadSHA           string
	Author            string
	Draft             bool
	Mergeable         interface{} // nil, true, or false
	HasMergeConflicts bool
}

// Review represents a Gitea PR review.
type Review struct {
	State    string
	Author   string
	CommitID string
}

// CommitStatusInfo holds the CI status for a commit.
type CommitStatusInfo struct {
	State      string
	TotalCount int
}

// ReviewerClient provides the Gitea API methods needed for classification.
type ReviewerClient interface {
	ListPRReviews(owner, repo string, number int) ([]Review, error)
	ListBranchCommitStatuses(owner, repo, sha string) (CommitStatusInfo, error)
}

// Classification holds the result of classify.
type Classification struct {
	Action Action
	Reason string
	PR     PRInfo
	// LatestReview is the latest substantive review by the reviewer (may be nil).
	LatestReview *Review
}

// Classify returns the next action for the given PR.
// Mirrors state_machine.py:classify().
func Classify(
	client ReviewerClient,
	owner, repo string,
	pr PRInfo,
	reviewerUser string,
	autoMerge bool,
	autoAddressFeedback bool,
) Classification {
	// Draft check.
	if pr.Draft {
		return Classification{Action: ActionSkip, Reason: "draft", PR: pr}
	}

	// Mergeability check.
	if pr.Mergeable == false || pr.HasMergeConflicts {
		return Classification{Action: ActionSkip, Reason: "merge_conflict", PR: pr}
	}

	// Fetch reviews.
	reviews, err := client.ListPRReviews(owner, repo, pr.Number)
	if err != nil {
		// If we can't fetch reviews, skip (fail-safe).
		return Classification{Action: ActionSkip, Reason: "review_fetch_error", PR: pr}
	}

	// Filter to substantive reviews by the reviewer.
	var reviewerReviews []Review
	for _, r := range reviews {
		if r.Author == reviewerUser && (r.State == "APPROVED" || r.State == "REQUEST_CHANGES") {
			reviewerReviews = append(reviewerReviews, r)
		}
	}

	// Find the latest substantive review by the reviewer.
	var latest *Review
	if len(reviewerReviews) > 0 {
		latest = &reviewerReviews[len(reviewerReviews)-1]
	}

	// No prior review by us → review.
	if latest == nil {
		return Classification{Action: ActionReview, Reason: "no_prior_review", PR: pr}
	}

	// Latest review covers a stale commit → re-review.
	if latest.CommitID != "" && latest.CommitID != pr.HeadSHA {
		return Classification{
			Action:       ActionReview,
			Reason:       "head_advanced_since_review",
			PR:           pr,
			LatestReview: latest,
		}
	}

	state := latest.State
	if state == "REQUEST_CHANGES" {
		if !autoAddressFeedback {
			return Classification{
				Action:       ActionSkip,
				Reason:       "request_changes_but_auto_address_disabled",
				PR:           pr,
				LatestReview: latest,
			}
		}
		if pr.Author != reviewerUser {
			return Classification{
				Action:       ActionSkip,
				Reason:       "request_changes_on_other_author_pr",
				PR:           pr,
				LatestReview: latest,
			}
		}
		return Classification{
			Action:       ActionAddressFeedback,
			Reason:       "request_changes_unaddressed",
			PR:           pr,
			LatestReview: latest,
		}
	}

	if state == "APPROVED" {
		if !autoMerge {
			return Classification{
				Action:       ActionSkip,
				Reason:       "approved_but_auto_merge_disabled",
				PR:           pr,
				LatestReview: latest,
			}
		}
		return Classification{
			Action:       ActionMerge,
			Reason:       "approved_and_auto_merge_enabled",
			PR:           pr,
			LatestReview: latest,
		}
	}

	// Unhandled review state.
	return Classification{
		Action:       ActionSkip,
		Reason:       "unhandled_state:" + state,
		PR:           pr,
		LatestReview: latest,
	}
}
