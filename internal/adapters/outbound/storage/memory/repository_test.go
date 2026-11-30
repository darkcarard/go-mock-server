package memory

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

var (
	t0     = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	limits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32}
)

type spec struct {
	n       uint64
	ns      string
	method  string
	path    string
	owner   mock.OwnerID
	status  int
	ttl     int64
	created time.Time
}

func idFor(t testing.TB, n uint64) mock.ID {
	t.Helper()
	var b [16]byte
	binary.BigEndian.PutUint64(b[8:], n)
	id, err := mock.NewID(bytesReader(b[:]))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type bytesReader []byte

func (b bytesReader) Read(p []byte) (int, error) { return copy(p, b), nil }

func build(t testing.TB, s spec) *mock.Mock {
	t.Helper()
	ns, method, path, owner, status, created := s.ns, s.method, s.path, s.owner, s.status, s.created
	if ns == "" {
		ns = "team-a"
	}
	if method == "" {
		method = "GET"
	}
	if path == "" {
		path = fmt.Sprintf("/m/%d", s.n)
	}
	if owner == "" {
		owner = "bob"
	}
	if status == 0 {
		status = 200
	}
	if created.IsZero() {
		created = t0
	}
	def := mock.Definition{Namespace: &ns, Method: method, Path: path, StatusCode: status}
	if s.ttl > 0 {
		def.TTLSeconds = &s.ttl
	}
	m, err := mock.New(idFor(t, s.n), owner, def, created, limits)
	if err != nil {
		t.Fatalf("mock.New(%+v) error = %v", s, err)
	}
	return m
}

func newRepo(t *testing.T, ms ...*mock.Mock) *Repository {
	t.Helper()
	r := New()
	if err := r.Save(context.Background(), ms...); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	return r
}

func list(t *testing.T, r *Repository, q ports.ListQuery) []mock.ID {
	t.Helper()
	if q.Now.IsZero() {
		q.Now = t0
	}
	ms, err := r.List(context.Background(), q)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	ids := make([]mock.ID, len(ms))
	for i, m := range ms {
		ids[i] = m.ID()
	}
	return ids
}

func assertIDs(t *testing.T, got []mock.ID, want ...*mock.Mock) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d mocks %v, want %d", len(got), got, len(want))
	}
	for i, m := range want {
		if got[i] != m.ID() {
			t.Fatalf("mock %d = %s, want %s", i, got[i], m.ID())
		}
	}
}

func ptr[T any](v T) *T { return &v }

// covers: FR-017
func TestRepository_Get_AnyStateOrNotFound(t *testing.T) {
	active := build(t, spec{n: 1})
	deleted := build(t, spec{n: 2}).MarkDeleted("bob", t0, time.Hour)
	expired := build(t, spec{n: 3, ttl: 1})
	r := newRepo(t, active, deleted, expired)

	for _, want := range []*mock.Mock{active, deleted, expired} {
		got, err := r.Get(context.Background(), want.ID())
		if err != nil || got != want {
			t.Errorf("Get(%s) = %v, %v; want the stored mock", want.ID(), got, err)
		}
	}
	missing := idFor(t, 99)
	_, err := r.Get(context.Background(), missing)
	var nf *mock.NotFoundError
	if !errors.As(err, &nf) || nf.ID != string(missing) || !errors.Is(err, mock.ErrMockNotFound) {
		t.Fatalf("Get(missing) error = %v, want *mock.NotFoundError naming it", err)
	}
}

