package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/darkcarard/go-mock-server/internal/ports"
)

// RebuildIndex loads every mock of repo that is active at now into idx, in
// one Apply call (mock-engine ADR-004). The server calls it at startup,
// before it reports ready. On a repository error it applies nothing and
// returns the error wrapped.
func RebuildIndex(ctx context.Context, repo ports.MockRepository, idx ports.MockIndex, now time.Time) error {
	active, err := repo.List(ctx, ports.ListQuery{Now: now})
	if err != nil {
		return fmt.Errorf("rebuilding the mock index: %w", err)
	}
	if len(active) > 0 {
		idx.Apply(active...)
	}
	return nil
}
