package mock

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	testID    ID = "0f8fad5b-d9cb-469f-a165-70867728950e"
	otherID   ID = "1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed"
	testOwner    = OwnerID("alice")
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func at(h, m, s int) time.Time { return time.Date(2026, 11, 23, h, m, s, 0, time.UTC) }

func validDefinition() Definition {
	return Definition{
		Method:          "GET",
		Path:            "/api/v1/user/{user_id}",
		Headers:         []Criterion{{Name: "X-Env", Value: "prod"}},
		StatusCode:      200,
		ResponseHeaders: []Header{{Name: "X-Trace", Value: "1"}},
		BodyKind:        BodyJSON,
		Body:            []byte(`{"user_id": "{{path.user_id | int}}"}`),
	}
}

func mustNew(t *testing.T, def Definition, now time.Time) *Mock {
	t.Helper()
	m, err := New(testID, testOwner, def, now, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return m
}

func errorFields(t *testing.T, err error) []string {
	t.Helper()
	if !errors.Is(err, ErrInvalidMock) {
		t.Fatalf("error = %v, want ErrInvalidMock", err)
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v is not a *ValidationError", err)
	}
	return fieldsOf(ve.Fields)
}

// covers: mock-domain/AC-001
func TestNew_ValidDefinition_SetsIdentityAndDefaults(t *testing.T) {
	m := mustNew(t, validDefinition(), t0)

	if m.ID() != testID || m.Owner() != "alice" || m.Locked() {
		t.Fatalf("ID, Owner, Locked = %q, %q, %v; want %q, alice, false", m.ID(), m.Owner(), m.Locked(), testID)
	}
	if !m.CreatedAt().Equal(t0) || !m.UpdatedAt().Equal(t0) {
		t.Fatalf("CreatedAt, UpdatedAt = %v, %v; want %v", m.CreatedAt(), m.UpdatedAt(), t0)
	}
	if m.Method() != MethodGet || m.Path().String() != "/api/v1/user/{user_id}" || m.Criteria().Len() != 1 {
		t.Fatalf("rules = %s %s (%d criteria)", m.Method(), m.Path(), m.Criteria().Len())
	}
	if m.Response().StatusCode() != 200 || m.Response().ContentType() != ContentTypeJSON {
		t.Fatalf("response = %d %q", m.Response().StatusCode(), m.Response().ContentType())
	}
	if m.Signature() == "" {
		t.Fatalf("Signature() is empty")
	}
}

// covers: mock-domain/AC-002
func TestNew_IdentityComesFromArguments_NotFromDefinition(t *testing.T) {
	// Definition has no ID or owner field, so a request cannot carry them
	// into the domain: the mock takes both from New's arguments.
	if _, ok := reflect.TypeOf(Definition{}).FieldByName("ID"); ok {
		t.Fatalf("Definition must not have an ID field")
	}
	for _, name := range []string{"Owner", "OwnerID"} {
		if _, ok := reflect.TypeOf(Definition{}).FieldByName(name); ok {
			t.Fatalf("Definition must not have a %s field", name)
		}
	}

	m, err := New(otherID, "bob", validDefinition(), t0, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if m.ID() != otherID || m.Owner() != "bob" {
		t.Fatalf("ID, Owner = %q, %q; want %q, bob", m.ID(), m.Owner(), otherID)
	}
}

// covers: mock-domain/FR-001
func TestNew_MissingIdentity_RejectedOnIDAndOwner(t *testing.T) {
	_, err := New("not-a-uuid", "", validDefinition(), t0, testLimits)
	if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"id", "owner_id"}) {
		t.Fatalf("error fields = %v, want [id owner_id]", got)
	}
}

