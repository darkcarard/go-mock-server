package admin

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// createN creates n mocks in namespace ns, one second apart, and returns them
// in creation order.
func (f fixture) createN(t *testing.T, who auth.Identity, ns string, n int) []*mock.Mock {
	t.Helper()
	out := make([]*mock.Mock, n)
	for i := range n {
		out[i] = f.mustCreate(t, who, def(ns, "/m/"+strconv.Itoa(i)))
		f.clock.Advance(time.Second)
	}
	return out
}

func (f fixture) list(t *testing.T, req ListRequest) Page {
	t.Helper()
	p, err := f.svc.ListMocks(context.Background(), alice, req)
	if err != nil {
		t.Fatalf("ListMocks() error = %v", err)
	}
	if p.Mocks == nil {
		t.Fatal("ListMocks() returned nil Mocks, want a non-nil slice")
	}
	return p
}

// listAll follows next_cursor until it is absent and returns the page sizes
// and every mock in order.
func (f fixture) listAll(t *testing.T, req ListRequest) (sizes []int, all []mock.ID) {
	t.Helper()
	for range 1000 {
		p := f.list(t, req)
		sizes = append(sizes, len(p.Mocks))
		for _, m := range p.Mocks {
			all = append(all, m.ID())
		}
		if p.NextCursor == "" {
			return sizes, all
		}
		req.Cursor = strp(p.NextCursor)
	}
	t.Fatal("listing did not end")
	return nil, nil
}

func idsOf(ms []*mock.Mock) []mock.ID {
	out := make([]mock.ID, len(ms))
	for i, m := range ms {
		out[i] = m.ID()
	}
	return out
}

func assertIDs(t *testing.T, got, want []mock.ID) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d mocks %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("mock %d = %s, want %s (got %v, want %v)", i, got[i], want[i], got, want)
		}
	}
}

func assertQueryError(t *testing.T, err error, param string) {
	t.Helper()
	var qe *QueryError
	if !errors.Is(err, ErrInvalidQuery) || !errors.As(err, &qe) {
		t.Fatalf("error = %v, want a *QueryError", err)
	}
	if qe.Param != param {
		t.Fatalf("QueryError.Param = %q, want %q", qe.Param, param)
	}
}

// covers: FR-012, AC-047
func TestListMocks_NamespaceFilter_OnlyThatNamespace(t *testing.T) {
	f := newFixture(t)
	a := f.createN(t, bob, "a", 2)
	f.createN(t, bob, "b", 2)

	assertIDs(t, idsOf(f.list(t, ListRequest{Namespace: strp("a")}).Mocks), idsOf(a))
}

// covers: FR-012, AC-048
func TestListMocks_PathFilter_NormalizedExactMatch(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/users/{id}"))

	assertIDs(t, idsOf(f.list(t, ListRequest{Path: strp("//users/{id}/")}).Mocks), []mock.ID{m.ID()})
	assertIDs(t, idsOf(f.list(t, ListRequest{Path: strp("/users")}).Mocks), nil)
}

// covers: FR-012, AC-049
func TestListMocks_OwnerAndLocked_CombineWithAnd(t *testing.T) {
	f := newFixture(t)
	carol := auth.Identity{ID: "carol", Role: auth.RoleEditor}
	bobLocked := f.put(t, f.mustCreate(t, bob, def("team-a", "/1")).WithLocked(true))
	f.mustCreate(t, bob, def("team-a", "/2"))
	f.put(t, f.mustCreate(t, carol, def("team-a", "/3")).WithLocked(true))
	f.mustCreate(t, carol, def("team-a", "/4"))

	got := f.list(t, ListRequest{Owner: strp("bob"), Locked: strp("true")})

	assertIDs(t, idsOf(got.Mocks), []mock.ID{bobLocked.ID()})
}

// covers: FR-012, AC-050
func TestListMocks_MethodAnyCase_FiltersByUpperCase(t *testing.T) {
	f := newFixture(t)
	get := f.mustCreate(t, bob, def("team-a", "/x"))
	post := def("team-a", "/x")
	post.Method = "POST"
	f.mustCreate(t, bob, post)

	assertIDs(t, idsOf(f.list(t, ListRequest{Method: strp("get")}).Mocks), []mock.ID{get.ID()})
}

// covers: FR-012
func TestListMocks_StatusCodeFilter_ExactMatch(t *testing.T) {
	f := newFixture(t)
	f.mustCreate(t, bob, def("team-a", "/ok"))
	created := def("team-a", "/created")
	created.StatusCode = 201
	m := f.mustCreate(t, bob, created)

	assertIDs(t, idsOf(f.list(t, ListRequest{StatusCode: strp("201")}).Mocks), []mock.ID{m.ID()})
}

