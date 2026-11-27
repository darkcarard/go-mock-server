package clock

import (
	"context"
	"errors"
	"testing"
	"time"
)

// prompt bounds how long a cancelled or zero sleep may take in tests.
const prompt = time.Second

// covers: AC-038
func TestSleeper_ContextCancelledDuringLongSleep_ReturnsCanceledPromptly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Sleeper{}.Sleep(ctx, 30*time.Second) }()

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Sleep error = %v, want context.Canceled", err)
		}
	case <-time.After(prompt):
		t.Fatal("Sleep kept waiting after the context was cancelled")
	}
}

// covers: FR-010
func TestSleeper_AlreadyEndedContext_ReturnsContextErrorForAnyDuration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	for _, d := range []time.Duration{-time.Second, 0, 30 * time.Second} {
		if err := (Sleeper{}).Sleep(ctx, d); !errors.Is(err, context.Canceled) {
			t.Errorf("Sleep(%v) with an ended context = %v, want context.Canceled", d, err)
		}
	}
}

// covers: FR-010
func TestSleeper_ZeroOrNegativeDuration_ReturnsNilAtOnce(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Millisecond} {
		start := time.Now()
		if err := (Sleeper{}).Sleep(context.Background(), d); err != nil {
			t.Fatalf("Sleep(%v) = %v, want nil", d, err)
		}
		if elapsed := time.Since(start); elapsed > prompt {
			t.Fatalf("Sleep(%v) took %v", d, elapsed)
		}
	}
}

// covers: FR-010
func TestSleeper_ShortDuration_WaitsAtLeastThatLong(t *testing.T) {
	const d = 2 * time.Millisecond
	start := time.Now()

	if err := (Sleeper{}).Sleep(context.Background(), d); err != nil {
		t.Fatalf("Sleep = %v, want nil", err)
	}
	if elapsed := time.Since(start); elapsed < d {
		t.Fatalf("Sleep returned after %v, before %v", elapsed, d)
	}
}

// covers: FR-010
func TestSleeper_DeadlineExceeded_ReturnsDeadlineError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()

	if err := (Sleeper{}).Sleep(ctx, 30*time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Sleep error = %v, want context.DeadlineExceeded", err)
	}
}
