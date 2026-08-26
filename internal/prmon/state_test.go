package prmon

import (
	"testing"
)

// mockClient implements ReviewerClient for testing.
type mockClient struct {
	reviews []Review
	status  CommitStatusInfo
}

func (m *mockClient) ListPRReviews(_ string, _ string, _ int) ([]Review, error) {
	return m.reviews, nil
}

func (m *mockClient) ListBranchCommitStatuses(_ string, _ string, _ string) (CommitStatusInfo, error) {
	return m.status, nil
}

func makePR(opts ...func(*PRInfo)) PRInfo {
	pr := PRInfo{
		Number:    1,
		HeadSHA:   "abc123",
		Author:    "alice",
		Draft:     false,
		Mergeable: true,
	}
	for _, o := range opts {
		o(&pr)
	}
	return pr
}

func withDraft() func(*PRInfo) {
	return func(p *PRInfo) { p.Draft = true }
}

func withMergeableFalse() func(*PRInfo) {
	return func(p *PRInfo) { p.Mergeable = false }
}

func withConflicts() func(*PRInfo) {
	return func(p *PRInfo) { p.HasMergeConflicts = true }
}

func withHeadSHA(sha string) func(*PRInfo) {
	return func(p *PRInfo) { p.HeadSHA = sha }
}

func withAuthor(a string) func(*PRInfo) {
	return func(p *PRInfo) { p.Author = a }
}

func makeReview(opts ...func(*Review)) Review {
	r := Review{
		State:    "APPROVED",
		Author:   "bob",
		CommitID: "abc123",
	}
	for _, o := range opts {
		o(&r)
	}
	return r
}

func withReviewState(s string) func(*Review) {
	return func(r *Review) { r.State = s }
}

func withReviewAuthor(a string) func(*Review) {
	return func(r *Review) { r.Author = a }
}

func withReviewCommitID(sha string) func(*Review) {
	return func(r *Review) { r.CommitID = sha }
}

