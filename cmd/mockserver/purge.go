package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/darkcarard/go-mock-server/internal/application/admin"
)

// purger runs one purge pass; *admin.Service implements it.
type purger interface {
	Purge(ctx context.Context) (admin.PurgeResult, error)
}

// runPurgeLoop calls p.Purge every interval until ctx ends
// (embedded-storage FR-008).
func runPurgeLoop(ctx context.Context, p purger, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	purgeLoop(ctx, p, ticker.C, logger)
}

// purgeLoop runs a purge pass on every tick until ctx ends. A pass that
// removed something is logged as "purge pass" with the expired and deleted
// counts; a pass that removed nothing logs nothing (AC-024). A failed pass is
// logged at error level with the counts it reached, and the next tick tries
// again. A pass cut short by ctx is not logged.
func purgeLoop(ctx context.Context, p purger, ticks <-chan time.Time, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
		res, err := p.Purge(ctx)
		switch {
		case err != nil && ctx.Err() != nil:
			return
		case err != nil:
			logger.LogAttrs(ctx, slog.LevelError, "purge pass failed",
				slog.String("error", err.Error()),
				slog.Int("expired", res.Expired),
				slog.Int("deleted", res.Deleted))
		case res.Expired+res.Deleted > 0:
			logger.LogAttrs(ctx, slog.LevelInfo, "purge pass",
				slog.Int("expired", res.Expired),
				slog.Int("deleted", res.Deleted))
		}
	}
}
