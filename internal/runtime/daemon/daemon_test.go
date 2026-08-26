package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/corypolicht/asi/internal/runtime/exec"
	"github.com/corypolicht/asi/internal/runtime/store"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

// fakeTrigger returns a controllable next-fire time.
type fakeTrigger struct {
	next time.Time
}

func (f *fakeTrigger) Next(time.Time) time.Time {
	return f.next
}

// cronLikeTrigger mimics real cron.Schedule.Next semantics: Next(t) always
// returns a time STRICTLY AFTER t, walking forward on a fixed
// anchor+interval schedule. This is what exposes the daemon's post-sleep
// dispatch bug — unlike fakeTrigger (which ignores its argument and always
// returns the same fixed value, so a second Next(now) call post-sleep
// coincidentally still equals "now" and masks the bug), cronLikeTrigger
// returns the FOLLOWING occurrence when queried again at exactly the fire
// time, matching real cron.Schedule behavior.
type cronLikeTrigger struct {
	anchor   time.Time
	interval time.Duration
}

func (c *cronLikeTrigger) Next(t time.Time) time.Time {
	if t.Before(c.anchor) {
		return c.anchor
	}
	elapsed := t.Sub(c.anchor)
	n := elapsed/c.interval + 1
	return c.anchor.Add(time.Duration(n) * c.interval)
}

// fakeRunner captures definitions passed to RunDefinition.
type fakeRunner struct {
	calls []runCall
}

type runCall struct {
	name     string
	defn     map[string]any
	settings map[string]any
}

func (f *fakeRunner) RunDefinition(defn map[string]any, settings map[string]any, _ exec.Logger) int {
	name := "unknown"
	if n, ok := defn["name"].(string); ok {
		name = n
	}
	f.calls = append(f.calls, runCall{name: name, defn: defn, settings: settings})
	return 0
}

// fakeClock returns a controllable time.
type fakeClock struct {
	now time.Time
}

func (f *fakeClock) Tick(d time.Duration) {
	f.now = f.now.Add(d)
}

func (f *fakeClock) Now() time.Time {
	return f.now
}

// fakeSleeper records sleep durations and advances the linked fake clock so
// simulated time actually passes (otherwise the loop spins with time frozen).
type fakeSleeper struct {
	durations []time.Duration
	clock     *fakeClock
}

func (f *fakeSleeper) Sleep(d time.Duration) {
	f.durations = append(f.durations, d)
	if f.clock != nil {
		f.clock.Tick(d)
	}
}

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func writeDefJSON(t *testing.T, dir string, name, kind, agent, prompt string, schedule map[string]any) {
	t.Helper()
	def := store.Definition{
		Name:     name,
		Kind:     kind,
		Agent:    agent,
		Prompt:   prompt,
		Schedule: schedule,
		Extra:    make(map[string]any),
	}
	n := store.NormalizeName(name)
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, n+".json"), data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func setupDaemonDirs(t *testing.T, tmpDir string) string {
	t.Helper()
	stateDir := filepath.Join(tmpDir, "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pidfile := filepath.Join(stateDir, "daemon.pid")
	f, err := os.Create(pidfile)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("0")
	_ = f.Close()
	return stateDir
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestRunForever_nextFireSelection(t *testing.T) {
	// RunForever must compute next-fire time from triggers and sleep
	// until the earliest.
	t.Run("next-fire time from trigger", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Write a schedule definition.
		writeDefJSON(t, tmpDir, "test-schedule", "agent", "test-agent", "test prompt",
			map[string]any{"kind": "daily", "at": "08:00"})

		stateDir := setupDaemonDirs(t, tmpDir)

		fc := &fakeClock{now: time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)}
		fs := &fakeSleeper{clock: fc}
		fr := &fakeRunner{}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		rc := RunForever(ctx, Config{
			StoreDir:          tmpDir,
			StateDir:          stateDir,
			ReloadInterval:    100 * time.Millisecond,
			HeartbeatInterval: 10 * time.Second,
			Logger:            noOpLogger{},
			ToTrigger: func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
				return &fakeTrigger{next: fc.Now().Add(1 * time.Second)}, nil
			},
			RunDefinition: fr.RunDefinition,
			Clock:         fc.Now,
			Sleep:         fs.Sleep,
		})

		// The daemon should have slept at least once.
		if len(fs.durations) == 0 {
			t.Error("expected at least one sleep duration")
		}

		// Context timeout should cause clean shutdown.
		if rc != 0 {
			t.Errorf("expected exit code 0, got %d", rc)
		}
	})
}

