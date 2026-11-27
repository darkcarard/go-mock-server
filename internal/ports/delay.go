package ports

import (
	"context"
	"time"
)

// Sleeper waits before a delayed response is sent (mock-engine FR-010,
// ADR-005). The Data Plane never calls time.Sleep directly, so tests can
// observe requested delays without waiting.
type Sleeper interface {
	// Sleep waits for d and returns nil, or returns ctx.Err() as soon as ctx
	// ends first. A zero or negative d returns nil at once unless ctx has
	// already ended.
	Sleep(ctx context.Context, d time.Duration) error
}

// Random draws the random numbers of range delays (mock-engine ADR-005).
// Implementations are safe for concurrent use.
type Random interface {
	// Int64N returns a uniformly distributed value in [0, n). n must be
	// positive.
	Int64N(n int64) int64
}
