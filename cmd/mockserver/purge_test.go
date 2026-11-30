package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/application/admin"
)

// pass is the outcome of one fake purge pass.
type pass struct {
	res admin.PurgeResult
	err error
}

// fakePurger returns its passes in order, then empty passes, and counts the
// calls.
type fakePurger struct {
	mu     sync.Mutex
	passes []pass
	calls  int
}

func (p *fakePurger) Purge(context.Context) (admin.PurgeResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if len(p.passes) == 0 {
		return admin.PurgeResult{}, nil
	}
	next := p.passes[0]
	p.passes = p.passes[1:]
	return next.res, next.err
}

func (p *fakePurger) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// runTicks runs purgeLoop over p for n ticks, then stops it and returns
// every log record. The ticks channel is unbuffered, so each send waits for
// the previous pass to finish, and the loop finishes the last pass before
// it sees the cancellation.
func runTicks(t *testing.T, p purger, n int) []map[string]any {
	t.Helper()
	var logs lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	ticks := make(chan time.Time)
	done := make(chan struct{})
	go func() {
		defer close(done)
		purgeLoop(ctx, p, ticks, slog.New(slog.NewJSONHandler(&logs, nil)))
	}()
	for range n {
		ticks <- time.Now()
	}
	cancel()
	<-done
	var recs []map[string]any
	for line := range strings.Lines(logs.String()) {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		recs = append(recs, rec)
	}
	return recs
}

// covers: FR-008, AC-021
func TestPurgeLoop_PassRemovedMocks_LogsCounts(t *testing.T) {
	p := &fakePurger{passes: []pass{{res: admin.PurgeResult{Expired: 3, Deleted: 2}}}}

	recs := runTicks(t, p, 1)

	if len(recs) != 1 {
		t.Fatalf("log records = %v, want one", recs)
	}
	rec := recs[0]
	if rec["msg"] != "purge pass" || rec["level"] != "INFO" || rec["expired"] != float64(3) || rec["deleted"] != float64(2) {
		t.Fatalf("record = %v, want an INFO purge pass with 3 expired and 2 deleted", rec)
	}
}

// covers: FR-008, AC-024
func TestPurgeLoop_NothingRemoved_LogsNothing(t *testing.T) {
	p := &fakePurger{}

	recs := runTicks(t, p, 3)

	if len(recs) != 0 {
		t.Fatalf("log records = %v, want none", recs)
	}
	if n := p.callCount(); n != 3 {
		t.Fatalf("Purge calls = %d, want one per tick (3)", n)
	}
}

// covers: FR-008
func TestPurgeLoop_PassFails_LoggedAsErrorAndNextTickRetries(t *testing.T) {
	p := &fakePurger{passes: []pass{
		{res: admin.PurgeResult{Expired: 1000}, err: errors.New("disk full")},
		{res: admin.PurgeResult{Expired: 5}},
	}}

	recs := runTicks(t, p, 2)

	if len(recs) != 2 {
		t.Fatalf("log records = %v, want the failure and the retry", recs)
	}
	if f := recs[0]; f["level"] != "ERROR" || f["msg"] != "purge pass failed" || f["error"] != "disk full" || f["expired"] != float64(1000) {
		t.Fatalf("failure record = %v, want an ERROR with the cause and the counts so far", f)
	}
	if r := recs[1]; r["msg"] != "purge pass" || r["expired"] != float64(5) {
		t.Fatalf("retry record = %v, want a purge pass with 5 expired", r)
	}
}

// cancelledPurger blocks until ctx ends and then fails with its error, like
// a pass cut short by shutdown.
type cancelledPurger struct{ started chan struct{} }

func (p cancelledPurger) Purge(ctx context.Context) (admin.PurgeResult, error) {
	close(p.started)
	<-ctx.Done()
	return admin.PurgeResult{Expired: 1}, ctx.Err()
}

// covers: FR-008
func TestPurgeLoop_CancelledDuringPass_StopsWithoutLogging(t *testing.T) {
	var logs lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	p := cancelledPurger{started: make(chan struct{})}
	ticks := make(chan time.Time, 1)
	ticks <- time.Now()
	done := make(chan struct{})
	go func() {
		defer close(done)
		purgeLoop(ctx, p, ticks, slog.New(slog.NewJSONHandler(&logs, nil)))
	}()
	<-p.started

	cancel()

	<-done
	if out := logs.String(); out != "" {
		t.Fatalf("logs = %s, want nothing for a pass cut short by shutdown", out)
	}
}

// covers: FR-008
func TestPurgeLoop_NoTick_NoPass(t *testing.T) {
	p := &fakePurger{}

	runTicks(t, p, 0)

	if n := p.callCount(); n != 0 {
		t.Fatalf("Purge calls = %d before any tick, want 0", n)
	}
}