// covers: FR-012, AC-052, AC-056
func TestListMocks_InvalidValues_RejectedNamingParameter(t *testing.T) {
	tests := []struct {
		name  string
		req   ListRequest
		param string
	}{
		{"unknown method", ListRequest{Method: strp("FETCH")}, "method"},
		{"empty method", ListRequest{Method: strp("")}, "method"},
		{"status not a number", ListRequest{StatusCode: strp("abc")}, "status_code"},
		{"status below range", ListRequest{StatusCode: strp("199")}, "status_code"},
		{"status above range", ListRequest{StatusCode: strp("600")}, "status_code"},
		{"locked yes", ListRequest{Locked: strp("yes")}, "locked"},
		{"locked 1", ListRequest{Locked: strp("1")}, "locked"},
		{"deleted TRUE", ListRequest{Deleted: strp("TRUE")}, "deleted"},
		{"empty namespace", ListRequest{Namespace: strp("")}, "namespace"},
		{"upper-case namespace", ListRequest{Namespace: strp("Team")}, "namespace"},
		{"relative path", ListRequest{Path: strp("users")}, "path"},
		{"owner with space", ListRequest{Owner: strp("b ob")}, "owner"},
		{"limit 0", ListRequest{Limit: strp("0")}, "limit"},
		{"limit 501", ListRequest{Limit: strp("501")}, "limit"},
		{"limit abc", ListRequest{Limit: strp("abc")}, "limit"},
		{"limit negative", ListRequest{Limit: strp("-1")}, "limit"},
		{"cursor not issued", ListRequest{Cursor: strp("bogus")}, "cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			_, err := f.svc.ListMocks(context.Background(), alice, tt.req)
			assertQueryError(t, err, tt.param)
		})
	}
}

// covers: FR-013
func TestListMocks_LimitBounds_1And500Accepted(t *testing.T) {
	f := newFixture(t)
	f.createN(t, bob, "team-a", 2)

	if got := f.list(t, ListRequest{Limit: strp("1")}); len(got.Mocks) != 1 || got.NextCursor == "" {
		t.Errorf("limit=1: %d mocks, next %q; want 1 and a cursor", len(got.Mocks), got.NextCursor)
	}
	if got := f.list(t, ListRequest{Limit: strp("500")}); len(got.Mocks) != 2 || got.NextCursor != "" {
		t.Errorf("limit=500: %d mocks, next %q; want 2 and no cursor", len(got.Mocks), got.NextCursor)
	}
}

// covers: FR-012, AC-053
func TestListMocks_NoMatch_EmptyNonNilPageWithoutCursor(t *testing.T) {
	f := newFixture(t)
	f.createN(t, bob, "team-a", 2)

	got := f.list(t, ListRequest{Namespace: strp("nothing-here")})

	if len(got.Mocks) != 0 || got.NextCursor != "" {
		t.Fatalf("got %d mocks and cursor %q, want an empty last page", len(got.Mocks), got.NextCursor)
	}
}

// covers: FR-013, AC-054
func TestListMocks_120Mocks_PagesOf50_50_20InCreationOrder(t *testing.T) {
	f := newFixture(t)
	ms := f.createN(t, bob, "team-a", 120)

	sizes, all := f.listAll(t, ListRequest{})

	if len(sizes) != 3 || sizes[0] != 50 || sizes[1] != 50 || sizes[2] != 20 {
		t.Fatalf("page sizes = %v, want [50 50 20]", sizes)
	}
	assertIDs(t, all, idsOf(ms))
}

// covers: FR-013
func TestListMocks_ExactMultipleOfLimit_NoTrailingEmptyPage(t *testing.T) {
	f := newFixture(t)
	f.createN(t, bob, "team-a", 4)

	sizes, _ := f.listAll(t, ListRequest{Limit: strp("2")})

	if len(sizes) != 2 {
		t.Fatalf("page sizes = %v, want [2 2]", sizes)
	}
}

// covers: FR-013
func TestListMocks_SameCreationTime_OrderedByID(t *testing.T) {
	f := newFixture(t)
	var want []mock.ID
	for i := range 5 {
		want = append(want, f.mustCreate(t, bob, def("team-a", "/same/"+strconv.Itoa(i))).ID())
	}

	_, all := f.listAll(t, ListRequest{Limit: strp("2")})

	assertIDs(t, all, want) // seqReader yields increasing IDs
}

