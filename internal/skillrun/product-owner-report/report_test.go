//go:build productowner

package productownerreport

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/skillrun/product-owner/sections"
)

// TestParseArgsValid checks that valid required args are accepted.
func TestParseArgsValid(t *testing.T) {
	vr, umb, fmt, err := ParseArgs([]string{
		"--vault-root", "C:/vault",
		"--umbrella", "Runtime-Infrastructure",
	})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if vr != "C:/vault" || umb != "Runtime-Infrastructure" {
		t.Fatalf("unexpected parsed args: vr=%q umb=%q fmt=%q", vr, umb, fmt)
	}
}

// TestParseArgsDefaultFormat checks that format defaults to empty (then "json").
func TestParseArgsDefaultFormat(t *testing.T) {
	vr, umb, fmt, err := ParseArgs([]string{"--vault-root", "C:/vault", "--umbrella", "U"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if vr != "C:/vault" || umb != "U" || fmt != "" {
		t.Fatalf("vr=%q umb=%q fmt=%q", vr, umb, fmt)
	}
}

// TestParseArgsUnsafeFlags rejects unsafe flags.
func TestParseArgsUnsafeFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--vault-root", "C:/vault", "--umbrella", "U", "--force"},
		{"--vault-root", "C:/vault", "--umbrella", "U", "--render"},
		{"--vault-root", "C:/vault", "--umbrella", "U", "--script", "other.py"},
	} {
		_, _, _, err := ParseArgs(args)
		if err == nil {
			t.Fatalf("unsafe flag accepted: %v", args)
		}
		if !strings.Contains(err.Error(), "unsafe") && !strings.Contains(err.Error(), "rejected") {
			t.Fatalf("expected unsafe flag error, got: %v", err)
		}
	}
}

// TestParseArgsMissingRequired rejects incomplete args.
func TestParseArgsMissingRequired(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"no args", []string{}},
		{"no vault-root", []string{"--umbrella", "U"}},
		{"no umbrella", []string{"--vault-root", "C:/vault"}},
		{"vault-root missing value", []string{"--vault-root"}},
		{"umbrella missing value", []string{"--vault-root", "C:/vault", "--umbrella"}},
	}
	for _, tc := range cases {
		_, _, _, err := ParseArgs(tc.args)
		if err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}

// TestParseArgsUnknown rejects unknown arguments.
func TestParseArgsUnknown(t *testing.T) {
	_, _, _, err := ParseArgs([]string{"--unknown", "val"})
	if err == nil {
		t.Fatal("expected error for unknown arg, got nil")
	}
	if !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("expected unknown arg error, got: %v", err)
	}
}

// TestHandleIntegration tests Handle through a minimal vault directory.
func TestHandleIntegration(t *testing.T) {
	tmp := t.TempDir()

	// Create minimal vault structure
	umbrellaDir := filepath.Join(tmp, "Projects", "_Portfolio")
	os.MkdirAll(umbrellaDir, 0755)
	os.WriteFile(filepath.Join(umbrellaDir, "umbrellas.yml"), []byte(`
umbrellas:
  TEST:
    members:
      - Alpha
`), 0644)

	projDir := filepath.Join(tmp, "Projects", "Alpha")
	os.MkdirAll(projDir, 0755)
	os.WriteFile(filepath.Join(projDir, "Alpha.md"), []byte(`---
type: project
---
# Alpha
`), 0644)

	// Call Handle directly
	args := []string{"--vault-root", tmp, "--umbrella", "TEST"}
	var buf bytes.Buffer
	err := Handle(args, nil, &buf)
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	// Verify output is valid JSON with expected keys
	output := buf.String()
	if !strings.Contains(output, `"umbrella"`) {
		t.Fatalf("expected umbrella key in output, got: %s", output)
	}
	if !strings.Contains(output, `"timestamp"`) {
		t.Fatalf("expected timestamp key in output, got: %s", output)
	}
}

// TestBuildReportInputDirect tests sections.BuildReportInput with minimal vault.
func TestBuildReportInputDirect(t *testing.T) {
	tmp := t.TempDir()

	umbrellaDir := filepath.Join(tmp, "Projects", "_Portfolio")
	os.MkdirAll(umbrellaDir, 0755)
	os.WriteFile(filepath.Join(umbrellaDir, "umbrellas.yml"), []byte(`
umbrellas:
  DTEST:
    members:
      - Beta
`), 0644)

	projDir := filepath.Join(tmp, "Projects", "Beta")
	os.MkdirAll(projDir, 0755)
	os.WriteFile(filepath.Join(projDir, "Beta.md"), []byte(`---
type: project
---
# Beta
`), 0644)

	reportInput, err := sections.BuildReportInput(tmp, "DTEST")
	if err != nil {
		t.Fatalf("BuildReportInput: %v", err)
	}

	if reportInput["umbrella"] != "DTEST" {
		t.Errorf("umbrella = %q, want %q", reportInput["umbrella"], "DTEST")
	}
}
