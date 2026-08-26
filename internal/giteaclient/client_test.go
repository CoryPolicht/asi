package giteaclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGiteaRequest_expected404_suppresses_404(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
	}))
	defer server.Close()

	c := New(server.URL, "admin", "fake-token", 1, 0)
	result, err := c.giteaRequest("GET", "/repos/owner/repo/compare/a...b", true, nil)
	if err != nil {
		t.Fatalf("expected nil error for expected404=404, got: %v", err)
	}
	if result != nil {
		t.Fatalf("expected nil result for expected404=404, got: %v", result)
	}
}

func TestGiteaRequest_non404_4xx_surfaces_error(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
	}))
	defer server.Close()

	c := New(server.URL, "admin", "fake-token", 1, 0)
	if _, err := c.giteaRequest("GET", "/repos/owner/repo/something", true, nil); err == nil {
		t.Fatal("expected error for 403 with expected404=true, got nil")
	}
}

func TestGiteaRequest_MaxAttempts_zero_clamps_to_1(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(server.URL, "admin", "fake-token", 0, 0)
	_, err := c.giteaRequest("GET", "/repos/owner/repo/test", false, nil)
	if err == nil {
		t.Fatal("expected error when MaxAttempts=0, got nil")
	}
	if err.Error() == "" {
		t.Error("expected non-empty error message, got empty")
	}
}

func TestGetPRDiff_returnsRawText(t *testing.T) {
	const diff = "diff --git a/x b/x\n+added\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/o/r/pulls/5.diff" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(diff))
	}))
	defer server.Close()

	c := New(server.URL, "admin", "t", 1, 0)
	got, err := c.GetPRDiff("o", "r", 5)
	if err != nil {
		t.Fatalf("GetPRDiff: %v", err)
	}
	if got != diff {
		t.Fatalf("GetPRDiff = %q, want %q", got, diff)
	}
}

func TestGetRawFile_404_returnsEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	c := New(server.URL, "admin", "t", 1, 0)
	got, err := c.GetRawFile("o", "r", "main", "missing.txt")
	if err != nil {
		t.Fatalf("GetRawFile 404 should be nil error, got: %v", err)
	}
	if got != "" {
		t.Fatalf("GetRawFile 404 should be empty, got %q", got)
	}
}

func TestGetTree_collectsEntries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"tree":[{"path":"a.go","type":"blob"},{"path":"pkg","type":"tree"}],"truncated":false}`))
	}))
	defer server.Close()

	c := New(server.URL, "admin", "t", 1, 0)
	entries, err := c.GetTree("o", "r", "deadbeef")
	if err != nil {
		t.Fatalf("GetTree: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("GetTree len = %d, want 2 (%v)", len(entries), entries)
	}
	if entries[0]["path"] != "a.go" {
		t.Fatalf("GetTree[0].path = %v, want a.go", entries[0]["path"])
	}
}
