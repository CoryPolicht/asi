// Package exec provides the schedule execution layer for the agent-skill-installer
// scheduler: dispatching type:command and type:agent schedules, running the
// headless Claude harness, inferring cadence via a planner agent, and resolving
// agent body text from the catalog.
//
// # Architecture
//
// The executor is the runtime heart of the scheduler daemon (D15).  It reads a
// schedule definition from the store, inspects its "type" field, and dispatches
// to either a subprocess command runner or the Claude harness.  Every run writes
// a health-check JSON record and a stdout/stderr capture so the daemon can
// diagnose failures without tailing live logs.
//
// # Layering
//
//	exec (this package)
//	  └── asihome (imported for log-dir and user-path resolution)
//
// The CommandRunner interface abstracts subprocess execution so tests can inject
// a fake without spawning real processes.
package exec
