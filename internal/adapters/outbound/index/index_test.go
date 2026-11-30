package index

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

var (
	t0     = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	limits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32}
)

func newMock(t testing.TB, id int, ns, method, path string) *mock.Mock {
	t.Helper()
	d := mock.Definition{Method: method, Path: path, StatusCode: 200}
	if ns != "" {
		d.Namespace = &ns
	}
	m, err := mock.New(mock.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", id)), "bob", d, t0, limits)
	if err != nil {
		t.Fatalf("mock.New(%s %s): %v", method, path, err)
	}
	return m
}

func candidates(x *Index, ns, method, path string) []*mock.Mock {
	return x.Candidates(mock.Namespace(ns), mock.Method(method), mock.NormalizeRequestPath(path), nil)
}

func sameSet(got, want []*mock.Mock) bool {
	if len(got) != len(want) {
		return false
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			return false
		}
	}
	return true
}

func paths(ms []*mock.Mock) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Path().String()
	}
	return out
}

// covers: AC-016
func TestIndex_StaticAndParameterBranches_BothCollectedAndSelectPicksStatic(t *testing.T) {
	me := newMock(t, 1, "", "GET", "/users/me")
	byID := newMock(t, 2, "", "GET", "/users/{id}")
	other := newMock(t, 3, "", "GET", "/orders/{id}")
	x := New()
	x.Apply(me, byID, other)

	got := candidates(x, "default", "GET", "/users/me")
	if !sameSet(got, []*mock.Mock{me, byID}) {
		t.Fatalf("candidates for /users/me = %v, want /users/me and /users/{id}", paths(got))
	}
	req := mock.Request{Namespace: "default", Method: "GET", Segments: mock.NormalizeRequestPath("/users/me")}
	if winner, _, ok := mock.Select(got, req, t0); !ok || winner != me {
		t.Fatalf("Select chose %v, want /users/me", winner)
	}

	got = candidates(x, "default", "GET", "/users/7")
	if !sameSet(got, []*mock.Mock{byID}) {
		t.Fatalf("candidates for /users/7 = %v, want /users/{id}", paths(got))
	}
}

// covers: FR-004
func TestIndex_MixedDepths_EveryMatchingShapeCollected(t *testing.T) {
	a := newMock(t, 1, "", "GET", "/a/{x}/c")
	b := newMock(t, 2, "", "GET", "/a/b/{y}")
	c := newMock(t, 3, "", "GET", "/a/b/c")
	short := newMock(t, 4, "", "GET", "/a/b")
	long := newMock(t, 5, "", "GET", "/a/b/c/d")
	x := New()
	x.Apply(a, b, c, short, long)

	if got := candidates(x, "default", "GET", "/a/b/c"); !sameSet(got, []*mock.Mock{a, b, c}) {
		t.Fatalf("candidates = %v, want the three three-segment paths", paths(got))
	}
	if got := candidates(x, "default", "GET", "/a/z/c"); !sameSet(got, []*mock.Mock{a}) {
		t.Fatalf("candidates = %v, want /a/{x}/c", paths(got))
	}
}

// covers: FR-004
func TestIndex_RootPath_CollectedOnlyForRootRequest(t *testing.T) {
	root := newMock(t, 1, "", "GET", "/")
	param := newMock(t, 2, "", "GET", "/{x}")
	x := New()
	x.Apply(root, param)

	if got := candidates(x, "default", "GET", "/"); !sameSet(got, []*mock.Mock{root}) {
		t.Fatalf("candidates for / = %v, want only /", paths(got))
	}
	if got := candidates(x, "default", "GET", "//"); !sameSet(got, []*mock.Mock{root}) {
		t.Fatalf("candidates for // = %v, want only /", paths(got))
	}
}

// covers: FR-004
func TestIndex_EmptySegment_NeverMatchesParameter(t *testing.T) {
	x := New()
	x.Apply(newMock(t, 1, "", "GET", "/users/{id}"))

	got := x.Candidates("default", "GET", []string{"users", ""}, nil)
	if len(got) != 0 {
		t.Fatalf("candidates = %v, want none for an empty segment", paths(got))
	}
}

// covers: FR-005
func TestIndex_OtherNamespaceOrMethod_NoCandidates(t *testing.T) {
	x := New()
	x.Apply(newMock(t, 1, "suite-a", "GET", "/items"))

	for _, tt := range []struct{ ns, method string }{{"suite-b", "GET"}, {"default", "GET"}, {"suite-a", "HEAD"}, {"suite-a", "get"}} {
		if got := candidates(x, tt.ns, tt.method, "/items"); len(got) != 0 {
			t.Errorf("candidates in %s %s = %v, want none", tt.ns, tt.method, paths(got))
		}
	}
}

