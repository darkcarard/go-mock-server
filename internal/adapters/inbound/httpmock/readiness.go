package httpmock

import "sync/atomic"

// Readiness tells /_mockserver/readyz whether the server is ready: both
// listeners accept requests and the mock index is loaded (FR-013). The
// entrypoint sets it once it is, and clears it when shutdown begins
// (mock-engine ADR-007). The zero value is not ready. It is safe for
// concurrent use.
type Readiness struct {
	ready atomic.Bool
}

// Set records whether the server is ready.
func (r *Readiness) Set(ready bool) { r.ready.Store(ready) }

// Ready reports whether the server is ready. A nil Readiness is never
// ready.
func (r *Readiness) Ready() bool { return r != nil && r.ready.Load() }
