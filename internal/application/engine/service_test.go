package engine

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

func request(ns, method, path string) mock.Request {
	return mock.Request{
		Namespace: mock.Namespace(ns),
		Method:    mock.Method(method),
		Segments:  mock.NormalizeRequestPath(path),
	}
}

// covers: AC-016
func TestResolve_StaticAndParameterPaths_StaticWinsOnlyWhereItMatches(t *testing.T) {
	me := newMock(t, "00000000-0000-4000-8000-000000000001", getDef("/users/me", "me"), t0)
	byID := newMock(t, "00000000-0000-4000-8000-000000000002", getDef("/users/{id}", "id"), t0)
	svc := newTestService(newFakeIndex(byID, me), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})

	tests := []struct {
		path   string
		want   *mock.Mock
		params mock.Params
	}{
		{"/users/me", me, mock.Params{}},
		{"/users/7", byID, mock.Params{"id": "7"}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, ok, err := svc.Resolve(context.Background(), request("default", "GET", tt.path))
			if err != nil || !ok {
				t.Fatalf("Resolve(%s) = ok %v, err %v; want a match", tt.path, ok, err)
			}
			if got.Mock != tt.want {
				t.Fatalf("Resolve(%s) chose %s, want %s", tt.path, got.Mock.Path(), tt.want.Path())
			}
			if len(got.Params) != len(tt.params) || got.Params["id"] != tt.params["id"] {
				t.Fatalf("Resolve(%s) params = %v, want %v", tt.path, got.Params, tt.params)
			}
		})
	}
}

// covers: AC-019
func TestResolve_TTLBoundary_ActiveUntilExpiryThenAbsent(t *testing.T) {
	d := getDef("/items", "ttl")
	ttl := int64(60)
	d.TTLSeconds = &ttl
	m := newMock(t, "00000000-0000-4000-8000-000000000003", d, t0)
	clk := &fakeClock{now: t0}
	svc := newTestService(newFakeIndex(m), clk, &fakeSleeper{}, &fakeRandom{})

	clk.Set(t0.Add(59 * time.Second))
	if got, ok, _ := svc.Resolve(context.Background(), request("default", "GET", "/items")); !ok || got.Mock != m {
		t.Fatalf("at 10:00:59 Resolve = ok %v, want the mock", ok)
	}

	clk.Set(t0.Add(60 * time.Second))
	if _, ok, err := svc.Resolve(context.Background(), request("default", "GET", "/items")); ok || err != nil {
		t.Fatalf("at 10:01:00 Resolve = ok %v, err %v; want no match", ok, err)
	}
}

// covers: FR-005
func TestResolve_OtherNamespaceMethodOrDeleted_NoMatch(t *testing.T) {
	m := newMock(t, "00000000-0000-4000-8000-000000000004", getDef("/items", "x"), t0)
	idx := newFakeIndex(m)
	svc := newTestService(idx, &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})

	for _, req := range []mock.Request{
		request("suite-a", "GET", "/items"),
		request("default", "HEAD", "/items"),
		request("default", "GET", "/items/1"),
	} {
		if _, ok, err := svc.Resolve(context.Background(), req); ok || err != nil {
			t.Errorf("Resolve(%+v) = ok %v, err %v; want no match", req, ok, err)
		}
	}

	idx.Apply(m.MarkDeleted("bob", t0, time.Hour))
	if _, ok, _ := svc.Resolve(context.Background(), request("default", "GET", "/items")); ok {
		t.Error("a deleted mock still answers")
	}
}

// covers: FR-005
func TestResolve_CancelledContext_ReturnsContextError(t *testing.T) {
	m := newMock(t, "00000000-0000-4000-8000-000000000005", getDef("/items", "x"), t0)
	svc := newTestService(newFakeIndex(m), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, ok, err := svc.Resolve(ctx, request("default", "GET", "/items")); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Resolve with a cancelled context = ok %v, err %v; want context.Canceled", ok, err)
	}
}

// delayMatch returns a match on a mock with the given delay fields.
func delayMatch(t *testing.T, fixed, lo, hi *int64) Match {
	t.Helper()
	d := getDef("/slow", "slow")
	d.DelayMs, d.MinDelayMs, d.MaxDelayMs = fixed, lo, hi
	return Match{Mock: newMock(t, "00000000-0000-4000-8000-000000000020", d, t0)}
}

func ms(v int64) *int64 { return &v }

