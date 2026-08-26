//go:build windows

package service

import "testing"

// ---------------------------------------------------------------------------
// parseSchtasksStatus — CSV Status field parsing
// ---------------------------------------------------------------------------

func TestParseSchtasksStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		csv  string
		want string
	}{
		{
			name: "running task",
			csv:  `"\asi-daemon","N/A","Running"`,
			want: "running",
		},
		{
			name: "ready but not running (crashed/exited)",
			csv:  `"\asi-daemon","N/A","Ready"`,
			want: "stopped",
		},
		{
			name: "disabled task",
			csv:  `"\asi-daemon","N/A","Disabled"`,
			want: "stopped",
		},
		{
			name: "trailing newline from schtasks output",
			csv:  "\"\\asi-daemon\",\"N/A\",\"Running\"\r\n",
			want: "running",
		},
		{
			name: "empty output",
			csv:  "",
			want: "unknown",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseSchtasksStatus(tc.csv)
			if got != tc.want {
				t.Errorf("parseSchtasksStatus(%q) = %q, want %q", tc.csv, got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// statusWindows — full path through the Runner seam
// ---------------------------------------------------------------------------

func TestStatusWindows_RunningVsReadyButDead(t *testing.T) {
	t.Parallel()

	running := &testRunner{rc: 0, output: `"\asi-daemon","N/A","Running"` + "\r\n"}
	if got := statusWindows(running); got != "running" {
		t.Errorf("statusWindows() with Running CSV = %q, want %q", got, "running")
	}

	// This is the exact regression this test guards against: a task that is
	// registered but crashed/exited must NOT be reported as healthy just
	// because the schtasks query itself succeeded (rc=0).
	deadButRegistered := &testRunner{rc: 0, output: `"\asi-daemon","N/A","Ready"` + "\r\n"}
	if got := statusWindows(deadButRegistered); got != "stopped" {
		t.Errorf("statusWindows() with Ready CSV = %q, want %q", got, "stopped")
	}

	notRegistered := &testRunner{rc: 1, output: ""}
	if got := statusWindows(notRegistered); got != "not_registered" {
		t.Errorf("statusWindows() on query failure = %q, want %q", got, "not_registered")
	}
}
