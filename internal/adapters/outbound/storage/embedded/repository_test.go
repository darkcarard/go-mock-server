package embedded

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

var bg = context.Background()

// openLoaded opens and loads dir, and closes it when the test ends.
func openLoaded(t testing.TB, dir string) *Repository {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if _, err := r.Load(bg); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	return r
}

// reopen closes r and returns the directory opened and loaded again.
func reopen(t testing.TB, r *Repository) *Repository {
	t.Helper()
	if err := r.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	return openLoaded(t, r.dir)
}

func mustSave(t testing.TB, r *Repository, ms ...*mock.Mock) {
	t.Helper()
	if err := r.Save(bg, ms...); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
}

func mustGet(t *testing.T, r *Repository, id mock.ID) *mock.Mock {
	t.Helper()
	m, err := r.Get(bg, id)
	if err != nil {
		t.Fatalf("Get(%s) error = %v", id, err)
	}
	return m
}

// failingUpdate makes every transaction of r run fn and then fail, so bbolt
// rolls back whatever fn wrote. It returns a function that restores r.
func failingUpdate(r *Repository) (restore func()) {
	real := r.update
	r.update = func(fn func(*bolt.Tx) error) error {
		return real(func(tx *bolt.Tx) error {
			if err := fn(tx); err != nil {
				return err
			}
			return errors.New("injected write failure")
		})
	}
	return func() { r.update = real }
}

// covers: FR-001, AC-001, AC-002, AC-004
func TestRepository_SaveCloseReopen_LoadsEqualMocks(t *testing.T) {
	ttl := jsonDef("default", "/ttl")
	ttl.TTLSeconds = i64(3600)
	locked := newMock(t, 1, jsonDef("default", "/locked"), t0).WithLocked(true)
	deleted := newMock(t, 2, jsonDef("default", "/deleted"), t0).MarkDeleted("alice", t0, 24*time.Hour)
	expiring := newMock(t, 3, ttl, t0)
	r := openLoaded(t, t.TempDir())
	mustSave(t, r, locked, deleted, expiring)

	r = reopen(t, r)

	for _, want := range []*mock.Mock{locked, deleted, expiring} {
		if got := mustGet(t, r, want.ID()); !reflect.DeepEqual(got, want) {
			t.Errorf("reloaded %s = %+v, want %+v", want.ID(), got, want)
		}
	}
	// AC-002: listed as deleted two hours later, still restorable.
	at12 := t0.Add(2 * time.Hour)
	ms, err := r.List(bg, ports.ListQuery{Deleted: true, Now: at12})
	if err != nil || len(ms) != 1 || ms[0].ID() != deleted.ID() || !ms[0].IsRestorable(at12) {
		t.Fatalf("List(deleted) = %v, %v; want the deleted mock, restorable", ms, err)
	}
	// AC-004: still active at 10:30, expiring at 11:00.
	if exp, _ := mustGet(t, r, expiring.ID()).ExpiresAt(); !exp.Equal(t0.Add(time.Hour)) {
		t.Fatalf("ExpiresAt() = %v, want 11:00:00Z", exp)
	}
	if active, _ := r.List(bg, ports.ListQuery{Now: t0.Add(30 * time.Minute)}); len(active) != 2 {
		t.Fatalf("active at 10:30 = %d mocks, want the locked and the expiring one", len(active))
	}
}

// covers: FR-001, AC-003
func TestRepository_Reopen_PurgeTimeKeptAsStored(t *testing.T) {
	// The store keeps the deletion as written: nothing on reload depends on
	// the retention configured then.
	purgeAt := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	m := newMock(t, 1, jsonDef("default", "/x"), t0).MarkDeleted("alice", t0, purgeAt.Sub(t0))
	r := openLoaded(t, t.TempDir())
	mustSave(t, r, m)

	r = reopen(t, r)

	if d, ok := mustGet(t, r, m.ID()).Deletion(); !ok || !d.PurgeAt.Equal(purgeAt) {
		t.Fatalf("Deletion() = %+v, %v; want purge_at %v", d, ok, purgeAt)
	}
}

