package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// listRepo is a ports.MockRepository that answers List with every mock
// active at q.Now, or with err. Other methods are unused by RebuildIndex.
type listRepo struct {
	mocks   []*mock.Mock
	err     error
	queries []ports.ListQuery
}

func (r *listRepo) List(_ context.Context, q ports.ListQuery) ([]*mock.Mock, error) {
	r.queries = append(r.queries, q)
	if r.err != nil {
		return nil, r.err
	}
	var out []*mock.Mock
	for _, m := range r.mocks {
		if m.IsActive(q.Now) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *listRepo) Get(context.Context, mock.ID) (*mock.Mock, error) {
	return nil, errors.New("unused")
}

func (r *listRepo) FindByShape(context.Context, mock.Namespace, mock.Method, string) ([]*mock.Mock, error) {
	return nil, errors.New("unused")
}

func (r *listRepo) Save(context.Context, ...*mock.Mock) error { return errors.New("unused") }

func (r *listRepo) Purge(context.Context, time.Time, int) ([]*mock.Mock, error) {
	return nil, errors.New("unused")
}

// countingIndex records every Apply call.
type countingIndex struct {
	*fakeIndex
	applies [][]*mock.Mock
}

func (c *countingIndex) Apply(ms ...*mock.Mock) {
	c.applies = append(c.applies, ms)
	c.fakeIndex.Apply(ms...)
}

// covers: FR-011
func TestRebuildIndex_ActiveMocks_AppliedInOneCall(t *testing.T) {
	active := newMock(t, "00000000-0000-4000-8000-000000000030", getDef("/a", "a"), t0)
	deleted := newMock(t, "00000000-0000-4000-8000-000000000031", getDef("/b", "b"), t0).MarkDeleted("bob", t0, time.Hour)
	d := getDef("/c", "c")
	ttl := int64(1)
	d.TTLSeconds = &ttl
	expired := newMock(t, "00000000-0000-4000-8000-000000000032", d, t0)
	repo := &listRepo{mocks: []*mock.Mock{active, deleted, expired}}
	idx := &countingIndex{fakeIndex: newFakeIndex()}
	now := t0.Add(time.Minute)

	if err := RebuildIndex(context.Background(), repo, idx, now); err != nil {
		t.Fatalf("RebuildIndex error = %v", err)
	}

	if len(repo.queries) != 1 || !repo.queries[0].Now.Equal(now) || repo.queries[0].Deleted {
		t.Fatalf("List queries = %+v, want one query for active mocks at %v", repo.queries, now)
	}
	if len(idx.applies) != 1 || len(idx.applies[0]) != 1 || idx.applies[0][0] != active {
		t.Fatalf("Apply calls = %v, want one call with the active mock only", idx.applies)
	}
}

// covers: FR-011
func TestRebuildIndex_RepositoryError_WrappedAndNothingApplied(t *testing.T) {
	boom := errors.New("disk on fire")
	idx := &countingIndex{fakeIndex: newFakeIndex()}

	err := RebuildIndex(context.Background(), &listRepo{err: boom}, idx, t0)

	if !errors.Is(err, boom) {
		t.Fatalf("RebuildIndex error = %v, want it to wrap %v", err, boom)
	}
	if len(idx.applies) != 0 {
		t.Fatalf("Apply called %d times after a repository error", len(idx.applies))
	}
}

// covers: FR-011
func TestRebuildIndex_EmptyRepository_NoApply(t *testing.T) {
	idx := &countingIndex{fakeIndex: newFakeIndex()}

	if err := RebuildIndex(context.Background(), &listRepo{}, idx, t0); err != nil {
		t.Fatalf("RebuildIndex error = %v", err)
	}
	if len(idx.applies) != 0 {
		t.Fatalf("Apply called %d times for an empty repository", len(idx.applies))
	}
}
