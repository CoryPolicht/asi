package skillrun

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func noop(_ []string, _ io.Reader, _ io.Writer) error { return nil }

func TestDispatch_SingleAction_ResolvesWithoutName(t *testing.T) {
	r := NewRegistry()
	var gotArgs []string
	r.Register("solo-skill", "only", func(args []string, _ io.Reader, out io.Writer) error {
		gotArgs = args
		_, _ = out.Write([]byte("ran"))
		return nil
	})

	var out bytes.Buffer
	if err := r.Dispatch("solo-skill", "", []string{"a", "b"}, strings.NewReader(""), &out); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if out.String() != "ran" {
		t.Fatalf("handler output = %q, want %q", out.String(), "ran")
	}
	if len(gotArgs) != 2 || gotArgs[0] != "a" || gotArgs[1] != "b" {
		t.Fatalf("forwarded args = %v, want [a b]", gotArgs)
	}
}

func TestDispatch_MultipleActions_RequiresName(t *testing.T) {
	r := NewRegistry()
	r.Register("multi", "review-pr", noop)
	r.Register("multi", "post-comments", noop)

	err := r.Dispatch("multi", "", nil, strings.NewReader(""), io.Discard)
	if err == nil {
		t.Fatal("expected error dispatching ambiguous multi-action skill without an action")
	}
	// The error must enumerate the available actions to guide the caller.
	if !strings.Contains(err.Error(), "post-comments") || !strings.Contains(err.Error(), "review-pr") {
		t.Fatalf("error %q should list both actions", err.Error())
	}
}

func TestDispatch_ExplicitAction_Runs(t *testing.T) {
	r := NewRegistry()
	r.Register("multi", "review-pr", func(_ []string, _ io.Reader, out io.Writer) error {
		_, _ = out.Write([]byte("review"))
		return nil
	})
	r.Register("multi", "post-comments", noop)

	var out bytes.Buffer
	if err := r.Dispatch("multi", "review-pr", nil, strings.NewReader(""), &out); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if out.String() != "review" {
		t.Fatalf("dispatched wrong action: output = %q", out.String())
	}
}

func TestDispatch_UnknownSkillOrAction_Errors(t *testing.T) {
	r := NewRegistry()
	r.Register("known", "act", noop)

	if err := r.Dispatch("missing", "", nil, strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("expected error for unknown skill")
	}
	if err := r.Dispatch("known", "nope", nil, strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("expected error for unknown action")
	}
}

func TestDispatch_PropagatesHandlerError(t *testing.T) {
	r := NewRegistry()
	sentinel := errors.New("boom")
	r.Register("s", "a", func(_ []string, _ io.Reader, _ io.Writer) error { return sentinel })

	if err := r.Dispatch("s", "a", nil, strings.NewReader(""), io.Discard); !errors.Is(err, sentinel) {
		t.Fatalf("Dispatch error = %v, want to wrap sentinel", err)
	}
}

func TestList_SortedBySkillThenAction(t *testing.T) {
	r := NewRegistry()
	r.Register("b-skill", "z", noop)
	r.Register("a-skill", "y", noop)
	r.Register("a-skill", "x", noop)

	got := r.List()
	want := []Entry{
		{SkillID: "a-skill", Action: "x"},
		{SkillID: "a-skill", Action: "y"},
		{SkillID: "b-skill", Action: "z"},
	}
	if len(got) != len(want) {
		t.Fatalf("List len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("List[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestRegister_DuplicatePanics(t *testing.T) {
	r := NewRegistry()
	r.Register("s", "a", noop)
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on duplicate registration")
		}
	}()
	r.Register("s", "a", noop)
}

func TestRegister_NilHandlerPanics(t *testing.T) {
	r := NewRegistry()
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on nil handler")
		}
	}()
	r.Register("s", "a", nil)
}

func TestExitError_ErrorText(t *testing.T) {
	if got := (&ExitError{Code: 2}).Error(); got != "exit status 2" {
		t.Fatalf("ExitError.Error() = %q, want %q", got, "exit status 2")
	}
	if got := (&ExitError{Code: 0}).Error(); got != "exit status 0" {
		t.Fatalf("ExitError.Error() = %q, want %q", got, "exit status 0")
	}
}

func TestExitError_SurvivesWrapping(t *testing.T) {
	wrapped := fmt.Errorf("run demo:act: %w", &ExitError{Code: 3})
	var ee *ExitError
	if !errors.As(wrapped, &ee) {
		t.Fatalf("errors.As failed to find ExitError through %%w wrapping: %v", wrapped)
	}
	if ee.Code != 3 {
		t.Fatalf("unwrapped code = %d, want 3", ee.Code)
	}
}

func TestDispatch_PropagatesExitError(t *testing.T) {
	r := NewRegistry()
	r.Register("s", "exit2", func(_ []string, _ io.Reader, _ io.Writer) error {
		return &ExitError{Code: 2}
	})

	err := r.Dispatch("s", "exit2", nil, strings.NewReader(""), io.Discard)
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 2 {
		t.Fatalf("Dispatch error = %v, want ExitError code 2", err)
	}
}