// covers: FR-001, AC-005
func TestRepository_UpdateAfterRestart_SurvivesNextRestart(t *testing.T) {
	m := newMock(t, 1, jsonDef("default", "/x"), t0)
	r := openLoaded(t, t.TempDir())
	mustSave(t, r, m)
	r = reopen(t, r)
	upd := jsonDef("default", "/x")
	upd.StatusCode = 418
	updated, err := mustGet(t, r, m.ID()).Replace(upd, t0.Add(time.Hour), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	mustSave(t, r, updated)

	r = reopen(t, r)

	if got := mustGet(t, r, m.ID()); !reflect.DeepEqual(got, updated) {
		t.Fatalf("reloaded = %+v, want the updated mock", got)
	}
}

// covers: FR-002, AC-008
func TestRepository_BulkSave_OneTransactionAllOrNothing(t *testing.T) {
	ms := make([]*mock.Mock, 50)
	for i := range ms {
		ms[i] = newMock(t, i+1, jsonDef("default", fmt.Sprintf("/m/%d", i)), t0)
	}
	r := openLoaded(t, t.TempDir())
	mustSave(t, r, ms...)
	deleted := make([]*mock.Mock, len(ms))
	for i, m := range ms {
		deleted[i] = m.MarkDeleted("alice", t0.Add(time.Minute), time.Hour)
	}

	t.Run("one transaction", func(t *testing.T) {
		calls := 0
		real := r.update
		r.update = func(fn func(*bolt.Tx) error) error { calls++; return real(fn) }
		defer func() { r.update = real }()

		mustSave(t, r, deleted...)

		if calls != 1 {
			t.Fatalf("Save of 50 mocks ran %d transactions, want 1", calls)
		}
	})
	t.Run("failure keeps none", func(t *testing.T) {
		restored := make([]*mock.Mock, len(deleted))
		for i, m := range deleted {
			restored[i] = m.Restored()
		}
		restore := failingUpdate(r)

		err := r.Save(bg, restored...)

		restore()
		if err == nil {
			t.Fatal("Save() succeeded, want the injected failure")
		}
		r2 := reopen(t, r)
		r = r2
		for _, m := range deleted {
			if !mustGet(t, r, m.ID()).IsDeleted() {
				t.Fatalf("mock %s was restored by a failed bulk save", m.ID())
			}
		}
	})
}

// covers: FR-002, AC-009
func TestRepository_SaveFails_FileAndCacheUnchangedThenRetrySucceeds(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	m := newMock(t, 1, jsonDef("default", "/x"), t0)
	restore := failingUpdate(r)

	err := r.Save(bg, m)

	if err == nil {
		t.Fatal("Save() succeeded, want the injected failure")
	}
	if _, err := r.Get(bg, m.ID()); !errors.Is(err, mock.ErrMockNotFound) {
		t.Fatalf("cache Get() error = %v, want not found", err)
	}
	if ms, _ := r.List(bg, ports.ListQuery{Now: t0}); len(ms) != 0 {
		t.Fatalf("cache lists %d mocks, want 0", len(ms))
	}
	restore()
	mustSave(t, r, m)
	r = reopen(t, r)
	if got := mustGet(t, r, m.ID()); !reflect.DeepEqual(got, m) {
		t.Fatal("the retried save did not persist the mock")
	}
}

// covers: FR-002
func TestRepository_Reads_ServedFromCache(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	m := newMock(t, 1, jsonDef("default", "/items/{id}"), t0)
	mustSave(t, r, m)
	// Remove the record behind the cache's back.
	if err := r.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bucketMocks).Delete([]byte(m.ID())) }); err != nil {
		t.Fatal(err)
	}

	if mustGet(t, r, m.ID()) != m {
		t.Fatal("Get did not return the cached mock")
	}
	if ms, err := r.FindByShape(bg, "default", "GET", m.Path().Shape()); err != nil || len(ms) != 1 {
		t.Fatalf("FindByShape() = %v, %v; want the cached mock", ms, err)
	}
	if ms, err := r.List(bg, ports.ListQuery{Now: t0}); err != nil || len(ms) != 1 {
		t.Fatalf("List() = %v, %v; want the cached mock", ms, err)
	}
}