// covers: AC-018
func TestIndex_DeletedMock_Removed(t *testing.T) {
	m := newMock(t, 1, "", "GET", "/items")
	keep := newMock(t, 2, "", "GET", "/items/{id}")
	x := New()
	x.Apply(m, keep)

	for name, deleted := range map[string]*mock.Mock{
		"within retention": m.MarkDeleted("bob", t0, time.Hour),
		"after retention":  m.MarkDeleted("bob", t0.Add(-48*time.Hour), time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			x.Apply(m)
			x.Apply(deleted)

			if got := candidates(x, "default", "GET", "/items"); len(got) != 0 {
				t.Fatalf("candidates = %v, want none after the deletion", paths(got))
			}
			if got := candidates(x, "default", "GET", "/items/1"); !sameSet(got, []*mock.Mock{keep}) {
				t.Fatalf("the other mock of the key was lost: %v", paths(got))
			}
		})
	}
}

// covers: FR-011
func TestIndex_UpdateAcrossNamespaceAndMethod_MovedNotDuplicated(t *testing.T) {
	v1 := newMock(t, 1, "suite-a", "GET", "/items")
	x := New()
	x.Apply(v1)

	moved, err := v1.Replace(mock.Definition{Namespace: ptr("suite-b"), Method: "POST", Path: "/items", StatusCode: 201}, t0, limits)
	if err != nil {
		t.Fatal(err)
	}
	x.Apply(moved)

	if got := candidates(x, "suite-a", "GET", "/items"); len(got) != 0 {
		t.Fatalf("old key still has %v", paths(got))
	}
	if got := candidates(x, "suite-b", "POST", "/items"); !sameSet(got, []*mock.Mock{moved}) {
		t.Fatalf("new key has %v, want the moved mock", paths(got))
	}
}

// covers: FR-011
func TestIndex_UpdateSameKey_ReplacesVersion(t *testing.T) {
	v1 := newMock(t, 1, "", "GET", "/items")
	x := New()
	x.Apply(v1)

	v2, err := v1.Replace(mock.Definition{Method: "GET", Path: "/items/{id}", StatusCode: 200}, t0, limits)
	if err != nil {
		t.Fatal(err)
	}
	x.Apply(v2)

	if got := candidates(x, "default", "GET", "/items"); len(got) != 0 {
		t.Fatalf("old path still indexed: %v", paths(got))
	}
	if got := candidates(x, "default", "GET", "/items/3"); !sameSet(got, []*mock.Mock{v2}) {
		t.Fatalf("candidates = %v, want the new version only", paths(got))
	}
}

// covers: FR-011
func TestIndex_PublishedSnapshot_UnchangedByLaterApply(t *testing.T) {
	a := newMock(t, 1, "", "GET", "/a")
	x := New()
	x.Apply(a)
	before := x.current.Load()

	x.Apply(newMock(t, 2, "", "GET", "/a/{id}"), a.MarkDeleted("bob", t0, time.Hour))

	root := before.tries[key{ns: "default", method: "GET"}]
	if got := root.collect([]string{"a"}, nil); !sameSet(got, []*mock.Mock{a}) {
		t.Fatalf("the old snapshot changed: %v", paths(got))
	}
	if got := root.collect([]string{"a", "1"}, nil); len(got) != 0 {
		t.Fatalf("the old snapshot gained %v", paths(got))
	}
}

// covers: FR-011
func TestIndex_ApplyNothing_SnapshotKept(t *testing.T) {
	x := New()
	before := x.current.Load()

	x.Apply()

	if x.current.Load() != before {
		t.Fatal("Apply with no mocks published a new snapshot")
	}
}

// covers: FR-011
func TestIndex_Candidates_AppendsToDst(t *testing.T) {
	m := newMock(t, 1, "", "GET", "/items")
	x := New()
	x.Apply(m)
	sentinel := newMock(t, 2, "", "GET", "/other")

	got := x.Candidates("default", "GET", []string{"items"}, []*mock.Mock{sentinel})

	if len(got) != 2 || got[0] != sentinel || got[1] != m {
		t.Fatalf("Candidates = %v, want dst extended with the match", paths(got))
	}
}

