package admin

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

var (
	t0    = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	alice = auth.Identity{ID: "alice", Role: auth.RoleEditor}
	bob   = auth.Identity{ID: "bob", Role: auth.RoleEditor}
	root  = auth.Identity{ID: "root", Role: auth.RoleAdmin}

	testLimits = mock.Limits{
		MaxDelayMs:         30000,
		MaxTTLSeconds:      86400,
		MaxTemplateBytes:   65536,
		MaxCriteria:        16,
		MaxResponseHeaders: 32,
	}
	testRetention = 24 * time.Hour
)

type fixture struct {
	svc   *Service
	repo  *fakeRepo
	index *fakeIndex
	clock *fakeClock
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	return newFixtureWithLimits(t, testLimits)
}

func newFixtureWithLimits(t *testing.T, lim mock.Limits) fixture {
	t.Helper()
	repo := newFakeRepo()
	index := newFakeIndex(repo)
	clock := newFakeClock(t0)
	svc := NewService(repo, index, clock, &seqReader{}, Config{
		Limits:    lim,
		Retention: testRetention,
		CursorKey: make([]byte, 32),
	})
	return fixture{svc: svc, repo: repo, index: index, clock: clock}
}

func strp(s string) *string { return &s }
func i64p(v int64) *int64   { return &v }