// covers: FR-017
func TestRepository_FindByShape_MatchesNamespaceMethodAndShapeInAnyState(t *testing.T) {
	a := build(t, spec{n: 1, path: "/users/{id}"})
	b := build(t, spec{n: 2, path: "/users/{other}"}).MarkDeleted("bob", t0, time.Hour)
	otherNS := build(t, spec{n: 3, ns: "team-b", path: "/users/{id}"})
	otherMethod := build(t, spec{n: 4, method: "POST", path: "/users/{id}"})
	otherShape := build(t, spec{n: 5, path: "/users/me"})
	r := newRepo(t, a, b, otherNS, otherMethod, otherShape)

	got, err := r.FindByShape(context.Background(), "team-a", "GET", a.Path().Shape())
	if err != nil {
		t.Fatal(err)
	}
	found := map[mock.ID]bool{}
	for _, m := range got {
		found[m.ID()] = true
	}
	if len(got) != 2 || !found[a.ID()] || !found[b.ID()] {
		t.Fatalf("FindByShape() = %v, want exactly %s and %s", got, a.ID(), b.ID())
	}
}

// covers: FR-012, AC-047, AC-048, AC-049
func TestRepository_List_FiltersCombineWithAnd(t *testing.T) {
	nsA := build(t, spec{n: 1, ns: "a", path: "/users/{id}"})
	nsB := build(t, spec{n: 2, ns: "b"})
	bobLocked := build(t, spec{n: 3, ns: "a"}).WithLocked(true)
	carolLocked := build(t, spec{n: 4, ns: "a", owner: "carol"}).WithLocked(true)
	post := build(t, spec{n: 5, ns: "a", method: "POST", status: 201})
	r := newRepo(t, nsA, nsB, bobLocked, carolLocked, post)

	normalized, ferr := mock.ParsePath("//users/{id}/")
	if ferr != nil {
		t.Fatal(ferr)
	}
	tests := []struct {
		name string
		q    ports.ListQuery
		want []*mock.Mock
	}{
		{"no filters", ports.ListQuery{}, []*mock.Mock{nsA, nsB, bobLocked, carolLocked, post}},
		{"namespace a", ports.ListQuery{Namespace: ptr(mock.Namespace("a"))}, []*mock.Mock{nsA, bobLocked, carolLocked, post}},
		{"normalized path", ports.ListQuery{Path: ptr(normalized.String())}, []*mock.Mock{nsA}},
		{"path prefix is not a match", ports.ListQuery{Path: ptr("/users")}, nil},
		{"owner bob and locked", ports.ListQuery{Owner: ptr(mock.OwnerID("bob")), Locked: ptr(true)}, []*mock.Mock{bobLocked}},
		{"unlocked", ports.ListQuery{Locked: ptr(false)}, []*mock.Mock{nsA, nsB, post}},
		{"method", ports.ListQuery{Method: ptr(mock.Method("POST"))}, []*mock.Mock{post}},
		{"status code", ports.ListQuery{StatusCode: ptr(201)}, []*mock.Mock{post}},
		{"namespace and method", ports.ListQuery{Namespace: ptr(mock.Namespace("b")), Method: ptr(mock.Method("POST"))}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertIDs(t, list(t, r, tt.q), tt.want...)
		})
	}
}

// covers: FR-012, AC-051
func TestRepository_List_ExpiredMock_Hidden(t *testing.T) {
	short := build(t, spec{n: 1, ttl: 60})
	forever := build(t, spec{n: 2})
	r := newRepo(t, short, forever)

	assertIDs(t, list(t, r, ports.ListQuery{Now: t0.Add(59 * time.Second)}), short, forever)
	assertIDs(t, list(t, r, ports.ListQuery{Now: t0.Add(60 * time.Second)}), forever)
	if _, err := r.Get(context.Background(), short.ID()); err != nil {
		t.Errorf("expired mock was removed: %v", err)
	}
}