// covers: FR-011
func TestIndex_ConcurrentApplyAndCandidates_RaceFree(t *testing.T) {
	x := New()
	const writers, readers, rounds = 4, 8, 200
	// Build every mock on the test goroutine: newMock may call t.Fatalf.
	mocks := make([][]*mock.Mock, writers)
	for w := range writers {
		for i := range rounds {
			mocks[w] = append(mocks[w], newMock(t, w*rounds+i+1, "", "GET", fmt.Sprintf("/w%d/{id}", w)))
		}
	}
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i, m := range mocks[w] {
				x.Apply(m)
				if i%2 == 0 {
					x.Apply(m.MarkDeleted("bob", t0, time.Hour))
				}
			}
		})
	}
	for r := range readers {
		wg.Go(func() {
			for range rounds {
				for _, c := range candidates(x, "default", "GET", fmt.Sprintf("/w%d/1", r%writers)) {
					if c == nil || c.IsDeleted() {
						t.Error("a reader saw a nil or deleted mock")
						return
					}
				}
			}
		})
	}
	wg.Wait()

	for w := range writers {
		if got := candidates(x, "default", "GET", fmt.Sprintf("/w%d/1", w)); len(got) != rounds/2 {
			t.Errorf("writer %d left %d mocks, want %d", w, len(got), rounds/2)
		}
	}
}

func ptr(s string) *string { return &s }

// covers: FR-011
func TestIndex_DeleteOfUnindexedMock_SnapshotKept(t *testing.T) {
	x := New()
	x.Apply(newMock(t, 1, "", "GET", "/a"))
	before := x.current.Load()

	x.Apply(newMock(t, 2, "", "GET", "/b").MarkDeleted("bob", t0, time.Hour))

	if x.current.Load() != before {
		t.Fatal("deleting a mock that was never indexed published a new snapshot")
	}
}

// covers: FR-008
func TestIndexRemove_RemovedIDs_NoLongerCandidatesOthersStay(t *testing.T) {
	gone := newMock(t, 1, "", "GET", "/users/{id}")
	stays := newMock(t, 2, "", "GET", "/users/me")
	otherKey := newMock(t, 3, "suite-a", "POST", "/orders")
	x := New()
	x.Apply(gone, stays, otherKey)

	x.Remove(gone.ID(), otherKey.ID())

	if got := candidates(x, "default", "GET", "/users/me"); !sameSet(got, []*mock.Mock{stays}) {
		t.Fatalf("candidates for /users/me = %v, want only /users/me", paths(got))
	}
	if got := candidates(x, "default", "GET", "/users/7"); len(got) != 0 {
		t.Fatalf("candidates for /users/7 = %v, want none", paths(got))
	}
	if got := candidates(x, "suite-a", "POST", "/orders"); len(got) != 0 {
		t.Fatalf("candidates for POST /orders = %v, want none", paths(got))
	}
	// A removed mock can be indexed again, as after a restore.
	x.Apply(gone)
	if got := candidates(x, "default", "GET", "/users/7"); !sameSet(got, []*mock.Mock{gone}) {
		t.Fatalf("after re-applying, candidates = %v, want /users/{id}", paths(got))
	}
}

// covers: FR-008
func TestIndexRemove_UnknownOrNoIDs_SnapshotKept(t *testing.T) {
	x := New()
	x.Apply(newMock(t, 1, "", "GET", "/a"))
	before := x.current.Load()

	x.Remove()
	x.Remove(newMock(t, 2, "", "GET", "/b").ID())

	if x.current.Load() != before {
		t.Fatal("removing nothing indexed published a new snapshot")
	}
}

// covers: FR-008
func TestIndexRemove_PublishedSnapshot_Unchanged(t *testing.T) {
	a := newMock(t, 1, "", "GET", "/a")
	x := New()
	x.Apply(a)
	before := x.current.Load()

	x.Remove(a.ID())

	root := before.tries[key{ns: "default", method: "GET"}]
	if got := root.collect([]string{"a"}, nil); !sameSet(got, []*mock.Mock{a}) {
		t.Fatalf("the old snapshot changed: %v", paths(got))
	}
}

// covers: FR-008
func TestIndexRemove_ConcurrentReaders_SeeAllOrNoneOfOneCall(t *testing.T) {
	const total, batch, rounds = 100, 50, 200
	ms := make([]*mock.Mock, total)
	for i := range ms {
		ms[i] = newMock(t, i+1, "", "GET", "/a/{p}")
	}
	ids := make([]mock.ID, batch)
	for i := range ids {
		ids[i] = ms[i].ID()
	}
	x := New()
	x.Apply(ms...)

	var wg sync.WaitGroup
	wg.Go(func() {
		for range rounds {
			x.Remove(ids...)
			x.Apply(ms[:batch]...)
		}
	})
	for range 4 {
		wg.Go(func() {
			for range rounds {
				if n := len(candidates(x, "default", "GET", "/a/1")); n != total && n != total-batch {
					t.Errorf("a reader saw %d candidates, want %d or %d", n, total, total-batch)
					return
				}
			}
		})
	}
	wg.Wait()
}
