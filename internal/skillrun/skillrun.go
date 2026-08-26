// Package skillrun is a registry and dispatcher for native (Go) skill actions invoked via
// `asi run <skill-id>[:<action>]`. It supersedes the earlier Python-subprocess distribution
// design (IP-D): actions are compiled into the binary and registered from each skill
// sub-package's init(), so a dispatched session needs no external interpreter.
//
// Resolution semantics (per IP-D): a skill with exactly one registered action may be invoked
// without naming it (`asi run <skill-id>`); a skill with several requires `:<action>`.
package skillrun

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

// HandlerFunc is a single native skill action. It receives the forwarded CLI args (everything
// after the skill/action selector), a stdin reader, and a stdout writer, and returns an error
// on failure. Handlers must not call os.Exit — the caller maps the error to an exit code:
// a plain error maps to 1; an *ExitError selects the code explicitly.
type HandlerFunc func(args []string, stdin io.Reader, stdout io.Writer) error

// ExitError is returned by a handler to request a specific process exit code instead of the
// generic failure code 1 — e.g. the 0/1/2 contracts the vault-tooling scripts carried
// (0 = success, 1 = reportable condition, 2 = error). Code 0 means success. The CLI exits
// with the code without printing further diagnostics: handlers returning a non-zero ExitError
// are expected to have written their own message to stdout/stderr first.
type ExitError struct {
	Code int
}

// Error implements error. The text mirrors exec.ExitError and exists for test assertions and
// logs; the CLI does not print it.
func (e *ExitError) Error() string {
	return fmt.Sprintf("exit status %d", e.Code)
}

// Entry is a registered (skill, action) pair, returned by List for `asi run --list`.
type Entry struct {
	SkillID string
	Action  string
}

// Registry holds native skill actions keyed by skill id then action name. The zero value is
// not usable; construct with NewRegistry. It is safe for concurrent use.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]map[string]HandlerFunc
}

// NewRegistry returns an empty registry. Tests construct isolated registries; production code
// uses the package-level default via Register/Dispatch/List.
func NewRegistry() *Registry {
	return &Registry{entries: map[string]map[string]HandlerFunc{}}
}

// Register adds an action for a skill. It panics on an empty id/action, a nil handler, or a
// duplicate (skillID, action): registrations are fixed at compile time via init(), so any of
// these is a programming error that should fail loudly at startup rather than silently.
func (r *Registry) Register(skillID, action string, fn HandlerFunc) {
	if skillID == "" || action == "" {
		panic("skillrun.Register: skillID and action must be non-empty")
	}
	if fn == nil {
		panic(fmt.Sprintf("skillrun.Register: nil handler for %s:%s", skillID, action))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries[skillID] == nil {
		r.entries[skillID] = map[string]HandlerFunc{}
	}
	if _, dup := r.entries[skillID][action]; dup {
		panic(fmt.Sprintf("skillrun.Register: duplicate action %s:%s", skillID, action))
	}
	r.entries[skillID][action] = fn
}

// Dispatch resolves the action for skillID and runs it. When action is empty and the skill has
// exactly one registered action, that action is used; when the skill has several, an error
// listing them is returned.
func (r *Registry) Dispatch(skillID, action string, args []string, stdin io.Reader, stdout io.Writer) error {
	r.mu.RLock()
	fn, resolved, err := r.resolve(skillID, action)
	r.mu.RUnlock()
	if err != nil {
		return err
	}
	_ = resolved
	return fn(args, stdin, stdout)
}

// List returns every registered entry, sorted by skill id then action, for `asi run --list`.
func (r *Registry) List() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Entry
	for skillID, actions := range r.entries {
		for action := range actions {
			out = append(out, Entry{SkillID: skillID, Action: action})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SkillID != out[j].SkillID {
			return out[i].SkillID < out[j].SkillID
		}
		return out[i].Action < out[j].Action
	})
	return out
}

// resolve picks the handler for (skillID, action). Caller must hold at least a read lock.
func (r *Registry) resolve(skillID, action string) (HandlerFunc, string, error) {
	actions := r.entries[skillID]
	if len(actions) == 0 {
		return nil, "", fmt.Errorf("no registered actions for skill %q", skillID)
	}
	if action != "" {
		fn, ok := actions[action]
		if !ok {
			return nil, "", fmt.Errorf("skill %q has no action %q (have: %s)", skillID, action, strings.Join(sortedKeys(actions), ", "))
		}
		return fn, action, nil
	}
	if len(actions) == 1 {
		for a, fn := range actions {
			return fn, a, nil
		}
	}
	return nil, "", fmt.Errorf("skill %q has multiple actions; specify one of: %s", skillID, strings.Join(sortedKeys(actions), ", "))
}

func sortedKeys(actions map[string]HandlerFunc) []string {
	out := make([]string, 0, len(actions))
	for a := range actions {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// defaultRegistry backs the package-level Register/Dispatch/List, populated from skill
// sub-package init() functions.
var defaultRegistry = NewRegistry()

// Register adds an action to the default registry. Call from a skill sub-package's init().
func Register(skillID, action string, fn HandlerFunc) {
	defaultRegistry.Register(skillID, action, fn)
}

// Dispatch runs an action from the default registry.
func Dispatch(skillID, action string, args []string, stdin io.Reader, stdout io.Writer) error {
	return defaultRegistry.Dispatch(skillID, action, args, stdin, stdout)
}

// List returns the default registry's entries.
func List() []Entry {
	return defaultRegistry.List()
}
