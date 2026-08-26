// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build !windows

package remote

import "os"

// isTTYImpl reports whether os.Stdin is attached to a real character
// device (a terminal) rather than a pipe, redirect, or closed fd. Stdlib
// only — no golang.org/x/term dependency needed, since we only care about
// "is this an interactive terminal at all", not raw-mode/echo control.
func isTTYImpl() bool {
	stat, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return stat.Mode()&os.ModeCharDevice != 0
}
