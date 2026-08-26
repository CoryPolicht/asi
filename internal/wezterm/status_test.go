// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package wezterm

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestFormatSequence(t *testing.T) {
	tests := []struct {
		name    string
		state   string
		want    string // expected normalized state encoded into the sequence
		wantErr bool
	}{
		{name: "idle uppercase", state: "IDLE", want: "IDLE"},
		{name: "processing lowercase normalizes", state: "processing", want: "PROCESSING"},
		{name: "waiting for user mixed case", state: "Waiting_For_User", want: "WAITING_FOR_USER"},
		{name: "success", state: "SUCCESS", want: "SUCCESS"},
		{name: "error", state: "ERROR", want: "ERROR"},
		{name: "padded whitespace", state: "  IDLE  ", want: "IDLE"},
		{name: "invalid state", state: "BOGUS", wantErr: true},
		{name: "empty state", state: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FormatSequence(tt.state)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("FormatSequence(%q) = %q, want error", tt.state, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("FormatSequence(%q) unexpected error: %v", tt.state, err)
			}

			wantEncoded := base64.StdEncoding.EncodeToString([]byte(tt.want))
			wantSeq := "\x1b]1337;SetUserVar=agent_status=" + wantEncoded + "\x07"
			if got != wantSeq {
				t.Errorf("FormatSequence(%q) = %q, want %q", tt.state, got, wantSeq)
			}
			if !strings.HasPrefix(got, "\x1b]1337;SetUserVar=agent_status=") {
				t.Errorf("FormatSequence(%q) = %q, missing OSC 1337 prefix", tt.state, got)
			}
		})
	}
}

func TestEmitStatus_InvalidStateNeverOpensTerminal(t *testing.T) {
	// Invalid states must fail during validation, before openControllingTerminal
	// is ever called — this keeps the invalid-input path testable without a
	// real tty/CONOUT$, which CI does not have.
	if err := EmitStatus("NOT_A_REAL_STATE"); err == nil {
		t.Fatal("EmitStatus with invalid state returned nil error, want validation error")
	}
}
