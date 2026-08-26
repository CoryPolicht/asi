// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build windows

package remote

// isTTYImpl always allows the interactive prompt on Windows. os.ModeCharDevice
// detection is unreliable for the Windows console (os.Stdin.Stat() often
// doesn't report it as a char device even when attached to a real console),
// so this preserves the prior permissive behavior rather than risk false
// negatives that would silently skip the prompt.
func isTTYImpl() bool {
	return true
}
