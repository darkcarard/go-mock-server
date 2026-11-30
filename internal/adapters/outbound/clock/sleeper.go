package clock

import (
	"context"
	"time"

	"github.com/darkcarard/go-mock-server/internal/ports"
)

// Sleeper is the system ports.Sleeper. It waits on a timer and stops the
// timer as soon as the context ends, so an abandoned delay releases its
// request at once (mock-engine FR-010, ADR-005). The zero value is ready to
// use.
type Sleeper struct{}

var _ ports.Sleeper = Sleeper{}

// Sleep waits for d, or returns ctx.Err() as soon as ctx ends. It returns
// ctx.Err() at once when ctx has already ended, whatever d is, and nil at
// once for a zero or negative d otherwise.
func (Sleeper) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
