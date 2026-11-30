package ports

import "github.com/darkcarard/go-mock-server/internal/domain/mock"

// MockIndex is the in-memory routing index the Data Plane resolves requests
// against (mock-engine ADR-002). The Control Plane applies every
// acknowledged write to it; the Data Plane only reads it.
//
// Every method works in memory, never blocks and cannot fail, so none takes a
// context or returns an error (mock-engine ADR-003): a write that storage
// has committed must always reach the index. Implementations are safe for
// concurrent use, and readers never wait for writers.
type MockIndex interface {
	// Apply indexes each mock that is not deleted and removes each deleted
	// one, replacing any earlier version with the same ID, including one
	// indexed under another namespace or method. Readers see all of one
	// call's changes or none. Every mock must be non-nil.
	Apply(ms ...*mock.Mock)

	// Candidates appends to dst every indexed mock of the namespace and
	// method whose path shape can match segments (the request path after
	// mock.NormalizeRequestPath, each segment percent-decoded), and returns
	// the extended slice. Candidates may include expired mocks and mocks
	// whose criteria the request does not satisfy: mock.Select filters them
	// and picks the winner.
	Candidates(ns mock.Namespace, method mock.Method, segments []string, dst []*mock.Mock) []*mock.Mock

	// Remove drops the mocks with the given IDs, which the purge removed from
	// storage (embedded-storage ADR-006); unknown IDs are ignored. Readers
	// see all of one call's removals or none.
	Remove(ids ...mock.ID)
}