func TestClassify(t *testing.T) {
	reviewer := "bob"
	tests := []struct {
		name       string
		pr         PRInfo
		reviews    []Review
		autoMerge  bool
		autoAddr   bool
		wantAction Action
		wantReason string
	}{
		{
			name:       "draft_pr_skipped",
			pr:         makePR(withDraft()),
			reviews:    nil,
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "skip",
			wantReason: "draft",
		},
		{
			name:       "not_mergeable_skipped",
			pr:         makePR(withMergeableFalse()),
			reviews:    nil,
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "skip",
			wantReason: "merge_conflict",
		},
		{
			name:       "has_merge_conflicts_skipped",
			pr:         makePR(withConflicts()),
			reviews:    nil,
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "skip",
			wantReason: "merge_conflict",
		},
		{
			name:       "no_prior_review_triggers_review",
			pr:         makePR(withHeadSHA("abc123")),
			reviews:    nil,
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "review",
			wantReason: "no_prior_review",
		},
		{
			name: "head_advanced_since_review_triggers_rereview",
			pr:   makePR(withHeadSHA("def456")),
			reviews: []Review{
				makeReview(
					withReviewState("APPROVED"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "review",
			wantReason: "head_advanced_since_review",
		},
		{
			name: "approved_no_auto_merge_skipped",
			pr:   makePR(withHeadSHA("abc123")),
			reviews: []Review{
				makeReview(
					withReviewState("APPROVED"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  false,
			autoAddr:   true,
			wantAction: "skip",
			wantReason: "approved_but_auto_merge_disabled",
		},
		{
			name: "approved_with_auto_merge_triggers_merge",
			pr:   makePR(withHeadSHA("abc123")),
			reviews: []Review{
				makeReview(
					withReviewState("APPROVED"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "merge",
			wantReason: "approved_and_auto_merge_enabled",
		},
		{
			name: "request_changes_no_auto_address_skipped",
			pr:   makePR(withHeadSHA("abc123"), withAuthor("alice")),
			reviews: []Review{
				makeReview(
					withReviewState("REQUEST_CHANGES"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  true,
			autoAddr:   false,
			wantAction: "skip",
			wantReason: "request_changes_but_auto_address_disabled",
		},
		{
			name: "request_changes_on_other_author_skipped",
			pr:   makePR(withHeadSHA("abc123"), withAuthor("charlie")),
			reviews: []Review{
				makeReview(
					withReviewState("REQUEST_CHANGES"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "skip",
			wantReason: "request_changes_on_other_author_pr",
		},
		{
			name: "request_changes_on_own_pr_with_auto_address_triggers_address",
			pr:   makePR(withHeadSHA("abc123"), withAuthor(reviewer)),
			reviews: []Review{
				makeReview(
					withReviewState("REQUEST_CHANGES"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "address_feedback",
			wantReason: "request_changes_unaddressed",
		},
		{
			// Mirrors state_machine.py: COMMENTED is filtered out BEFORE the
			// state switch (only APPROVED/REQUEST_CHANGES are substantive),
			// so a comment-only review history classifies as no_prior_review.
			// Python's unhandled_state branch is unreachable through the
			// public API for any state the filter excludes.
			name: "commented_review_not_substantive",
			pr:   makePR(withHeadSHA("abc123")),
			reviews: []Review{
				makeReview(
					withReviewState("COMMENTED"),
					withReviewAuthor(reviewer),
					withReviewCommitID("abc123"),
				),
			},
			autoMerge:  true,
			autoAddr:   true,
			wantAction: "review",
			wantReason: "no_prior_review",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &mockClient{reviews: tt.reviews}
			got := Classify(client, "owner", "repo", tt.pr, reviewer, tt.autoMerge, tt.autoAddr)
			if got.Action != tt.wantAction {
				t.Errorf("Classify() Action = %q, want %q", got.Action, tt.wantAction)
			}
			if got.Reason != tt.wantReason {
				t.Errorf("Classify() Reason = %q, want %q", got.Reason, tt.wantReason)
			}
			if got.PR.Number != tt.pr.Number {
				t.Errorf("Classify() PR.Number = %d, want %d", got.PR.Number, tt.pr.Number)
			}
		})
	}
}

func TestClassifyLatestReviewByReviewer(t *testing.T) {
	reviewer := "bob"
	// Multiple reviews by reviewer + one by someone else;
	// Classify should pick the latest by the reviewer.
	pr := makePR(withHeadSHA("abc123"))
	reviews := []Review{
		makeReview(
			withReviewState("REQUEST_CHANGES"),
			withReviewAuthor(reviewer),
			withReviewCommitID("abc123"),
		),
		makeReview(
			withReviewState("COMMENTED"), // not substantive, should be ignored
			withReviewAuthor(reviewer),
			withReviewCommitID("abc123"),
		),
		makeReview(
			withReviewState("APPROVED"),
			withReviewAuthor("other"),
			withReviewCommitID("abc123"),
		),
	}
	client := &mockClient{reviews: reviews}

	got := Classify(client, "owner", "repo", pr, reviewer, true, true)
	// The latest substantive review by bob is COMMENTED (non-substantive,
	// but it's the only one left after filtering), so state is unhandled.
	if got.Action != "skip" {
		t.Errorf("Classify() Action = %q, want skip", got.Action)
	}
}

func TestClassifyNoSubstantiveReviewerReview(t *testing.T) {
	reviewer := "bob"
	pr := makePR(withHeadSHA("abc123"))
	// Only COMMENTED reviews by reviewer — no substantive review exists.
	reviews := []Review{
		makeReview(
			withReviewState("COMMENTED"),
			withReviewAuthor(reviewer),
			withReviewCommitID("abc123"),
		),
	}
	client := &mockClient{reviews: reviews}

	got := Classify(client, "owner", "repo", pr, reviewer, true, true)
	if got.Action != "review" {
		t.Errorf("Classify() Action = %q, want review", got.Action)
	}
	if got.Reason != "no_prior_review" {
		t.Errorf("Classify() Reason = %q, want no_prior_review", got.Reason)
	}
}
