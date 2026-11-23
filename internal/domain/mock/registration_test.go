package mock

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

// idN returns a valid, distinct ID for each n.
func idN(t *testing.T, n byte) ID {
	t.Helper()
	id, err := NewID(bytes.NewReader(bytes.Repeat([]byte{n}, 16)))
	if err != nil {
		t.Fatalf("NewID() error = %v", err)
	}
	return id
}

type mockSpec struct {
	id      byte
	ns      string
	method  string
	path    string
	headers []Criterion
	query   []Criterion
	ttl     *int64
	created time.Time
}

func buildMock(t *testing.T, s mockSpec) *Mock {
	t.Helper()
	def := Definition{
		Method:     s.method,
		Path:       s.path,
		Headers:    s.headers,
		Query:      s.query,
		StatusCode: 200,
		TTLSeconds: s.ttl,
	}
	if def.Method == "" {
		def.Method = "GET"
	}
	if s.ns != "" {
		def.Namespace = strPtr(s.ns)
	}
	created := s.created
	if created.IsZero() {
		created = t0
	}
	m, err := New(idN(t, s.id), testOwner, def, created, testLimits)
	if err != nil {
		t.Fatalf("New(%+v) error = %v", s, err)
	}
	return m
}

func assertConflict(t *testing.T, err, kind error, id ID) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("CheckRegistration() error = %v, want %v", err, kind)
	}
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.ConflictingID != id {
		t.Fatalf("ConflictingID = %v, want %q", ce, id)
	}
}

var (
	xEnvProd    = []Criterion{{Name: "X-Env", Value: "prod"}}
	xEnvStaging = []Criterion{{Name: "X-Env", Value: "staging"}}
	page1       = []Criterion{{Name: "page", Value: "1"}}
)

// covers: AC-018
func TestCheckRegistration_SameShapeDifferentParamName_Duplicate(t *testing.T) {
	existing := buildMock(t, mockSpec{id: 1, path: "/users/{id}"})
	candidate := buildMock(t, mockSpec{id: 2, path: "/users/{user_id}"})

	assertConflict(t, CheckRegistration(candidate, []*Mock{existing}, t0), ErrMockAlreadyExists, existing.ID())
}

// covers: AC-019
func TestCheckRegistration_OtherNamespace_Accepted(t *testing.T) {
	existing := buildMock(t, mockSpec{id: 1, ns: "suite-a", path: "/users/{id}"})
	candidate := buildMock(t, mockSpec{id: 2, ns: "suite-b", path: "/users/{id}"})

	if err := CheckRegistration(candidate, []*Mock{existing}, t0); err != nil {
		t.Fatalf("CheckRegistration() error = %v, want nil", err)
	}
}

// covers: AC-021
func TestCheckRegistration_ExpiredDuplicate_Accepted(t *testing.T) {
	expired := buildMock(t, mockSpec{id: 1, path: "/users/{id}", ttl: i64(60)})
	candidate := buildMock(t, mockSpec{id: 2, path: "/users/{id}"})

	if err := CheckRegistration(candidate, []*Mock{expired}, t0.Add(60*time.Second)); err != nil {
		t.Fatalf("CheckRegistration() after expiry error = %v, want nil", err)
	}
	assertConflict(t, CheckRegistration(candidate, []*Mock{expired}, t0.Add(59*time.Second)), ErrMockAlreadyExists, expired.ID())
}

