package engine

import (
	"context"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// DelayFor draws the delay before m's response (FR-010): 0 without a delay,
// the fixed delay, or a uniformly drawn value in [min, max] milliseconds,
// both bounds included (ADR-005).
func (s *Service) DelayFor(m Match) time.Duration {
	d := m.Mock.Delay()
	switch d.Kind() {
	case mock.DelayFixed:
		return time.Duration(d.MinMs()) * time.Millisecond
	case mock.DelayRange:
		ms := d.MinMs() + s.random.Int64N(d.MaxMs()-d.MinMs()+1)
		return time.Duration(ms) * time.Millisecond
	default:
		return 0
	}
}

// Wait waits d through the Sleeper. A zero or negative d returns nil at
// once. Otherwise it returns the Sleeper's result: nil once d has passed,
// or ctx.Err() when ctx ends first, for example because the client went
// away (FR-010).
func (s *Service) Wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	return s.sleeper.Sleep(ctx, d)
}
