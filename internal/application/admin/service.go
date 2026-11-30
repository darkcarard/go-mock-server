package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// Config holds the settings the service applies to every use case.
type Config struct {
	// Limits are the maximums a definition is validated against.
	Limits mock.Limits
	// Retention is how long a deleted mock stays restorable. It must be
	// positive.
	Retention time.Duration
	// CursorKey signs listing cursors. It must be 32 random bytes.
	CursorKey []byte
}

// Service runs the Admin use cases. Writes are serialized by a mutex held
// from the first read to the save (ADR-003), so registration checks and
// saves are linearizable. After a successful save, still under the mutex,
// the saved mocks are applied to the routing index, so an acknowledged
// write is visible to the Data Plane (mock-engine FR-011, ADR-004). Reads
// take no service lock. A Service is safe for concurrent use.
type Service struct {
	repo  ports.MockRepository
	index ports.MockIndex
	clock ports.Clock
	ids   io.Reader
	cfg   Config

	mu sync.Mutex // serializes every write use case
}

// NewService returns a service over repo. index receives every saved mock;
// a nil index means there is no Data Plane and nothing is indexed. clock
// gives the current time and ids the random bytes of new mock IDs
// (crypto/rand.Reader in production).
func NewService(repo ports.MockRepository, index ports.MockIndex, clock ports.Clock, ids io.Reader, cfg Config) *Service {
	return &Service{repo: repo, index: index, clock: clock, ids: ids, cfg: cfg}
}

// CreateMock validates def and registers it as a new mock owned by who. It
// fails with an ErrInvalidMock error for an invalid definition, and with a
// *mock.ConflictError (ErrMockAlreadyExists or ErrMockAmbiguous) naming the
// conflicting mock when an active mock is in the way.
func (s *Service) CreateMock(ctx context.Context, who auth.Identity, def mock.Definition) (*mock.Mock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	id, err := mock.NewID(s.ids)
	if err != nil {
		return nil, fmt.Errorf("creating mock: %w", err)
	}
	m, err := mock.New(id, who.OwnerID(), def, now, s.cfg.Limits)
	if err != nil {
		return nil, err
	}
	if err := s.checkRegistration(ctx, m, now); err != nil {
		return nil, err
	}
	if err := s.save(ctx, "creating mock", m); err != nil {
		return nil, err
	}
	return m, nil
}

// GetMock returns the active mock with the given ID to any identity. An ID
// that is malformed, unknown, deleted or expired fails with a
// *mock.NotFoundError naming the requested value.
func (s *Service) GetMock(ctx context.Context, who auth.Identity, id string) (*mock.Mock, error) {
	m, err := s.activeMock(ctx, id, s.clock.Now())
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(who, auth.ActionRead, m); err != nil {
		return nil, err
	}
	return m, nil
}

// activeMock loads the mock named by the raw id and requires it to be
// active at now.
func (s *Service) activeMock(ctx context.Context, id string, now time.Time) (*mock.Mock, error) {
	return s.mockWhere(ctx, id, now, (*mock.Mock).IsActive)
}

// mockWhere loads the mock named by the raw id and requires visible(now).
// A malformed, unknown or invisible ID is a *mock.NotFoundError with the raw
// value; any other repository error is wrapped. Write use cases read the
// clock once and pass the same now to every step.
func (s *Service) mockWhere(ctx context.Context, id string, now time.Time, visible func(*mock.Mock, time.Time) bool) (*mock.Mock, error) {
	parsed, err := mock.ParseID(id)
	if err != nil {
		return nil, &mock.NotFoundError{ID: id}
	}
	m, err := s.repo.Get(ctx, parsed)
	switch {
	case errors.Is(err, mock.ErrMockNotFound):
		return nil, &mock.NotFoundError{ID: id}
	case err != nil:
		return nil, fmt.Errorf("loading mock %s: %w", id, err)
	case !visible(m, now):
		return nil, &mock.NotFoundError{ID: id}
	}
	return m, nil
}

// checkRegistration applies the duplicate and ambiguity rules to candidate
// against the stored mocks of its namespace, method and path shape.
func (s *Service) checkRegistration(ctx context.Context, candidate *mock.Mock, now time.Time) error {
	existing, err := s.repo.FindByShape(ctx, candidate.Namespace(), candidate.Method(), candidate.Path().Shape())
	if err != nil {
		return fmt.Errorf("checking registration: %w", err)
	}
	return mock.CheckRegistration(candidate, existing, now)
}

// save stores ms after a last cancellation check, so a cancelled request
// never acknowledges or applies a write, then applies them to the index.
// The index changes only after the save succeeded, and is never skipped
// once it has (mock-engine ADR-003).
func (s *Service) save(ctx context.Context, op string, ms ...*mock.Mock) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.repo.Save(ctx, ms...); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if s.index != nil {
		s.index.Apply(ms...)
	}
	return nil
}

