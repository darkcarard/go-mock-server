// Package ports declares the driven ports the application depends on. It
// imports the domain only, never an adapter.
package ports

import (
	"context"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Position is a mock's place in listing order: by CreatedAt, then by ID.
type Position struct {
	CreatedAt time.Time
	ID        mock.ID
}

// Less reports whether p comes strictly before q in listing order. It is the
// single ordering rule shared by repository adapters and the listing cursor.
func (p Position) Less(q Position) bool {
	if !p.CreatedAt.Equal(q.CreatedAt) {
		return p.CreatedAt.Before(q.CreatedAt)
	}
	return p.ID < q.ID
}

// ListQuery selects the mocks that MockRepository.List returns. A nil filter
// matches every mock; set filters combine with AND, each as an exact match.
type ListQuery struct {
	// Namespace, when set, matches the mock's namespace.
	Namespace *mock.Namespace
	// Method, when set, matches the mock's method.
	Method *mock.Method
	// Path, when set, matches the mock's normalized template, as returned
	// by PathTemplate.String.
	Path *string
	// StatusCode, when set, matches the mock's response status code.
	StatusCode *int
	// Owner, when set, matches the mock's owner.
	Owner *mock.OwnerID
	// Locked, when set, matches the mock's lock state.
	Locked *bool
	// Deleted selects visibility at Now: false keeps the mocks for which
	// IsActive(Now) holds, true keeps those for which IsRestorable(Now) holds.
	Deleted bool
	// Now is the instant visibility is evaluated at. The caller must set it
	// from its Clock; a zero Now is a caller bug, not "the beginning of time".
	Now time.Time
	// After, when set, keeps only mocks strictly after this position.
	After *Position
	// Limit caps the number of mocks returned. 0 or a negative value means
	// no limit.
	Limit int
}

// MockRepository stores mocks. Implementations must be safe for concurrent
// use. Every method returns ctx.Err() when ctx is already cancelled or is
// cancelled before the operation completes. Mocks are immutable, so the
// mocks a method returns may be shared with the repository and with other
// callers. Any error other than ctx.Err() and *mock.NotFoundError is a
// storage failure.
type MockRepository interface {
	// Get returns the mock with the given ID in any state: active, expired
	// or deleted. It returns a *mock.NotFoundError when no record exists,
	// and any other error only on a storage failure.
	Get(ctx context.Context, id mock.ID) (*mock.Mock, error)

	// FindByShape returns every mock, in any state, with the given
	// namespace, method and path shape (PathTemplate.Shape). Callers apply
	// the domain registration rules, which skip mocks that are not active.
	FindByShape(ctx context.Context, ns mock.Namespace, method mock.Method, shape string) ([]*mock.Mock, error)

	// List returns the mocks that match q, ordered by Position.Less. It
	// decides visibility only through the domain methods IsActive and
	// IsRestorable, as ListQuery.Deleted says.
	List(ctx context.Context, q ListQuery) ([]*mock.Mock, error)

	// Save inserts or replaces each mock by ID. It applies all of them or
	// none: on error the repository is unchanged. Save with no mocks is a
	// no-op that returns nil. Every mock must be non-nil; passing a nil mock
	// is a caller bug.
	Save(ctx context.Context, ms ...*mock.Mock) error

	// Purge removes up to limit mocks for which Purgeable(now) holds and
	// returns them, in listing order (embedded-storage FR-008, ADR-006). It
	// removes all of them or none: on error the repository is unchanged.
	// limit must be positive; a non-positive limit is a caller bug.
	Purge(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error)
}
