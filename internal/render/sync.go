package render

// sync.go — thin re-export layer for sync orchestration.
//
// The actual sync implementations (SyncTarget, SyncTargets, RunSync) live
// in render.go.  This file provides documentation and a stable API surface
// for callers that import the render package and expect sync functions
// from a dedicated sync.go file.
//
// Import graph: internal/render imports internal/catalog (category loading).
// Leaf packages (fsutil, msg, config, asihome) import nothing but stdlib.
