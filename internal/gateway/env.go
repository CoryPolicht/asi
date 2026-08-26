// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

// UserEnv is the seam for reading/writing persistent user environment
// variables. Implementations include RegistryEnv (Windows, build-tagged)
// and MemoryEnv (in-memory, for tests and non-Windows).
type UserEnv interface {
	Get(name string) string
	Set(name, value string)
	Delete(name string)
}

// MemoryEnv is a test helper: an in-memory persistent environment store.
type MemoryEnv struct {
	values map[string]string
}

// NewMemoryEnv creates a MemoryEnv optionally seeded with initial values.
func NewMemoryEnv(initial map[string]string) *MemoryEnv {
	if initial == nil {
		initial = make(map[string]string)
	}
	return &MemoryEnv{values: initial}
}

// Get returns the value for name from the in-memory store.
func (m *MemoryEnv) Get(name string) string {
	return m.values[name]
}

// Set stores name=value in the in-memory store.
func (m *MemoryEnv) Set(name, value string) {
	m.values[name] = value
}

// Delete removes name from the in-memory store.
func (m *MemoryEnv) Delete(name string) {
	delete(m.values, name)
}

// Values returns a copy of the underlying map (for test assertions).
func (m *MemoryEnv) Values() map[string]string {
	out := make(map[string]string, len(m.values))
	for k, v := range m.values {
		out[k] = v
	}
	return out
}
