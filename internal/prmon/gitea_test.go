package prmon

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// capturingHandler records the request body and status it would return.
type capturingHandler struct {
	BodyReceived []byte
	StatusCode   int
	CallCount    int
}

func (h *capturingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.CallCount++
	body, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err == nil {
		h.BodyReceived = body
	}
	w.WriteHeader(h.StatusCode)
	if h.StatusCode < 400 && h.BodyReceived != nil {
		_, _ = w.Write([]byte("{}"))
	}
}

func TestGiteaRequest_POST_retry_receives_body(t *testing.T) {
	handler := &capturingHandler{StatusCode: 500}
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		body, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if callCount == 1 {
			w.WriteHeader(http.StatusBadGateway)
		} else {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{}"))
		}
		handler.BodyReceived = body
		handler.CallCount++
	}))
	defer server.Close()

	client := NewGiteaReviewer(server.URL, "admin", "fake-token", 3, 0)
	_, err := client.MergePR("owner", "repo", 42, "squash")
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}

	expectedBody := `{"Do":"squash"}`
	if string(handler.BodyReceived) != expectedBody {
		t.Errorf("second request body = %q; want %q", handler.BodyReceived, expectedBody)
	}
}

func TestGiteaRequest_POST_retry_preserves_full_body(t *testing.T) {
	var firstBody, secondBody []string
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		body, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if callCount == 1 {
			firstBody = append(firstBody, string(body))
			w.WriteHeader(http.StatusTooManyRequests)
		} else {
			secondBody = append(secondBody, string(body))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("{}"))
		}
	}))
	defer server.Close()

	client := NewGiteaReviewer(server.URL, "admin", "fake-token", 3, 0)
	_, err := client.PostIssueComment("owner", "repo", 7, "this is a test comment body")
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}

	if len(firstBody) != 1 {
		t.Fatalf("expected 1 first call, got %d", len(firstBody))
	}
	if len(secondBody) != 1 {
		t.Fatalf("expected 1 second call, got %d", len(secondBody))
	}

	expected := `{"body":"this is a test comment body"}`
	if firstBody[0] != expected {
		t.Errorf("first call body = %q; want %q", firstBody[0], expected)
	}
	if secondBody[0] != expected {
		t.Errorf("second call body = %q; want %q", secondBody[0], expected)
	}
}

func TestCheckGiteaConnectivity_OK(t *testing.T) {
	handler := &capturingHandler{StatusCode: 200}
	server := httptest.NewServer(handler)
	defer server.Close()

	result := CheckGiteaConnectivity(server.URL, "fake-token", nil)
	if !result.OK {
		t.Errorf("expected OK, got false: %s", result.Detail)
	}
}

func TestCheckGiteaConnectivity_NotOK(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	result := CheckGiteaConnectivity(server.URL, "fake-token", nil)
	if result.OK {
		t.Error("expected not OK, got true")
	}
	if !strings.Contains(result.Detail, "503") {
		t.Errorf("expected detail to contain '503', got: %s", result.Detail)
	}
}

func TestCheckGiteaConnectivity_NetworkError(t *testing.T) {
	result := CheckGiteaConnectivity("http://127.0.0.1:0", "fake-token", nil)
	if result.OK {
		t.Error("expected not OK for network error, got true")
	}
}

// TestCompare_404_returns_empty_map tests that Compare yields {} when the
// server returns 404 (deliverable 3).
func TestCompare_404_returns_empty_map(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
	}))
	defer server.Close()

	client := NewGiteaReviewer(server.URL, "admin", "fake-token", 1, 0)
	result, err := client.Compare("owner", "repo", "main", "feature")
	if err != nil {
		t.Fatalf("Compare expected nil error for 404, got: %v", err)
	}
	if result == nil {
		t.Fatal("Compare expected non-nil empty map for 404, got nil")
	}
	if len(result) != 0 {
		t.Errorf("Compare expected empty map for 404, got: %v", result)
	}
}

// TestMergePR_MaxAttempts_zero_clamps_to_1 tests that MaxAttempts < 1 is clamped
// to 1 and returns a non-nil formatted error rather than panicking on nil lastErr.
// (giteaRequest itself is covered directly in the giteaclient package tests.)
func TestMergePR_MaxAttempts_zero_clamps_to_1(t *testing.T) {
	// Use a server that always returns 500 so retries are exhausted.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	client := NewGiteaReviewer(server.URL, "admin", "fake-token", 0, 0)
	_, err := client.MergePR("owner", "repo", 1, "squash")
	if err == nil {
		t.Fatal("expected error when MaxAttempts=0, got nil")
	}
	// The error should be properly formatted (not panic on nil lastErr).
	if err.Error() == "" {
		t.Error("expected non-empty error message, got empty")
	}
}