// covers: FR-013, AC-055
func TestListMocks_WritesBetweenPages_EverySurvivorExactlyOnce(t *testing.T) {
	f := newFixture(t)
	ms := f.createN(t, bob, "team-a", 10)
	req := ListRequest{Limit: strp("3")}

	first := f.list(t, req)
	seen := idsOf(first.Mocks)
	// Between pages: delete one mock already returned and one not yet
	// returned, and create two new ones.
	for _, m := range []*mock.Mock{ms[1], ms[6]} {
		if err := f.svc.DeleteMock(context.Background(), bob, string(m.ID())); err != nil {
			t.Fatal(err)
		}
	}
	f.createN(t, bob, "team-a-new", 2)

	req.Cursor = strp(first.NextCursor)
	_, rest := f.listAll(t, req)
	seen = append(seen, rest...)

	count := map[mock.ID]int{}
	for _, id := range seen {
		count[id]++
	}
	for i, m := range ms {
		if i == 1 || i == 6 {
			continue // did not exist for the whole iteration
		}
		if count[m.ID()] != 1 {
			t.Errorf("mock %d (%s) returned %d times, want exactly once", i, m.ID(), count[m.ID()])
		}
	}
	for id, n := range count {
		if n > 1 {
			t.Errorf("mock %s returned %d times", id, n)
		}
	}
}

// covers: FR-012, AC-068, AC-038
func TestListMocks_DeletedFilter_SeparatesActiveAndDeleted(t *testing.T) {
	f := newFixture(t)
	active := f.mustCreate(t, bob, def("a", "/active"))
	gone := f.mustCreate(t, bob, def("a", "/gone"))
	if err := f.svc.DeleteMock(context.Background(), root, string(gone.ID())); err != nil {
		t.Fatal(err)
	}

	assertIDs(t, idsOf(f.list(t, ListRequest{Namespace: strp("a")}).Mocks), []mock.ID{active.ID()})
	assertIDs(t, idsOf(f.list(t, ListRequest{Namespace: strp("a"), Deleted: strp("false")}).Mocks), []mock.ID{active.ID()})

	deleted := f.list(t, ListRequest{Namespace: strp("a"), Deleted: strp("true")}).Mocks
	assertIDs(t, idsOf(deleted), []mock.ID{gone.ID()})
	d, ok := deleted[0].Deletion()
	if !ok || d.By != "root" || !d.At.Equal(t0) || !d.PurgeAt.Equal(t0.Add(testRetention)) {
		t.Errorf("Deletion() = %+v, %v; want by root at %v, purge at %v", d, ok, t0, t0.Add(testRetention))
	}
}

// covers: FR-012, FR-020, AC-051, AC-076
func TestListMocks_ExpiredOrPastRetention_NotListed(t *testing.T) {
	f := newFixture(t)
	short := def("team-a", "/short")
	short.TTLSeconds = i64p(60)
	f.mustCreate(t, bob, short)
	gone := f.mustCreate(t, bob, def("team-a", "/gone"))
	if err := f.svc.DeleteMock(context.Background(), bob, string(gone.ID())); err != nil {
		t.Fatal(err)
	}

	f.clock.Set(t0.Add(testRetention - time.Second))
	assertIDs(t, idsOf(f.list(t, ListRequest{}).Mocks), nil)
	assertIDs(t, idsOf(f.list(t, ListRequest{Deleted: strp("true")}).Mocks), []mock.ID{gone.ID()})

	f.clock.Set(t0.Add(testRetention))
	assertIDs(t, idsOf(f.list(t, ListRequest{Deleted: strp("true")}).Mocks), nil)
}

// covers: FR-013, AC-057
func TestListMocks_CursorWithOtherFilters_RejectedNamingCursor(t *testing.T) {
	f := newFixture(t)
	f.createN(t, bob, "team-a", 3)
	first := f.list(t, ListRequest{Namespace: strp("team-a"), Limit: strp("1")})

	_, err := f.svc.ListMocks(context.Background(), alice, ListRequest{Namespace: strp("team-b"), Limit: strp("1"), Cursor: strp(first.NextCursor)})
	assertQueryError(t, err, "cursor")

	// The page size is not a filter, and equivalent spellings are the same filters.
	if _, err := f.svc.ListMocks(context.Background(), alice, ListRequest{Namespace: strp("team-a"), Limit: strp("2"), Deleted: strp("false"), Cursor: strp(first.NextCursor)}); err != nil {
		t.Errorf("same filters with another limit: error = %v", err)
	}
}

// covers: FR-012
func TestListMocks_CancelledContext_ReturnsContextError(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.svc.ListMocks(ctx, alice, ListRequest{})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
