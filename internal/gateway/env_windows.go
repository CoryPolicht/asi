// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

//go:build windows

package gateway

import (
	"golang.org/x/sys/windows/registry"
	"os"
)

// RegistryEnv reads/writes Windows user environment variables via the
// registry. Its Get/Set/Delete semantics mirror the Python UserEnv class
// which falls through to os.environ when the registry is unavailable.
type RegistryEnv struct{}

// Get returns the user-level environment variable named name.
// Falls back to os.Getenv on registry errors.
func (RegistryEnv) Get(name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return os.Getenv(name)
	}
	defer k.Close()
	value, _, err := k.GetStringValue(name)
	if err != nil {
		return os.Getenv(name)
	}
	return value
}

// Set writes name=value to the Windows user environment registry key
// and also to os.Setenv so the current process sees it immediately.
func (RegistryEnv) Set(name, value string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE)
	if err == nil {
		defer k.Close()
		_ = k.SetStringValue(name, value)
	}
	os.Setenv(name, value)
}

// Delete removes name from the Windows user environment registry key
// and from os.Environ. Silently ignores missing keys.
func (RegistryEnv) Delete(name string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE)
	if err == nil {
		defer k.Close()
		_ = k.DeleteValue(name)
	}
	os.Unsetenv(name)
}

// defaultUserEnv returns the default UserEnv implementation for Windows.
func defaultUserEnv() UserEnv {
	return &RegistryEnv{}
}
