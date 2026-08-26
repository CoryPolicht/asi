// Package store provides persistence for scheduled-agent definitions.
//
// Each schedule is one JSON file under the user-space store
// (~/.asi/schedules/<name>.json by default; override with ASI_HOME).
// The store lives in user space — not in the source checkout — so it is
// portable and cross-platform.
//
// Legacy compatibility: BEB_SCHEDULE_STORE is honoured for one release
// with a deprecation warning. ASI_HOME / the new ~/.asi/schedules default
// wins when set.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/corypolicht/asi/internal/asihome"
)

var nameRe = regexp.MustCompile(`[^a-z0-9-]+`)

// DefaultStoreDir returns the canonical user-space schedule store directory.
//
// Resolution order:
//
//  1. $BEB_SCHEDULE_STORE (deprecated — honoured for one release, warns).
//  2. $ASI_HOME/schedules when $ASI_HOME is set.
//  3. ~/.asi/schedules (default).
func DefaultStoreDir() string {
	// Legacy override: BEB_SCHEDULE_STORE — one-release compat shim.
	if legacy := os.Getenv("BEB_SCHEDULE_STORE"); legacy != "" {
		fmt.Fprintf(os.Stderr, "Warning: BEB_SCHEDULE_STORE is deprecated; set ASI_HOME instead.\n")
		return legacy
	}

	return asihome.SchedulesDir()
}

// NormalizeName lowercases, strips non-alphanumeric characters (replacing
// with hyphens), and trims leading/trailing hyphens.
func NormalizeName(name string) string {
	slug := nameRe.ReplaceAllString(strings.ToLower(name), "-")
	slug = strings.TrimFunc(slug, func(r rune) bool {
		return r == '-'
	})
	if slug == "" {
		slug = "schedule"
	}
	return slug
}

// Definition represents a schedule entry stored on disk.
type Definition struct {
	Name     string         `json:"name"`
	Kind     string         `json:"kind"`
	Schedule map[string]any `json:"schedule,omitempty"`
	Agent    string         `json:"agent,omitempty"`
	Prompt   string         `json:"prompt,omitempty"`
	Extra    map[string]any `json:"-"` // preserves unknown fields on round-trip
}

// Save writes a schedule definition keyed by its normalized name.
func Save(storeDir string, def Definition) (string, error) {
	if def.Name == "" {
		return "", fmt.Errorf("schedule definition missing name")
	}

	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		return "", fmt.Errorf("store: mkdir %s: %w", storeDir, err)
	}

	// Preserve unknown fields.
	extra := def.Extra
	if extra == nil {
		extra = make(map[string]any)
	}
	// Copy known fields into extra for round-trip preservation,
	// then marshal the combined map.
	combined := map[string]any{
		"name": NormalizeName(def.Name),
	}
	for k, v := range extra {
		if _, ok := combined[k]; !ok {
			combined[k] = v
		}
	}
	// Overwrite known struct fields.
	if def.Kind != "" {
		combined["kind"] = def.Kind
	}
	if def.Schedule != nil {
		combined["schedule"] = def.Schedule
	}
	if def.Agent != "" {
		combined["agent"] = def.Agent
	}
	if def.Prompt != "" {
		combined["prompt"] = def.Prompt
	}

	data, err := json.Marshal(combined)
	if err != nil {
		return "", fmt.Errorf("store: marshal definition: %w", err)
	}

	name := NormalizeName(def.Name)
	path := filepath.Join(storeDir, name+".json")
	if err := writeAtomic(path, data); err != nil {
		return "", err
	}
	return path, nil
}

// Load reads a schedule definition by name from the store directory.
func Load(storeDir, name string) (Definition, error) {
	name = NormalizeName(name)
	path := filepath.Join(storeDir, name+".json")

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Definition{}, fmt.Errorf("store: no schedule named %q in %s", name, storeDir)
		}
		return Definition{}, fmt.Errorf("store: read %s: %w", path, err)
	}

	var def Definition
	if err := json.Unmarshal(data, &def); err != nil {
		return Definition{}, fmt.Errorf("store: parse %s: %w", path, err)
	}
	return def, nil
}

// MarshalJSON serializes def with known fields and Extra keys merged in.
func (d Definition) MarshalJSON() ([]byte, error) {
	combined := map[string]any{
		"name": NormalizeName(d.Name),
	}
	if d.Kind != "" {
		combined["kind"] = d.Kind
	}
	if d.Schedule != nil {
		combined["schedule"] = d.Schedule
	}
	if d.Agent != "" {
		combined["agent"] = d.Agent
	}
	if d.Prompt != "" {
		combined["prompt"] = d.Prompt
	}
	// Merge Extra (preserves unknown fields on round-trip).
	if d.Extra != nil {
		for k, v := range d.Extra {
			if _, exists := combined[k]; !exists {
				combined[k] = v
			}
		}
	}
	return json.Marshal(combined)
}

// UnmarshalJSON deserializes known fields and captures unknown keys into Extra.
func (d *Definition) UnmarshalJSON(data []byte) error {
	// First, unmarshal into an anonymous map to capture everything.
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	def := Definition{}
	known := map[string]bool{"name": true, "kind": true, "schedule": true, "agent": true, "prompt": true}

	for k, v := range raw {
		if known[k] {
			switch k {
			case "name":
				def.Name = fmt.Sprintf("%v", v)
			case "kind":
				def.Kind = fmt.Sprintf("%v", v)
			case "schedule":
				if m, ok := v.(map[string]any); ok {
					def.Schedule = m
				}
			case "agent":
				def.Agent = fmt.Sprintf("%v", v)
			case "prompt":
				def.Prompt = fmt.Sprintf("%v", v)
			}
		} else {
			if def.Extra == nil {
				def.Extra = make(map[string]any)
			}
			def.Extra[k] = v
		}
	}
	*d = def
	return nil
}

// Delete removes a schedule definition by name.
// Returns true if a file was removed, false if it did not exist.
func Delete(storeDir, name string) (bool, error) {
	name = NormalizeName(name)
	path := filepath.Join(storeDir, name+".json")

	if _, err := os.Stat(path); os.IsNotExist(err) {
		return false, nil
	}

	if err := os.Remove(path); err != nil {
		return false, fmt.Errorf("store: delete %s: %w", path, err)
	}
	return true, nil
}

// ListAll returns all schedule definitions sorted by name.
func ListAll(storeDir string) ([]Definition, error) {
	entries, err := os.ReadDir(storeDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("store: read dir %s: %w", storeDir, err)
	}

	var defs []Definition
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(storeDir, entry.Name()))
		if err != nil {
			continue // skip unreadable files
		}

		var def Definition
		if err := json.Unmarshal(data, &def); err != nil {
			continue // skip malformed files
		}
		defs = append(defs, def)
	}

	// Sort by name.
	for i := 0; i < len(defs); i++ {
		for j := i + 1; j < len(defs); j++ {
			if defs[i].Name > defs[j].Name {
				defs[i], defs[j] = defs[j], defs[i]
			}
		}
	}

	return defs, nil
}

// writeAtomic writes data to path via a temp-file + os.Rename swap.
// The temp file lives in the same directory as the target to ensure
// the rename is a same-filesystem operation.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("store: mkdir %s: %w", dir, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("store: write temp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		// Swap failed — remove the temp file so no partial artifact remains.
		_ = os.Remove(tmp)
		return fmt.Errorf("store: rename %s -> %s: %w", tmp, path, err)
	}
	return nil
}