func TestRunForever_dispatchOrdering(t *testing.T) {
	// RunForever must dispatch the job with the earliest next-fire time.
	t.Run("dispatches earliest job", func(t *testing.T) {
		tmpDir := t.TempDir()

		writeDefJSON(t, tmpDir, "early-job", "agent", "test-agent", "prompt 1",
			map[string]any{"kind": "daily", "at": "08:00"})
		writeDefJSON(t, tmpDir, "late-job", "agent", "test-agent", "prompt 2",
			map[string]any{"kind": "daily", "at": "14:00"})

		stateDir := setupDaemonDirs(t, tmpDir)

		fc := &fakeClock{now: time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)}
		fs := &fakeSleeper{clock: fc}
		fr := &fakeRunner{}

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		RunForever(ctx, Config{
			StoreDir:          tmpDir,
			StateDir:          stateDir,
			ReloadInterval:    100 * time.Millisecond,
			HeartbeatInterval: 10 * time.Second,
			Logger:            noOpLogger{},
			// ToTrigger receives the SCHEDULE block only (mirrors Python's
			// to_trigger(definition["schedule"])), so key on its "at" field.
			// Fire times are FIXED relative to the start instant — computing
			// them from fc.Now() here would push them forever into the future
			// because reconcileJobs re-invokes ToTrigger on every reload.
			ToTrigger: func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
				start := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
				if at, _ := m["at"].(string); at == "08:00" { // early-job
					return &fakeTrigger{next: start.Add(500 * time.Millisecond)}, nil
				}
				return &fakeTrigger{next: start.Add(2 * time.Second)}, nil
			},
			RunDefinition: fr.RunDefinition,
			Clock:         fc.Now,
			Sleep:         fs.Sleep,
		})

		// early-job should have been dispatched first.
		if len(fr.calls) == 0 {
			t.Fatal("expected at least one dispatch")
		}
		if fr.calls[0].name != "early-job" {
			t.Errorf("expected first dispatch to be early-job, got %s", fr.calls[0].name)
		}
	})
}

func TestRunForever_dispatchesDueJob(t *testing.T) {
	// CRITICAL regression test for the unreachable post-sleep dispatch gate.
	// cron.Schedule.Next(t) always returns a time strictly AFTER t, so
	// recomputing next := trigger.Next(now) post-sleep and gating dispatch
	// on !next.After(now) can never be true. A job whose trigger fires at T
	// must still be dispatched (runDef invoked) once the daemon wakes at or
	// after T. This test fails against the pre-fix code (zero calls).
	tmpDir := t.TempDir()

	writeDefJSON(t, tmpDir, "due-job", "agent", "test-agent", "prompt",
		map[string]any{"kind": "daily", "at": "08:00"})

	stateDir := setupDaemonDirs(t, tmpDir)

	start := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
	fc := &fakeClock{now: start}
	fs := &fakeSleeper{clock: fc}
	fr := &fakeRunner{}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	RunForever(ctx, Config{
		StoreDir:          tmpDir,
		StateDir:          stateDir,
		ReloadInterval:    100 * time.Millisecond,
		HeartbeatInterval: 10 * time.Second,
		Logger:            noOpLogger{},
		ToTrigger: func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
			return &cronLikeTrigger{anchor: start.Add(500 * time.Millisecond), interval: time.Hour}, nil
		},
		RunDefinition: fr.RunDefinition,
		Clock:         fc.Now,
		Sleep:         fs.Sleep,
	})

	if len(fr.calls) == 0 {
		t.Fatal("expected due-job to be dispatched once the daemon woke at/after its fire time, got 0 calls")
	}
	if fr.calls[0].name != "due-job" {
		t.Errorf("dispatched job = %q, want %q", fr.calls[0].name, "due-job")
	}
}

func TestRunForever_doesNotDispatchBeforeDue(t *testing.T) {
	// Edge case from the IP: reload-interval wakeups where no job is due
	// yet must not dispatch.
	tmpDir := t.TempDir()

	writeDefJSON(t, tmpDir, "future-job", "agent", "test-agent", "prompt",
		map[string]any{"kind": "daily", "at": "08:00"})

	stateDir := setupDaemonDirs(t, tmpDir)

	start := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
	fc := &fakeClock{now: start}
	fs := &fakeSleeper{clock: fc}
	fr := &fakeRunner{}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	RunForever(ctx, Config{
		StoreDir:          tmpDir,
		StateDir:          stateDir,
		ReloadInterval:    50 * time.Millisecond,
		HeartbeatInterval: 10 * time.Second,
		Logger:            noOpLogger{},
		ToTrigger: func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
			return &cronLikeTrigger{anchor: start.Add(1 * time.Hour), interval: time.Hour}, nil
		},
		RunDefinition: fr.RunDefinition,
		Clock:         fc.Now,
		Sleep:         fs.Sleep,
	})

	if len(fr.calls) != 0 {
		t.Errorf("expected no dispatch before due time, got %d calls", len(fr.calls))
	}
}

