// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

// Package wezterm emits WezTerm OSC 1337 SetUserVar escape sequences that
// drive the pane status pills in ~/.wezterm.lua, so Claude Code hooks can
// report real state transitions instead of the status bar polling and
// regex-scanning pane text.
package wezterm

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// validStates mirrors the states ~/.wezterm.lua's update_window_status
// already understands (render_status branches in the pill-styling logic).
var validStates = map[string]bool{
	"IDLE":             true,
	"PROCESSING":       true,
	"WAITING_FOR_USER": true,
	"SUCCESS":          true,
	"ERROR":            true,
}

// FormatSequence validates state (case-insensitive) and returns the literal
// OSC 1337 SetUserVar=agent_status=<base64> escape sequence WezTerm reads via
// pane:get_user_vars(). Pure and side-effect free — the seam unit tests
// exercise directly, without touching a real terminal device.
func FormatSequence(state string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(state))
	if !validStates[normalized] {
		return "", fmt.Errorf("invalid wezterm agent_status %q (valid: IDLE, PROCESSING, WAITING_FOR_USER, SUCCESS, ERROR)", state)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(normalized))
	return fmt.Sprintf("\x1b]1337;SetUserVar=agent_status=%s\x07", encoded), nil
}

// EmitStatus writes the SetUserVar sequence for state to the controlling
// terminal device (CONOUT$ on Windows, /dev/tty elsewhere) rather than
// stdout, because a Claude Code hook's stdout is consumed by the harness
// (transcript/logging) and is not guaranteed to reach the pane's PTY that
// WezTerm is actually reading.
func EmitStatus(state string) error {
	seq, err := FormatSequence(state)
	if err != nil {
		return err
	}

	tty, err := openControllingTerminal()
	if err != nil {
		return fmt.Errorf("opening controlling terminal: %w", err)
	}
	defer func() { _ = tty.Close() }()

	_, err = tty.WriteString(seq)
	return err
}
