package admin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// withTTL returns def(ns, path) with a TTL in seconds.
func withTTL(ns, path string, ttl int64) mock.Definition {
	d := def(ns, path)
	d.TTLSeconds = i64p(ttl)
	return d
}

// purgeProbeRepo wraps fakeRepo to observe how the service calls Purge.
// Every Purge call checks that the service's write mutex is held, and
// counts the calls where it was free. With ignoreCtx set, Purge runs with a
// fresh context, so only the service's own check can stop a cancelled pass.
type purgeProbeRepo struct {
	*fakeRepo
	svc       *Service
	ignoreCtx bool

	mu       sync.Mutex
	unlocked int
}

func (r *purgeProbeRepo) Purge(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error) {
	if r.svc.mu.TryLock() {
		r.svc.mu.Unlock()
		r.mu.Lock()
		r.unlocked++
		r.mu.Unlock()
	}
	if r.ignoreCtx {
		ctx = context.Background()
	}
	return r.fakeRepo.Purge(ctx, now, limit)
}

// unlockedCalls returns how many Purge calls ran without the write mutex.
func (r *purgeProbeRepo) unlockedCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.unlocked
}

// newProbeFixture returns a fixture whose service uses a purgeProbeRepo
// over the fixture's fake repository.
func newProbeFixture(t *testing.T) (fixture, *purgeProbeRepo) {
	t.Helper()
	f := newFixture(t)
	probe := &purgeProbeRepo{fakeRepo: f.repo}
	f.svc = NewService(probe, f.index, f.clock, &seqReader{}, f.svc.cfg)
	probe.svc = f.svc
	return f, probe
}

// covers: FR-008, AC-021
func TestServicePurge_MixedStates_RemovesOnlyPurgeableAndCountsThem(t *testing.T) {
	f := newFixture(t)
	var expired, deletedPast []*mock.Mock
	for i := range 3 {
		expired = append(expired, f.mustCreate(t, alice, withTTL("team-a", fmt.Sprintf("/expired/%d", i), 60)))
	}
	// One expired mock that is also deleted counts as expired.
	expired[2] = f.put(t, expired[2].MarkDeleted("alice", t0, testRetention))
	for i := range 2 {
		m := f.mustCreate(t, alice, def("team-a", fmt.Sprintf("/deleted/%d", i)))
		if err := f.svc.DeleteMock(context.Background(), alice, string(m.ID())); err != nil {
			t.Fatal(err)
		}
		deletedPast = append(deletedPast, m)
	}
	f.clock.Advance(testRetention) // past the purge time of every deletion above
	retained := f.mustCreate(t, alice, def("team-a", "/retained"))
	if err := f.svc.DeleteMock(context.Background(), alice, string(retained.ID())); err != nil {
		t.Fatal(err)
	}
	active := f.mustCreate(t, alice, def("team-a", "/active"))

	got, err := f.svc.Purge(context.Background())

	if err != nil {
		t.Fatalf("Purge() error = %v", err)
	}
	if want := (PurgeResult{Expired: 3, Deleted: 2}); got != want {
		t.Fatalf("Purge() = %+v, want %+v", got, want)
	}
	for _, m := range slices.Concat(expired, deletedPast) {
		if _, err := f.repo.Get(context.Background(), m.ID()); !errors.Is(err, mock.ErrMockNotFound) {
			t.Errorf("purged mock %s still stored (err = %v)", m.ID(), err)
		}
	}
	if m := f.stored(t, retained.ID()); !m.IsRestorable(f.clock.Now()) {
		t.Error("the deleted mock within its retention is no longer restorable")
	}
	if m := f.stored(t, active.ID()); !m.IsActive(f.clock.Now()) {
		t.Error("the active mock is no longer active")
	}
	if f.index.indexed(active.ID()) == nil {
		t.Error("the active mock left the index")
	}
	calls := f.index.removeCalls()
	if len(calls) != 1 || len(calls[0]) != 5 {
		t.Fatalf("index.Remove calls = %v, want one call with the 5 purged IDs", calls)
	}
	for _, m := range expired {
		if f.index.indexed(m.ID()) != nil {
			t.Errorf("expired mock %s still indexed", m.ID())
		}
	}
}

