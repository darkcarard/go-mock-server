package mock

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// snapshotCases are mocks produced by every constructor and transition.
func snapshotCases(t *testing.T) map[string]*Mock {
	t.Helper()
	ttl := validDefinition()
	ttl.TTLSeconds = i64(3600)
	ttl.DelayMs = i64(250)

	ranged := validDefinition()
	ranged.MinDelayMs, ranged.MaxDelayMs = i64(10), i64(20)
	ns := "suite-a"
	ranged.Namespace = &ns
	ranged.Query = []Criterion{{Name: "page", Value: "2"}, {Name: "Sort", Value: "asc"}}

	text := Definition{
		Method:          "POST",
		Path:            "//files/{name}/",
		StatusCode:      201,
		ResponseHeaders: []Header{{Name: "Content-Type", Value: "text/plain"}, {Name: "Set-Cookie", Value: "a=1"}, {Name: "Set-Cookie", Value: "{{path.name}}"}},
		BodyKind:        BodyText,
		Body:            []byte("hello {{path.name}}"),
	}
	noBody := Definition{Method: "DELETE", Path: "/x", StatusCode: 204}

	created := mustNew(t, ttl, t0)
	replaced, err := created.Replace(ranged, at(11, 0, 0), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	deleted := created.WithLocked(true).MarkDeleted("bob", at(12, 0, 0), 24*time.Hour)
	return map[string]*Mock{
		"new with TTL and fixed delay": created,
		"replaced with range":          replaced,
		"locked":                       created.WithLocked(true),
		"deleted":                      deleted,
		"restored":                     deleted.Restored(),
		"text body":                    mustNew(t, text, t0),
		"no body":                      mustNew(t, noBody, t0),
	}
}

// covers: FR-001, AC-001, AC-004
func TestSnapshot_RoundTrip_EqualInEveryField(t *testing.T) {
	for name, m := range snapshotCases(t) {
		t.Run(name, func(t *testing.T) {
			got, err := FromSnapshot(m.Snapshot())
			if err != nil {
				t.Fatalf("FromSnapshot() error = %v", err)
			}
			// The struct holds every field, compiled templates included.
			if !reflect.DeepEqual(got, m) {
				t.Fatalf("FromSnapshot(m.Snapshot()) = %+v, want %+v", got, m)
			}
			if got.Signature() != m.Signature() {
				t.Fatalf("signature = %q, want %q", got.Signature(), m.Signature())
			}
		})
	}
}

// covers: AC-004
func TestSnapshot_TTL_ExpiryRecomputedFromUpdateTime(t *testing.T) {
	def := validDefinition()
	def.TTLSeconds = i64(3600)
	m := mustNew(t, def, at(10, 0, 0))

	got, err := FromSnapshot(m.Snapshot())
	if err != nil {
		t.Fatal(err)
	}

	exp, ok := got.ExpiresAt()
	if !ok || !exp.Equal(at(11, 0, 0)) {
		t.Fatalf("ExpiresAt = %v, %v; want 11:00:00", exp, ok)
	}
	if !got.IsActive(at(10, 30, 0)) {
		t.Fatal("the rebuilt mock is not active at 10:30:00")
	}
}

// covers: FR-001
func TestSnapshot_Deletion_KeptAsStored(t *testing.T) {
	m := mustNew(t, validDefinition(), t0).MarkDeleted("alice", at(10, 0, 0), 24*time.Hour)

	s := m.Snapshot()

	want := Deletion{At: at(10, 0, 0), By: "alice", PurgeAt: at(10, 0, 0).Add(24 * time.Hour)}
	if s.Deletion == nil || *s.Deletion != want {
		t.Fatalf("Snapshot().Deletion = %v, want %v", s.Deletion, want)
	}
	if m.WithLocked(false).Restored().Snapshot().Deletion != nil {
		t.Fatal("a restored mock's snapshot has a deletion")
	}
}

// covers: FR-001
func TestFromSnapshot_AboveEveryCurrentLimit_StillRebuilds(t *testing.T) {
	s := mustNew(t, validDefinition(), t0).Snapshot()
	// Every value exceeds testLimits: rebuilding never consults the
	// configured limits, so lowering them later does not prevent a stored
	// mock from loading.
	s.Definition.DelayMs = i64(testLimits.MaxDelayMs + 1)
	s.Definition.TTLSeconds = i64(testLimits.MaxTTLSeconds + 1)
	s.Definition.Body = []byte(`{"pad":"` + strings.Repeat("x", testLimits.MaxTemplateBytes) + `"}`)
	s.Definition.Headers = nil
	for i := range testLimits.MaxCriteria + 1 {
		s.Definition.Headers = append(s.Definition.Headers, Criterion{Name: fmt.Sprintf("x-c%02d", i), Value: "v"})
	}
	s.Definition.ResponseHeaders = nil
	for i := range testLimits.MaxResponseHeaders + 1 {
		s.Definition.ResponseHeaders = append(s.Definition.ResponseHeaders, Header{Name: fmt.Sprintf("X-H%02d", i), Value: "v"})
	}
	if _, err := New(testID, testOwner, s.Definition, t0, testLimits); err == nil {
		t.Fatal("the definition is within testLimits; the test would prove nothing")
	}

	got, err := FromSnapshot(s)

	if err != nil {
		t.Fatalf("FromSnapshot() error = %v, want a mock above every limit", err)
	}
	ttl, _ := got.TTLSeconds()
	if got.Delay().MinMs() != testLimits.MaxDelayMs+1 || ttl != testLimits.MaxTTLSeconds+1 ||
		len(got.Response().Body()) <= testLimits.MaxTemplateBytes ||
		got.Criteria().Len() != testLimits.MaxCriteria+1 || len(got.Response().Headers()) != testLimits.MaxResponseHeaders+1 {
		t.Fatal("the rebuilt mock lost part of its definition")
	}
}

// covers: FR-006
func TestFromSnapshot_TTLBeyondDuration_ValidationErrorOnTTL(t *testing.T) {
	s := mustNew(t, validDefinition(), t0).Snapshot()
	s.Definition.TTLSeconds = i64(maxTTLSeconds + 1)

	_, err := FromSnapshot(s)

	if got := errorFields(t, err); !slices.Contains(got, "ttl_seconds") {
		t.Fatalf("fields = %v, want ttl_seconds", got)
	}
}

// covers: FR-006
func TestFromSnapshot_InvalidDefinition_ValidationError(t *testing.T) {
	s := mustNew(t, validDefinition(), t0).Snapshot()
	s.Definition.Path = "no-leading-slash"
	s.Definition.Body = []byte("{not json")

	_, err := FromSnapshot(s)

	if got := errorFields(t, err); len(got) < 2 {
		t.Fatalf("fields = %v, want the path and body errors", got)
	}
}

// covers: FR-006
func TestFromSnapshot_InconsistentState_ErrInvalidSnapshot(t *testing.T) {
	base := func() Snapshot {
		return mustNew(t, validDefinition(), t0).MarkDeleted("bob", at(11, 0, 0), time.Hour).Snapshot()
	}
	tests := map[string]func(*Snapshot){
		"invalid id":             func(s *Snapshot) { s.ID = "not-a-uuid" },
		"empty owner":            func(s *Snapshot) { s.Owner = "" },
		"zero creation time":     func(s *Snapshot) { s.CreatedAt = time.Time{} },
		"zero update time":       func(s *Snapshot) { s.UpdatedAt = time.Time{} },
		"update before creation": func(s *Snapshot) { s.UpdatedAt = s.CreatedAt.Add(-time.Second) },
		"zero deletion time":     func(s *Snapshot) { s.Deletion.At = time.Time{} },
		"zero purge time":        func(s *Snapshot) { s.Deletion.PurgeAt = time.Time{} },
		"empty deleting identity": func(s *Snapshot) {
			s.Deletion.By = ""
		},
		"purge before deletion": func(s *Snapshot) { s.Deletion.PurgeAt = s.Deletion.At },
	}
	for name, corrupt := range tests {
		t.Run(name, func(t *testing.T) {
			s := base()
			corrupt(&s)

			_, err := FromSnapshot(s)

			if !errors.Is(err, ErrInvalidSnapshot) {
				t.Fatalf("FromSnapshot() error = %v, want ErrInvalidSnapshot", err)
			}
			var se *SnapshotError
			if !errors.As(err, &se) || se.ID != s.ID {
				t.Fatalf("error %v is not a *SnapshotError naming %q", err, s.ID)
			}
		})
	}
}

// covers: data-plane-auth/FR-001
func TestSnapshot_ProtectedMocks_RoundTrip(t *testing.T) {
	apiKey := validDefinition()
	apiKey.Auth = &AuthDefinition{Scheme: "api_key", Header: strPtr("X-API-Key"), Credentials: []string{"k1"}}
	for name, def := range map[string]Definition{
		"bearer with rejection": protectedDefinition(),
		"api_key":               apiKey,
	} {
		t.Run(name, func(t *testing.T) {
			m, err := New(testID, testOwner, def, t0, authLimits)
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			got, err := FromSnapshot(m.Snapshot())
			if err != nil {
				t.Fatalf("FromSnapshot() error = %v", err)
			}
			if !reflect.DeepEqual(got, m) {
				t.Fatalf("FromSnapshot(m.Snapshot()) = %+v, want %+v", got, m)
			}
		})
	}
}

// A mock stored with more credentials than a later, lower maximum still
// loads, because FromSnapshot validates against no maximums
// (unlimitedLimits); only an update applies the current limit.
func TestFromSnapshot_StoredCredentialsBeyondCurrentMaximum_StillLoad(t *testing.T) {
	def := validDefinition()
	def.Auth = &AuthDefinition{Scheme: "bearer", Credentials: []string{"a", "b", "c"}}
	lim := authLimits
	lim.MaxAuthCredentials = 3
	m, err := New(testID, testOwner, def, t0, lim)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if _, err := FromSnapshot(m.Snapshot()); err != nil {
		t.Fatalf("FromSnapshot() error = %v", err)
	}
	lim.MaxAuthCredentials = 2
	if _, err := m.Replace(def, at(11, 0, 0), lim); err == nil {
		t.Fatal("Replace() under a lower limit succeeded")
	}
}

// covers: AC-052
func TestFromSnapshot_DotSegmentStoredBeforeRule_RebuildsAndMatchesButUpdateRejected(t *testing.T) {
	s := mustNew(t, Definition{Method: "GET", Path: "/a/x/b", StatusCode: 200}, t0).Snapshot()
	s.Definition.Path = "/a/../b"

	got, err := FromSnapshot(s)

	if err != nil {
		t.Fatalf("FromSnapshot() error = %v, want the stored mock rebuilt", err)
	}
	if got.Path().String() != "/a/../b" {
		t.Fatalf("path = %q, want /a/../b", got.Path().String())
	}
	if _, ok := got.Path().Match([]string{"a", "..", "b"}); !ok {
		t.Fatal("the rebuilt mock no longer matches the request path /a/../b")
	}
	_, err = got.Replace(s.Definition, t0, testLimits)
	if fields := errorFields(t, err); !slices.Equal(fields, []string{"path"}) {
		t.Fatalf("Replace keeping the path: fields = %v, want [path]", fields)
	}
}
