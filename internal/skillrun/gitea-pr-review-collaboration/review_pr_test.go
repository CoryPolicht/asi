package giteaprreview

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/giteaclient"
)

func TestExtractCitedPaths(t *testing.T) {
	body := "See [[docs/Design|the design]] and [[Overview]]. Also `internal/foo.go` and `README.md` " +
		"but not `justword` and not `x`. Duplicate [[Overview]] ignored."
	got := extractCitedPaths(body)
	want := []string{"docs/Design", "Overview", "internal/foo.go", "README.md"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d: got %q want %q (full %v)", i, got[i], want[i], got)
		}
	}
}

func TestResolveCited(t *testing.T) {
	tree := []string{"docs/Design.md", "internal/foo.go", "notes/Overview.md"}
	cited := []string{"docs/Design", "internal/foo.go", "Overview", "does/not/exist"}
	got := resolveCited(cited, tree)

	cases := map[string]string{
		"docs/Design":    "docs/Design.md",  // exact + .md
		"internal/foo.go": "internal/foo.go", // exact
		"Overview":       "notes/Overview.md", // basename+.md / stem
		"does/not/exist": "",                  // unresolved
	}
	for c, want := range cases {
		if got[c] != want {
			t.Errorf("resolveCited[%q] = %q, want %q", c, got[c], want)
		}
	}
}

func TestResolveCited_EachPathUsedOnce(t *testing.T) {
	// Two citations that would both resolve to the same tree entry: only the first wins.
	tree := []string{"a/Shared.md"}
	got := resolveCited([]string{"Shared", "Shared.md"}, tree)
	used := 0
	for _, v := range got {
		if v == "a/Shared.md" {
			used++
		}
	}
	if used != 1 {
		t.Fatalf("expected the tree entry used exactly once, got %d (%v)", used, got)
	}
}

func TestFenceLangFor(t *testing.T) {
	cases := map[string]string{
		"a/b/c.go": "go", "x.md": "markdown", "s.py": "python", "noext": "", "weird.zzz": "",
	}
	for p, want := range cases {
		if got := fenceLangFor(p); got != want {
			t.Errorf("fenceLangFor(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestTruncateLines(t *testing.T) {
	text := "1\n2\n3\n4\n5"
	got, truncated := truncateLines(text, 3)
	if !truncated {
		t.Fatal("expected truncation")
	}
	if !strings.HasPrefix(got, "1\n2\n3") || !strings.Contains(got, "2 more lines") {
		t.Fatalf("unexpected truncation output: %q", got)
	}
	if _, tr := truncateLines("a\nb", 5); tr {
		t.Fatal("did not expect truncation for short input")
	}
}

func TestRenderReviewBundle_Sections(t *testing.T) {
	b := reviewBundle{
		pr: map[string]interface{}{
			"number": float64(7), "title": "Fix things", "state": "open",
			"user": map[string]interface{}{"login": "alice"},
			"base": map[string]interface{}{"ref": "main", "sha": "abcdef1234"},
			"head": map[string]interface{}{"ref": "feat", "sha": "1234567890"},
			"body": "Body text",
		},
		diff:          "diff --git a/x b/x",
		commits:       []map[string]interface{}{{"sha": "deadbeefcafe", "commit": map[string]interface{}{"message": "msg\nrest", "author": map[string]interface{}{"name": "alice"}}}},
		files:         []map[string]interface{}{{"status": "modified", "filename": "x.go", "additions": float64(3), "deletions": float64(1)}},
		citedResolved: map[string]string{},
		citedContents: map[string]string{},
		changedState:  map[string]string{},
		maxFileLines:  800,
	}
	out := renderReviewBundle(b)
	for _, want := range []string{
		"# Gitea PR Review Bundle <-- PR #7", "**Title**: Fix things", "**Author**: alice",
		"**Base**: `main` (abcdef1)", "## Commits", "`deadbee` msg (alice)",
		"## Changed Files", "| modified | `x.go` | +3 / -1 |", "## Full Diff", "```diff",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("bundle missing %q\n---\n%s", want, out)
		}
	}
}

func TestBundlePR_Integration(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/o/r/pulls/7", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"number":7,"title":"T","state":"open","body":"cite [[Design]]",
			"user":{"login":"bob"},"base":{"ref":"main","sha":"base123"},"head":{"ref":"f","sha":"head456"}}`))
	})
	mux.HandleFunc("/api/v1/repos/o/r/pulls/7.diff", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("diff --git a/x b/x\n+new\n"))
	})
	mux.HandleFunc("/api/v1/repos/o/r/pulls/7/files", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"status":"modified","filename":"x.go","additions":2,"deletions":0}]`))
	})
	mux.HandleFunc("/api/v1/repos/o/r/pulls/7/reviews", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	mux.HandleFunc("/api/v1/repos/o/r/issues/7/comments", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	mux.HandleFunc("/api/v1/repos/o/r/pulls/7/commits", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	mux.HandleFunc("/api/v1/repos/o/r/git/trees/base123", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tree":[{"path":"docs/Design.md","type":"blob"},{"path":"x.go","type":"blob"}],"truncated":false}`))
	})
	// Raw file content for the cited Design doc (base) and the changed x.go (head).
	mux.HandleFunc("/api/v1/repos/o/r/raw/docs/Design.md", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("# Design\nbody"))
	})
	mux.HandleFunc("/api/v1/repos/o/r/raw/x.go", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("package x"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := giteaclient.New(server.URL, "admin", "tok", 1, 0)
	bundle, err := BundlePR(client, "o", "r", 7)
	if err != nil {
		t.Fatalf("BundlePR: %v", err)
	}
	for _, want := range []string{
		"PR #7", "## Cited Files", "`Design` --> `docs/Design.md`", "# Design",
		"## Current State of Changed Files", "### `x.go`", "package x", "```diff",
	} {
		if !strings.Contains(bundle, want) {
			t.Errorf("bundle missing %q\n---\n%s", want, bundle)
		}
	}
}

func TestResolvePR(t *testing.T) {
	// owner/repo#N form carries no host, so pass one explicitly to keep the test independent of the
	// ambient git origin.
	host, repo, num, err := resolvePR("owner/name#12", "gitea.example", "")
	if err != nil {
		t.Fatalf("resolvePR: %v", err)
	}
	if host != "https://gitea.example" || repo != "owner/name" || num != 12 {
		t.Fatalf("resolvePR owner/name#12 = (%q, %q, %d), want (https://gitea.example, owner/name, 12)", host, repo, num)
	}

	// Full URL form carries its own host and number.
	host, repo, num, err = resolvePR("https://git.example/owner/name/pulls/9", "", "")
	if err != nil {
		t.Fatalf("resolvePR URL form: %v", err)
	}
	if host != "https://git.example" || repo != "owner/name" || num != 9 {
		t.Fatalf("resolvePR URL = (%q, %q, %d), want (https://git.example, owner/name, 9)", host, repo, num)
	}

	if _, _, _, err := resolvePR("not a ref", "", ""); err == nil {
		t.Fatal("expected error for unrecognized ref")
	}
}