// def returns a valid definition for GET <path> in namespace ns.
func def(ns, path string) mock.Definition {
	return mock.Definition{
		Namespace:  strp(ns),
		Method:     "GET",
		Path:       path,
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"ok":true}`),
	}
}

func (f fixture) mustCreate(t *testing.T, who auth.Identity, d mock.Definition) *mock.Mock {
	t.Helper()
	m, err := f.svc.CreateMock(context.Background(), who, d)
	if err != nil {
		t.Fatalf("CreateMock() error = %v", err)
	}
	return m
}

// stored returns the repository's record for id, in any state.
func (f fixture) stored(t *testing.T, id mock.ID) *mock.Mock {
	t.Helper()
	m, err := f.repo.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("repo.Get(%s) error = %v", id, err)
	}
	return m
}

func (f fixture) activeCount(t *testing.T) int {
	t.Helper()
	ms, err := f.repo.List(context.Background(), ports.ListQuery{Now: f.clock.Now()})
	if err != nil {
		t.Fatalf("repo.List() error = %v", err)
	}
	return len(ms)
}

func assertFieldError(t *testing.T, err error, field string) {
	t.Helper()
	if !errors.Is(err, mock.ErrInvalidMock) {
		t.Fatalf("error = %v, want ErrInvalidMock", err)
	}
	var ve *mock.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %T, want *mock.ValidationError", err)
	}
	for _, fe := range ve.Fields {
		if fe.Field == field {
			return
		}
	}
	t.Fatalf("fields = %v, want one naming %q", ve.Fields, field)
}

func assertConflict(t *testing.T, err, kind error, id mock.ID) {
	t.Helper()
	var ce *mock.ConflictError
	if !errors.Is(err, kind) || !errors.As(err, &ce) {
		t.Fatalf("error = %v, want *mock.ConflictError of kind %v", err, kind)
	}
	if ce.ConflictingID != id {
		t.Fatalf("ConflictingID = %s, want %s", ce.ConflictingID, id)
	}
}

func assertNotFound(t *testing.T, err error, id string) {
	t.Helper()
	var nf *mock.NotFoundError
	if !errors.Is(err, mock.ErrMockNotFound) || !errors.As(err, &nf) {
		t.Fatalf("error = %v, want *mock.NotFoundError", err)
	}
	if nf.ID != id {
		t.Fatalf("NotFoundError.ID = %q, want %q", nf.ID, id)
	}
}

func assertDenied(t *testing.T, err, kind error) {
	t.Helper()
	var de *auth.DeniedError
	if !errors.Is(err, kind) || !errors.As(err, &de) {
		t.Fatalf("error = %v, want *auth.DeniedError of kind %v", err, kind)
	}
}

// covers: FR-005, FR-017, AC-065
func TestCreateMock_ValidDefinition_OwnedByCallerAndReadableByOthers(t *testing.T) {
	f := newFixture(t)

	m := f.mustCreate(t, alice, def("team-a", "/items/{id}"))

	if m.Owner() != "alice" {
		t.Errorf("Owner() = %q, want alice", m.Owner())
	}
	if !m.CreatedAt().Equal(t0) || m.Locked() {
		t.Errorf("CreatedAt() = %v, Locked() = %v; want %v, false", m.CreatedAt(), m.Locked(), t0)
	}
	if _, err := mock.ParseID(string(m.ID())); err != nil {
		t.Errorf("ID() = %q is not a valid ID: %v", m.ID(), err)
	}
	got, err := f.svc.GetMock(context.Background(), bob, string(m.ID()))
	if err != nil {
		t.Fatalf("GetMock() by another identity error = %v", err)
	}
	if got.ID() != m.ID() {
		t.Errorf("GetMock() = %s, want %s", got.ID(), m.ID())
	}
}

// covers: FR-005
func TestCreateMock_TwoMocks_GetDistinctIDs(t *testing.T) {
	f := newFixture(t)
	a := f.mustCreate(t, alice, def("team-a", "/a"))
	b := f.mustCreate(t, alice, def("team-a", "/b"))
	if a.ID() == b.ID() {
		t.Fatalf("two creates share ID %s", a.ID())
	}
}

// covers: FR-002, AC-005, AC-006
func TestCreateMock_DelayLimits_AppliesConfiguredMaximum(t *testing.T) {
	tests := []struct {
		name     string
		maxDelay int64
		delay    int64
		wantOK   bool
	}{
		{"default maximum accepted", 30000, 30000, true},
		{"default maximum exceeded", 30000, 30001, false},
		{"configured maximum exceeded", 5000, 5001, false},
		{"configured maximum accepted", 5000, 5000, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lim := testLimits
			lim.MaxDelayMs = tt.maxDelay
			f := newFixtureWithLimits(t, lim)
			d := def("team-a", "/slow")
			d.DelayMs = i64p(tt.delay)

			_, err := f.svc.CreateMock(context.Background(), alice, d)

			if tt.wantOK {
				if err != nil {
					t.Fatalf("CreateMock() error = %v, want nil", err)
				}
				return
			}
			assertFieldError(t, err, "delay_ms")
			if n := f.activeCount(t); n != 0 {
				t.Errorf("%d mocks stored after a rejected create, want 0", n)
			}
		})
	}
}

// covers: FR-005, AC-016
func TestCreateMock_DuplicateSignature_ReturnsConflictNamingExisting(t *testing.T) {
	f := newFixture(t)
	existing := f.mustCreate(t, alice, def("team-a", "/items/{id}"))

	_, err := f.svc.CreateMock(context.Background(), bob, def("team-a", "/items/{other}"))

	assertConflict(t, err, mock.ErrMockAlreadyExists, existing.ID())
	if n := f.activeCount(t); n != 1 {
		t.Errorf("%d active mocks, want 1", n)
	}
}

// covers: FR-005, AC-017
func TestCreateMock_AmbiguousCriteria_ReturnsConflictNamingExisting(t *testing.T) {
	f := newFixture(t)
	withHeader := def("team-a", "/items")
	withHeader.Headers = []mock.Criterion{{Name: "X-Env", Value: "prod"}}
	existing := f.mustCreate(t, alice, withHeader)

	withQuery := def("team-a", "/items")
	withQuery.Query = []mock.Criterion{{Name: "page", Value: "1"}}
	_, err := f.svc.CreateMock(context.Background(), alice, withQuery)

	assertConflict(t, err, mock.ErrMockAmbiguous, existing.ID())
}

// covers: FR-019, AC-074
func TestCreateMock_DeletedMockSameSignature_AcceptedWithNewID(t *testing.T) {
	f := newFixture(t)
	old := f.mustCreate(t, alice, def("team-a", "/items"))
	if err := f.repo.Save(context.Background(), old.MarkDeleted("alice", t0, testRetention)); err != nil {
		t.Fatal(err)
	}

	m, err := f.svc.CreateMock(context.Background(), bob, def("team-a", "/items"))

	if err != nil {
		t.Fatalf("CreateMock() error = %v, want nil", err)
	}
	if m.ID() == old.ID() {
		t.Errorf("new mock reused the deleted mock's ID %s", m.ID())
	}
}

// covers: FR-017, AC-066
func TestCreateMock_SaveFails_RepositoryUnchanged(t *testing.T) {
	f := newFixture(t)
	f.repo.setFailSave(true)

	_, err := f.svc.CreateMock(context.Background(), alice, def("team-a", "/items"))

	if !errors.Is(err, errSaveFailed) {
		t.Fatalf("error = %v, want the storage failure", err)
	}
	if n := f.activeCount(t); n != 0 {
		t.Errorf("%d mocks stored after a failed save, want 0", n)
	}
	f.repo.setFailSave(false)
	if _, err := f.svc.CreateMock(context.Background(), alice, def("team-a", "/items")); err != nil {
		t.Errorf("retry after a failed save: error = %v, want nil", err)
	}
}

// covers: FR-002, AC-009
func TestCreateMock_StorageFailure_NothingIndexedAndRetrySucceeds(t *testing.T) {
	f := newFixture(t)
	f.repo.setFailSave(true)

	_, err := f.svc.CreateMock(context.Background(), alice, def("team-a", "/items"))

	if !errors.Is(err, errSaveFailed) {
		t.Fatalf("error = %v, want the storage failure", err)
	}
	if n := f.index.applyCount(); n != 0 {
		t.Fatalf("index.Apply called %d times after a failed save, want 0", n)
	}
	if got := f.index.Candidates("team-a", "GET", []string{"items"}, nil); len(got) != 0 {
		t.Fatalf("the Data Plane sees %d mocks after a failed save, want 0", len(got))
	}
	page, err := f.svc.ListMocks(context.Background(), alice, ListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Mocks) != 0 {
		t.Fatalf("listing shows %d mocks after a failed save, want 0", len(page.Mocks))
	}

	f.repo.setFailSave(false)
	m, err := f.svc.CreateMock(context.Background(), alice, def("team-a", "/items"))

	if err != nil {
		t.Fatalf("retry once storage works: error = %v, want nil", err)
	}
	if f.index.indexed(m.ID()) != m {
		t.Fatal("the retried mock is not indexed")
	}
}

// covers: FR-017
func TestCreateMock_CancelledContext_NothingSaved(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.svc.CreateMock(ctx, alice, def("team-a", "/items"))

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if f.repo.saveCallCount() != 0 {
		t.Error("a cancelled create reached Save")
	}
}

// covers: FR-017
func TestService_CancelledAfterRegistrationCheck_NeverCallsSave(t *testing.T) {
	writes := map[string]func(f fixture, ctx context.Context, id string) error{
		"create": func(f fixture, ctx context.Context, _ string) error {
			_, err := f.svc.CreateMock(ctx, bob, def("team-a", "/new"))
			return err
		},
		"update": func(f fixture, ctx context.Context, id string) error {
			_, err := f.svc.UpdateMock(ctx, bob, id, def("team-a", "/new"))
			return err
		},
		"restore": func(f fixture, ctx context.Context, id string) error {
			if err := f.svc.DeleteMock(context.Background(), bob, id); err != nil {
				return err
			}
			_, err := f.svc.RestoreMock(ctx, bob, id)
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			m := f.mustCreate(t, bob, def("team-a", "/items"))
			before := f.repo.saveCallCount()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if name == "restore" {
				before++ // the setup delete saves once
			}
			f.repo.onFindByShape = cancel

			err := write(f, ctx, string(m.ID()))

			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if got := f.repo.saveCallCount(); got != before {
				t.Errorf("Save called %d times after the cancellation, want 0", got-before)
			}
		})
	}
}

// covers: FR-017, AC-067
func TestCreateMock_100ConcurrentSameSignature_ExactlyOneSucceeds(t *testing.T) {
	f := newFixture(t)
	const n = 100
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			_, errs[i] = f.svc.CreateMock(context.Background(), alice, def("team-a", "/race"))
		})
	}
	wg.Wait()

	created, duplicates := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, mock.ErrMockAlreadyExists):
			duplicates++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if created != 1 || duplicates != n-1 {
		t.Fatalf("created = %d, duplicates = %d; want 1 and %d", created, duplicates, n-1)
	}
	if c := f.activeCount(t); c != 1 {
		t.Errorf("%d active mocks, want 1", c)
	}
}

// covers: FR-008, AC-029
func TestGetMock_MockOfAnotherOwner_ReturnedToEditor(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, alice, def("team-a", "/items"))

	for _, who := range []auth.Identity{alice, bob, root} {
		got, err := f.svc.GetMock(context.Background(), who, string(m.ID()))
		if err != nil {
			t.Fatalf("GetMock() as %s error = %v", who.ID, err)
		}
		if got != m {
			t.Errorf("GetMock() as %s returned a different mock", who.ID)
		}
	}
}

// covers: FR-008, AC-030
func TestGetMock_UnknownDeletedExpiredOrMalformed_NotFoundNamingID(t *testing.T) {
	f := newFixture(t)
	deleted := f.mustCreate(t, alice, def("team-a", "/deleted"))
	if err := f.repo.Save(context.Background(), deleted.MarkDeleted("alice", t0, testRetention)); err != nil {
		t.Fatal(err)
	}
	short := def("team-a", "/short")
	short.TTLSeconds = i64p(60)
	expired := f.mustCreate(t, alice, short)
	f.clock.Advance(time.Minute)

	never, err := mock.NewID(&seqReader{n: 1000})
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{
		"never created":  string(never),
		"deleted":        string(deleted.ID()),
		"expired":        string(expired.ID()),
		"malformed":      "not-an-id",
		"uppercase":      "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA",
		"empty":          "",
		"path traversal": "../../etc/passwd",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.svc.GetMock(context.Background(), root, id)
			assertNotFound(t, err, id)
		})
	}
}

// covers: FR-008
func TestGetMock_CancelledContext_ReturnsContextErrorNotNotFound(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, alice, def("team-a", "/items"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.svc.GetMock(ctx, alice, string(m.ID()))

	if !errors.Is(err, context.Canceled) || errors.Is(err, mock.ErrMockNotFound) {
		t.Fatalf("error = %v, want context.Canceled and not a not-found", err)
	}
}

// put stores m directly, bypassing the service, to set up a state.
func (f fixture) put(t *testing.T, m *mock.Mock) *mock.Mock {
	t.Helper()
	if err := f.repo.Save(context.Background(), m); err != nil {
		t.Fatalf("repo.Save() error = %v", err)
	}
	return m
}

func (f fixture) assertUnchanged(t *testing.T, want *mock.Mock) {
	t.Helper()
	if got := f.stored(t, want.ID()); got != want {
		t.Fatalf("stored mock %s changed", want.ID())
	}
}

// covers: FR-009, AC-031
func TestUpdateMock_OwnerRemovesDelay_KeepsIdentityAndRefreshesUpdatedAt(t *testing.T) {
	f := newFixture(t)
	withDelay := def("team-a", "/items")
	withDelay.DelayMs = i64p(250)
	m := f.mustCreate(t, bob, withDelay)
	f.clock.Advance(time.Minute)

	got, err := f.svc.UpdateMock(context.Background(), bob, string(m.ID()), def("team-a", "/items"))

	if err != nil {
		t.Fatalf("UpdateMock() error = %v", err)
	}
	if got.Delay().Kind() != mock.DelayNone {
		t.Errorf("Delay().Kind() = %v, want none", got.Delay().Kind())
	}
	if got.ID() != m.ID() || got.Owner() != "bob" || !got.CreatedAt().Equal(t0) {
		t.Errorf("identity changed: id %s owner %s created %v", got.ID(), got.Owner(), got.CreatedAt())
	}
	if !got.UpdatedAt().Equal(t0.Add(time.Minute)) {
		t.Errorf("UpdatedAt() = %v, want %v", got.UpdatedAt(), t0.Add(time.Minute))
	}
	if f.stored(t, m.ID()) != got {
		t.Error("the update was not stored")
	}
}

// covers: FR-009
func TestUpdateMock_Admin_UpdatesAnotherOwnersMock(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))

	got, err := f.svc.UpdateMock(context.Background(), root, string(m.ID()), def("team-a", "/other"))

	if err != nil {
		t.Fatalf("UpdateMock() error = %v", err)
	}
	if got.Owner() != "bob" {
		t.Errorf("Owner() = %q, want bob: the owner never changes", got.Owner())
	}
}

// covers: FR-009, AC-032, AC-033, AC-034, AC-035
func TestUpdateMock_Rejections_LeaveMockUnchanged(t *testing.T) {
	invalid := def("team-a", "/items")
	invalid.StatusCode = 99

	tests := []struct {
		name   string
		who    auth.Identity
		locked bool
		def    mock.Definition
		check  func(t *testing.T, err error)
	}{
		{"other editor, valid definition", alice, false, def("team-a", "/new"),
			func(t *testing.T, err error) { assertDenied(t, err, auth.ErrForbidden) }},
		{"owner, locked mock", bob, true, def("team-a", "/new"),
			func(t *testing.T, err error) { assertDenied(t, err, auth.ErrMockLocked) }},
		{"admin, locked mock", root, true, def("team-a", "/new"),
			func(t *testing.T, err error) { assertDenied(t, err, auth.ErrMockLocked) }},
		{"other editor, invalid definition: authorization first", alice, false, invalid,
			func(t *testing.T, err error) {
				assertDenied(t, err, auth.ErrForbidden)
				if errors.Is(err, mock.ErrInvalidMock) {
					t.Error("validation ran before authorization")
				}
			}},
		{"owner, invalid definition", bob, false, invalid,
			func(t *testing.T, err error) { assertFieldError(t, err, "status_code") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			m := f.mustCreate(t, bob, def("team-a", "/items"))
			if tt.locked {
				m = f.put(t, m.WithLocked(true))
			}
			f.clock.Advance(time.Minute)

			_, err := f.svc.UpdateMock(context.Background(), tt.who, string(m.ID()), tt.def)

			tt.check(t, err)
			f.assertUnchanged(t, m)
		})
	}
}

// covers: FR-009, FR-019, AC-036
func TestUpdateMock_TakesSignatureOfAnotherMock_ConflictNamingIt(t *testing.T) {
	f := newFixture(t)
	a := f.mustCreate(t, bob, def("team-a", "/a"))
	b := f.mustCreate(t, alice, def("team-a", "/b"))

	_, err := f.svc.UpdateMock(context.Background(), bob, string(a.ID()), def("team-a", "/b"))

	assertConflict(t, err, mock.ErrMockAlreadyExists, b.ID())
	f.assertUnchanged(t, a)
}

// covers: FR-009, FR-019
func TestUpdateMock_OwnSignatureOrDeletedMocksSignature_Accepted(t *testing.T) {
	f := newFixture(t)
	a := f.mustCreate(t, bob, def("team-a", "/a"))
	gone := f.mustCreate(t, bob, def("team-a", "/b"))
	f.put(t, gone.MarkDeleted("bob", t0, testRetention))

	if _, err := f.svc.UpdateMock(context.Background(), bob, string(a.ID()), def("team-a", "/a")); err != nil {
		t.Fatalf("update keeping its own signature: error = %v", err)
	}
	if _, err := f.svc.UpdateMock(context.Background(), bob, string(a.ID()), def("team-a", "/b")); err != nil {
		t.Fatalf("update taking a deleted mock's signature: error = %v", err)
	}
}

// covers: FR-009, AC-037
func TestUpdateMock_IDNotActive_NotFoundAndNothingCreated(t *testing.T) {
	f := newFixture(t)
	deleted := f.mustCreate(t, bob, def("team-a", "/deleted"))
	f.put(t, deleted.MarkDeleted("bob", t0, testRetention))
	never, _ := mock.NewID(&seqReader{n: 1000})

	for name, id := range map[string]string{
		"never created": string(never),
		"deleted":       string(deleted.ID()),
		"malformed":     "nope",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.svc.UpdateMock(context.Background(), root, id, def("team-a", "/fresh"))
			assertNotFound(t, err, id)
			if n := f.activeCount(t); n != 0 {
				t.Errorf("%d active mocks, want 0", n)
			}
		})
	}
}

// covers: FR-017, AC-066
func TestUpdateMock_SaveFails_MockUnchanged(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))
	f.repo.setFailSave(true)

	_, err := f.svc.UpdateMock(context.Background(), bob, string(m.ID()), def("team-a", "/other"))

	if !errors.Is(err, errSaveFailed) {
		t.Fatalf("error = %v, want the storage failure", err)
	}
	f.assertUnchanged(t, m)
}

// covers: FR-010, AC-038
func TestDeleteMock_AdminDeletesUnlockedMock_MarkedDeletedAndHidden(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))
	deletedAt := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	f.clock.Set(deletedAt)

	if err := f.svc.DeleteMock(context.Background(), root, string(m.ID())); err != nil {
		t.Fatalf("DeleteMock() error = %v", err)
	}

	_, err := f.svc.GetMock(context.Background(), bob, string(m.ID()))
	assertNotFound(t, err, string(m.ID()))

	got := f.stored(t, m.ID())
	d, ok := got.Deletion()
	if !ok {
		t.Fatal("stored mock is not deleted")
	}
	want := mock.Deletion{At: deletedAt, By: "root", PurgeAt: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)}
	if !d.At.Equal(want.At) || d.By != want.By || !d.PurgeAt.Equal(want.PurgeAt) {
		t.Errorf("Deletion() = %+v, want %+v", d, want)
	}
	if !got.IsRestorable(deletedAt) {
		t.Error("deleted mock is not restorable within its retention")
	}
}

// covers: FR-010
func TestDeleteMock_Owner_DeletesOwnMock(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))

	if err := f.svc.DeleteMock(context.Background(), bob, string(m.ID())); err != nil {
		t.Fatalf("DeleteMock() error = %v", err)
	}
	if d, ok := f.stored(t, m.ID()).Deletion(); !ok || d.By != "bob" {
		t.Errorf("Deletion() = %+v, %v; want deleted by bob", d, ok)
	}
}

// covers: FR-010, AC-039, AC-040
func TestDeleteMock_Rejections_MockStillExists(t *testing.T) {
	tests := []struct {
		name   string
		who    auth.Identity
		locked bool
		kind   error
	}{
		{"other editor", alice, false, auth.ErrForbidden},
		{"admin, locked mock", root, true, auth.ErrMockLocked},
		{"owner, locked mock", bob, true, auth.ErrMockLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			m := f.mustCreate(t, bob, def("team-a", "/items"))
			if tt.locked {
				m = f.put(t, m.WithLocked(true))
			}

			err := f.svc.DeleteMock(context.Background(), tt.who, string(m.ID()))

			assertDenied(t, err, tt.kind)
			f.assertUnchanged(t, m)
		})
	}
}

// covers: FR-010, AC-041
func TestDeleteMock_IDNotActive_NotFound(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))
	if err := f.svc.DeleteMock(context.Background(), bob, string(m.ID())); err != nil {
		t.Fatal(err)
	}
	deleted := f.stored(t, m.ID())
	never, _ := mock.NewID(&seqReader{n: 1000})

	for name, id := range map[string]string{
		"already deleted": string(m.ID()),
		"never created":   string(never),
		"malformed":       "nope",
	} {
		t.Run(name, func(t *testing.T) {
			err := f.svc.DeleteMock(context.Background(), root, id)
			assertNotFound(t, err, id)
		})
	}
	f.assertUnchanged(t, deleted)
}

// covers: FR-017, AC-066
func TestDeleteMock_SaveFails_MockStaysActive(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))
	f.repo.setFailSave(true)

	if err := f.svc.DeleteMock(context.Background(), bob, string(m.ID())); !errors.Is(err, errSaveFailed) {
		t.Fatalf("error = %v, want the storage failure", err)
	}
	f.assertUnchanged(t, m)
}

// covers: FR-011, AC-042
func TestSetLocked_OwnerLocks_OnlyTheFlagChanges(t *testing.T) {
	f := newFixture(t)
	d := def("team-a", "/items")
	d.TTLSeconds = i64p(3600)
	m := f.mustCreate(t, bob, d)
	f.clock.Advance(time.Minute)

	got, err := f.svc.SetLocked(context.Background(), bob, string(m.ID()), true)

	if err != nil {
		t.Fatalf("SetLocked() error = %v", err)
	}
	if !got.Locked() {
		t.Error("Locked() = false, want true")
	}
	wantExp, _ := m.ExpiresAt()
	gotExp, _ := got.ExpiresAt()
	if !got.UpdatedAt().Equal(m.UpdatedAt()) || !gotExp.Equal(wantExp) {
		t.Errorf("updated_at %v / expires_at %v changed, want %v / %v", got.UpdatedAt(), gotExp, m.UpdatedAt(), wantExp)
	}
	if f.stored(t, m.ID()) != got {
		t.Error("the lock was not stored")
	}
}

// covers: FR-011, AC-043
func TestSetLocked_AdminUnlocks_OwnerCanThenUpdate(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))
	if _, err := f.svc.SetLocked(context.Background(), bob, string(m.ID()), true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateMock(context.Background(), bob, string(m.ID()), def("team-a", "/new")); !errors.Is(err, auth.ErrMockLocked) {
		t.Fatalf("update of a locked mock: error = %v, want ErrMockLocked", err)
	}

	got, err := f.svc.SetLocked(context.Background(), root, string(m.ID()), false)

	if err != nil || got.Locked() {
		t.Fatalf("SetLocked(false) = locked %v, error %v; want unlocked", got != nil && got.Locked(), err)
	}
	if _, err := f.svc.UpdateMock(context.Background(), bob, string(m.ID()), def("team-a", "/new")); err != nil {
		t.Errorf("update after unlock: error = %v", err)
	}
}

// covers: FR-011, AC-044
func TestSetLocked_OtherEditor_ForbiddenAndUnchanged(t *testing.T) {
	for _, locked := range []bool{true, false} {
		t.Run(lockName(locked), func(t *testing.T) {
			f := newFixture(t)
			m := f.mustCreate(t, bob, def("team-a", "/items"))
			if !locked {
				m = f.put(t, m.WithLocked(true))
			}

			_, err := f.svc.SetLocked(context.Background(), alice, string(m.ID()), locked)

			assertDenied(t, err, auth.ErrForbidden)
			f.assertUnchanged(t, m)
		})
	}
}

// covers: FR-011, AC-045
func TestSetLocked_AlreadyInState_Idempotent(t *testing.T) {
	for _, locked := range []bool{true, false} {
		t.Run(lockName(locked), func(t *testing.T) {
			f := newFixture(t)
			m := f.put(t, f.mustCreate(t, bob, def("team-a", "/items")).WithLocked(locked))

			got, err := f.svc.SetLocked(context.Background(), bob, string(m.ID()), locked)

			if err != nil || got.Locked() != locked {
				t.Fatalf("SetLocked(%v) on a mock in that state: locked %v, error %v", locked, got != nil && got.Locked(), err)
			}
		})
	}
}

// covers: FR-011, AC-046
func TestSetLocked_IDNotActive_NotFound(t *testing.T) {
	f := newFixture(t)
	m := f.mustCreate(t, bob, def("team-a", "/items"))
	f.put(t, m.MarkDeleted("bob", t0, testRetention))
	never, _ := mock.NewID(&seqReader{n: 1000})

	for name, id := range map[string]string{"deleted": string(m.ID()), "never created": string(never), "malformed": "nope"} {
		for _, locked := range []bool{true, false} {
			t.Run(name+"/"+lockName(locked), func(t *testing.T) {
				_, err := f.svc.SetLocked(context.Background(), root, id, locked)
				assertNotFound(t, err, id)
			})
		}
	}
}

func lockName(locked bool) string {
	if locked {
		return "lock"
	}
	return "unlock"
}

// createDeleted creates a mock of owner at the current time and deletes it as owner at "at".
func (f fixture) createDeleted(t *testing.T, owner auth.Identity, d mock.Definition, at time.Time) *mock.Mock {
	t.Helper()
	m := f.mustCreate(t, owner, d)
	f.clock.Set(at)
	if err := f.svc.DeleteMock(context.Background(), owner, string(m.ID())); err != nil {
		t.Fatalf("DeleteMock() error = %v", err)
	}
	return f.stored(t, m.ID())
}

// covers: FR-018, AC-070
func TestRestoreMock_OwnerWithinRetention_EveryFieldAsBefore(t *testing.T) {
	f := newFixture(t)
	d := def("team-a", "/items")
	d.TTLSeconds = i64p(7200)
	original := f.mustCreate(t, bob, d)
	f.clock.Advance(time.Minute)
	if err := f.svc.DeleteMock(context.Background(), bob, string(original.ID())); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)

	got, err := f.svc.RestoreMock(context.Background(), bob, string(original.ID()))

	if err != nil {
		t.Fatalf("RestoreMock() error = %v", err)
	}
	if _, deleted := got.Deletion(); deleted {
		t.Error("restored mock still carries a deletion")
	}
	gotExp, _ := got.ExpiresAt()
	wantExp, _ := original.ExpiresAt()
	if got.ID() != original.ID() || got.Owner() != original.Owner() || got.Locked() != original.Locked() ||
		!got.CreatedAt().Equal(original.CreatedAt()) || !got.UpdatedAt().Equal(original.UpdatedAt()) ||
		!gotExp.Equal(wantExp) || got.Signature() != original.Signature() {
		t.Error("restored mock differs from the mock before the deletion")
	}
	if _, err := f.svc.GetMock(context.Background(), alice, string(original.ID())); err != nil {
		t.Errorf("GetMock() after restore: error = %v", err)
	}
}

// covers: FR-018, AC-070
func TestRestoreMock_LockedWhenDeleted_RestoredLockedWithoutLockCheck(t *testing.T) {
	f := newFixture(t)
	m := f.put(t, f.mustCreate(t, bob, def("team-a", "/items")).WithLocked(true))
	f.put(t, m.MarkDeleted("bob", t0, testRetention))

	got, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID()))

	if err != nil {
		t.Fatalf("RestoreMock() error = %v", err)
	}
	if !got.Locked() {
		t.Error("Locked() = false, want the lock state from before the deletion")
	}
}

// covers: FR-018, AC-071
func TestRestoreMock_AdminRestoresOtherEditorForbidden(t *testing.T) {
	f := newFixture(t)
	m := f.createDeleted(t, bob, def("team-a", "/items"), t0)

	_, err := f.svc.RestoreMock(context.Background(), alice, string(m.ID()))
	assertDenied(t, err, auth.ErrForbidden)
	f.assertUnchanged(t, m)

	if _, err := f.svc.RestoreMock(context.Background(), root, string(m.ID())); err != nil {
		t.Fatalf("RestoreMock() as admin: error = %v", err)
	}
	if f.stored(t, m.ID()).IsDeleted() {
		t.Error("mock still deleted after an admin restore")
	}
}

// covers: FR-018, FR-020, AC-072, AC-073, AC-076
func TestRestoreMock_NotRestorable_NotFoundAndStaysAsIs(t *testing.T) {
	deletedAt := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	t.Run("active mock", func(t *testing.T) {
		f := newFixture(t)
		m := f.mustCreate(t, bob, def("team-a", "/items"))
		_, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID()))
		assertNotFound(t, err, string(m.ID()))
		f.assertUnchanged(t, m)
	})
	t.Run("never created and malformed", func(t *testing.T) {
		f := newFixture(t)
		never, _ := mock.NewID(&seqReader{n: 1000})
		for _, id := range []string{string(never), "nope"} {
			_, err := f.svc.RestoreMock(context.Background(), root, id)
			assertNotFound(t, err, id)
		}
	})
	t.Run("retention ended exactly at purge_at", func(t *testing.T) {
		f := newFixture(t)
		m := f.createDeleted(t, bob, def("team-a", "/items"), deletedAt)
		f.clock.Set(time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC))
		_, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID()))
		assertNotFound(t, err, string(m.ID()))
		f.assertUnchanged(t, m)
	})
	t.Run("own expiry passed", func(t *testing.T) {
		f := newFixture(t)
		d := def("team-a", "/items")
		d.TTLSeconds = i64p(60)
		m := f.createDeleted(t, bob, d, t0)
		f.clock.Advance(time.Minute)
		_, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID()))
		assertNotFound(t, err, string(m.ID()))
		f.assertUnchanged(t, m)
	})
}

// covers: FR-020, AC-076
func TestRestoreMock_OneSecondBeforePurgeAt_Restored(t *testing.T) {
	f := newFixture(t)
	m := f.createDeleted(t, bob, def("team-a", "/items"), time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC))
	f.clock.Set(time.Date(2026, 11, 26, 9, 59, 59, 0, time.UTC))

	if _, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID())); err != nil {
		t.Fatalf("RestoreMock() error = %v", err)
	}
}

// covers: FR-019, AC-075
func TestRestoreMock_SignatureTaken_ConflictAndStaysRestorable(t *testing.T) {
	f := newFixture(t)
	m := f.createDeleted(t, bob, def("team-a", "/items"), t0)
	active := f.mustCreate(t, alice, def("team-a", "/items"))

	_, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID()))

	assertConflict(t, err, mock.ErrMockAlreadyExists, active.ID())
	if stored := f.stored(t, m.ID()); stored != m || !stored.IsRestorable(f.clock.Now()) {
		t.Error("stored mock changed or is no longer restorable after a rejected restore")
	}
}

// covers: FR-017, AC-066
func TestRestoreMock_SaveFails_StaysDeleted(t *testing.T) {
	f := newFixture(t)
	m := f.createDeleted(t, bob, def("team-a", "/items"), t0)
	f.repo.setFailSave(true)

	if _, err := f.svc.RestoreMock(context.Background(), bob, string(m.ID())); !errors.Is(err, errSaveFailed) {
		t.Fatalf("error = %v, want the storage failure", err)
	}
	f.assertUnchanged(t, m)
}

var carol = auth.Identity{ID: "carol", Role: auth.RoleEditor}

// bulkNamespace creates, in namespace ns, an unlocked mock of bob, a locked
// mock of bob and an unlocked mock of carol, in that order.
func (f fixture) bulkNamespace(t *testing.T, ns string) (bobOpen, bobLocked, carolOpen *mock.Mock) {
	t.Helper()
	bobOpen = f.mustCreate(t, bob, def(ns, "/1"))
	f.clock.Advance(time.Second)
	bobLocked = f.put(t, f.mustCreate(t, bob, def(ns, "/2")).WithLocked(true))
	f.clock.Advance(time.Second)
	carolOpen = f.mustCreate(t, carol, def(ns, "/3"))
	f.clock.Advance(time.Second)
	return bobOpen, bobLocked, carolOpen
}

// covers: FR-014, AC-058
func TestBulkDelete_EditorOwnNamespaceMix_DeletesOwnUnlockedAndReportsSkipped(t *testing.T) {
	f := newFixture(t)
	bobOpen, bobLocked, carolOpen := f.bulkNamespace(t, "team-a")
	other := f.mustCreate(t, bob, def("team-b", "/1"))

	res, err := f.svc.BulkDelete(context.Background(), bob, "team-a", nil)

	if err != nil {
		t.Fatalf("BulkDelete() error = %v", err)
	}
	assertIDs(t, res.Deleted, []mock.ID{bobOpen.ID()})
	want := []auth.Skipped{{MockID: bobLocked.ID(), Reason: auth.SkipLocked}, {MockID: carolOpen.ID(), Reason: auth.SkipForbidden}}
	if len(res.Skipped) != 2 || res.Skipped[0] != want[0] || res.Skipped[1] != want[1] {
		t.Fatalf("Skipped = %v, want %v", res.Skipped, want)
	}
	if d, ok := f.stored(t, bobOpen.ID()).Deletion(); !ok || d.By != "bob" || !d.PurgeAt.Equal(d.At.Add(testRetention)) {
		t.Errorf("Deletion() = %+v, %v; want deleted by bob with the configured retention", d, ok)
	}
	f.assertUnchanged(t, bobLocked)
	f.assertUnchanged(t, carolOpen)
	f.assertUnchanged(t, other)
}

// covers: FR-014, AC-059
func TestBulkDelete_AdminWithOwnerFilter_DeletesOnlyThatOwner(t *testing.T) {
	f := newFixture(t)
	bobOpen, bobLocked, carolOpen := f.bulkNamespace(t, "team-a")

	res, err := f.svc.BulkDelete(context.Background(), root, "team-a", strp("carol"))

	if err != nil {
		t.Fatalf("BulkDelete() error = %v", err)
	}
	assertIDs(t, res.Deleted, []mock.ID{carolOpen.ID()})
	if res.Skipped == nil || len(res.Skipped) != 0 {
		t.Fatalf("Skipped = %#v, want an empty non-nil slice", res.Skipped)
	}
	f.assertUnchanged(t, bobOpen)
	f.assertUnchanged(t, bobLocked)
}

// covers: FR-014, AC-060
func TestBulkDelete_EmptyOrAllSkipped_NonNilEmptySlices(t *testing.T) {
	t.Run("empty namespace", func(t *testing.T) {
		f := newFixture(t)
		res, err := f.svc.BulkDelete(context.Background(), bob, "empty", nil)
		if err != nil {
			t.Fatalf("BulkDelete() error = %v", err)
		}
		if res.Deleted == nil || res.Skipped == nil || len(res.Deleted)+len(res.Skipped) != 0 {
			t.Fatalf("result = %#v, want two empty non-nil slices", res)
		}
		if f.repo.saveCount() != 0 {
			t.Error("an empty bulk delete saved something")
		}
	})
	t.Run("every mock skipped", func(t *testing.T) {
		f := newFixture(t)
		f.bulkNamespace(t, "team-a")
		res, err := f.svc.BulkDelete(context.Background(), alice, "team-a", nil)
		if err != nil {
			t.Fatalf("BulkDelete() error = %v", err)
		}
		if res.Deleted == nil || len(res.Deleted) != 0 || len(res.Skipped) != 3 {
			t.Fatalf("result = %#v, want no deletions and three skipped", res)
		}
	})
}

// covers: FR-014, AC-061
func TestBulkDelete_MissingOrInvalidParams_QueryErrorAndNothingDeleted(t *testing.T) {
	tests := []struct {
		name      string
		namespace string
		owner     *string
		param     string
	}{
		{"missing namespace", "", nil, "namespace"},
		{"invalid namespace", "Team_A", nil, "namespace"},
		{"invalid owner", "team-a", strp("b ob"), "owner"},
		{"empty owner", "team-a", strp(""), "owner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.bulkNamespace(t, "team-a")
			saves := f.repo.saveCallCount()

			_, err := f.svc.BulkDelete(context.Background(), root, tt.namespace, tt.owner)

			assertQueryError(t, err, tt.param)
			if f.repo.saveCallCount() != saves || f.activeCount(t) != 3 {
				t.Error("a rejected bulk delete changed the repository")
			}
		})
	}
}

// covers: FR-014, AC-069
func TestBulkDelete_AlreadyDeletedMock_IgnoredAndAllThreeListedAsDeleted(t *testing.T) {
	f := newFixture(t)
	gone := f.mustCreate(t, bob, def("team-a", "/gone"))
	if err := f.svc.DeleteMock(context.Background(), bob, string(gone.ID())); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Second)
	a := f.mustCreate(t, bob, def("team-a", "/a"))
	f.clock.Advance(time.Second)
	b := f.mustCreate(t, bob, def("team-a", "/b"))

	res, err := f.svc.BulkDelete(context.Background(), bob, "team-a", nil)

	if err != nil {
		t.Fatalf("BulkDelete() error = %v", err)
	}
	assertIDs(t, res.Deleted, []mock.ID{a.ID(), b.ID()})
	if len(res.Skipped) != 0 {
		t.Errorf("Skipped = %v, want none", res.Skipped)
	}
	listed := f.list(t, ListRequest{Namespace: strp("team-a"), Deleted: strp("true")})
	assertIDs(t, idsOf(listed.Mocks), []mock.ID{gone.ID(), a.ID(), b.ID()})
}

// covers: FR-014, FR-017, AC-066
func TestBulkDelete_SaveFails_NothingDeleted(t *testing.T) {
	f := newFixture(t)
	f.createN(t, bob, "team-a", 3)
	f.repo.setFailSave(true)

	_, err := f.svc.BulkDelete(context.Background(), bob, "team-a", nil)

	if !errors.Is(err, errSaveFailed) {
		t.Fatalf("error = %v, want the storage failure", err)
	}
	if n := f.activeCount(t); n != 3 {
		t.Errorf("%d active mocks after a failed bulk delete, want 3", n)
	}
}

// covers: FR-014, FR-017
func TestBulkDelete_ManyDeletable_OneSave(t *testing.T) {
	f := newFixture(t)
	f.createN(t, bob, "team-a", 5)
	saves := f.repo.saveCallCount()

	res, err := f.svc.BulkDelete(context.Background(), bob, "team-a", nil)

	if err != nil || len(res.Deleted) != 5 {
		t.Fatalf("BulkDelete() = %d deleted, error %v; want 5", len(res.Deleted), err)
	}
	if got := f.repo.saveCallCount() - saves; got != 1 {
		t.Errorf("Save called %d times, want once", got)
	}
}

// assertIndexed fails unless the index holds exactly want for its ID.
func (f fixture) assertIndexed(t *testing.T, want *mock.Mock) {
	t.Helper()
	if got := f.index.indexed(want.ID()); got != want {
		t.Fatalf("index holds %p for %s, want the saved mock %p", got, want.ID(), want)
	}
}

// assertNotIndexed fails if the index holds any version of id.
func (f fixture) assertNotIndexed(t *testing.T, id mock.ID) {
	t.Helper()
	if got := f.index.indexed(id); got != nil {
		t.Fatalf("index still holds %s", id)
	}
}

// assertNeverAhead fails if any Apply happened before the repository held
// the applied mock.
func (f fixture) assertNeverAhead(t *testing.T) {
	t.Helper()
	if ahead := f.index.aheadOfRepo(); len(ahead) > 0 {
		t.Fatalf("mocks %v were indexed before they were saved", ahead)
	}
}

// covers: AC-040, AC-041
func TestService_CreateAndUpdate_IndexHoldsSavedVersion(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	created := f.mustCreate(t, bob, def("default", "/new"))
	f.assertIndexed(t, created)

	d := def("default", "/new")
	d.Body = []byte(`{"version":2}`)
	updated, err := f.svc.UpdateMock(ctx, bob, string(created.ID()), d)
	if err != nil {
		t.Fatalf("UpdateMock() error = %v", err)
	}
	f.assertIndexed(t, updated)
	if string(f.index.indexed(created.ID()).Response().Body()) != `{"version":2}` {
		t.Fatal("the index does not serve the new body after the update")
	}
	f.assertNeverAhead(t)
}

// covers: FR-011
func TestService_DeleteRestoreAndLock_IndexFollowsEachWrite(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.mustCreate(t, bob, def("default", "/items"))

	if err := f.svc.DeleteMock(ctx, bob, string(m.ID())); err != nil {
		t.Fatalf("DeleteMock() error = %v", err)
	}
	f.assertNotIndexed(t, m.ID())

	restored, err := f.svc.RestoreMock(ctx, bob, string(m.ID()))
	if err != nil {
		t.Fatalf("RestoreMock() error = %v", err)
	}
	f.assertIndexed(t, restored)

	locked, err := f.svc.SetLocked(ctx, bob, string(m.ID()), true)
	if err != nil {
		t.Fatalf("SetLocked() error = %v", err)
	}
	f.assertIndexed(t, locked)
	f.assertNeverAhead(t)
}

// covers: AC-042
func TestService_BulkDelete_IndexDropsDeletedAndKeepsSkipped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	own := f.mustCreate(t, bob, def("suite-a", "/a"))
	lockedOwn := f.mustCreate(t, bob, def("suite-a", "/b"))
	if _, err := f.svc.SetLocked(ctx, bob, string(lockedOwn.ID()), true); err != nil {
		t.Fatal(err)
	}
	others := f.mustCreate(t, alice, def("suite-a", "/c"))
	elsewhere := f.mustCreate(t, bob, def("suite-b", "/a"))
	before := f.index.applyCount()

	res, err := f.svc.BulkDelete(ctx, bob, "suite-a", nil)
	if err != nil {
		t.Fatalf("BulkDelete() error = %v", err)
	}
	if len(res.Deleted) != 1 || res.Deleted[0] != own.ID() {
		t.Fatalf("deleted = %v, want only %s", res.Deleted, own.ID())
	}

	if got := f.index.applyCount() - before; got != 1 {
		t.Fatalf("bulk delete made %d Apply calls, want 1", got)
	}
	f.assertNotIndexed(t, own.ID())
	for _, kept := range []*mock.Mock{others, elsewhere} {
		f.assertIndexed(t, kept)
	}
	if got := f.index.indexed(lockedOwn.ID()); got == nil || !got.Locked() {
		t.Fatal("the skipped locked mock left the index")
	}
	f.assertNeverAhead(t)
}

// covers: AC-043
func TestService_SaveFails_IndexUnchanged(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.mustCreate(t, bob, def("suite-a", "/items"))
	gone := f.mustCreate(t, bob, def("suite-a", "/gone"))
	if err := f.svc.DeleteMock(ctx, bob, string(gone.ID())); err != nil {
		t.Fatal(err)
	}
	applies := f.index.applyCount()
	f.repo.setFailSave(true)

	if _, err := f.svc.CreateMock(ctx, bob, def("suite-a", "/other")); !errors.Is(err, errSaveFailed) {
		t.Fatalf("CreateMock() error = %v, want the save failure", err)
	}
	d := def("suite-a", "/items")
	d.Body = []byte(`{"version":2}`)
	if _, err := f.svc.UpdateMock(ctx, bob, string(m.ID()), d); !errors.Is(err, errSaveFailed) {
		t.Fatalf("UpdateMock() error = %v, want the save failure", err)
	}
	if err := f.svc.DeleteMock(ctx, bob, string(m.ID())); !errors.Is(err, errSaveFailed) {
		t.Fatalf("DeleteMock() error = %v, want the save failure", err)
	}
	if _, err := f.svc.BulkDelete(ctx, bob, "suite-a", nil); !errors.Is(err, errSaveFailed) {
		t.Fatalf("BulkDelete() error = %v, want the save failure", err)
	}
	if _, err := f.svc.SetLocked(ctx, bob, string(m.ID()), true); !errors.Is(err, errSaveFailed) {
		t.Fatalf("SetLocked() error = %v, want the save failure", err)
	}
	if _, err := f.svc.RestoreMock(ctx, bob, string(gone.ID())); !errors.Is(err, errSaveFailed) {
		t.Fatalf("RestoreMock() error = %v, want the save failure", err)
	}

	if got := f.index.applyCount(); got != applies {
		t.Fatalf("Apply called %d times after failed saves", got-applies)
	}
	f.assertIndexed(t, m)
	f.assertNotIndexed(t, gone.ID())
}

// covers: FR-011
func TestService_NilIndex_WritesSucceed(t *testing.T) {
	svc := NewService(newFakeRepo(), nil, newFakeClock(t0), &seqReader{}, Config{
		Limits:    testLimits,
		Retention: testRetention,
		CursorKey: make([]byte, 32),
	})

	if _, err := svc.CreateMock(context.Background(), bob, def("default", "/x")); err != nil {
		t.Fatalf("CreateMock() with no index error = %v", err)
	}
}

// Authentication is not part of the signature: a definition that differs
// from an active mock only in its auth block is a duplicate, in both
// directions.
//
// covers: data-plane-auth/AC-022
func TestCreateMock_AuthOnlyDifference_ReturnsConflict(t *testing.T) {
	lim := testLimits
	lim.MaxAuthCredentials = 16
	protected := func(ns string) mock.Definition {
		d := def(ns, "/orders")
		d.Auth = &mock.AuthDefinition{Scheme: "bearer", Credentials: []string{"t1"}}
		return d
	}

	t.Run("protected after unprotected", func(t *testing.T) {
		f := newFixtureWithLimits(t, lim)
		existing := f.mustCreate(t, alice, def("team-a", "/orders"))
		_, err := f.svc.CreateMock(context.Background(), bob, protected("team-a"))
		assertConflict(t, err, mock.ErrMockAlreadyExists, existing.ID())
		if n := f.activeCount(t); n != 1 {
			t.Errorf("%d active mocks, want 1", n)
		}
	})
	t.Run("unprotected after protected", func(t *testing.T) {
		f := newFixtureWithLimits(t, lim)
		existing := f.mustCreate(t, alice, protected("team-a"))
		_, err := f.svc.CreateMock(context.Background(), bob, def("team-a", "/orders"))
		assertConflict(t, err, mock.ErrMockAlreadyExists, existing.ID())
		if n := f.activeCount(t); n != 1 {
			t.Errorf("%d active mocks, want 1", n)
		}
	})
}
