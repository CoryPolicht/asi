// Package worktasks implements the work-tasks skill: lightweight, file-backed task management
// for in-session work tracking. Tasks use the same frontmatter schema as vault tasks
// (category, priority, project, tags) so both systems stay legible together.
//
// Persistence defaults to ~/.asi/skills/work-tasks/tasks.json; override via the
// ASI_WORK_TASKS_STORE environment variable (used by tests to avoid the real file).
package worktasks

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/corypolicht/asi/internal/asihome"
	"github.com/corypolicht/asi/internal/skillrun"
)

const skillID = "work-tasks"

func init() {
	skillrun.Register(skillID, "create", runCreate)
	skillrun.Register(skillID, "list", runList)
	skillrun.Register(skillID, "update", runUpdate)
}

// ── Data model ───────────────────────────────────────────────────────────

// Task mirrors the vault task frontmatter schema: category, priority, project, tags, status.
type Task struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Priority string   `json:"priority"`
	Project  string   `json:"project"`
	Status   string   `json:"status"`
	Tags     []string `json:"tags,omitempty"`
	Due      string   `json:"due,omitempty"` // YYYY-MM-DD or empty
}

// Store is a file-backed task store. The zero value is not usable; use NewStore.
type Store struct {
	path  string
	tasks map[string]Task // keyed by ID
}

// NewStore returns a Store reading from path. If path does not exist the store starts empty.
func NewStore(path string) *Store {
	s := &Store{path: path, tasks: make(map[string]Task)}
	_ = s.load()
	return s
}

// LoadPath returns the effective store path, honouring ASI_WORK_TASKS_STORE for tests.
func LoadPath() string {
	if override := os.Getenv("ASI_WORK_TASKS_STORE"); override != "" {
		return override
	}
	return filepath.Join(asihome.Home(), "skills", "work-tasks", "tasks.json")
}

// All returns every task in the store.
func (s *Store) All() []Task {
	out := make([]Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, t)
	}
	return out
}

// Get returns the task with the given ID, or (nil, false) if not found.
func (s *Store) Get(id string) (*Task, bool) {
	t, ok := s.tasks[id]
	if !ok {
		return nil, false
	}
	return &t, true
}

// Add inserts a task. If a task with the same ID already exists Add returns a warning
// message (not an error) so the caller can inform the user without aborting.
func (s *Store) Add(t Task) string {
	if _, exists := s.tasks[t.ID]; exists {
		return fmt.Sprintf("WARN: task %q already exists — not overwritten", t.ID)
	}
	s.tasks[t.ID] = t
	return ""
}

// UpdateStatus transitions a task's status, returning an error if the transition is invalid.
// Valid transitions: backlog -> in-progress -> done.
func (s *Store) UpdateStatus(id, status string) error {
	t, ok := s.tasks[id]
	if !ok {
		return fmt.Errorf("task %q not found", id)
	}
	if err := validTransition(t.Status, status); err != nil {
		return err
	}
	t.Status = status
	s.tasks[id] = t
	return nil
}

// Save writes the store to disk (creating parent dirs as needed).
func (s *Store) Save() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("work-tasks: create store dir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(s.tasks, "", "  ")
	if err != nil {
		return fmt.Errorf("work-tasks: marshal tasks: %w", err)
	}
	return os.WriteFile(s.path, data, 0o644)
}

// load reads the store file from disk. If the file is missing or empty the store starts fresh.
func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, &s.tasks)
}

// ── create action ────────────────────────────────────────────────────────

func runCreate(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := parseCreate(args)
	if err != nil {
		return err
	}
	store := NewStore(LoadPath())
	task := Task{
		ID:       generateID(parsed.title),
		Title:    parsed.title,
		Category: parsed.category,
		Priority: parsed.priority,
		Project:  parsed.project,
		Status:   "backlog",
		Tags:     parsed.tags,
		Due:      parsed.due,
	}
	warn := store.Add(task)
	if err := store.Save(); err != nil {
		return err
	}
	// On collision nothing was created — the existing task is left untouched.
	// Saying "Created" here would contradict the warning on the next line and
	// misreport what happened to the store.
	if warn != "" {
		_, _ = fmt.Fprintln(stdout, warn)
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "Created task %q: %s\n", task.ID, task.Title)
	return nil
}

type createArgs struct {
	title    string
	category string
	priority string
	project  string
	tags     []string
	due      string
}

func parseCreate(args []string) (createArgs, error) {
	var parsed createArgs
	var tags []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--title":
			if i+1 >= len(args) {
				return createArgs{}, fmt.Errorf("create: --title requires a value")
			}
			parsed.title = args[i+1]
			i++
		case "--category":
			if i+1 >= len(args) {
				return createArgs{}, fmt.Errorf("create: --category requires a value")
			}
			parsed.category = args[i+1]
			i++
		case "--priority":
			if i+1 >= len(args) {
				return createArgs{}, fmt.Errorf("create: --priority requires a value")
			}
			parsed.priority = args[i+1]
			i++
		case "--project":
			if i+1 >= len(args) {
				return createArgs{}, fmt.Errorf("create: --project requires a value")
			}
			parsed.project = args[i+1]
			i++
		case "--tags":
			if i+1 >= len(args) {
				return createArgs{}, fmt.Errorf("create: --tags requires a value (comma-separated)")
			}
			tags = splitTags(args[i+1])
			i++
		case "--due":
			if i+1 >= len(args) {
				return createArgs{}, fmt.Errorf("create: --due requires a value (YYYY-MM-DD)")
			}
			parsed.due = args[i+1]
			i++
		default:
			return createArgs{}, fmt.Errorf("create: unknown argument %q", args[i])
		}
	}
	if parsed.title == "" {
		return createArgs{}, fmt.Errorf("create: --title is required")
	}
	if tags != nil {
		parsed.tags = tags
	}
	return parsed, nil
}

