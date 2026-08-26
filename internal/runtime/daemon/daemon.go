// Package daemon implements the umbrella daemon loop: load all schedule
// definitions from the store, compute next-fire times via internal/runtime/trigger,
// sleep until the earliest, dispatch through internal/runtime/exec.RunDefinition,
// reload definitions on change, and handle context cancellation cleanly.
//
// Ported from installer/asi_runtime/daemon.py.
package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/corypolicht/asi/internal/asihome"
	"github.com/corypolicht/asi/internal/runtime/exec"
	"github.com/corypolicht/asi/internal/runtime/store"
	"github.com/corypolicht/asi/internal/runtime/trigger"
)

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

// Config carries the injectable seams and configuration for RunForever.
type Config struct {
	// StoreDir is the schedule store directory.  Resolved from
	// asihome.SchedulesDir() when empty.
	StoreDir string

	// StateDir is the runtime state directory (pidfile, heartbeat).
	// Resolved from asihome.StateDir() when empty.
	StateDir string

	// ReloadInterval is the hot-reload tick interval.  Default 5 s.
	ReloadInterval time.Duration

	// HeartbeatInterval is the health-file refresh interval.  Default 30 s.
	HeartbeatInterval time.Duration

	// Logger is the logger used by the daemon loop.  When nil a no-op
	// logger is used.
	Logger exec.Logger

	// ToTrigger converts a schedule block (map) to a cron.Schedule.
	// When nil, trigger.ToTrigger is used.
	ToTrigger func(map[string]any) (interface{ Next(time.Time) time.Time }, error)

	// RunDefinition runs a schedule definition.  When nil,
	// exec.RunDefinition is used.
	RunDefinition func(map[string]any, map[string]any, exec.Logger) int

	// Clock returns the current time.  When nil, time.Now is used.
	Clock func() time.Time

	// Sleep pauses for d.  When nil, time.Sleep is used.
	Sleep func(time.Duration)

	// Settings is the pre-loaded settings dict passed to RunDefinition.
	Settings map[string]any
}

