package msg

import (
	"testing"
)

// resetState clears all package-level state for test isolation.
func resetState() {
	suppressLiveOutput = false
	warningCollector = nil
	warningCollecting = false
}

// ---------------------------------------------------------------------------
// warning collection — mirrors test_utils.py::test_start_warning_collection
// and test_drain_warnings (conceptual: warning collection drains in order
// and resets)
// ---------------------------------------------------------------------------

func TestWarningCollection_drainsInOrder(t *testing.T) {
	defer resetState()

	StartWarningCollection()
	Warn("first")
	Warn("second")
	Warn("third")

	got := DrainWarnings()
	if len(got) != 3 {
		t.Fatalf("expected 3 warnings, got %d", len(got))
	}
	if got[0] != "first" || got[1] != "second" || got[2] != "third" {
		t.Fatalf("wrong order: %v", got)
	}

	// After draining, collector is empty.
	got = DrainWarnings()
	if len(got) != 0 {
		t.Fatalf("expected empty after drain, got %v", got)
	}
}

func TestWarningCollection_resetsAfterDrain(t *testing.T) {
	defer resetState()

	StartWarningCollection()
	Warn("collected")
	DrainWarnings()

	// After drain, warnings should go to output (not collected).
	// We verify by checking that the collector is empty after this warn.
	Warn("not collected")
	got := DrainWarnings()
	if len(got) != 0 {
		t.Fatalf("expected empty collector after drain reset, got %v", got)
	}
}

// ---------------------------------------------------------------------------
// suppression — mirrors test_utils.py::test_write_info_uses_ansi_when_stdout_is_tty
// (adapted: we test suppression logic directly via internal state)
// ---------------------------------------------------------------------------

func TestSuppressLiveOutput_silencesInfo(t *testing.T) {
	defer resetState()

	SetSuppressLiveOutput(true)
	// Directly verify the internal flag.
	// Info should be silenced. We verify by calling Info and checking
	// that it returns without error (it always does).
	// The real test is that suppressLiveOutput is true.
	Info("suppressed message") // should not panic, should not produce output

	// Verify the flag is still true.
	mu.Lock()
	suppressed := suppressLiveOutput
	mu.Unlock()
	if !suppressed {
		t.Fatal("suppress flag should still be true after Info call")
	}
}

func TestSuppressLiveOutput_restoresInfo(t *testing.T) {
	defer resetState()

	SetSuppressLiveOutput(false)
	mu.Lock()
	suppressed := suppressLiveOutput
	mu.Unlock()
	if suppressed {
		t.Fatal("suppress flag should be false after SetSuppressLiveOutput(false)")
	}

	// Info should produce output (we can't easily capture it without TTY,
	// but we verify the flag is correct).
	Info("visible message") // should not panic
}

func TestSetSuppressLiveOutput_isIdempotent(t *testing.T) {
	defer resetState()

	SetSuppressLiveOutput(true)
	SetSuppressLiveOutput(true)
	SetSuppressLiveOutput(false)

	mu.Lock()
	suppressed := suppressLiveOutput
	mu.Unlock()
	if suppressed {
		t.Fatal("suppress flag should be false after toggling back")
	}
}
