package embedded

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// purgeStates stores the mocks of AC-021 and returns them with the time to
// purge at: 3 expired (one of them also deleted), 2 deleted past purge_at,
// 1 deleted within retention and 1 active.
func purgeStates(t *testing.T, r *Repository) (purged, kept []*mock.Mock, now time.Time) {
	t.Helper()
	now = t0.Add(48 * time.Hour)
	ttl := func(path string) mock.Definition {
		d := jsonDef("default", path)
		d.TTLSeconds = i64(60)
		return d
	}
	purged = []*mock.Mock{
		newMock(t, 1, ttl("/e1"), t0),
		newMock(t, 2, ttl("/e2"), t0),
		newMock(t, 3, ttl("/e3"), t0).MarkDeleted("alice", t0, 72*time.Hour),
		newMock(t, 4, jsonDef("default", "/d1"), t0).MarkDeleted("alice", t0, 24*time.Hour),
		newMock(t, 5, jsonDef("default", "/d2"), t0).MarkDeleted("bob", t0, 24*time.Hour),
	}
	kept = []*mock.Mock{
		newMock(t, 6, jsonDef("default", "/retained"), t0).MarkDeleted("alice", now.Add(-time.Hour), 24*time.Hour),
		newMock(t, 7, jsonDef("default", "/active"), t0),
	}
	mustSave(t, r, slices.Concat(purged, kept)...)
	return purged, kept, now
}

func ids(ms []*mock.Mock) []mock.ID {
	out := make([]mock.ID, len(ms))
	for i, m := range ms {
		out[i] = m.ID()
	}
	return out
}

// storedIDs returns the IDs of every record in the file, in key order.
func storedIDs(t *testing.T, r *Repository) []mock.ID {
	t.Helper()
	var out []mock.ID
	err := r.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketMocks).ForEach(func(k, _ []byte) error {
			out = append(out, mock.ID(k))
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// covers: FR-008, AC-021
func TestRepositoryPurge_MixedStates_OnlyActiveAndRestorableRemainAfterReopen(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	purged, kept, now := purgeStates(t, r)

	got, err := r.Purge(bg, now, 1000)

	if err != nil {
		t.Fatalf("Purge() error = %v", err)
	}
	if !slices.Equal(ids(got), ids(purged)) {
		t.Fatalf("Purge() = %v, want %v in listing order", ids(got), ids(purged))
	}
	r = reopen(t, r)
	if stored := storedIDs(t, r); !slices.Equal(stored, ids(kept)) {
		t.Fatalf("stored after reopen = %v, want %v", stored, ids(kept))
	}
	for _, m := range purged {
		if _, err := r.Get(bg, m.ID()); !errors.Is(err, mock.ErrMockNotFound) {
			t.Errorf("purged mock %s still loads (err = %v)", m.ID(), err)
		}
	}
}

// covers: FR-008
func TestRepositoryPurge_Limit_FirstInListingOrderInOneTransaction(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	purged, _, now := purgeStates(t, r)
	calls := 0
	real := r.update
	r.update = func(fn func(*bolt.Tx) error) error { calls++; return real(fn) }

	got, err := r.Purge(bg, now, 2)

	r.update = real
	if err != nil || !slices.Equal(ids(got), ids(purged[:2])) {
		t.Fatalf("Purge(limit 2) = %v, %v; want %v", ids(got), err, ids(purged[:2]))
	}
	if calls != 1 {
		t.Fatalf("Purge ran %d transactions, want 1", calls)
	}
	if _, err := r.Get(bg, purged[2].ID()); err != nil {
		t.Fatalf("the third purgeable mock left the cache: %v", err)
	}
	if n := len(storedIDs(t, r)); n != 5 {
		t.Fatalf("stored records = %d, want 5", n)
	}
}

// covers: FR-008
func TestRepositoryPurge_TransactionFails_FileAndCacheUnchanged(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	purged, _, now := purgeStates(t, r)
	restore := failingUpdate(r)

	_, err := r.Purge(bg, now, 1000)

	restore()
	if err == nil {
		t.Fatal("Purge() succeeded, want the injected failure")
	}
	for _, m := range purged {
		if _, err := r.Get(bg, m.ID()); err != nil {
			t.Fatalf("mock %s left the cache after a failed purge", m.ID())
		}
	}
	if n := len(storedIDs(t, r)); n != 7 {
		t.Fatalf("stored records = %d, want 7", n)
	}
	if got, err := r.Purge(bg, now, 1000); err != nil || len(got) != len(purged) {
		t.Fatalf("retried Purge() = %d mocks, %v; want %d", len(got), err, len(purged))
	}
}

// covers: FR-008
func TestRepositoryPurge_NothingPurgeable_NoTransaction(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	mustSave(t, r, newMock(t, 1, jsonDef("default", "/x"), t0))
	calls := 0
	real := r.update
	r.update = func(fn func(*bolt.Tx) error) error { calls++; return real(fn) }
	defer func() { r.update = real }()

	got, err := r.Purge(bg, t0, 10)

	if err != nil || len(got) != 0 || calls != 0 {
		t.Fatalf("Purge() = %v, %v with %d transactions; want nothing", got, err, calls)
	}
}

// covers: FR-008
func TestRepositoryPurge_BadCalls_Fail(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	ctx, cancel := context.WithCancel(bg)
	cancel()

	if _, err := r.Purge(bg, t0, 0); !errors.Is(err, errBadLimit) {
		t.Errorf("Purge(limit 0) error = %v, want errBadLimit", err)
	}
	if _, err := r.Purge(ctx, t0, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("Purge(cancelled) error = %v, want context.Canceled", err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Purge(bg, t0, 1); !errors.Is(err, errNotLoaded) {
		t.Errorf("Purge() after Close error = %v, want errNotLoaded", err)
	}
}

// covers: NFR-004
func TestRepositoryPurge_TenCreatePurgeCycles_FileAtMostTwiceFirstCycle(t *testing.T) {
	// 2,000 mocks per cycle keep the test fast under the race detector and
	// make the file small enough for growth to show; the integration load
	// test measures the full NFR-004 workload of 10,000 (T7.4).
	if testing.Short() {
		t.Skip("creates and purges 20,000 mocks")
	}
	dir := t.TempDir()
	r := openLoaded(t, dir)
	const perCycle, batch = 2000, 500
	def := jsonDef("default", "/c")
	def.TTLSeconds = i64(60)
	size := func() int64 {
		info, err := os.Stat(filepath.Join(dir, fileName))
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	// Build the mocks once: every cycle stores the same records again
	// after the previous pass purged them, so the pages they used are freed
	// and must be reused rather than appended.
	ms := make([]*mock.Mock, perCycle)
	for i := range ms {
		d := def
		d.Path = fmt.Sprintf("/c/%d", i)
		ms[i] = newMock(t, i+1, d, t0)
	}
	purgeAt := t0.Add(time.Minute)
	var first int64
	for cycle := range 10 {
		for start := 0; start < perCycle; start += batch {
			mustSave(t, r, ms[start:start+batch]...)
		}
		for {
			got, err := r.Purge(bg, purgeAt, batch)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) < batch {
				break
			}
		}
		if cycle == 0 {
			first = size()
		}
	}
	if n := len(storedIDs(t, r)); n != 0 {
		t.Fatalf("stored records = %d, want 0", n)
	}
	t.Logf("file size: first cycle %d bytes, after 10 cycles %d bytes", first, size())
	if last := size(); last > 2*first {
		t.Fatalf("file size after 10 cycles = %d bytes, more than twice the first cycle's %d", last, first)
	}
}
