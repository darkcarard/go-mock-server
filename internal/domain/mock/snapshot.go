package mock

import (
	"math"
	"time"
)

// Snapshot is everything needed to rebuild a mock: its definition as
// normalized at registration, and its server-side state. Storage adapters
// persist snapshots and rebuild mocks with FromSnapshot (embedded-storage
// ADR-003). The expiry time is not part of it: it is always UpdatedAt plus
// the definition's TTLSeconds, exactly as at registration.
type Snapshot struct {
	ID        ID
	Owner     OwnerID
	Locked    bool
	CreatedAt time.Time
	UpdatedAt time.Time
	// Definition is rebuilt from the mock's accessors, so it holds the
	// normalized forms (path, lowercase header criteria in name order).
	// Parsing it again yields the same mock.
	Definition Definition
	// Deletion is nil when the mock is not deleted.
	Deletion *Deletion
}

// unlimitedLimits returns the maximums FromSnapshot validates against: a mock
// accepted under earlier limits must still load after they were lowered, so
// only the structure of a stored definition is checked, never the current
// limits. The TTL is capped at the largest one whose expiry a time.Duration
// can represent, so build rejects a larger one as a ValidationError.
func unlimitedLimits() Limits {
	return Limits{
		MaxDelayMs:         math.MaxInt64,
		MaxTTLSeconds:      maxTTLSeconds,
		MaxTemplateBytes:   math.MaxInt,
		MaxCriteria:        math.MaxInt,
		MaxResponseHeaders: math.MaxInt,
		MaxAuthCredentials: math.MaxInt,
	}
}

// maxTTLSeconds is the largest TTL whose expiry time.Duration can represent.
const maxTTLSeconds = math.MaxInt64 / int64(time.Second)

// Snapshot returns everything needed to rebuild m with FromSnapshot.
func (m *Mock) Snapshot() Snapshot {
	ns := string(m.namespace)
	def := Definition{
		Namespace:       &ns,
		Method:          string(m.method),
		Path:            m.path.String(),
		Headers:         m.criteria.Headers(),
		Query:           m.criteria.Query(),
		StatusCode:      m.response.StatusCode(),
		ResponseHeaders: m.response.Headers(),
		BodyKind:        m.response.BodyKind(),
		Body:            m.response.Body(),
	}
	switch m.delay.Kind() {
	case DelayFixed:
		v := m.delay.MinMs()
		def.DelayMs = &v
	case DelayRange:
		lo, hi := m.delay.MinMs(), m.delay.MaxMs()
		def.MinDelayMs, def.MaxDelayMs = &lo, &hi
	}
	if ttl, ok := m.TTLSeconds(); ok {
		def.TTLSeconds = &ttl
	}
	if a, ok := m.Auth(); ok {
		def.Auth = a.definition()
	}
	s := Snapshot{
		ID:         m.id,
		Owner:      m.owner,
		Locked:     m.locked,
		CreatedAt:  m.createdAt,
		UpdatedAt:  m.updatedAt,
		Definition: def,
	}
	if d, ok := m.Deletion(); ok {
		s.Deletion = &d
	}
	return s
}

// FromSnapshot rebuilds a mock from a snapshot. It revalidates the
// definition with the same parsers as New, against no maximums, so a mock
// accepted under earlier limits still loads (embedded-storage ADR-003); the
// current limits apply only when the mock is updated. Likewise a path with a
// '.' or '..' segment, stored before New rejected it, still loads (FR-004,
// ADR-009). It fails with a
// *ValidationError when the definition is not valid, and with an error
// matching ErrInvalidSnapshot when the server-side state is inconsistent.
func FromSnapshot(s Snapshot) (*Mock, error) {
	if err := checkSnapshotState(s); err != nil {
		return nil, err
	}
	m, errs := build(s.Definition, s.UpdatedAt, unlimitedLimits(), false)
	if err := validationError(errs); err != nil {
		return nil, err
	}
	m.id = s.ID
	m.owner = s.Owner
	m.locked = s.Locked
	m.createdAt = s.CreatedAt
	if s.Deletion != nil {
		m.deletedAt = s.Deletion.At
		m.deletedBy = s.Deletion.By
		m.purgeAt = s.Deletion.PurgeAt
	}
	return m, nil
}

// checkSnapshotState checks the server-side state that New, Replace and
// MarkDeleted guarantee for every mock they produce. It reports the first
// inconsistency only: one is enough to reject the snapshot.
func checkSnapshotState(s Snapshot) error {
	invalid := func(reason string) error {
		return &SnapshotError{ID: s.ID, Reason: reason}
	}
	switch {
	case !isUUIDv4(string(s.ID)):
		return invalid("id must be a lowercase UUIDv4")
	case s.Owner == "":
		return invalid("owner is required")
	case s.CreatedAt.IsZero() || s.UpdatedAt.IsZero():
		return invalid("creation and update times are required")
	case s.UpdatedAt.Before(s.CreatedAt):
		return invalid("update time is before creation time")
	}
	if d := s.Deletion; d != nil {
		switch {
		case d.At.IsZero() || d.PurgeAt.IsZero():
			return invalid("deletion and purge times are required")
		case d.By == "":
			return invalid("deleting identity is required")
		case !d.PurgeAt.After(d.At):
			return invalid("purge time is not after deletion time")
		}
	}
	return nil
}

// definition returns the unvalidated block that parses back to a.
func (a Auth) definition() *AuthDefinition {
	def := &AuthDefinition{Scheme: a.scheme.String(), Credentials: a.Credentials()}
	if a.scheme == AuthAPIKey {
		h := a.header
		def.Header = &h
	}
	if r, ok := a.Unauthorized(); ok {
		def.Unauthorized = &ResponseDefinition{
			StatusCode: r.StatusCode(),
			Headers:    r.Headers(),
			BodyKind:   r.BodyKind(),
			Body:       r.Body(),
		}
	}
	return def
}