// UpdateMock replaces the definition of the active mock with the given ID,
// keeping its ID, owner and creation time. Authorization comes before
// validation, so a caller that may not update the mock learns nothing about
// its definition (AC-034). It fails with a *mock.NotFoundError for an ID
// that does not name an active mock, an *auth.DeniedError (ErrForbidden or
// ErrMockLocked), an ErrInvalidMock error, or a *mock.ConflictError. On any
// failure the stored mock is unchanged.
func (s *Service) UpdateMock(ctx context.Context, who auth.Identity, id string, def mock.Definition) (*mock.Mock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	m, err := s.activeMock(ctx, id, now)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(who, auth.ActionUpdate, m); err != nil {
		return nil, err
	}
	updated, err := m.Replace(def, now, s.cfg.Limits)
	if err != nil {
		return nil, err
	}
	if err := s.checkRegistration(ctx, updated, now); err != nil {
		return nil, err
	}
	if err := s.save(ctx, "updating mock", updated); err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteMock logically deletes the active mock with the given ID: it records
// who deleted it and when, and keeps it restorable for the configured
// retention. Nothing is physically removed. It fails with a
// *mock.NotFoundError for an ID that does not name an active mock (including
// one already deleted) and an *auth.DeniedError (ErrForbidden or
// ErrMockLocked).
func (s *Service) DeleteMock(ctx context.Context, who auth.Identity, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	m, err := s.activeMock(ctx, id, now)
	if err != nil {
		return err
	}
	if err := auth.Authorize(who, auth.ActionDelete, m); err != nil {
		return err
	}
	return s.save(ctx, "deleting mock", m.MarkDeleted(who.OwnerID(), now, s.cfg.Retention))
}

// SetLocked locks (locked true) or unlocks the active mock with the given ID
// and returns the result. It is idempotent and changes neither updated_at nor
// expires_at. It fails with a *mock.NotFoundError for an ID that does not
// name an active mock and an *auth.DeniedError (ErrForbidden) for a caller
// that is neither the owner nor an admin.
func (s *Service) SetLocked(ctx context.Context, who auth.Identity, id string, locked bool) (*mock.Mock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, err := s.activeMock(ctx, id, s.clock.Now())
	if err != nil {
		return nil, err
	}
	action := auth.ActionUnlock
	if locked {
		action = auth.ActionLock
	}
	if err := auth.Authorize(who, action, m); err != nil {
		return nil, err
	}
	updated := m.WithLocked(locked)
	if err := s.save(ctx, "setting lock", updated); err != nil {
		return nil, err
	}
	return updated, nil
}

// RestoreMock makes a deleted mock within its retention period active again,
// with every field as it was before the deletion, and returns it. The lock
// state is not checked (ADR-002). The restored mock is checked against the
// active mocks as if it were being created. It fails with a
// *mock.NotFoundError for an ID that does not name a restorable mock (active,
// past its retention, or past its own expiry), an *auth.DeniedError
// (ErrForbidden), or a *mock.ConflictError, leaving the mock deleted.
func (s *Service) RestoreMock(ctx context.Context, who auth.Identity, id string) (*mock.Mock, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	m, err := s.mockWhere(ctx, id, now, (*mock.Mock).IsRestorable)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(who, auth.ActionRestore, m); err != nil {
		return nil, err
	}
	restored := m.Restored()
	if err := s.checkRegistration(ctx, restored, now); err != nil {
		return nil, err
	}
	if err := s.save(ctx, "restoring mock", restored); err != nil {
		return nil, err
	}
	return restored, nil
}

// BulkResult reports a bulk deletion. Both slices are non-nil.
type BulkResult struct {
	// Deleted are the IDs of the mocks deleted, in listing order.
	Deleted []mock.ID
	// Skipped are the mocks left in place, with the reason.
	Skipped []auth.Skipped
}

// BulkDelete logically deletes every active mock of the namespace, optionally
// only those of owner, that who may delete under the bulk deletion policy,
// in one all-or-nothing save. Mocks that are locked or that who may not
// delete are reported as skipped; mocks already deleted are ignored. A
// missing or invalid namespace, or an invalid owner, fails with a
// *QueryError and deletes nothing.
func (s *Service) BulkDelete(ctx context.Context, who auth.Identity, namespace string, owner *string) (BulkResult, error) {
	if namespace == "" {
		return BulkResult{}, &QueryError{Param: "namespace", Reason: "is required"}
	}
	ns, ferr := mock.ParseNamespace(&namespace)
	if ferr != nil {
		return BulkResult{}, &QueryError{Param: "namespace", Reason: ferr.Reason}
	}
	q := ports.ListQuery{Namespace: &ns}
	if owner != nil {
		o, err := parseOwnerParam(*owner)
		if err != nil {
			return BulkResult{}, err
		}
		q.Owner = &o
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	q.Now = now
	selected, err := s.repo.List(ctx, q)
	if err != nil {
		return BulkResult{}, fmt.Errorf("bulk deleting mocks: %w", err)
	}
	deletable, skipped := auth.PartitionDeletion(who, selected)

	result := BulkResult{Deleted: make([]mock.ID, 0, len(deletable)), Skipped: skipped}
	if result.Skipped == nil {
		result.Skipped = []auth.Skipped{}
	}
	marked := make([]*mock.Mock, len(deletable))
	for i, m := range deletable {
		marked[i] = m.MarkDeleted(who.OwnerID(), now, s.cfg.Retention)
		result.Deleted = append(result.Deleted, m.ID())
	}
	if len(marked) > 0 {
		if err := s.save(ctx, "bulk deleting mocks", marked...); err != nil {
			return BulkResult{}, err
		}
	}
	return result, nil
}