// covers: mock-domain/AC-003, mock-domain/FR-014
func TestMock_Replace_KeepsIdentityAndReplacesDefinition(t *testing.T) {
	original := mustNew(t, validDefinition(), t0)
	locked := *original
	locked.locked = true

	def := validDefinition()
	def.Method = "POST"
	def.Path = "/orders"
	def.Body = []byte(`{"created": true}`) // the old body references {user_id}
	def.Headers = nil
	def.StatusCode = 201

	later := at(11, 0, 0)
	updated, err := locked.Replace(def, later, testLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	if updated.ID() != testID || updated.Owner() != testOwner || !updated.CreatedAt().Equal(t0) || !updated.Locked() {
		t.Fatalf("Replace() changed identity: %q %q %v locked=%v", updated.ID(), updated.Owner(), updated.CreatedAt(), updated.Locked())
	}
	if !updated.UpdatedAt().Equal(later) {
		t.Fatalf("UpdatedAt() = %v, want %v", updated.UpdatedAt(), later)
	}
	if updated.Method() != MethodPost || updated.Path().String() != "/orders" || updated.Criteria().Len() != 0 || updated.Response().StatusCode() != 201 {
		t.Fatalf("Replace() did not replace the definition: %s %s", updated.Method(), updated.Path())
	}
	if updated.Signature() == original.Signature() {
		t.Fatalf("Signature() was not recomputed")
	}
	if original.Method() != MethodGet || !original.UpdatedAt().Equal(t0) {
		t.Fatalf("Replace() mutated the receiver")
	}
}

// covers: mock-domain/FR-014
func TestMock_Replace_InvalidDefinition_ReturnsErrorAndKeepsOriginal(t *testing.T) {
	original := mustNew(t, validDefinition(), t0)
	def := validDefinition()
	def.StatusCode = 600

	updated, err := original.Replace(def, at(11, 0, 0), testLimits)
	if updated != nil {
		t.Fatalf("Replace() returned a mock on error")
	}
	if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"status_code"}) {
		t.Fatalf("error fields = %v", got)
	}
	if original.Response().StatusCode() != 200 {
		t.Fatalf("original mutated")
	}
}

// covers: mock-domain/AC-004
func TestNew_NoNamespace_BelongsToDefault(t *testing.T) {
	if got := mustNew(t, validDefinition(), t0).Namespace(); got != DefaultNamespace {
		t.Fatalf("Namespace() = %q, want default", got)
	}

	def := validDefinition()
	def.Namespace = strPtr("suite-42")
	if got := mustNew(t, def, t0).Namespace(); got != "suite-42" {
		t.Fatalf("Namespace() = %q, want suite-42", got)
	}
}

// covers: mock-domain/AC-039
func TestMock_IsActive_TTLBoundary(t *testing.T) {
	def := validDefinition()
	def.TTLSeconds = i64(60)
	m := mustNew(t, def, at(10, 0, 0))

	if !m.IsActive(at(10, 0, 59)) {
		t.Fatalf("IsActive(10:00:59) = false, want true")
	}
	if m.IsActive(at(10, 1, 0)) {
		t.Fatalf("IsActive(10:01:00) = true, want false")
	}
	if exp, ok := m.ExpiresAt(); !ok || !exp.Equal(at(10, 1, 0)) {
		t.Fatalf("ExpiresAt() = %v, %v; want 10:01:00, true", exp, ok)
	}
	if ttl, ok := m.TTLSeconds(); !ok || ttl != 60 {
		t.Fatalf("TTLSeconds() = %d, %v; want 60, true", ttl, ok)
	}
}

// covers: mock-domain/AC-040
func TestMock_IsActive_NoTTL_NeverExpires(t *testing.T) {
	m := mustNew(t, validDefinition(), t0)
	for _, now := range []time.Time{t0, t0.Add(24 * time.Hour), t0.AddDate(100, 0, 0)} {
		if !m.IsActive(now) {
			t.Fatalf("IsActive(%v) = false, want true", now)
		}
	}
	if _, ok := m.ExpiresAt(); ok {
		t.Fatalf("ExpiresAt() ok = true for a mock without TTL")
	}
	if _, ok := m.TTLSeconds(); ok {
		t.Fatalf("TTLSeconds() ok = true for a mock without TTL")
	}
}