// covers: FR-012, FR-020, AC-068, AC-076
func TestRepository_List_DeletedVisibilityAndRetention(t *testing.T) {
	active := build(t, spec{n: 1, ns: "a"})
	deleted := build(t, spec{n: 2, ns: "a"}).MarkDeleted("alice", t0, 24*time.Hour)
	r := newRepo(t, active, deleted)
	nsA := ptr(mock.Namespace("a"))

	assertIDs(t, list(t, r, ports.ListQuery{Namespace: nsA}), active)
	assertIDs(t, list(t, r, ports.ListQuery{Namespace: nsA, Deleted: true}), deleted)

	justBefore := time.Date(2026, 11, 26, 9, 59, 59, 0, time.UTC)
	purgeAt := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	assertIDs(t, list(t, r, ports.ListQuery{Deleted: true, Now: justBefore}), deleted)
	assertIDs(t, list(t, r, ports.ListQuery{Deleted: true, Now: purgeAt}))
	if _, err := r.Get(context.Background(), deleted.ID()); err != nil {
		t.Errorf("deleted mock past retention was removed: %v", err)
	}
}

// covers: FR-012
func TestRepository_List_OrderAfterAndLimit(t *testing.T) {
	// Inserted out of order; two share a creation time and order by ID.
	c := build(t, spec{n: 3, created: t0.Add(-1 * time.Second)})
	a := build(t, spec{n: 1, created: t0.Add(-3 * time.Second)})
	b2 := build(t, spec{n: 5, created: t0.Add(-2 * time.Second)})
	b1 := build(t, spec{n: 4, created: t0.Add(-2 * time.Second)})
	r := newRepo(t, c, a, b2, b1)

	assertIDs(t, list(t, r, ports.ListQuery{}), a, b1, b2, c)
	assertIDs(t, list(t, r, ports.ListQuery{Limit: 2}), a, b1)
	after := ports.Position{CreatedAt: b1.CreatedAt(), ID: b1.ID()}
	assertIDs(t, list(t, r, ports.ListQuery{After: &after}), b2, c)
	assertIDs(t, list(t, r, ports.ListQuery{After: &after, Limit: 1}), b2)
	assertIDs(t, list(t, r, ports.ListQuery{Limit: -1}), a, b1, b2, c)
}

// covers: FR-017
func TestRepository_Save_ReplacesByIDAndRejectsNilAtomically(t *testing.T) {
	m := build(t, spec{n: 1})
	r := newRepo(t, m)
	locked := m.WithLocked(true)
	other := build(t, spec{n: 2})

	if err := r.Save(context.Background(), other, nil); err == nil {
		t.Fatal("Save() with a nil mock succeeded")
	}
	if _, err := r.Get(context.Background(), other.ID()); err == nil {
		t.Fatal("a failed Save stored part of its mocks")
	}
	if err := r.Save(context.Background()); err != nil {
		t.Fatalf("Save() with no mocks error = %v", err)
	}
	if err := r.Save(context.Background(), locked); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Get(context.Background(), m.ID()); got != locked {
		t.Fatal("Save did not replace the mock by ID")
	}
}

// covers: FR-017
func TestRepository_CancelledContext_EveryMethodReturnsCtxErr(t *testing.T) {
	r := newRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := build(t, spec{n: 1})

	_, errGet := r.Get(ctx, m.ID())
	_, errFind := r.FindByShape(ctx, "team-a", "GET", "/x")
	_, errList := r.List(ctx, ports.ListQuery{Now: t0})
	errSave := r.Save(ctx, m)
	for name, err := range map[string]error{"Get": errGet, "FindByShape": errFind, "List": errList, "Save": errSave} {
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s error = %v, want context.Canceled", name, err)
		}
	}
	if _, err := r.Get(context.Background(), m.ID()); err == nil {
		t.Error("a cancelled Save stored the mock")
	}
}