// covers: FR-008, AC-022
func TestServicePurge_RestoredBeforePurgeTime_StaysActive(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, alice, def("team-a", "/items/{id}"))
	if err := f.svc.DeleteMock(context.Background(), alice, string(m.ID())); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(testRetention - time.Second)
	if _, err := f.svc.RestoreMock(context.Background(), alice, string(m.ID())); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Hour) // past the original purge time

	got, err := f.svc.Purge(context.Background())

	if err != nil || got != (PurgeResult{}) {
		t.Fatalf("Purge() = %+v, %v; want nothing removed", got, err)
	}
	if !f.stored(t, m.ID()).IsActive(f.clock.Now()) || f.index.indexed(m.ID()) == nil {
		t.Fatal("the restored mock is not active and indexed after the purge")
	}
}

// covers: FR-008, AC-022
func TestServicePurge_ConcurrentWithRestore_SerializedAndRestoredMockSurvives(t *testing.T) {
	f, probe := newProbeFixture(t)
	// Enough expired mocks for several batches, so the pass releases the
	// write mutex while the restore runs.
	for i := range 2*purgeBatch + 10 {
		f.put(t, mustMock(t, f, withTTL("bulk", fmt.Sprintf("/m/%d", i), 1)))
	}
	m := f.mustCreate(t, alice, def("team-a", "/restored"))
	if err := f.svc.DeleteMock(context.Background(), alice, string(m.ID())); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute) // every bulk mock expired; m still restorable

	var wg sync.WaitGroup
	var purgeErr, restoreErr error
	var res PurgeResult
	wg.Go(func() { res, purgeErr = f.svc.Purge(context.Background()) })
	wg.Go(func() { _, restoreErr = f.svc.RestoreMock(context.Background(), alice, string(m.ID())) })
	wg.Wait()

	if purgeErr != nil || restoreErr != nil {
		t.Fatalf("Purge() error = %v, RestoreMock() error = %v", purgeErr, restoreErr)
	}
	if res != (PurgeResult{Expired: 2*purgeBatch + 10}) {
		t.Fatalf("Purge() = %+v, want every bulk mock expired", res)
	}
	if !f.stored(t, m.ID()).IsActive(f.clock.Now()) || f.index.indexed(m.ID()) == nil {
		t.Fatal("the restored mock is not active and indexed")
	}
	if n := len(f.repo.purgeCalls()); n != 3 {
		t.Fatalf("repository Purge calls = %d, want 3 batches", n)
	}
	if n := probe.unlockedCalls(); n != 0 {
		t.Fatalf("%d repository Purge calls ran without the write mutex, want 0", n)
	}
}

