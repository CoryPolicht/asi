// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build windows

package wezterm

import "os"

// openControllingTerminal opens the calling process's console output device
// directly, bypassing stdout (which a Claude Code hook's harness captures
// rather than forwarding to the pane's PTY).
func openControllingTerminal() (*os.File, error) {
	return os.OpenFile("CONOUT$", os.O_WRONLY, 0)
}