// ── list action ──────────────────────────────────────────────────────────

type listArgs struct {
	category string
	priority string
	project  string
	status   string
}

func parseList(args []string) (listArgs, error) {
	var parsed listArgs
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--category":
			if i+1 >= len(args) {
				return listArgs{}, fmt.Errorf("list: --category requires a value")
			}
			parsed.category = args[i+1]
			i++
		case "--priority":
			if i+1 >= len(args) {
				return listArgs{}, fmt.Errorf("list: --priority requires a value")
			}
			parsed.priority = args[i+1]
			i++
		case "--project":
			if i+1 >= len(args) {
				return listArgs{}, fmt.Errorf("list: --project requires a value")
			}
			parsed.project = args[i+1]
			i++
		case "--status":
			if i+1 >= len(args) {
				return listArgs{}, fmt.Errorf("list: --status requires a value")
			}
			parsed.status = args[i+1]
			i++
		default:
			return listArgs{}, fmt.Errorf("list: unknown argument %q", args[i])
		}
	}
	return parsed, nil
}

func runList(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := parseList(args)
	if err != nil {
		return err
	}
	store := NewStore(LoadPath())
	matches := filterTasks(store.All(), parsed.category, parsed.priority, parsed.project, parsed.status)
	if len(matches) == 0 {
		_, _ = fmt.Fprintln(stdout, "No tasks found.")
		return nil
	}
	for _, t := range matches {
		_, _ = fmt.Fprintf(stdout, "%s [%s] %s", statusLine(t), t.Priority, t.Title)
		if t.Project != "" {
			_, _ = fmt.Fprintf(stdout, " (%s)", t.Project)
		}
		if len(t.Tags) > 0 {
			_, _ = fmt.Fprintf(stdout, " #%s", strings.Join(t.Tags, " #"))
		}
		if t.Due != "" {
			_, _ = fmt.Fprintf(stdout, " due:%s", t.Due)
		}
		_, _ = fmt.Fprintln(stdout)
	}
	return nil
}

func statusLine(t Task) string {
	switch t.Status {
	case "backlog":
		return "[ ]"
	case "in-progress":
		return "[~]"
	case "done":
		return "[x]"
	default:
		return "[?]"
	}
}

func filterTasks(tasks []Task, category, priority, project, status string) []Task {
	if category == "" && priority == "" && project == "" && status == "" {
		return tasks
	}
	var out []Task
	for _, t := range tasks {
		if category != "" && t.Category != category {
			continue
		}
		if priority != "" && t.Priority != priority {
			continue
		}
		if project != "" && t.Project != project {
			continue
		}
		if status != "" && t.Status != status {
			continue
		}
		out = append(out, t)
	}
	return out
}

// ── update action ────────────────────────────────────────────────────────

type updateArgs struct {
	id     string
	status string
}

func parseUpdate(args []string) (updateArgs, error) {
	var parsed updateArgs
	var positional []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--status":
			if i+1 >= len(args) {
				return updateArgs{}, fmt.Errorf("update: --status requires a value")
			}
			parsed.status = args[i+1]
			i++
		default:
			positional = append(positional, args[i])
		}
	}
	if len(positional) == 0 {
		return updateArgs{}, fmt.Errorf("update: task id is required (positional argument)")
	}
	if parsed.status == "" {
		return updateArgs{}, fmt.Errorf("update: --status is required")
	}
	parsed.id = positional[0]
	return parsed, nil
}

func runUpdate(args []string, _ io.Reader, stdout io.Writer) error {
	parsed, err := parseUpdate(args)
	if err != nil {
		return err
	}
	store := NewStore(LoadPath())
	if err := store.UpdateStatus(parsed.id, parsed.status); err != nil {
		return err
	}
	if err := store.Save(); err != nil {
		return err
	}
	t, _ := store.Get(parsed.id)
	_, _ = fmt.Fprintf(stdout, "Updated task %q to %s\n", t.ID, parsed.status)
	return nil
}

// ── helpers ──────────────────────────────────────────────────────────────

func splitTags(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// validTransition checks that from->to is an allowed state change.
func validTransition(from, to string) error {
	ok := map[string][]string{
		"":            {"backlog"},       // uninitialized / new
		"backlog":     {"in-progress"},  // vault uses "backlog" as initial
		"in-progress": {"done"},
		"done":        {}, // done is terminal
	}
	for _, okTo := range ok[from] {
		if okTo == to {
			return nil
		}
	}
	return fmt.Errorf("invalid status transition %q -> %q (allowed: %v)", from, to, ok[from])
}

// generateID slugifies the title into a store-safe key.
func generateID(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = nonAlphaNumRE.ReplaceAllString(s, "-")
	s = collapseHyphens.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "untitled"
	}
	return s
}

var (
	nonAlphaNumRE   = regexp.MustCompile(`[^a-z0-9]+`)
	collapseHyphens = regexp.MustCompile(`-{2,}`)
)
