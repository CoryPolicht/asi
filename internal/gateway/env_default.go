// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build !windows

package gateway

import "os"

// SysEnv reads/writes process-level environment variables on non-Windows.
type SysEnv struct{}

// Get returns the process environment variable named name.
func (SysEnv) Get(name string) string {
	return os.Getenv(name)
}

// Set writes name=value to the process environment.
func (SysEnv) Set(name, value string) {
	_ = os.Setenv(name, value)
}

// Delete removes name from the process environment.
func (SysEnv) Delete(name string) {
	_ = os.Unsetenv(name)
}

// defaultUserEnv returns the default UserEnv implementation for non-Windows
// platforms (process env; there is no persistent user-env store to write).
func defaultUserEnv() UserEnv {
	return SysEnv{}
}