// covers: FR-006
func TestRepository_DamagedRecord_LoadFailsNamingIDWithoutWriting(t *testing.T) {
	good := newMock(t, 1, jsonDef("default", "/ok"), t0)
	goodRecord, err := encodeRecord(good.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	badDef := good.Snapshot()
	badDef.ID = "00000000-0000-4000-8000-000000000002"
	badDef.Definition.Path = "no-slash"
	badDefRecord, err := encodeRecord(badDef)
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		key   string
		value []byte
	}{
		"not JSON":           {key: "00000000-0000-4000-8000-000000000002", value: []byte("{garbage")},
		"invalid definition": {key: string(badDef.ID), value: badDefRecord},
		"key is not its id":  {key: "00000000-0000-4000-8000-000000000009", value: goodRecord},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeBolt(t, dir, func(tx *bolt.Tx) error {
				if err := putMeta("1", true)(tx); err != nil {
					return err
				}
				b := tx.Bucket(bucketMocks)
				if err := b.Put([]byte(good.ID()), goodRecord); err != nil {
					return err
				}
				return b.Put([]byte(tc.key), tc.value)
			})
			r, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			before := dirState(t, dir)

			_, err = r.Load(bg)

			var ue *UnreadableError
			if !errors.Is(err, ErrUnreadable) || !errors.As(err, &ue) || ue.ID != tc.key {
				t.Fatalf("Load() error = %v, want an *UnreadableError for %s", err, tc.key)
			}
			assertDirUnchanged(t, dir, before)
			if _, err := r.Get(bg, good.ID()); !errors.Is(err, errNotLoaded) {
				t.Fatalf("Get() after a failed Load error = %v, want errNotLoaded", err)
			}
		})
	}
}

// covers: FR-001
func TestRepository_NotLoadedOrClosed_CallsFail(t *testing.T) {
	r, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newMock(t, 1, jsonDef("default", "/x"), t0)

	if _, err := r.Get(bg, m.ID()); !errors.Is(err, errNotLoaded) {
		t.Errorf("Get() before Load error = %v", err)
	}
	if err := r.Save(bg, m); !errors.Is(err, errNotLoaded) {
		t.Errorf("Save() before Load error = %v", err)
	}
	if n, err := r.Load(bg); err != nil || n != 0 {
		t.Fatalf("Load() = %d, %v; want 0 mocks", n, err)
	}
	if _, err := r.Load(bg); err == nil {
		t.Error("a second Load() succeeded")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(bg, ports.ListQuery{Now: t0}); !errors.Is(err, errNotLoaded) {
		t.Errorf("List() after Close error = %v", err)
	}
	if _, err := r.Load(bg); err == nil {
		t.Error("Load() after Close succeeded")
	}
}

// covers: FR-002
func TestRepository_CancelledContext_NothingWritten(t *testing.T) {
	r := openLoaded(t, t.TempDir())
	ctx, cancel := context.WithCancel(bg)
	cancel()
	m := newMock(t, 1, jsonDef("default", "/x"), t0)

	if err := r.Save(ctx, m); !errors.Is(err, context.Canceled) {
		t.Fatalf("Save() error = %v, want context.Canceled", err)
	}
	r = reopen(t, r)
	if _, err := r.Get(bg, m.ID()); !errors.Is(err, mock.ErrMockNotFound) {
		t.Fatalf("Get() error = %v, want not found", err)
	}
}

// BenchmarkRepository_Create_10kStored measures one durable create (one
// fsynced transaction plus the cache update) with 10,000 mocks stored.
//
// covers: NFR-001
func BenchmarkRepository_Create_10kStored(b *testing.B) {
	dir := b.TempDir()
	r := openLoaded(b, dir)
	const stored = 10_000
	batch := make([]*mock.Mock, 0, 1000)
	for i := range stored {
		batch = append(batch, newMock(b, i+1, jsonDef("default", fmt.Sprintf("/s/%d", i)), t0))
		if len(batch) == cap(batch) {
			mustSave(b, r, batch...)
			batch = batch[:0]
		}
	}
	if info, err := os.Stat(filepath.Join(dir, fileName)); err == nil {
		b.ReportMetric(float64(info.Size()), "file-bytes")
	}
	b.ResetTimer()
	for i := range b.N {
		mustSave(b, r, newMock(b, stored+1+i, jsonDef("default", fmt.Sprintf("/n/%d", i)), t0))
	}
}