// covers: mock-domain/AC-041
func TestMock_Replace_TTLResetOrRemoved(t *testing.T) {
	def := validDefinition()
	def.TTLSeconds = i64(60)
	m := mustNew(t, def, at(10, 0, 0))

	renewed, err := m.Replace(def, at(10, 0, 30), testLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	if exp, ok := renewed.ExpiresAt(); !ok || !exp.Equal(at(10, 1, 30)) {
		t.Fatalf("ExpiresAt() = %v, %v; want 10:01:30", exp, ok)
	}
	if !renewed.IsActive(at(10, 1, 29)) || renewed.IsActive(at(10, 1, 30)) {
		t.Fatalf("renewed mock expiry boundary is wrong")
	}

	def.TTLSeconds = nil
	permanent, err := m.Replace(def, at(10, 0, 30), testLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	if _, ok := permanent.ExpiresAt(); ok || !permanent.IsActive(at(23, 59, 59)) {
		t.Fatalf("mock updated without ttl_seconds still expires")
	}
}

// covers: mock-domain/AC-042
func TestNew_InvalidTTL_RejectedOnTTLSeconds(t *testing.T) {
	for _, ttl := range []int64{0, -1, testLimits.MaxTTLSeconds + 1} {
		def := validDefinition()
		def.TTLSeconds = i64(ttl)
		_, err := New(testID, testOwner, def, t0, testLimits)
		if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"ttl_seconds"}) {
			t.Fatalf("ttl_seconds=%d error fields = %v, want [ttl_seconds]", ttl, got)
		}
	}

	def := validDefinition()
	def.TTLSeconds = i64(testLimits.MaxTTLSeconds)
	mustNew(t, def, t0)
}

// covers: mock-domain/AC-046
func TestNew_InvalidNamespaceAndStatus_ReportsBoth(t *testing.T) {
	def := validDefinition()
	def.Namespace = strPtr("Suite_42")
	def.StatusCode = 600

	m, err := New(testID, testOwner, def, t0, testLimits)
	if m != nil {
		t.Fatalf("New() returned a mock on error")
	}
	if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"namespace", "status_code"}) {
		t.Fatalf("error fields = %v, want [namespace status_code]", got)
	}
}

// covers: mock-domain/FR-013
func TestNew_EveryFieldInvalid_ReportsAllInFixedOrder(t *testing.T) {
	def := Definition{
		Namespace:  strPtr(""),
		Method:     "FETCH",
		Path:       "users",
		Headers:    []Criterion{{Name: "", Value: "x"}},
		StatusCode: 199,
		BodyKind:   BodyJSON,
		Body:       []byte("{"),
		DelayMs:    i64(-1),
		TTLSeconds: i64(0),
	}
	_, err := New("", "", def, t0, testLimits)
	want := []string{"id", "owner_id", "namespace", "method", "path", "headers[]", "status_code", "body", "delay_ms", "ttl_seconds"}
	if got := errorFields(t, err); !reflect.DeepEqual(got, want) {
		t.Fatalf("error fields = %v\nwant %v", got, want)
	}
}