// RunForever starts the umbrella daemon loop and blocks until ctx is cancelled.
//
// It:
//
//  1. Claims an atomic pidfile at <StateDir>/daemon.pid.
//  2. Loads all schedule definitions from the store.
//  3. Converts each definition with a "schedule" block to a cron trigger.
//  4. Finds the earliest next-fire time and sleeps until then.
//  5. On wake: reconciles jobs (add new, remove deleted, rebuilds full job set),
//     dispatches the due job, and repeats.
//  6. On ctx cancellation: writes final heartbeat, removes pidfile, returns 0.
//
// Returns 0 on clean shutdown, 1 if a live pidfile is found, 2 on error.
func RunForever(ctx context.Context, cfg Config) int {
	logger := cfg.Logger
	if logger == nil {
		logger = noOpLogger{}
	}

	toTrigger := cfg.ToTrigger
	if toTrigger == nil {
		toTrigger = func(m map[string]any) (interface{ Next(time.Time) time.Time }, error) {
			return trigger.ToTrigger(m)
		}
	}

	runDef := cfg.RunDefinition
	if runDef == nil {
		runDef = exec.RunDefinition
	}

	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}

	sleeper := cfg.Sleep
	if sleeper == nil {
		sleeper = time.Sleep
	}

	storeDir := cfg.StoreDir
	if storeDir == "" {
		storeDir = asihome.SchedulesDir()
	}

	stateDir := cfg.StateDir
	if stateDir == "" {
		stateDir = asihome.StateDir()
	}

	reloadInterval := cfg.ReloadInterval
	if reloadInterval <= 0 {
		reloadInterval = 5 * time.Second
	}

	heartbeatInterval := cfg.HeartbeatInterval
	if heartbeatInterval <= 0 {
		heartbeatInterval = 30 * time.Second
	}

	settings := cfg.Settings
	if settings == nil {
		settings = make(map[string]any)
	}

	// --- Atomic pidfile claim ---
	pidfile := filepath.Join(stateDir, "daemon.pid")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		logger.Error("pidfile_mkdir_failed", "", map[string]any{"error": err.Error()})
		return 2
	}

	pidfileFD, err := os.OpenFile(pidfile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		// File exists — check liveness.
		pid, alive, err := checkExistingPID(pidfile)
		if err != nil {
			logger.Error("pidfile_read_error", "", map[string]any{"error": err.Error()})
			return 2
		}
		if alive {
			logger.Error("daemon_already_running", "", map[string]any{"pid": pid})
			return 1
		}
		// Stale pidfile — remove and retry.
		_ = os.Remove(pidfile)
		pidfileFD, err = os.OpenFile(pidfile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			logger.Error("pidfile_create_failed", "", map[string]any{"error": err.Error()})
			return 2
		}
	}
	// Write our PID (checkExistingPID reads it back for liveness probes),
	// then close — the file itself is the exclusive lock.
	_, _ = fmt.Fprintf(pidfileFD, "%d", os.Getpid())
	_ = pidfileFD.Close()
	logger.Info("daemon_started", "", map[string]any{"pid": os.Getpid(), "pidfile": pidfile})

	// --- Initial load ---
	defs, err := store.ListAll(storeDir)
	if err != nil {
		logger.Error("store_read_failed", "", map[string]any{"error": err.Error()})
		return 2
	}

	jobs := reconcileJobs(defs, toTrigger, logger)
	if len(jobs) == 0 {
		logger.Info("no_schedule_definitions", "", nil)
	}

	// --- Initial heartbeat ---
	if err := writeHeartbeat(stateDir, len(jobs), logger); err != nil {
		logger.Error("heartbeat_failed", "", map[string]any{"error": err.Error()})
	}

	lastHeartbeat := clock()

	// --- Main loop ---
	for {
		select {
		case <-ctx.Done():
			logger.Info("daemon_shutdown", "", nil)
			_ = writeHeartbeat(stateDir, len(jobs), logger) // final heartbeat
			_ = os.Remove(pidfile)
			return 0
		default:
		}

		// Find earliest next-fire time and the job it belongs to. Both are
		// carried across the sleep below and used, unmodified, to decide
		// post-wake due-ness — see the dispatch comment further down for
		// why this value must not be recomputed via a second Next(now)
		// call after sleeping.
		now := clock()
		var earliest time.Time
		var earliestJob job
		var found bool
		for _, j := range jobs {
			next := j.trigger.Next(now)
			if !found || next.Before(earliest) {
				earliest = next
				earliestJob = j
				found = true
			}
		}

		if !found {
			// No jobs — sleep the full interval and reload.
			sleeper(reloadInterval)
			defs, err = store.ListAll(storeDir)
			if err != nil {
				logger.Error("store_read_failed", "", map[string]any{"error": err.Error()})
			} else {
				jobs = reconcileJobs(defs, toTrigger, logger)
			}
			continue
		}

		// Sleep until the earliest next-fire or the reload interval,
		// whichever comes first.
		sleepDuration := reloadInterval
		if earliest.Before(now.Add(reloadInterval)) {
			sleepDuration = earliest.Sub(now)
			if sleepDuration <= 0 {
				sleepDuration = time.Millisecond
			}
		}
		sleeper(sleepDuration)

		// Reload definitions.
		defs, err = store.ListAll(storeDir)
		if err != nil {
			logger.Error("store_read_failed", "", map[string]any{"error": err.Error()})
			continue
		}
		jobs = reconcileJobs(defs, toTrigger, logger)

		// Heartbeat.
		if clock().Sub(lastHeartbeat) >= heartbeatInterval {
			if err := writeHeartbeat(stateDir, len(jobs), logger); err != nil {
				logger.Error("heartbeat_failed", "", map[string]any{"error": err.Error()})
			}
			lastHeartbeat = clock()
		}

		// Dispatch the job that was earliest BEFORE the sleep, using the
		// pre-sleep fire time captured above. cron.Schedule.Next(t) always
		// returns a time strictly after t, so recomputing
		// earliestJob.trigger.Next(now) here to decide due-ness can never
		// be satisfied post-wake (now has already reached-or-passed the
		// fire time, so Next(now) always returns the FOLLOWING occurrence).
		// The pre-sleep earliest/earliestJob pair is the correct source of
		// truth for whether the intended occurrence is now due.
		if found && !earliest.After(clock()) {
			logger.Info("job_dispatch", "", map[string]any{"id": earliestJob.name})
			rc := runDef(earliestJob.defn, settings, logger)
			if rc != 0 {
				logger.Error("job_nonzero_exit", "", map[string]any{"id": earliestJob.name, "exit_code": rc})
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Internal types
// ---------------------------------------------------------------------------

type job struct {
	name    string
	defn    map[string]any
	trigger interface{ Next(time.Time) time.Time }
}

// ---------------------------------------------------------------------------
// Reconciler
// ---------------------------------------------------------------------------

func reconcileJobs(
	defs []store.Definition,
	toTrigger func(map[string]any) (interface{ Next(time.Time) time.Time }, error),
	logger exec.Logger,
) map[string]job {
	jobs := make(map[string]job)

	for _, def := range defs {
		name := def.Name
		if name == "" {
			continue
		}

		// Skip watcher-type definitions.
		if def.Kind == "watcher" {
			logger.Info("reconcile_skip_watcher", name, nil)
			continue
		}

		// Skip definitions without a schedule block.
		if def.Schedule == nil {
			logger.Info("reconcile_skip_no_schedule", name, nil)
			continue
		}

		// Build trigger.
		t, err := toTrigger(def.Schedule)
		if err != nil {
			logger.Error("trigger_build_failed", name, map[string]any{"error": err.Error()})
			continue
		}

		jobs[name] = job{
			name:    name,
			defn:    defToMap(def),
			trigger: t,
		}
	}

	return jobs
}

// ---------------------------------------------------------------------------
// Heartbeat
// ---------------------------------------------------------------------------

func writeHeartbeat(stateDir string, jobCount int, logger exec.Logger) error {
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}

	// Mirrors daemon.py's heartbeat record exactly — cross-version consumers
	// read daemon-health.json.
	record := map[string]any{
		"schema_version": 1,
		"updated_at":     time.Now().UTC().Format(time.RFC3339),
		"pid":            os.Getpid(),
		"job_count":      jobCount,
	}

	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(stateDir, "daemon-health.json"), data, 0o644)
}

// ---------------------------------------------------------------------------
// Pidfile helpers
// ---------------------------------------------------------------------------

func checkExistingPID(pidfile string) (int, bool, error) {
	data, err := os.ReadFile(pidfile)
	if err != nil {
		return 0, false, err
	}

	var pid int
	if _, err := fmt.Sscanf(string(data), "%d", &pid); err != nil {
		return 0, false, fmt.Errorf("invalid pidfile content: %w", err)
	}

	alive := isPIDAlive(pid)
	return pid, alive, nil
}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return isPIDAlivePlatform(pid)
}

// ---------------------------------------------------------------------------
// Definition -> map conversion
// ---------------------------------------------------------------------------

func defToMap(def store.Definition) map[string]any {
	m := map[string]any{
		"name":     def.Name,
		"kind":     def.Kind,
		"agent":    def.Agent,
		"prompt":   def.Prompt,
		"schedule": def.Schedule,
	}
	for k, v := range def.Extra {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	return m
}

// ---------------------------------------------------------------------------
// no-op logger
// ---------------------------------------------------------------------------

type noOpLogger struct{}

func (noOpLogger) Info(_, _ string, _ map[string]any)  {}
func (noOpLogger) Error(_, _ string, _ map[string]any) {}
