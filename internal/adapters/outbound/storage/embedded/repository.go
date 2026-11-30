package embedded

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

var _ ports.MockRepository = (*Repository)(nil)

// errBadLimit reports a Purge limit that is not positive.
var errBadLimit = errors.New("purge limit must be positive")

// errNilMock reports a nil mock passed to Save, a caller bug.
var errNilMock = errors.New("cannot save a nil mock")

// errNotLoaded reports a call before a successful Load or after Close: a
// caller bug, since the entrypoint serves nothing until the store is loaded.
var errNotLoaded = errors.New("embedded store is not loaded")

// Load reads every stored record into the cache and returns how many mocks
// it loaded. It runs one read-only transaction and never writes. A record
// that cannot be decoded or rebuilt fails the whole load with an
// *UnreadableError naming its key (it matches ErrUnreadable), and leaves the
// cache empty. Load succeeds once per Open.
func (r *Repository) Load(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db == nil {
		return 0, errors.New("loading a closed embedded store")
	}
	if r.loaded.Load() {
		return 0, errors.New("embedded store already loaded")
	}
	var ms []*mock.Mock
	err := r.db.View(func(tx *bolt.Tx) (err error) {
		// A damaged page can make bbolt panic while walking the tree.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("%w: %v", ErrUnreadable, p)
			}
		}()
		return tx.Bucket(bucketMocks).ForEach(func(k, v []byte) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			m, err := rebuild(k, v)
			if err != nil {
				return err
			}
			ms = append(ms, m)
			return nil
		})
	})
	if err != nil {
		if errors.Is(err, ErrUnreadable) {
			return 0, dirErr(r.dir, err)
		}
		return 0, err
	}
	if err := r.cache.Save(ctx, ms...); err != nil {
		return 0, err
	}
	r.loaded.Store(true)
	return len(ms), nil
}

// rebuild decodes the record stored under key and rebuilds its mock.
func rebuild(key, value []byte) (*mock.Mock, error) {
	s, err := decodeRecord(value)
	if err != nil {
		return nil, &UnreadableError{ID: string(key), Err: err}
	}
	if string(s.ID) != string(key) {
		return nil, &UnreadableError{ID: string(key), Err: fmt.Errorf("stored under another key than its id %q", s.ID)}
	}
	m, err := mock.FromSnapshot(s)
	if err != nil {
		return nil, &UnreadableError{ID: string(key), Err: err}
	}
	return m, nil
}

// Get returns the mock with the given ID in any state from the cache, or a
// *mock.NotFoundError.
func (r *Repository) Get(ctx context.Context, id mock.ID) (*mock.Mock, error) {
	if !r.loaded.Load() {
		return nil, errNotLoaded
	}
	return r.cache.Get(ctx, id)
}

// FindByShape returns every cached mock, in any state, with the given
// namespace, method and path shape.
func (r *Repository) FindByShape(ctx context.Context, ns mock.Namespace, method mock.Method, shape string) ([]*mock.Mock, error) {
	if !r.loaded.Load() {
		return nil, errNotLoaded
	}
	return r.cache.FindByShape(ctx, ns, method, shape)
}

// List returns the cached mocks that match q, in listing order.
func (r *Repository) List(ctx context.Context, q ports.ListQuery) ([]*mock.Mock, error) {
	if !r.loaded.Load() {
		return nil, errNotLoaded
	}
	return r.cache.List(ctx, q)
}

// Save writes the record of every mock in one bbolt transaction, which
// bbolt fsyncs before it returns, and only then applies the mocks to the
// cache (embedded-storage ADR-002, ADR-009). On error neither the file nor
// the cache changes.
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
	records := make([][]byte, len(ms))
	for i, m := range ms {
		data, err := encodeRecord(m.Snapshot())
		if err != nil {
			return err
		}
		records[i] = data
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.loaded.Load() {
		return errNotLoaded
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := r.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketMocks)
		for i, m := range ms {
			if err := b.Put([]byte(m.ID()), records[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("saving %d mocks to data directory %q: %w", len(ms), r.dir, err)
	}
	// Committed: the cache must follow even if ctx is cancelled now.
	return r.cache.Save(context.WithoutCancel(ctx), ms...)
}

// Purge removes up to limit mocks that are purgeable at now, the first ones
// in listing order, and returns them. The cache selects them; their records
// are deleted in one bbolt transaction, and only then are exactly those IDs
// dropped from the cache (embedded-storage ADR-006, ADR-009). On error
// neither the file nor the cache changes.
func (r *Repository) Purge(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, errBadLimit
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.loaded.Load() {
		return nil, errNotLoaded
	}
	selected, err := r.cache.Purgeable(ctx, now, limit)
	if err != nil || len(selected) == 0 {
		return nil, err
	}
	ids := make([]mock.ID, len(selected))
	for i, m := range selected {
		ids[i] = m.ID()
	}
	err = r.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketMocks)
		for _, id := range ids {
			if err := b.Delete([]byte(id)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("purging %d mocks from data directory %q: %w", len(ids), r.dir, err)
	}
	r.cache.Delete(ids...)
	return selected, nil
}