// covers: mock-domain/AC-049
func TestMock_Replace_WithoutDelay_ClearsDelay(t *testing.T) {
	def := validDefinition()
	def.DelayMs = i64(250)
	m := mustNew(t, def, t0)
	if m.Delay().Kind() != DelayFixed {
		t.Fatalf("Delay().Kind() = %v, want DelayFixed", m.Delay().Kind())
	}

	def.DelayMs = nil
	updated, err := m.Replace(def, at(11, 0, 0), testLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	if updated.Delay().Kind() != DelayNone {
		t.Fatalf("Delay().Kind() = %v after update without delay, want DelayNone", updated.Delay().Kind())
	}
}

// covers: mock-domain/FR-001
func TestNew_InputMutatedAfterCreation_MockUnchanged(t *testing.T) {
	def := validDefinition()
	ns := "suite-a"
	def.Namespace = &ns
	m := mustNew(t, def, t0)
	before := m.Signature()

	ns = "suite-b"
	def.Headers[0].Value = "mutated"
	def.ResponseHeaders[0].Value = "mutated"
	def.Body[0] = 'X'

	if m.Namespace() != "suite-a" || m.Signature() != before {
		t.Fatalf("mock rules changed after mutating the input")
	}
	if m.Criteria().Headers()[0].Value != "prod" || m.Response().Headers()[0].Value != "1" || m.Response().Body()[0] != '{' {
		t.Fatalf("mock response or criteria changed after mutating the input")
	}
}

// covers: admin-auth/AC-027, admin-auth/AC-031
func TestMock_WithLocked_LockAndUnlock_ChangeOnlyTheFlag(t *testing.T) {
	def := validDefinition()
	def.TTLSeconds = i64(60)
	original := mustNew(t, def, t0)

	locked := original.WithLocked(true)
	if !locked.Locked() {
		t.Fatal("WithLocked(true).Locked() = false")
	}
	if original.Locked() {
		t.Fatal("WithLocked modified its receiver")
	}

	unlocked := locked.WithLocked(false)
	if unlocked.Locked() {
		t.Fatal("WithLocked(false).Locked() = true")
	}

	for name, got := range map[string]*Mock{"locked": locked, "unlocked": unlocked} {
		t.Run(name, func(t *testing.T) {
			if got.ID() != original.ID() || got.Owner() != original.Owner() {
				t.Fatalf("identity changed")
			}
			if got.Signature() != original.Signature() || !reflect.DeepEqual(got.Response(), original.Response()) {
				t.Fatalf("definition changed")
			}
			if !got.CreatedAt().Equal(original.CreatedAt()) || !got.UpdatedAt().Equal(original.UpdatedAt()) {
				t.Fatalf("times changed: created %v updated %v", got.CreatedAt(), got.UpdatedAt())
			}
			gotExp, gotHas := got.ExpiresAt()
			wantExp, wantHas := original.ExpiresAt()
			if gotHas != wantHas || !gotExp.Equal(wantExp) {
				t.Fatalf("ExpiresAt() = %v, %v; want %v, %v", gotExp, gotHas, wantExp, wantHas)
			}
			gotTTL, _ := got.TTLSeconds()
			wantTTL, _ := original.TTLSeconds()
			if gotTTL != wantTTL {
				t.Fatalf("TTLSeconds() = %d, want %d", gotTTL, wantTTL)
			}
			if !reflect.DeepEqual(got.Delay(), original.Delay()) || !reflect.DeepEqual(got.Criteria(), original.Criteria()) {
				t.Fatalf("delay or criteria changed")
			}
			sameFlag := *got
			sameFlag.locked = original.locked
			if !reflect.DeepEqual(&sameFlag, original) {
				t.Fatalf("WithLocked changed a field other than locked")
			}
		})
	}
}

// covers: admin-auth/AC-030
func TestMock_WithLocked_SameState_ReturnsEqualMock(t *testing.T) {
	unlocked := mustNew(t, validDefinition(), t0)
	if again := unlocked.WithLocked(false); !reflect.DeepEqual(again, unlocked) {
		t.Fatal("unlocking an unlocked mock changed it")
	}

	locked := unlocked.WithLocked(true)
	again := locked.WithLocked(true)
	if !again.Locked() || !reflect.DeepEqual(again, locked) {
		t.Fatal("locking a locked mock changed it")
	}
}

// covers: admin-api/FR-010, admin-api/FR-019
func TestMock_IsActive_DeletedMock_IsNeverActive(t *testing.T) {
	m := mustNew(t, validDefinition(), t0)
	if !m.IsActive(t0) {
		t.Fatalf("IsActive() = false before deletion, want true")
	}

	deleted := m.MarkDeleted("bob", t0, 24*time.Hour)
	for _, now := range []time.Time{t0, t0.Add(time.Hour), t0.Add(48 * time.Hour)} {
		if deleted.IsActive(now) {
			t.Fatalf("IsActive(%v) = true for a deleted mock, want false", now)
		}
	}
	if !deleted.Restored().IsActive(t0.Add(time.Hour)) {
		t.Fatalf("IsActive() = false after Restored, want true")
	}
}

// covers: admin-api/FR-019
func TestCheckRegistration_DeletedMock_IsIgnoredAsDuplicateAndAmbiguity(t *testing.T) {
	existing := mustNew(t, validDefinition(), t0).MarkDeleted("bob", t0, 24*time.Hour)

	same, err := New(otherID, testOwner, validDefinition(), t0, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := CheckRegistration(same, []*Mock{existing}, t0.Add(time.Minute)); err != nil {
		t.Fatalf("CheckRegistration() against a deleted duplicate = %v, want nil", err)
	}

	ambiguousDef := validDefinition()
	ambiguousDef.Headers = nil
	ambiguousDef.Query = []Criterion{{Name: "page", Value: "1"}}
	ambiguous, err := New(otherID, testOwner, ambiguousDef, t0, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := CheckRegistration(ambiguous, []*Mock{existing.Restored()}, t0.Add(time.Minute)); !errors.Is(err, ErrMockAmbiguous) {
		t.Fatalf("precondition: CheckRegistration() against the active mock = %v, want ErrMockAmbiguous", err)
	}
	if err := CheckRegistration(ambiguous, []*Mock{existing}, t0.Add(time.Minute)); err != nil {
		t.Fatalf("CheckRegistration() against a deleted ambiguous mock = %v, want nil", err)
	}

	// Restoring the deleted mock is checked like a create: an active mock
	// with the same signature now conflicts with it.
	if err := CheckRegistration(existing.Restored(), []*Mock{same}, t0.Add(time.Minute)); !errors.Is(err, ErrMockAlreadyExists) {
		t.Fatalf("CheckRegistration(restored) = %v, want ErrMockAlreadyExists", err)
	}
}

// covers: AC-022
func TestNew_FaultyPlaceholdersAndStatus_ReportsAllTogether(t *testing.T) {
	def := validDefinition()
	def.StatusCode = 99
	def.Body = []byte(`{"a": "{{cookie.sid}}", "b": "{{path.user}}"}`)
	_, err := New(testID, testOwner, def, t0, testLimits)
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("error = %v, want *ValidationError", err)
	}
	var got []string
	for _, f := range verr.Fields {
		got = append(got, f.Field+": "+f.Reason)
	}
	want := []string{
		"status_code: must be between 200 and 599",
		`body: {{cookie.sid}}: unknown source "cookie"`,
		`body: {{path.user}}: unknown path parameter "user"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fields =\n%v\nwant\n%v", got, want)
	}
}

// An invalid path reports the path once, not every {{path.x}} again.
func TestNew_InvalidPath_SkipsPathParameterCheck(t *testing.T) {
	def := validDefinition()
	def.Path = "/users-{user_id}"
	_, err := New(testID, testOwner, def, t0, testLimits)
	if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"path"}) {
		t.Fatalf("fields = %v, want only path", got)
	}
}

// protectedDefinition is validDefinition with a bearer auth block and a
// custom rejection that uses a path parameter.
func protectedDefinition() Definition {
	def := validDefinition()
	def.Auth = &AuthDefinition{
		Scheme:      "bearer",
		Credentials: []string{"t1", "t2"},
		Unauthorized: &ResponseDefinition{
			StatusCode: 401,
			Headers:    []Header{{Name: "WWW-Authenticate", Value: `Bearer error="invalid_token"`}},
			BodyKind:   BodyJSON,
			Body:       []byte(`{"user":"{{path.user_id}}"}`),
		},
	}
	return def
}

// covers: data-plane-auth/FR-001
func TestNew_Auth_CarriedAndDroppedByReplace(t *testing.T) {
	def := protectedDefinition()
	m, err := New(testID, testOwner, def, t0, authLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	a, ok := m.Auth()
	if !ok || a.Scheme() != AuthBearer || !reflect.DeepEqual(a.Credentials(), []string{"t1", "t2"}) {
		t.Fatalf("Auth() = %+v, %v", a, ok)
	}
	def.Auth.Credentials[0] = "changed"
	if a, _ := m.Auth(); a.Credentials()[0] != "t1" {
		t.Fatalf("auth changed with its definition: %v", a.Credentials())
	}

	replaced, err := m.Replace(validDefinition(), at(11, 0, 0), authLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	if _, ok := replaced.Auth(); ok {
		t.Fatal("a replacement without auth is still protected")
	}
	if _, ok := mustNew(t, validDefinition(), t0).Auth(); ok {
		t.Fatal("a mock without auth is protected")
	}
}

// covers: data-plane-auth/AC-013
func TestNew_InvalidAuthAndStatus_ReportsBoth(t *testing.T) {
	def := validDefinition()
	def.StatusCode = 600
	def.Auth = &AuthDefinition{Scheme: "basic", Credentials: []string{"t"}}

	m, err := New(testID, testOwner, def, t0, authLimits)
	if m != nil {
		t.Fatal("New() returned a mock on error")
	}
	if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"status_code", "auth"}) {
		t.Fatalf("error fields = %v, want [status_code auth]", got)
	}
}

// The rejection's templates are checked against the mock path's
// parameters.
func TestNew_AuthRejectionUnknownPathParameter_RejectedOnAuth(t *testing.T) {
	def := protectedDefinition()
	def.Auth.Unauthorized.Body = []byte(`{"user":"{{path.user}}"}`)
	_, err := New(testID, testOwner, def, t0, authLimits)
	if got := errorFields(t, err); !reflect.DeepEqual(got, []string{"auth"}) {
		t.Fatalf("error fields = %v, want [auth]", got)
	}
}

// covers: AC-050, FR-013
func TestNew_DotSegmentInPath_RejectedOnPathWithOtherFailures(t *testing.T) {
	for _, path := range []string{"/a/../b", "/a/./b", "/..", "/files/../{name}"} {
		t.Run(path, func(t *testing.T) {
			def := Definition{Method: "GET", Path: path, StatusCode: 999}

			_, err := New(testID, testOwner, def, t0, testLimits)

			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("New(%s) error = %v, want a *ValidationError", path, err)
			}
			if got := fieldsOf(ve.Fields); !slices.Equal(got, []string{"path", "status_code"}) {
				t.Fatalf("fields = %v, want [path status_code]", got)
			}
			if !strings.Contains(ve.Fields[0].Reason, "'.' or '..'") {
				t.Fatalf("path reason = %q, want it to name '.' and '..' segments", ve.Fields[0].Reason)
			}
		})
	}
}

// covers: AC-050
func TestMock_Replace_DotSegmentInPath_RejectedOnPath(t *testing.T) {
	m := mustNew(t, Definition{Method: "GET", Path: "/a/b", StatusCode: 200}, t0)

	_, err := m.Replace(Definition{Method: "GET", Path: "/a/../b", StatusCode: 200}, t0, testLimits)

	if got := errorFields(t, err); !slices.Equal(got, []string{"path"}) {
		t.Fatalf("fields = %v, want [path]", got)
	}
}

// covers: AC-051
func TestNew_DotsInsideSegment_Accepted(t *testing.T) {
	for _, path := range []string{"/a/.../b", "/a/..b/c", "/.well-known/openid"} {
		t.Run(path, func(t *testing.T) {
			m := mustNew(t, Definition{Method: "GET", Path: path, StatusCode: 200}, t0)

			if got := m.Path().String(); got != path {
				t.Fatalf("path = %q, want %q", got, path)
			}
		})
	}
}

// covers: FR-004
func TestNew_UnparsablePathWithDots_OnlyParseFailureReported(t *testing.T) {
	_, err := New(testID, testOwner, Definition{Method: "GET", Path: "a/../b", StatusCode: 200}, t0, testLimits)

	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "path" ||
		strings.Contains(ve.Fields[0].Reason, "'.' or '..'") {
		t.Fatalf("error = %v, want only the must-start-with-'/' path failure", err)
	}
}
