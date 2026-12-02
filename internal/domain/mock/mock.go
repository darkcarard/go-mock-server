package mock

import (
	"strconv"
	"time"
)

// Mock is a validated, immutable mock. It is created with New and changed
// only by Replace and WithLocked, which return a new value, so a published
// *Mock can be shared between goroutines without locks.
type Mock struct {
	id        ID
	owner     OwnerID
	locked    bool
	createdAt time.Time
	updatedAt time.Time

	namespace Namespace
	method    Method
	path      PathTemplate
	criteria  Criteria
	response  Response
	delay     Delay

	// auth protects the mock when protected is true (data-plane-auth). It
	// is not part of the signature: two mocks that differ only in auth are
	// duplicates (FR-007).
	auth      Auth
	protected bool

	ttlSeconds int64     // 0 means no TTL
	expiresAt  time.Time // zero means never
	signature  Signature

	// Logical deletion (see deletion.go). deletedAt is zero while the mock
	// is not deleted.
	deletedAt time.Time
	deletedBy OwnerID
	purgeAt   time.Time
}

// New validates def and creates a mock with the given server-assigned id and
// owner, locked set to false and its creation time set to now. Every
// validation failure is reported at once in a *ValidationError that matches
// ErrInvalidMock.
func New(id ID, owner OwnerID, def Definition, now time.Time, lim Limits) (*Mock, error) {
	var errs []FieldError
	if !isUUIDv4(string(id)) {
		errs = append(errs, FieldError{Field: "id", Reason: "must be a lowercase UUIDv4"})
	}
	if owner == "" {
		errs = append(errs, FieldError{Field: "owner_id", Reason: "is required"})
	}

	m, defErrs := build(def, now, lim, true)
	errs = append(errs, defErrs...)
	if err := validationError(errs); err != nil {
		return nil, err
	}
	m.id = id
	m.owner = owner
	m.createdAt = now
	return m, nil
}

// Replace validates def as a full replacement of m's definition and returns
// the updated mock. The ID, owner, creation time and locked flag are kept;
// the update time becomes now and the expiry is recomputed from now. m
// itself is never modified.
//
// Replace is called only on active mocks: a deleted mock must be restored
// before it can be updated. The result therefore never carries a deletion.
func (m *Mock) Replace(def Definition, now time.Time, lim Limits) (*Mock, error) {
	next, errs := build(def, now, lim, true)
	if err := validationError(errs); err != nil {
		return nil, err
	}
	next.id = m.id
	next.owner = m.owner
	next.locked = m.locked
	next.createdAt = m.createdAt
	return next, nil
}

// WithLocked returns a copy of m with its locked flag set to locked. The
// definition, owner, creation and update times and expiry are unchanged, so
// locking never renews a TTL. Calling it with the current state returns an
// equal copy. m itself is never modified.
//
// The copy shares m's internal slices, which is safe because a Mock never
// mutates them after construction and every getter returns copies.
func (m *Mock) WithLocked(locked bool) *Mock {
	next := *m
	next.locked = locked
	return &next
}

