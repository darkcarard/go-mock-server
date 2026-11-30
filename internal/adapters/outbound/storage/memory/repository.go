// Package memory is a volatile, in-memory implementation of
// ports.MockRepository (admin-api ADR-004). Mocks are lost on restart.
// Expired mocks and deleted mocks past their retention stay in memory,
// hidden, until Purge removes them (embedded-storage FR-008). The embedded
// repository also uses it as its cache (embedded-storage ADR-002).
package memory

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// errNilMock reports a Save call with a nil mock, a caller bug.
var errNilMock = errors.New("memory repository: nil mock")

// errBadLimit reports a Purge call with a non-positive limit, a caller bug.
var errBadLimit = errors.New("memory repository: purge limit must be positive")

// Repository stores mocks in a map guarded by a read-write mutex. The zero
// value is not usable; create one with New. It is safe for concurrent use.
type Repository struct {
	mu    sync.RWMutex
	mocks map[mock.ID]*mock.Mock
}

var _ ports.MockRepository = (*Repository)(nil)

// New returns an empty repository.
func New() *Repository {
	return &Repository{mocks: make(map[mock.ID]*mock.Mock)}
}

// Get returns the mock with the given ID in any state, or a
// *mock.NotFoundError when there is none.
func (r *Repository) Get(ctx context.Context, id mock.ID) (*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	m, ok := r.mocks[id]
	r.mu.RUnlock()
	if !ok {
		return nil, &mock.NotFoundError{ID: string(id)}
	}
	return m, nil
}

// FindByShape returns every mock, in any state, with the given namespace,
// method and path shape.
func (r *Repository) FindByShape(ctx context.Context, ns mock.Namespace, method mock.Method, shape string) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*mock.Mock
	for _, m := range r.mocks {
		if m.Namespace() == ns && m.Method() == method && m.Path().Shape() == shape {
			out = append(out, m)
		}
	}
	return out, nil
}

// List returns the mocks that match q, ordered by ports.Position.Less, after
// q.After and at most q.Limit of them when q.Limit is positive. Visibility is
// decided by mock.IsActive or, with q.Deleted, mock.IsRestorable at q.Now.
func (r *Repository) List(ctx context.Context, q ports.ListQuery) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	var out []*mock.Mock
	for _, m := range r.mocks {
		if matches(m, q) {
			out = append(out, m)
		}
	}
	r.mu.RUnlock()

	sortByPosition(out)
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit:q.Limit]
	}
	return out, nil
}

// Save inserts or replaces each mock by ID under one write lock, so readers
// see all of them or none. A nil mock fails the whole call before anything
// changes; no mocks is a no-op.
func (r *Repository) Save(ctx context.Context, ms ...*mock.Mock) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if slices.Contains(ms, nil) {
		return errNilMock
	}
	if len(ms) == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range ms {
		r.mocks[m.ID()] = m
	}
	return nil
}

// Purge removes up to limit mocks that are purgeable at now, the first ones
// in listing order, under one write lock, and returns them.
func (r *Repository) Purge(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, errBadLimit
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.purgeable(now, limit)
	for _, m := range out {
		delete(r.mocks, m.ID())
	}
	return out, nil
}

// Purgeable returns, without removing them, the mocks Purge would remove
// with the same arguments. The embedded repository selects with it, deletes
// the records from its file and then calls Delete (embedded-storage
// ADR-002).
func (r *Repository) Purgeable(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, errBadLimit
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.purgeable(now, limit), nil
}

// purgeable returns the first limit mocks, in listing order, that are
// purgeable at now. The caller holds r.mu.
func (r *Repository) purgeable(now time.Time, limit int) []*mock.Mock {
	var out []*mock.Mock
	for _, m := range r.mocks {
		if m.Purgeable(now) {
			out = append(out, m)
		}
	}
	sortByPosition(out)
	if len(out) > limit {
		out = out[:limit:limit]
	}
	return out
}

// Delete removes the mocks with the given IDs, in any state, under one
// write lock; unknown IDs are ignored. It is not part of
// ports.MockRepository: the embedded repository uses it to drop from its
// cache exactly the records it deleted.
func (r *Repository) Delete(ids ...mock.ID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.mocks, id)
	}
}

// sortByPosition sorts ms in listing order (ports.Position.Less).
func sortByPosition(ms []*mock.Mock) {
	slices.SortFunc(ms, func(a, b *mock.Mock) int {
		pa, pb := position(a), position(b)
		switch {
		case pa.Less(pb):
			return -1
		case pb.Less(pa):
			return 1
		default:
			return 0
		}
	})
}

func position(m *mock.Mock) ports.Position {
	return ports.Position{CreatedAt: m.CreatedAt(), ID: m.ID()}
}

// matches applies visibility first, then every set filter (AND), then After.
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
		q.After != nil && !q.After.Less(position(m)):
		return false
	}
	return true
}
