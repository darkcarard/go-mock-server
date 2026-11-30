package admin

import (
	"context"
	"fmt"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// purgeBatch is the most mocks one purge batch removes while holding the
// write mutex (embedded-storage ADR-006).
const purgeBatch = 1000

// PurgeResult counts the mocks one purge pass removed.
type PurgeResult struct {
	// Expired counts mocks past their own expiry, whether or not they were
	// also deleted.
	Expired int
	// Deleted counts deleted mocks past their purge time that had not
	// expired.
	Deleted int
}

// Purge removes every purgeable mock (mock.Mock.Purgeable) from storage and
// from the routing index, in batches of up to 1,000. Each batch takes the
// write mutex, reads the clock, removes the batch from the repository and
// then its IDs from the index, and releases the mutex, so Admin writes
// interleave with a long pass and a mock restored before its purge time is
// never removed (embedded-storage ADR-006). It stops at the first error and
// returns the counts so far with it; the batches already removed stay
// removed.
func (s *Service) Purge(ctx context.Context) (PurgeResult, error) {
	var res PurgeResult
	for {
		n, err := s.purgeBatch(ctx, &res)
		if err != nil {
			return res, err
		}
		if n < purgeBatch {
			return res, nil
		}
	}
}

// purgeBatch removes one batch under the write mutex, adds it to res and
// returns how many mocks it removed.
func (s *Service) purgeBatch(ctx context.Context, res *PurgeResult) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := s.clock.Now()
	removed, err := s.repo.Purge(ctx, now, purgeBatch)
	if err != nil {
		return 0, fmt.Errorf("purging mocks: %w", err)
	}
	if len(removed) == 0 {
		return 0, nil
	}
	if s.index != nil {
		ids := make([]mock.ID, len(removed))
		for i, m := range removed {
			ids[i] = m.ID()
		}
		s.index.Remove(ids...)
	}
	for _, m := range removed {
		if expired(m, now) {
			res.Expired++
		} else {
			res.Deleted++
		}
	}
	return len(removed), nil
}

// expired reports whether m is past its own expiry at now.
func expired(m *mock.Mock, now time.Time) bool {
	exp, ok := m.ExpiresAt()
	return ok && !now.Before(exp)
}
