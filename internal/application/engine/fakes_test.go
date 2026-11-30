package engine

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// t0 is 10:00:00 UTC, the reference time of the tests.
var t0 = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

var testLimits = mock.Limits{
	MaxDelayMs:         30000,
	MaxTTLSeconds:      86400,
	MaxTemplateBytes:   65536,
	MaxCriteria:        16,
	MaxResponseHeaders: 32,
}

// fakeIndex returns every stored mock of the namespace and method, a
// superset of the real index's candidates that mock.Select narrows down.
type fakeIndex struct {
	mu    sync.Mutex
	mocks map[mock.ID]*mock.Mock
}

func newFakeIndex(ms ...*mock.Mock) *fakeIndex {
	f := &fakeIndex{mocks: make(map[mock.ID]*mock.Mock)}
	f.Apply(ms...)
	return f
}

func (f *fakeIndex) Apply(ms ...*mock.Mock) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range ms {
		if m.IsDeleted() {
			delete(f.mocks, m.ID())
			continue
		}
		f.mocks[m.ID()] = m
	}
}

func (f *fakeIndex) Remove(ids ...mock.ID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		delete(f.mocks, id)
	}
}

func (f *fakeIndex) Candidates(ns mock.Namespace, method mock.Method, _ []string, dst []*mock.Mock) []*mock.Mock {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.mocks {
		if m.Namespace() == ns && m.Method() == method {
			dst = append(dst, m)
		}
	}
	return dst
}

// fakeClock is a settable clock.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// fakeSleeper records the durations it is asked to wait. It returns at once,
// unless block is set: then it waits until ctx ends and returns ctx.Err().
// Like the port contract, it returns ctx.Err() when ctx has already ended.
type fakeSleeper struct {
	mu    sync.Mutex
	calls []time.Duration
	block bool
}

func (s *fakeSleeper) Sleep(ctx context.Context, d time.Duration) error {
	s.mu.Lock()
	s.calls = append(s.calls, d)
	block := s.block
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (s *fakeSleeper) Calls() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.calls...)
}

// fakeRandom returns scripted values in turn, each reduced modulo n, and
// records every n it receives.
type fakeRandom struct {
	mu     sync.Mutex
	values []int64
	ns     []int64
}

func (r *fakeRandom) Int64N(n int64) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ns = append(r.ns, n)
	if len(r.values) == 0 {
		return 0
	}
	v := r.values[0]
	r.values = r.values[1:]
	return v % n
}

// newMock builds a valid mock or fails the test. id must be unique per test.
func newMock(t *testing.T, id string, d mock.Definition, created time.Time) *mock.Mock {
	t.Helper()
	m, err := mock.New(mock.ID(id), "bob", d, created, testLimits)
	if err != nil {
		t.Fatalf("mock.New(%s): %v", id, err)
	}
	return m
}

// getDef is a GET definition of path in namespace default answering status
// 200 with the JSON body {"from": "<label>"}.
func getDef(path, label string) mock.Definition {
	return mock.Definition{
		Method:     "GET",
		Path:       path,
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(fmt.Sprintf(`{"from": %q}`, label)),
	}
}

func newTestService(idx *fakeIndex, clk *fakeClock, sl *fakeSleeper, rnd *fakeRandom) *Service {
	return NewService(idx, clk, sl, rnd, Config{MaxRenderedBytes: 1 << 20})
}
