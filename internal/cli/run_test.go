package cli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/skillrun"
	"github.com/spf13/cobra"
)

func TestParseSelector_SkillOnly(t *testing.T) {
	skillID, action, err := parseSelector("solo-skill")
	if err != nil {
		t.Fatalf("parseSelector: %v", err)
	}
	if skillID != "solo-skill" || action != "" {
		t.Fatalf("got (%q, %q), want (%q, %q)", skillID, action, "solo-skill", "")
	}
}

func TestParseSelector_SkillAndAction(t *testing.T) {
	skillID, action, err := parseSelector("multi:review-pr")
	if err != nil {
		t.Fatalf("parseSelector: %v", err)
	}
	if skillID != "multi" || action != "review-pr" {
		t.Fatalf("got (%q, %q), want (%q, %q)", skillID, action, "multi", "review-pr")
	}
}

func TestParseSelector_OnlyFirstColonSignificant(t *testing.T) {
	skillID, action, err := parseSelector("multi:review-pr:extra")
	if err != nil {
		t.Fatalf("parseSelector: %v", err)
	}
	if skillID != "multi" || action != "review-pr:extra" {
		t.Fatalf("got (%q, %q), want (%q, %q)", skillID, action, "multi", "review-pr:extra")
	}
}

func TestParseSelector_EmptySkillID_Errors(t *testing.T) {
	if _, _, err := parseSelector(":review-pr"); err == nil {
		t.Fatal("expected error for empty skill id")
	}
}

func TestParseSelector_Empty_Errors(t *testing.T) {
	if _, _, err := parseSelector(""); err == nil {
		t.Fatal("expected error for empty selector")
	}
}

// The fixture actions below register on the package-level default registry under a
// unique skill id so they cannot collide with production registrations.

func TestRunRun_ExitErrorPassesThroughUnwrapped(t *testing.T) {
	skillrun.Register("cli-exit-fixture", "code2", func(_ []string, _ io.Reader, _ io.Writer) error {
		return &skillrun.ExitError{Code: 2}
	})
	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetIn(strings.NewReader(""))

	err := runRun(cmd, []string{"cli-exit-fixture:code2"})
	var ee *skillrun.ExitError
	if !errors.As(err, &ee) || ee.Code != 2 {
		t.Fatalf("runRun error = %v, want ExitError code 2", err)
	}
	// Must be unwrapped: Execute() reads the code and exits silently, so the
	// error text must not carry the "run <selector>:" prefix.
	if strings.Contains(err.Error(), "cli-exit-fixture") {
		t.Fatalf("ExitError must not be wrapped with the run prefix: %q", err.Error())
	}
}

func TestRunRun_ExitErrorZeroIsSuccess(t *testing.T) {
	skillrun.Register("cli-exit-fixture", "code0", func(_ []string, _ io.Reader, _ io.Writer) error {
		return &skillrun.ExitError{Code: 0}
	})
	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetIn(strings.NewReader(""))

	if err := runRun(cmd, []string{"cli-exit-fixture:code0"}); err != nil {
		t.Fatalf("ExitError{Code: 0} must map to success, got: %v", err)
	}
}

func TestRunRun_PlainErrorStillWrapped(t *testing.T) {
	skillrun.Register("cli-exit-fixture", "boom", func(_ []string, _ io.Reader, _ io.Writer) error {
		return errors.New("boom")
	})
	cmd := &cobra.Command{}
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetIn(strings.NewReader(""))

	err := runRun(cmd, []string{"cli-exit-fixture:boom"})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "run cli-exit-fixture:boom") {
		t.Fatalf("plain handler error must keep the run prefix: %q", err.Error())
	}
}

// TestRunCmd_SilencesCobraNoise pins the no-cobra-noise contract: an action's
// ExitError exits with its own code, and cobra must not add an "Error:" line or
// a usage dump on top of what the handler already printed.
func TestRunCmd_SilencesCobraNoise(t *testing.T) {
	if !runCmd.SilenceErrors || !runCmd.SilenceUsage {
		t.Fatal("runCmd must silence cobra error/usage output so ExitError codes exit cleanly")
	}
}
