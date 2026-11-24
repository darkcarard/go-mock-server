package auth

import (
	"errors"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// SkipReason says why a bulk deletion left a mock in place.
type SkipReason string

const (
	// SkipForbidden: the caller is neither the mock's owner nor an admin.
	SkipForbidden SkipReason = "forbidden"
	// SkipLocked: the mock is locked and must be unlocked first.
	SkipLocked SkipReason = "locked"
)

// Skipped is a mock that a bulk deletion did not delete, with the reason.
type Skipped struct {
	MockID mock.ID
	Reason SkipReason
}

// PartitionDeletion splits the mocks selected by a bulk deletion into the
// ones who may delete and the ones that must be skipped (FR-011). Both
// results keep the input order. Skipping every mock is not an error: the
// caller reports it as a successful bulk deletion with an empty deletable
// list (AC-034). Nil entries are ignored.
func PartitionDeletion(who Identity, selected []*mock.Mock) (deletable []*mock.Mock, skipped []Skipped) {
	for _, m := range selected {
		if m == nil {
			continue
		}
		switch err := Authorize(who, ActionDelete, m); {
		case err == nil:
			deletable = append(deletable, m)
		case errors.Is(err, ErrMockLocked):
			skipped = append(skipped, Skipped{MockID: m.ID(), Reason: SkipLocked})
		default:
			skipped = append(skipped, Skipped{MockID: m.ID(), Reason: SkipForbidden})
		}
	}
	return deletable, skipped
}