// mustMock builds a mock owned by alice at the fixture's current time,
// without the service, so tests can store many quickly.
func mustMock(t *testing.T, f fixture, d mock.Definition) *mock.Mock {
	t.Helper()
	id, err := mock.NewID(f.svc.ids)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mock.New(id, alice.OwnerID(), d, f.clock.Now(), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// covers: FR-008, NFR-003
func TestServicePurge_ManyMocks_BatchesOf1000(t *testing.T) {
	f := newFixture(t)
	const total = 2*purgeBatch + 1
	for i := range total {
		f.put(t, mustMock(t, f, withTTL("bulk", fmt.Sprintf("/m/%d", i), 1)))
	}
	f.clock.Advance(time.Second)

	got, err := f.svc.Purge(context.Background())

	if err != nil || got != (PurgeResult{Expired: total}) {
		t.Fatalf("Purge() = %+v, %v; want %d expired", got, err, total)
	}
	// Two full batches, then one short batch ends the pass.
	if limits := f.repo.purgeCalls(); !slices.Equal(limits, []int{purgeBatch, purgeBatch, purgeBatch}) {
		t.Fatalf("repository Purge limits = %v, want three batches of %d", limits, purgeBatch)
	}
	var sizes []int
	for _, ids := range f.index.removeCalls() {
		sizes = append(sizes, len(ids))
	}
	if !slices.Equal(sizes, []int{purgeBatch, purgeBatch, 1}) {
		t.Fatalf("index.Remove sizes = %v, want [1000 1000 1]", sizes)
	}
}

// covers: FR-008
func TestServicePurge_ExactlyOneBatch_StopsAfterEmptyBatch(t *testing.T) {
	f := newFixture(t)
	for i := range purgeBatch {
		f.put(t, mustMock(t, f, withTTL("bulk", fmt.Sprintf("/m/%d", i), 1)))
	}
	f.clock.Advance(time.Second)

	got, err := f.svc.Purge(context.Background())

	if err != nil || got.Expired != purgeBatch {
		t.Fatalf("Purge() = %+v, %v", got, err)
	}
	if n := len(f.repo.purgeCalls()); n != 2 {
		t.Fatalf("repository Purge calls = %d, want 2", n)
	}
	if n := len(f.index.removeCalls()); n != 1 {
		t.Fatalf("index.Remove calls = %d, want 1 (an empty batch removes nothing)", n)
	}
}

// covers: FR-008
func TestServicePurge_SecondBatchFails_ReturnsCountsSoFar(t *testing.T) {
	f := newFixture(t)
	for i := range purgeBatch + 5 {
		f.put(t, mustMock(t, f, withTTL("bulk", fmt.Sprintf("/m/%d", i), 1)))
	}
	f.clock.Advance(time.Second)
	f.repo.failPurgeAfter = 2

	got, err := f.svc.Purge(context.Background())

	if !errors.Is(err, errPurgeFailed) {
		t.Fatalf("Purge() error = %v, want errPurgeFailed", err)
	}
	if got != (PurgeResult{Expired: purgeBatch}) {
		t.Fatalf("Purge() = %+v, want the first batch only", got)
	}
	if calls := f.index.removeCalls(); len(calls) != 1 || len(calls[0]) != purgeBatch {
		t.Fatal("the index did not lose exactly the first batch")
	}
	if n := f.activeCount(t); n != 0 {
		t.Fatalf("active mocks = %d, want 0 (all expired)", n)
	}
	f.repo.mu.Lock()
	left := len(f.repo.mocks)
	f.repo.mu.Unlock()
	if left != 5 {
		t.Fatalf("stored mocks = %d, want the 5 of the failed batch", left)
	}
}

// covers: FR-008
func TestServicePurge_CancelledContext_RemovesNothing(t *testing.T) {
	// The repository ignores the context, so the pass stops only if the
	// service checks it before each batch.
	f, probe := newProbeFixture(t)
	probe.ignoreCtx = true
	m := f.mustCreate(t, alice, withTTL("team-a", "/x", 1))
	f.clock.Advance(time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.svc.Purge(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Purge() error = %v, want context.Canceled", err)
	}
	f.stored(t, m.ID())
	if n := len(f.repo.purgeCalls()); n != 0 {
		t.Fatalf("repository Purge calls = %d, want 0", n)
	}
	if len(f.index.removeCalls()) != 0 {
		t.Fatal("the index changed")
	}
}

// covers: FR-008
func TestServicePurge_NothingPurgeable_NoIndexChange(t *testing.T) {
	f := newFixture(t)
	f.mustCreate(t, alice, def("team-a", "/x"))

	got, err := f.svc.Purge(context.Background())

	if err != nil || got != (PurgeResult{}) {
		t.Fatalf("Purge() = %+v, %v; want nothing", got, err)
	}
	if len(f.index.removeCalls()) != 0 {
		t.Fatal("index.Remove called with nothing to remove")
	}
}
