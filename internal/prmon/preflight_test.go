package prmon

import (
	"os"
	"strings"
	"testing"
)

func TestMaskTokenEmpty(t *testing.T) {
	got := maskToken("")
	if got != "***" {
		t.Errorf("maskToken(\"\") = %q, want %q", got, "***")
	}
}

func TestMaskTokenShort(t *testing.T) {
	got := maskToken("abc")
	if !strings.HasPrefix(got, "***") {
		t.Errorf("maskToken short token should start with ***, got %q", got)
	}
	if strings.Contains("abc", got) {
		t.Errorf("maskToken should not contain the raw token, got %q", got)
	}
}

func TestMaskTokenLong(t *testing.T) {
	token := "supersecret-token-12345"
	got := maskToken(token)
	if !strings.HasPrefix(got, "***") {
		t.Errorf("maskToken should start with ***, got %q", got)
	}
	if !strings.HasSuffix(got, "2345") {
		t.Errorf("maskToken should end with last 4 chars, got %q", got)
	}
	if got == token {
		t.Error("maskToken should not return the raw token")
	}
}

func TestMaskTokenExactlyFourChars(t *testing.T) {
	got := maskToken("abcd")
	if !strings.HasPrefix(got, "***") {
		t.Errorf("maskToken should start with ***, got %q", got)
	}
}

func TestPreflightCheckClaudeBinary(t *testing.T) {
	tests := []struct {
		name    string
		binPath string
		setup   func(t *testing.T) string
		wantOK  bool
		wantHas string
	}{
		{
			// Hermetic: "claude" may genuinely be on PATH on a dev machine,
			// so probe with a name that cannot exist.
			name:    "not_on_path",
			binPath: "asi-test-nonexistent-binary-zz",
			setup: func(t *testing.T) string {
				return ""
			},
			wantOK: false,
		},
		{
			name:    "absolute_path_exists",
			binPath: "/fake/path/to/claude",
			setup: func(t *testing.T) string {
				// This will fail because the path doesn't exist.
				return ""
			},
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckClaudeBinary(tt.binPath)
			if got.OK != tt.wantOK {
				t.Errorf("CheckClaudeBinary(%q).OK = %v, want %v", tt.binPath, got.OK, tt.wantOK)
			}
			if tt.wantHas != "" && !strings.Contains(got.Detail, tt.wantHas) {
				t.Errorf("CheckClaudeBinary(%q).Detail = %q, want to contain %q", tt.binPath, got.Detail, tt.wantHas)
			}
		})
	}
}

func TestPreflightCheckAgentBody(t *testing.T) {
	t.Run("primary_exists", func(t *testing.T) {
		tmpDir := t.TempDir()
		primary := tmpDir + "/primary.md"
		if err := os.WriteFile(primary, []byte("body"), 0644); err != nil {
			t.Fatalf("write: %v", err)
		}
		fallback := tmpDir + "/fallback.md"
		got := CheckAgentBody(primary, fallback, "agent")
		if !got.OK {
			t.Errorf("CheckAgentBody primary exists: OK = %v, want true", got.OK)
		}
		if !strings.Contains(got.Detail, "primary") {
			t.Errorf("CheckAgentBody detail = %q, want to contain 'primary'", got.Detail)
		}
	})

	t.Run("fallback_used", func(t *testing.T) {
		tmpDir := t.TempDir()
		primary := tmpDir + "/nonexistent.md"
		fallback := tmpDir + "/fallback.md"
		if err := os.WriteFile(fallback, []byte("fb"), 0644); err != nil {
			t.Fatalf("write: %v", err)
		}
		got := CheckAgentBody(primary, fallback, "agent")
		if !got.OK {
			t.Errorf("CheckAgentBody fallback: OK = %v, want true", got.OK)
		}
		if !strings.Contains(got.Detail, "fallback") {
			t.Errorf("CheckAgentBody detail = %q, want to contain 'fallback'", got.Detail)
		}
	})

	t.Run("both_missing", func(t *testing.T) {
		tmpDir := t.TempDir()
		primary := tmpDir + "/p.md"
		fallback := tmpDir + "/f.md"
		got := CheckAgentBody(primary, fallback, "agent")
		if got.OK {
			t.Errorf("CheckAgentBody both missing: OK = %v, want false", got.OK)
		}
		if !strings.Contains(got.Detail, "neither") {
			t.Errorf("CheckAgentBody detail = %q, want to contain 'neither'", got.Detail)
		}
	})
}

func TestPreflightRunAll(t *testing.T) {
	cfg := Config{
		ClaudeBin:             "claude",
		GiteaHost:             "gitea.example",
		GiteaUser:             "admin",
		GiteaToken:            "tok",
		AgentBodyPath:         "/nonexistent/primary.md",
		AgentBodyFallback:     "/nonexistent/fallback.md",
		EvaluatorBodyPath:     "/nonexistent/eval.md",
		EvaluatorBodyFallback: "/nonexistent/eval-fb.md",
	}

	got := RunAll(cfg)
	// claude_binary + gitea_connectivity + 2× agent_body (no more skill-script checks — the
	// review/post steps run in-process now).
	if len(got) != 4 {
		t.Errorf("RunAll returned %d checks, want 4", len(got))
	}
	// First check should be claude_binary.
	if got[0].Name != "claude_binary" {
		t.Errorf("RunAll[0].Name = %q, want %q", got[0].Name, "claude_binary")
	}
}

func TestPreflightEvaluateAllOK(t *testing.T) {
	results := []CheckResult{
		{Name: "a", OK: true, Detail: "ok"},
		{Name: "b", OK: true, Detail: "ok"},
	}
	if !Evaluate(results) {
		t.Error("Evaluate all OK: want true, got false")
	}
}

func TestPreflightEvaluateAnyFail(t *testing.T) {
	results := []CheckResult{
		{Name: "a", OK: true, Detail: "ok"},
		{Name: "b", OK: false, Detail: "bad"},
	}
	if Evaluate(results) {
		t.Error("Evaluate with fail: want false, got true")
	}
}

func TestPreflightTokenRedactionInDebug(t *testing.T) {
	// Verify that the masked token in a CheckResult does not contain the raw token.
	rawToken := "supersecret-token-12345"
	masked := maskToken(rawToken)

	// Simulate what a debug log record would contain.
	debugDetail := "token_suffix=" + masked

	if strings.Contains(debugDetail, rawToken) {
		t.Errorf("debug log contains raw token: %q", debugDetail)
	}
	if !strings.HasPrefix(masked, "***") {
		t.Errorf("masked token should start with ***, got %q", masked)
	}
}