// covers: FR-017
func TestRepository_SaveSeveral_ReadersSeeAllOrNone(t *testing.T) {
	r := newRepo(t)
	const batches, size = 200, 5
	all := make([][]*mock.Mock, batches) // built here: build may call t.Fatal
	for i := range batches {
		all[i] = make([]*mock.Mock, size)
		for j := range size {
			all[i][j] = build(t, spec{n: uint64(i*size + j + 1)})
		}
	}
	firstID := all[0][0].ID()
	var wg sync.WaitGroup
	wg.Go(func() {
		for _, batch := range all {
			if err := r.Save(context.Background(), batch...); err != nil {
				t.Error(err)
				return
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			for range batches {
				ms, err := r.List(context.Background(), ports.ListQuery{Now: t0})
				if err != nil {
					t.Error(err)
					return
				}
				if len(ms)%size != 0 {
					t.Errorf("reader saw %d mocks, a partial batch", len(ms))
					return
				}
				_, _ = r.FindByShape(context.Background(), "team-a", "GET", "/m/1")
				_, _ = r.Get(context.Background(), firstID)
			}
		})
	}
	wg.Wait()
	if got := len(list(t, r, ports.ListQuery{})); got != batches*size {
		t.Fatalf("%d mocks stored, want %d", got, batches*size)
	}
}

// purgeFixture is the population of AC-021: 3 expired mocks (one of them
// also deleted), 2 deleted mocks past purge_at, 1 deleted mock within its
// retention and 1 active mock, at purgeNow.
type purgeFixture struct {
	expired, retentionEnded []*mock.Mock
	restorable, active      *mock.Mock
}

var purgeNow = t0.Add(2 * time.Hour)

func newPurgeFixture(t *testing.T) purgeFixture {
	t.Helper()
	day := 24 * time.Hour
	return purgeFixture{
		expired: []*mock.Mock{
			build(t, spec{n: 1, ttl: 60}),
			build(t, spec{n: 2, ttl: 3600}),
			build(t, spec{n: 3, ttl: 60}).MarkDeleted("bob", t0, day), // expired within its retention
		},
		retentionEnded: []*mock.Mock{
			build(t, spec{n: 4}).MarkDeleted("bob", t0, time.Hour),
			build(t, spec{n: 5}).MarkDeleted("alice", t0, 2*time.Hour), // purge_at == purgeNow
		},
		restorable: build(t, spec{n: 6}).MarkDeleted("bob", t0, day),
		active:     build(t, spec{n: 7, ttl: 86400}),
	}
}

func (f purgeFixture) all() []*mock.Mock {
	return append(append(append([]*mock.Mock{}, f.expired...), f.retentionEnded...), f.restorable, f.active)
}

// covers: FR-008, AC-021
func TestRepositoryPurge_MixedStates_RemovesOnlyExpiredAndRetentionEnded(t *testing.T) {
	f := newPurgeFixture(t)
	r := newRepo(t, f.all()...)

	got, err := r.Purge(context.Background(), purgeNow, 100)

	if err != nil {
		t.Fatalf("Purge() error = %v", err)
	}
	ids := make([]mock.ID, len(got))
	for i, m := range got {
		ids[i] = m.ID()
	}
	assertIDs(t, ids, append(append([]*mock.Mock{}, f.expired...), f.retentionEnded...)...)
	for _, m := range got {
		if _, err := r.Get(context.Background(), m.ID()); !errors.Is(err, mock.ErrMockNotFound) {
			t.Errorf("Get(%s) after Purge = %v, want not found", m.ID(), err)
		}
	}
	for _, m := range []*mock.Mock{f.restorable, f.active} {
		if _, err := r.Get(context.Background(), m.ID()); err != nil {
			t.Errorf("Get(%s) after Purge = %v, want it kept", m.ID(), err)
		}
	}
}

// covers: FR-008
func TestRepositoryPurge_Limit_RemovesFirstInListingOrder(t *testing.T) {
	f := newPurgeFixture(t)
	r := newRepo(t, f.all()...)

	first, err := r.Purge(context.Background(), purgeNow, 2)
	if err != nil {
		t.Fatal(err)
	}
	rest, err := r.Purge(context.Background(), purgeNow, 100)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.Purge(context.Background(), purgeNow, 100)
	if err != nil {
		t.Fatal(err)
	}

	if len(first) != 2 || first[0].ID() != f.expired[0].ID() || first[1].ID() != f.expired[1].ID() {
		t.Fatalf("first batch = %d mocks, want the first two in listing order", len(first))
	}
	if len(rest) != 3 {
		t.Fatalf("second batch = %d mocks, want the remaining 3", len(rest))
	}
	if len(again) != 0 {
		t.Fatalf("third batch = %d mocks, want none", len(again))
	}
}

// covers: FR-008, AC-022
func TestRepositoryPurge_RestoredBeforePurgeAt_Kept(t *testing.T) {
	deleted := build(t, spec{n: 1}).MarkDeleted("bob", t0, time.Hour)
	r := newRepo(t, deleted)
	if err := r.Save(context.Background(), deleted.Restored()); err != nil {
		t.Fatal(err)
	}

	got, err := r.Purge(context.Background(), t0.Add(2*time.Hour), 100)

	if err != nil || len(got) != 0 {
		t.Fatalf("Purge() = %d mocks, %v; want none", len(got), err)
	}
	assertIDs(t, list(t, r, ports.ListQuery{Now: t0.Add(2 * time.Hour)}), deleted)
}

// covers: FR-008
func TestRepositoryPurge_BadLimitOrCancelled_Errors(t *testing.T) {
	r := newRepo(t, build(t, spec{n: 1, ttl: 60}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := r.Purge(ctx, purgeNow, 10); !errors.Is(err, context.Canceled) {
		t.Errorf("Purge(cancelled) error = %v, want context.Canceled", err)
	}
	for _, limit := range []int{0, -1} {
		if _, err := r.Purge(context.Background(), purgeNow, limit); err == nil {
			t.Errorf("Purge(limit %d) succeeded, want an error", limit)
		}
	}
	if _, err := r.Get(context.Background(), idFor(t, 1)); err != nil {
		t.Error("a failed Purge removed the mock")
	}
}

// covers: FR-008
func TestRepositoryPurgeable_SameSelectionAsPurgeWithoutRemoving(t *testing.T) {
	f := newPurgeFixture(t)
	r := newRepo(t, f.all()...)
	ctx := context.Background()

	got, err := r.Purgeable(ctx, purgeNow, 2)

	if err != nil || len(got) != 2 || got[0].ID() != f.expired[0].ID() || got[1].ID() != f.expired[1].ID() {
		t.Fatalf("Purgeable(limit 2) = %d mocks, %v; want the first two in listing order", len(got), err)
	}
	for _, m := range f.all() {
		if _, err := r.Get(ctx, m.ID()); err != nil {
			t.Fatalf("Purgeable removed %s", m.ID())
		}
	}
	removed, err := r.Purge(ctx, purgeNow, 2)
	if err != nil || removed[0] != got[0] || removed[1] != got[1] {
		t.Fatal("Purge with the same arguments removed other mocks")
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.Purgeable(cctx, purgeNow, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("Purgeable(cancelled) error = %v", err)
	}
	if _, err := r.Purgeable(ctx, purgeNow, 0); err == nil {
		t.Error("Purgeable(limit 0) succeeded")
	}
}

// covers: FR-008
func TestRepositoryDelete_RemovesGivenIDsInAnyState(t *testing.T) {
	f := newPurgeFixture(t)
	r := newRepo(t, f.all()...)
	ctx := context.Background()

	r.Delete(f.active.ID(), f.retentionEnded[0].ID(), idFor(t, 999))

	for _, m := range []*mock.Mock{f.active, f.retentionEnded[0]} {
		if _, err := r.Get(ctx, m.ID()); !errors.Is(err, mock.ErrMockNotFound) {
			t.Errorf("Get(%s) after Delete = %v, want not found", m.ID(), err)
		}
	}
	if _, err := r.Get(ctx, f.restorable.ID()); err != nil {
		t.Errorf("Delete removed a mock it was not given: %v", err)
	}
}