// build validates every field of def, in a fixed order, and returns the mock
// rules with updatedAt and the expiry computed from now. registering applies
// the rules that hold only when a mock is created or updated, not when a
// stored one is rebuilt: today, no '.' or '..' path segment (FR-004,
// ADR-009).
func build(def Definition, now time.Time, lim Limits, registering bool) (*Mock, []FieldError) {
	var errs []FieldError
	addOne := func(ferr *FieldError) {
		if ferr != nil {
			errs = append(errs, *ferr)
		}
	}

	ns, ferr := ParseNamespace(def.Namespace)
	addOne(ferr)
	method, ferr := ParseMethod(def.Method)
	addOne(ferr)
	path, pathErr := ParsePath(def.Path)
	addOne(pathErr)
	if registering && pathErr == nil && path.hasDotSegment() {
		addOne(pathError("must not contain '.' or '..' segments"))
	}
	criteria, cerrs := ParseCriteria(def.Headers, def.Query, lim)
	errs = append(errs, cerrs...)
	// An invalid path has no reliable parameter names, so template
	// references to path parameters are only checked against a valid one.
	response, rerrs := ParseResponse(def.StatusCode, def.ResponseHeaders, def.BodyKind, def.Body,
		path.ParamNames(), pathErr == nil, lim)
	errs = append(errs, rerrs...)
	auth, protected, aerrs := ParseAuth(def.Auth, path.ParamNames(), pathErr == nil, lim)
	errs = append(errs, aerrs...)
	delay, derrs := ParseDelay(def.DelayMs, def.MinDelayMs, def.MaxDelayMs, lim)
	errs = append(errs, derrs...)

	var ttl int64
	if def.TTLSeconds != nil {
		switch v := *def.TTLSeconds; {
		case v <= 0:
			errs = append(errs, FieldError{Field: "ttl_seconds", Reason: "must be a positive number of seconds"})
		case v > lim.MaxTTLSeconds:
			errs = append(errs, FieldError{Field: "ttl_seconds", Reason: "must not exceed the server maximum of " + strconv.FormatInt(lim.MaxTTLSeconds, 10) + " seconds"})
		default:
			ttl = v
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}
	m := &Mock{
		updatedAt:  now,
		namespace:  ns,
		method:     method,
		path:       path,
		criteria:   criteria,
		response:   response,
		delay:      delay,
		auth:       auth,
		protected:  protected,
		ttlSeconds: ttl,
		signature:  computeSignature(ns, method, path, criteria),
	}
	if ttl > 0 {
		m.expiresAt = now.Add(time.Duration(ttl) * time.Second)
	}
	return m, nil
}

// hasDotSegment reports whether a static segment of t is "." or "..".
// ParsePath accepts them as static text; New and Replace reject them
// (FR-004, ADR-009).
func (t PathTemplate) hasDotSegment() bool {
	for _, s := range t.segments {
		if !s.IsParam() && (s.Static == "." || s.Static == "..") {
			return true
		}
	}
	return false
}

// IsActive reports whether the mock is neither deleted nor expired at now.
// A mock is expired from its expiry time onwards; a mock without TTL never
// expires. Registration checks and request matching consider only active
// mocks, so deleted mocks never conflict with or answer anything.
func (m *Mock) IsActive(now time.Time) bool {
	return !m.IsDeleted() && m.notExpired(now)
}

// notExpired reports whether the mock's own TTL has not run out at now.
func (m *Mock) notExpired(now time.Time) bool {
	return m.expiresAt.IsZero() || now.Before(m.expiresAt)
}

// ID returns the server-assigned ID.
func (m *Mock) ID() ID { return m.id }

// Owner returns the ID of the identity that created the mock.
func (m *Mock) Owner() OwnerID { return m.owner }

// Locked reports whether the mock is locked against updates and deletion.
func (m *Mock) Locked() bool { return m.locked }

// CreatedAt returns the creation time.
func (m *Mock) CreatedAt() time.Time { return m.createdAt }

// UpdatedAt returns the time of the creation or of the last update.
func (m *Mock) UpdatedAt() time.Time { return m.updatedAt }

// ExpiresAt returns the expiry time and true, or the zero time and false
// when the mock never expires.
func (m *Mock) ExpiresAt() (time.Time, bool) { return m.expiresAt, !m.expiresAt.IsZero() }

// TTLSeconds returns the declared time to live and true, or 0 and false when
// the mock has none.
func (m *Mock) TTLSeconds() (int64, bool) { return m.ttlSeconds, m.ttlSeconds > 0 }

// Namespace returns the mock's namespace.
func (m *Mock) Namespace() Namespace { return m.namespace }

// Method returns the mock's HTTP method.
func (m *Mock) Method() Method { return m.method }

// Path returns the mock's path template.
func (m *Mock) Path() PathTemplate { return m.path }

// Criteria returns the mock's match criteria.
func (m *Mock) Criteria() Criteria { return m.criteria }

// Response returns the mock's response specification.
func (m *Mock) Response() Response { return m.response }

// Delay returns the mock's delay specification.
func (m *Mock) Delay() Delay { return m.delay }

// Auth returns the mock's auth block and true, or false when the mock is
// unprotected (data-plane-auth FR-001).
func (m *Mock) Auth() (Auth, bool) { return m.auth, m.protected }

// Signature returns the mock's signature.
func (m *Mock) Signature() Signature { return m.signature }
