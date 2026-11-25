package auth

import "github.com/darkcarard/go-mock-server/internal/domain/mock"

// Action is an operation an identity performs on an existing mock. The zero
// value is not a valid action and is always denied.
type Action int

const (
	// ActionRead reads a mock (get or list).
	ActionRead Action = iota + 1
	// ActionUpdate replaces a mock's definition.
	ActionUpdate
	// ActionDelete deletes a mock.
	ActionDelete
	// ActionLock sets a mock's locked flag.
	ActionLock
	// ActionUnlock clears a mock's locked flag.
	ActionUnlock
	// ActionRestore restores a logically deleted mock.
	ActionRestore
)

// String returns the action name, for logs and error messages.
func (a Action) String() string {
	switch a {
	case ActionRead:
		return "read"
	case ActionUpdate:
		return "update"
	case ActionDelete:
		return "delete"
	case ActionLock:
		return "lock"
	case ActionUnlock:
		return "unlock"
	case ActionRestore:
		return "restore"
	default:
		return "unknown"
	}
}

// Authorize decides whether who may perform action on m. It returns nil when
// the action is allowed, and otherwise a *DeniedError whose Kind is
// ErrForbidden or ErrMockLocked. The rules apply in this order:
//
//  1. Reading is allowed to every identity (FR-006).
//  2. A caller that is neither the owner nor an admin is forbidden (FR-008,
//     FR-010), whatever the lock state (AC-026).
//  3. Updating or deleting a locked mock is rejected as locked, for owners
//     and admins alike (FR-009).
//  4. Anything else is allowed; locking and unlocking ignore the current lock
//     state, so they are idempotent (AC-030), and restoring a deleted mock
//     never checks the lock (admin-api ADR-002).
//
// An unknown action or a nil mock is forbidden, so that a programming error
// fails closed.
func Authorize(who Identity, action Action, m *mock.Mock) error {
	if m == nil {
		return &DeniedError{Kind: ErrForbidden}
	}
	switch action {
	case ActionRead:
		return nil
	case ActionUpdate, ActionDelete, ActionLock, ActionUnlock, ActionRestore:
	default:
		return &DeniedError{Kind: ErrForbidden, MockID: m.ID()}
	}

	if !who.IsAdmin() && who.OwnerID() != m.Owner() {
		return &DeniedError{Kind: ErrForbidden, MockID: m.ID()}
	}
	if (action == ActionUpdate || action == ActionDelete) && m.Locked() {
		return &DeniedError{Kind: ErrMockLocked, MockID: m.ID()}
	}
	return nil
}