// covers: AC-027, AC-028, AC-029
func TestCheckRegistration_AmbiguityRule(t *testing.T) {
	existing := buildMock(t, mockSpec{id: 1, path: "/items", headers: xEnvProd})
	tests := []struct {
		name    string
		spec    mockSpec
		wantErr error
	}{
		{name: "AC-027 same header other value", spec: mockSpec{id: 2, path: "/items", headers: xEnvStaging}},
		{name: "AC-028 header vs query", spec: mockSpec{id: 2, path: "/items", query: page1}, wantErr: ErrMockAmbiguous},
		{name: "AC-029 more criteria", spec: mockSpec{id: 2, path: "/items", headers: xEnvProd, query: page1}},
		{name: "fewer criteria", spec: mockSpec{id: 2, path: "/items"}},
		{name: "other method", spec: mockSpec{id: 2, method: "POST", path: "/items", query: page1}},
		{name: "other shape", spec: mockSpec{id: 2, path: "/{collection}", query: page1}},
		{name: "other namespace", spec: mockSpec{id: 2, ns: "suite-a", path: "/items", query: page1}},
		{name: "disjoint header", spec: mockSpec{id: 2, path: "/items", headers: []Criterion{{Name: "X-Team", Value: "a"}}}, wantErr: ErrMockAmbiguous},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckRegistration(buildMock(t, tt.spec), []*Mock{existing}, t0)
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("CheckRegistration() error = %v, want nil", err)
				}
				return
			}
			assertConflict(t, err, tt.wantErr, existing.ID())
		})
	}
}

// covers: AC-047
func TestCheckRegistration_UpdateWithOwnDefinition_Accepted(t *testing.T) {
	def := Definition{Method: "GET", Path: "/items", Headers: xEnvProd, StatusCode: 200}
	a, err := New(idN(t, 1), testOwner, def, t0, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	updated, err := a.Replace(def, t0.Add(time.Minute), testLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}

	if err := CheckRegistration(updated, []*Mock{a}, t0.Add(time.Minute)); err != nil {
		t.Fatalf("CheckRegistration() error = %v, want nil", err)
	}
}

// covers: AC-048
func TestCheckRegistration_UpdateToOtherSignature_Duplicate(t *testing.T) {
	a := buildMock(t, mockSpec{id: 1, path: "/a"})
	b := buildMock(t, mockSpec{id: 2, path: "/b"})

	updated, err := a.Replace(Definition{Method: "GET", Path: "/b", StatusCode: 200}, t0.Add(time.Minute), testLimits)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	assertConflict(t, CheckRegistration(updated, []*Mock{a, b}, t0.Add(time.Minute)), ErrMockAlreadyExists, b.ID())
}

// covers: FR-006, FR-008
func TestCheckRegistration_DuplicateAndAmbiguous_DuplicateWinsRegardlessOfOrder(t *testing.T) {
	ambiguous := buildMock(t, mockSpec{id: 1, path: "/items", query: page1})
	duplicate := buildMock(t, mockSpec{id: 2, path: "/items", headers: xEnvProd})
	candidate := buildMock(t, mockSpec{id: 3, path: "/items", headers: xEnvProd})

	for _, existing := range [][]*Mock{{ambiguous, duplicate}, {duplicate, ambiguous}} {
		assertConflict(t, CheckRegistration(candidate, existing, t0), ErrMockAlreadyExists, duplicate.ID())
	}
}

// covers: FR-008
func TestCheckRegistration_SeveralConflicts_ReportsSmallestIDRegardlessOfOrder(t *testing.T) {
	a := buildMock(t, mockSpec{id: 0x20, path: "/items", query: page1})
	b := buildMock(t, mockSpec{id: 0x10, path: "/items", query: []Criterion{{Name: "size", Value: "10"}}})
	candidate := buildMock(t, mockSpec{id: 0x30, path: "/items", headers: xEnvProd})

	for _, existing := range [][]*Mock{{a, b}, {b, a}} {
		assertConflict(t, CheckRegistration(candidate, existing, t0), ErrMockAmbiguous, b.ID())
	}
}

// covers: FR-006
func TestCheckRegistration_NilEntries_Ignored(t *testing.T) {
	candidate := buildMock(t, mockSpec{id: 1, path: "/items"})
	if err := CheckRegistration(candidate, []*Mock{nil}, t0); err != nil {
		t.Fatalf("CheckRegistration() error = %v, want nil", err)
	}
	if err := CheckRegistration(nil, nil, t0); !errors.Is(err, ErrInvalidMock) {
		t.Fatalf("CheckRegistration(nil) error = %v, want ErrInvalidMock", err)
	}
}