// covers: AC-036
func TestDelayFor_FixedDelay_ExactlyThatDuration(t *testing.T) {
	rnd := &fakeRandom{}
	svc := newTestService(newFakeIndex(), &fakeClock{now: t0}, &fakeSleeper{}, rnd)

	if got := svc.DelayFor(delayMatch(t, ms(300), nil, nil)); got != 300*time.Millisecond {
		t.Fatalf("DelayFor = %v, want 300ms", got)
	}
	if len(rnd.ns) != 0 {
		t.Error("a fixed delay drew a random number")
	}
}

// covers: FR-010
func TestDelayFor_NoDelay_Zero(t *testing.T) {
	svc := newTestService(newFakeIndex(), &fakeClock{now: t0}, &fakeSleeper{}, &fakeRandom{})

	if got := svc.DelayFor(delayMatch(t, nil, nil, nil)); got != 0 {
		t.Fatalf("DelayFor = %v, want 0", got)
	}
}

// seededRandom is a deterministic ports.Random over math/rand/v2.
type seededRandom struct{ r *rand.Rand }

func (s seededRandom) Int64N(n int64) int64 { return s.r.Int64N(n) }

// covers: AC-037
func TestDelayFor_Range_1000DrawsWithinBoundsAndBothHalves(t *testing.T) {
	svc := NewService(newFakeIndex(), &fakeClock{now: t0}, &fakeSleeper{}, seededRandom{rand.New(rand.NewPCG(1, 2))}, Config{})
	m := delayMatch(t, nil, ms(100), ms(500))

	lower, upper := 0, 0
	for range 1000 {
		d := svc.DelayFor(m)
		if d < 100*time.Millisecond || d > 500*time.Millisecond {
			t.Fatalf("DelayFor = %v, outside [100ms, 500ms]", d)
		}
		if d < 300*time.Millisecond {
			lower++
		} else {
			upper++
		}
	}
	if lower == 0 || upper == 0 {
		t.Fatalf("draws: %d below 300ms and %d from 300ms; want both halves used", lower, upper)
	}
}

// covers: AC-037
func TestDelayFor_RangeExtremes_BothBoundsIncluded(t *testing.T) {
	rnd := &fakeRandom{values: []int64{0, 400}}
	svc := newTestService(newFakeIndex(), &fakeClock{now: t0}, &fakeSleeper{}, rnd)
	m := delayMatch(t, nil, ms(100), ms(500))

	if got := svc.DelayFor(m); got != 100*time.Millisecond {
		t.Errorf("lowest draw = %v, want 100ms", got)
	}
	if got := svc.DelayFor(m); got != 500*time.Millisecond {
		t.Errorf("highest draw = %v, want 500ms", got)
	}
	if len(rnd.ns) != 2 || rnd.ns[0] != 401 {
		t.Errorf("Int64N called with %v, want 401 twice", rnd.ns)
	}
}

// covers: AC-036
func TestWait_PositiveDelay_AsksSleeperForExactlyThatDuration(t *testing.T) {
	sl := &fakeSleeper{}
	svc := newTestService(newFakeIndex(), &fakeClock{now: t0}, sl, &fakeRandom{})

	if err := svc.Wait(context.Background(), 300*time.Millisecond); err != nil {
		t.Fatalf("Wait error = %v", err)
	}
	if calls := sl.Calls(); len(calls) != 1 || calls[0] != 300*time.Millisecond {
		t.Fatalf("sleeper calls = %v, want [300ms]", calls)
	}
}

// covers: FR-010
func TestWait_ZeroDelay_ReturnsWithoutSleeping(t *testing.T) {
	sl := &fakeSleeper{block: true}
	svc := newTestService(newFakeIndex(), &fakeClock{now: t0}, sl, &fakeRandom{})

	if err := svc.Wait(context.Background(), 0); err != nil {
		t.Fatalf("Wait(0) error = %v", err)
	}
	if calls := sl.Calls(); len(calls) != 0 {
		t.Fatalf("sleeper calls = %v, want none", calls)
	}
}

// covers: FR-010
func TestWait_ContextEnds_ReturnsContextError(t *testing.T) {
	svc := newTestService(newFakeIndex(), &fakeClock{now: t0}, &fakeSleeper{block: true}, &fakeRandom{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := svc.Wait(ctx, 30*time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait error = %v, want context.Canceled", err)
	}
}
