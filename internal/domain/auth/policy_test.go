package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

var (
	alice = Identity{ID: "alice", Role: RoleAdmin}
	bob   = Identity{ID: "bob", Role: RoleEditor}
	carol = Identity{ID: "carol", Role: RoleEditor}
)

var testLimits = mock.Limits{MaxDelayMs: 1000, MaxTTLSeconds: 3600, MaxTemplateBytes: 1024, MaxCriteria: 4, MaxResponseHeaders: 4}

// newMock builds a valid mock with the given ID suffix, owner and lock state.
func newMock(t *testing.T, idSuffix string, owner mock.OwnerID, locked bool) *mock.Mock {
	t.Helper()
	def := mock.Definition{
		Method:     "GET",
		Path:       "/users/" + idSuffix,
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"ok":true}`),
	}
	id := mock.ID("0f8fad5b-d9cb-469f-a165-70867728" + idSuffix)
	m, err := mock.New(id, owner, def, time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC), testLimits)
	if err != nil {
		t.Fatalf("mock.New() error = %v", err)
	}
	return m.WithLocked(locked)
}

// assertDecision checks that err is nil when want is nil, and otherwise a
// *DeniedError of kind want that names m.
func assertDecision(t *testing.T, err, want error, m *mock.Mock) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Fatalf("Authorize() = %v, want allowed", err)
		}
		return
	}
	if !errors.Is(err, want) {
		t.Fatalf("Authorize() = %v, want %v", err, want)
	}
	var denied *DeniedError
	if !errors.As(err, &denied) || denied.MockID != m.ID() {
		t.Fatalf("Authorize() = %v, want a *DeniedError naming %s", err, m.ID())
	}
}

// covers: AC-019, AC-021, AC-022, AC-023, AC-025, AC-026, AC-027, AC-029, AC-030
func TestAuthorize_CallerLockStateAndAction_Matrix(t *testing.T) {
	allowed := error(nil)
	tests := []struct {
		caller string
		who    Identity
		locked bool
		want   map[Action]error
	}{
		{"owner", bob, false, map[Action]error{
			ActionRead: allowed, ActionUpdate: allowed, ActionDelete: allowed, ActionLock: allowed, ActionUnlock: allowed,
		}},
		{"owner", bob, true, map[Action]error{
			ActionRead: allowed, ActionUpdate: ErrMockLocked, ActionDelete: ErrMockLocked, ActionLock: allowed, ActionUnlock: allowed,
		}},
		{"admin", alice, false, map[Action]error{
			ActionRead: allowed, ActionUpdate: allowed, ActionDelete: allowed, ActionLock: allowed, ActionUnlock: allowed,
		}},
		{"admin", alice, true, map[Action]error{
			ActionRead: allowed, ActionUpdate: ErrMockLocked, ActionDelete: ErrMockLocked, ActionLock: allowed, ActionUnlock: allowed,
		}},
		{"other editor", carol, false, map[Action]error{
			ActionRead: allowed, ActionUpdate: ErrForbidden, ActionDelete: ErrForbidden, ActionLock: ErrForbidden, ActionUnlock: ErrForbidden,
		}},
		{"other editor", carol, true, map[Action]error{
			ActionRead: allowed, ActionUpdate: ErrForbidden, ActionDelete: ErrForbidden, ActionLock: ErrForbidden, ActionUnlock: ErrForbidden,
		}},
	}
	for _, tt := range tests {
		m := newMock(t, "0001", "bob", tt.locked)
		for _, action := range []Action{ActionRead, ActionUpdate, ActionDelete, ActionLock, ActionUnlock} {
			name := tt.caller + "/unlocked/" + action.String()
			if tt.locked {
				name = tt.caller + "/locked/" + action.String()
			}
			t.Run(name, func(t *testing.T) {
				want, ok := tt.want[action]
				if !ok {
					t.Fatalf("test table has no expected decision for %s", action)
				}
				assertDecision(t, Authorize(tt.who, action, m), want, m)
				if m.Locked() != tt.locked || m.Owner() != "bob" {
					t.Fatal("Authorize changed the mock")
				}
			})
		}
	}
}

// covers: AC-024
func TestAuthorize_OwnerNoLongerConfigured_OnlyAdminAllowed(t *testing.T) {
	m := newMock(t, "0002", "departed-team", false)
	for _, action := range []Action{ActionUpdate, ActionDelete, ActionLock, ActionUnlock} {
		t.Run(action.String(), func(t *testing.T) {
			assertDecision(t, Authorize(alice, action, m), nil, m)
			assertDecision(t, Authorize(bob, action, m), ErrForbidden, m)
			assertDecision(t, Authorize(carol, action, m), ErrForbidden, m)
		})
	}
}

// covers: AC-027, AC-028, AC-030
func TestAuthorize_LockLifecycle_UnlockThenChangeAllowed(t *testing.T) {
	m := newMock(t, "0003", "bob", false)

	if err := Authorize(bob, ActionLock, m); err != nil {
		t.Fatalf("owner lock: %v", err)
	}
	m = m.WithLocked(true)
	if !m.Locked() {
		t.Fatal("mock not locked after lock")
	}
	if err := Authorize(bob, ActionLock, m); err != nil {
		t.Fatalf("locking a locked mock: %v", err)
	}
	assertDecision(t, Authorize(alice, ActionUpdate, m), ErrMockLocked, m)

	if err := Authorize(alice, ActionUnlock, m); err != nil {
		t.Fatalf("admin unlock: %v", err)
	}
	m = m.WithLocked(false)
	if m.Locked() {
		t.Fatal("mock still locked after unlock")
	}
	if err := Authorize(bob, ActionUnlock, m); err != nil {
		t.Fatalf("unlocking an unlocked mock: %v", err)
	}
	for _, action := range []Action{ActionUpdate, ActionDelete} {
		assertDecision(t, Authorize(alice, action, m), nil, m)
		assertDecision(t, Authorize(bob, action, m), nil, m)
	}
}

func TestAuthorize_UnknownActionOrNilMock_FailsClosed(t *testing.T) {
	m := newMock(t, "0004", "bob", false)
	for _, action := range []Action{0, ActionUnlock + 1} {
		if err := Authorize(alice, action, m); !errors.Is(err, ErrForbidden) {
			t.Fatalf("Authorize(admin, %d) = %v, want ErrForbidden", action, err)
		}
	}
	if err := Authorize(alice, ActionRead, nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("Authorize(nil mock) = %v, want ErrForbidden", err)
	}
}