func TestRunForever_reloadOnChange(t *testing.T) {
	// When a definition is added to the store, RunForever should pick it
	// up on the next reload tick.
	t.Run("adds new definitions", func(t *testing.T) {
		tmpDir := t.TempDir()

		writeDefJSON(t, tmpDir, "initial", "agent", "test-agent", "prompt",
			map[string]any{"kind": "daily", "at": "08:00"})

		stateDir := setupDaemonDirs(t, tmpDir)

		fc := &fakeClock{now: time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)}
		fs := &fakeSleeper{clock: fc}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		RunForever(ctx, Config{
			StoreDir:          tmpDir,
			StateDir:          stateDir,
			ReloadInterval:    100 * time.Millisecond,
			HeartbeatInterval: 10 * time.Second,
			Logger:            noOpLogger{},
			ToTrigger: func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
				return &fakeTrigger{next: fc.Now().Add(200 * time.Millisecond)}, nil
			},
			RunDefinition: (&fakeRunner{}).RunDefinition,
			Clock:         fc.Now,
			Sleep:         fs.Sleep,
		})

		// The daemon should have reconciled at least once.
		if len(fs.durations) == 0 {
			t.Error("expected at least one sleep")
		}
	})
}

func TestRunForever_cancellation(t *testing.T) {
	// When the context is cancelled, RunForever should return 0 and
	// remove the pidfile.
	t.Run("clean shutdown on context cancel", func(t *testing.T) {
		tmpDir := t.TempDir()

		if err := os.MkdirAll(tmpDir, 0o755); err != nil {
			t.Fatal(err)
		}

		stateDir := setupDaemonDirs(t, tmpDir)
		pidfile := filepath.Join(stateDir, "daemon.pid")

		ctx, cancel := context.WithCancel(context.Background())

		done := make(chan int, 1)
		go func() {
			rc := RunForever(ctx, Config{
				StoreDir:          tmpDir,
				StateDir:          stateDir,
				ReloadInterval:    50 * time.Millisecond,
				HeartbeatInterval: 10 * time.Second,
				Logger:            noOpLogger{},
				ToTrigger: func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
					return nil, nil
				},
				RunDefinition: (&fakeRunner{}).RunDefinition,
				Clock:         time.Now,
				Sleep: func(d time.Duration) {
					if d > 100*time.Millisecond {
						d = 100 * time.Millisecond
					}
					time.Sleep(d)
				},
			})
			done <- rc
		}()

		// Cancel after a short delay.
		time.Sleep(100 * time.Millisecond)
		cancel()

		select {
		case rc := <-done:
			if rc != 0 {
				t.Errorf("expected exit code 0, got %d", rc)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("RunForever did not exit within 5s after cancel")
		}

		// Pidfile should be removed.
		if _, err := os.Stat(pidfile); err == nil {
			t.Error("pidfile should have been removed on shutdown")
		}
	})
}

func TestReconcileJobs_skipsWatcher(t *testing.T) {
	// reconcileJobs should skip definitions with kind == "watcher".
	tmpDir := t.TempDir()

	writeDefJSON(t, tmpDir, "watcher-job", "watcher", "test-agent", "test", nil)

	defs, err := store.ListAll(tmpDir)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}

	jobs := reconcileJobs(defs, func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
		return &fakeTrigger{}, nil
	}, noOpLogger{})

	if len(jobs) != 0 {
		t.Errorf("expected 0 jobs (watcher skipped), got %d: %v", len(jobs), jobs)
	}
}

func TestReconcileJobs_skipsNoSchedule(t *testing.T) {
	// reconcileJobs should skip definitions without a schedule block.
	tmpDir := t.TempDir()

	// Write a def without schedule by hand.
	n := store.NormalizeName("no-schedule")
	data := []byte(`{"name":"no-schedule","kind":"agent","agent":"test-agent","prompt":"test"}`)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, n+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	defs, err := store.ListAll(tmpDir)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}

	jobs := reconcileJobs(defs, func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
		return &fakeTrigger{}, nil
	}, noOpLogger{})

	if len(jobs) != 0 {
		t.Errorf("expected 0 jobs (no schedule skipped), got %d: %v", len(jobs), jobs)
	}
}

func TestWriteHeartbeat(t *testing.T) {
	// writeHeartbeat should create the health file.
	tmpDir := t.TempDir()

	err := writeHeartbeat(tmpDir, 0, noOpLogger{})
	if err != nil {
		t.Fatalf("writeHeartbeat: %v", err)
	}

	healthPath := filepath.Join(tmpDir, "daemon-health.json")
	if _, err := os.Stat(healthPath); err != nil {
		t.Errorf("health file not created: %v", err)
	}
}

func TestConfigureLogging_createsLogDir(t *testing.T) {
	// ConfigureLogging should create the log directory.
	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")

	logger, err := ConfigureLogging("INFO", logDir, 7)
	if err != nil {
		t.Fatalf("ConfigureLogging: %v", err)
	}
	// Release scheduler.jsonl so TempDir cleanup works on Windows.
	if closer, ok := logger.(interface{ Close() error }); ok {
		defer func() { _ = closer.Close() }()
	}

	if _, err := os.Stat(logDir); err != nil {
		t.Errorf("log dir not created: %v", err)
	}

	if logger == nil {
		t.Error("expected non-nil logger")
	}
}
