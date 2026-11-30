package admin

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// fakeClock is a settable ports.Clock. It is safe for concurrent use.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(now time.Time) *fakeClock { return &fakeClock{now: now.UTC()} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now.UTC()
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// seqReader is a deterministic ID source: each 16-byte read yields the next
// counter value, so consecutive mocks get distinct, increasing IDs. It is
// safe for concurrent use.
type seqReader struct {
	mu sync.Mutex
	n  uint64
}

func (r *seqReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := 0; i < len(p); i += 16 {
		r.n++
		var block [16]byte
		binary.BigEndian.PutUint64(block[8:], r.n)
		copy(p[i:], block[:])
	}
	return len(p), nil
}

// errSaveFailed is what fakeRepo.Save returns when told to fail.
var errSaveFailed = errors.New("fake repository: save failed")

// errPurgeFailed is what fakeRepo.Purge returns when told to fail.
var errPurgeFailed = errors.New("fake repository: purge failed")

// errBadLimit is what fakeRepo.Purge returns for a limit that is not
// positive, as the port contract requires.
var errBadLimit = errors.New("fake repository: purge limit must be positive")

// fakeRepo is an in-memory ports.MockRepository that mirrors the port
// contract: any-state Get and FindByShape, List visibility through
// IsActive/IsRestorable, ordering by ports.Position.Less, and all-or-nothing
// Save and Purge. Set failSave to make Save fail without changing anything,
// failPurgeAfter to make Purge fail from that call on (0 never fails), and
// onFindByShape to run code (for example, cancel a context) right after a
// successful FindByShape, in the middle of a use case. saveCalls counts
// every call to Save, even failed ones; purgeLimits records the limit of
// every Purge call.
type fakeRepo struct {
	mu            sync.Mutex
	mocks         map[mock.ID]*mock.Mock
	failSave      bool
	saves         int
	saveCalls     int
	onFindByShape func()

	failPurgeAfter int
	purgeLimits    []int
}

var _ ports.MockRepository = (*fakeRepo)(nil)

func newFakeRepo(ms ...*mock.Mock) *fakeRepo {
	r := &fakeRepo{mocks: make(map[mock.ID]*mock.Mock)}
	for _, m := range ms {
		r.mocks[m.ID()] = m
	}
	return r
}

func (r *fakeRepo) setFailSave(fail bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failSave = fail
}

func (r *fakeRepo) saveCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saves
}

func (r *fakeRepo) saveCallCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveCalls
}

func (r *fakeRepo) Get(ctx context.Context, id mock.ID) (*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.mocks[id]
	if !ok {
		return nil, &mock.NotFoundError{ID: string(id)}
	}
	return m, nil
}

func (r *fakeRepo) FindByShape(ctx context.Context, ns mock.Namespace, method mock.Method, shape string) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.onFindByShape != nil {
		defer r.onFindByShape() // runs after a successful lookup
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*mock.Mock
	for _, m := range r.mocks {
		if m.Namespace() == ns && m.Method() == method && m.Path().Shape() == shape {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *fakeRepo) List(ctx context.Context, q ports.ListQuery) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*mock.Mock
	for _, m := range r.mocks {
		if matches(m, q) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, comparePositions)
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (r *fakeRepo) Save(ctx context.Context, ms ...*mock.Mock) error {
	r.mu.Lock()
	r.saveCalls++
	r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failSave {
		return errSaveFailed
	}
	r.saves++
	for _, m := range ms {
		r.mocks[m.ID()] = m
	}
	return nil
}

func (r *fakeRepo) Purge(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeLimits = append(r.purgeLimits, limit)
	if limit <= 0 {
		return nil, errBadLimit
	}
	if r.failPurgeAfter > 0 && len(r.purgeLimits) >= r.failPurgeAfter {
		return nil, errPurgeFailed
	}
	var out []*mock.Mock
	for _, m := range r.mocks {
		if m.Purgeable(now) {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, comparePositions)
	if len(out) > limit {
		out = out[:limit]
	}
	for _, m := range out {
		delete(r.mocks, m.ID())
	}
	return out, nil
}

// purgeCalls returns the limit of every Purge call so far.
func (r *fakeRepo) purgeCalls() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.purgeLimits)
}

func positionOf(m *mock.Mock) ports.Position {
	return ports.Position{CreatedAt: m.CreatedAt(), ID: m.ID()}
}

// comparePositions orders mocks by ports.Position.Less, the listing order
// that List and Purge share.
func comparePositions(a, b *mock.Mock) int {
	pa, pb := positionOf(a), positionOf(b)
	switch {
	case pa.Less(pb):
		return -1
	case pb.Less(pa):
		return 1
	}
	return 0
}

func matches(m *mock.Mock, q ports.ListQuery) bool {
	if q.Deleted {
		if !m.IsRestorable(q.Now) {
			return false
		}
	} else if !m.IsActive(q.Now) {
		return false
	}
	switch {
	case q.Namespace != nil && m.Namespace() != *q.Namespace,
		q.Method != nil && m.Method() != *q.Method,
		q.Path != nil && m.Path().String() != *q.Path,
		q.StatusCode != nil && m.Response().StatusCode() != *q.StatusCode,
		q.Owner != nil && m.Owner() != *q.Owner,
		q.Locked != nil && m.Locked() != *q.Locked,
		q.After != nil && !q.After.Less(positionOf(m)):
		return false
	}
	return true
}

// fakeIndex is a ports.MockIndex that keeps the indexed mocks by ID and
// records every Apply and Remove call. When repo is set, each Apply also checks that
// the repository already holds the very mocks being applied, so a test
// fails if the index ever runs ahead of storage.
type fakeIndex struct {
	mu      sync.Mutex
	repo    *fakeRepo
	mocks   map[mock.ID]*mock.Mock
	applies [][]*mock.Mock
	removes [][]mock.ID
	ahead   []mock.ID // mocks applied before the repository held them
}

var _ ports.MockIndex = (*fakeIndex)(nil)

func newFakeIndex(repo *fakeRepo) *fakeIndex {
	return &fakeIndex{repo: repo, mocks: make(map[mock.ID]*mock.Mock)}
}

func (x *fakeIndex) Apply(ms ...*mock.Mock) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.applies = append(x.applies, append([]*mock.Mock(nil), ms...))
	for _, m := range ms {
		if x.repo != nil {
			x.repo.mu.Lock()
			stored := x.repo.mocks[m.ID()]
			x.repo.mu.Unlock()
			if stored != m {
				x.ahead = append(x.ahead, m.ID())
			}
		}
		if m.IsDeleted() {
			delete(x.mocks, m.ID())
		} else {
			x.mocks[m.ID()] = m
		}
	}
}

func (x *fakeIndex) Remove(ids ...mock.ID) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.removes = append(x.removes, slices.Clone(ids))
	for _, id := range ids {
		delete(x.mocks, id)
	}
}

// removeCalls returns the IDs of every Remove call so far.
func (x *fakeIndex) removeCalls() [][]mock.ID {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.Clone(x.removes)
}

func (x *fakeIndex) Candidates(ns mock.Namespace, method mock.Method, _ []string, dst []*mock.Mock) []*mock.Mock {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, m := range x.mocks {
		if m.Namespace() == ns && m.Method() == method {
			dst = append(dst, m)
		}
	}
	return dst
}

// indexed returns the indexed version of id, or nil.
func (x *fakeIndex) indexed(id mock.ID) *mock.Mock {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.mocks[id]
}

func (x *fakeIndex) applyCount() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return len(x.applies)
}

func (x *fakeIndex) aheadOfRepo() []mock.ID {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]mock.ID(nil), x.ahead...)
}
