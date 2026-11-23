package mock

import "time"

// CheckRegistration reports whether candidate may be registered next to the
// existing mocks at now. It is used for creations and updates alike: an
// existing mock with the candidate's own ID is skipped (the mock being
// replaced), and so are mocks that are no longer active.
//
// Duplicates are checked first, over every existing mock: an equal signature
// returns a *ConflictError of kind ErrMockAlreadyExists. Otherwise, an
// existing mock with the same namespace, method and path shape, the same
// number of criteria, and criteria that do not exclude the candidate's,
// returns a *ConflictError of kind ErrMockAmbiguous, because one request
// could match both with equal precedence. When several mocks conflict, the
// smallest ID is reported, so the result does not depend on input order.
//
// Callers may pass any superset of the relevant mocks; passing only the
// mocks with the candidate's namespace, method and shape is enough.
func CheckRegistration(candidate *Mock, existing []*Mock, now time.Time) error {
	if candidate == nil {
		return validationError([]FieldError{{Field: "mock", Reason: "is required"}})
	}

	var duplicate, ambiguous *Mock
	for _, e := range existing {
		if e == nil || e.id == candidate.id || !e.IsActive(now) {
			continue
		}
		switch {
		case e.signature == candidate.signature:
			duplicate = smallerID(duplicate, e)
		case ambiguousWith(candidate, e):
			ambiguous = smallerID(ambiguous, e)
		}
	}

	switch {
	case duplicate != nil:
		return &ConflictError{Kind: ErrMockAlreadyExists, ConflictingID: duplicate.id}
	case ambiguous != nil:
		return &ConflictError{Kind: ErrMockAmbiguous, ConflictingID: ambiguous.id}
	default:
		return nil
	}
}

// ambiguousWith reports whether a request could match both a and b with
// equal precedence (FR-008).
func ambiguousWith(a, b *Mock) bool {
	return a.namespace == b.namespace &&
		a.method == b.method &&
		a.path.Shape() == b.path.Shape() &&
		a.criteria.Len() == b.criteria.Len() &&
		!a.criteria.Excludes(b.criteria)
}

func smallerID(current, next *Mock) *Mock {
	if current == nil || next.id < current.id {
		return next
	}
	return current
}
