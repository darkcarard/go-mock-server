package embedded

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

var (
	t0 = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	testLimits = mock.Limits{
		MaxDelayMs:         30000,
		MaxTTLSeconds:      86400,
		MaxTemplateBytes:   65536,
		MaxCriteria:        16,
		MaxResponseHeaders: 32,
	}
)

func i64(v int64) *int64    { return &v }
func strp(s string) *string { return &s }

// newMock builds a mock with ID number n, owned by bob, created at at.
func newMock(t testing.TB, n int, def mock.Definition, at time.Time) *mock.Mock {
	t.Helper()
	var b [16]byte
	b[15] = byte(n)
	b[14] = byte(n >> 8)
	b[13] = byte(n >> 16)
	id, err := mock.NewID(bytes.NewReader(b[:]))
	if err != nil {
		t.Fatal(err)
	}
	m, err := mock.New(id, "bob", def, at, testLimits)
	if err != nil {
		t.Fatalf("mock.New() error = %v", err)
	}
	return m
}

// jsonDef is a JSON mock for GET path in namespace ns.
func jsonDef(ns, path string) mock.Definition {
	return mock.Definition{
		Namespace:  strp(ns),
		Method:     "GET",
		Path:       path,
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"ok":true}`),
	}
}

// recordCases are mocks in every state a record must hold.
func recordCases(t *testing.T) map[string]*mock.Mock {
	t.Helper()
	full := jsonDef("suite-a", "/users/{id}")
	full.Headers = []mock.Criterion{{Name: "X-Env", Value: "qa"}}
	full.Query = []mock.Criterion{{Name: "page", Value: "2"}}
	full.ResponseHeaders = []mock.Header{{Name: "Set-Cookie", Value: "a=1"}, {Name: "Set-Cookie", Value: "b=2"}}
	full.MinDelayMs, full.MaxDelayMs = i64(10), i64(20)
	full.Body = []byte(`{"id":"{{path.id}}"}`)

	ttl := jsonDef("default", "/ttl")
	ttl.TTLSeconds = i64(3600)
	ttl.DelayMs = i64(250)

	text := mock.Definition{
		Method:          "POST",
		Path:            "/files/{name}",
		StatusCode:      201,
		ResponseHeaders: []mock.Header{{Name: "Content-Type", Value: "text/plain; charset=utf-8"}},
		BodyKind:        mock.BodyText,
		Body:            []byte("héllo \x00\xff {{path.name}}"),
	}

	created := newMock(t, 1, full, t0)
	updated, err := created.Replace(jsonDef("suite-a", "/users/{id}"), t0.Add(time.Hour), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*mock.Mock{
		"every optional member":  created,
		"replaced":               updated,
		"locked":                 newMock(t, 2, jsonDef("default", "/locked"), t0).WithLocked(true),
		"deleted by alice":       newMock(t, 3, jsonDef("default", "/del"), t0).MarkDeleted("alice", t0, 24*time.Hour),
		"ttl and fixed delay":    newMock(t, 4, ttl, t0),
		"binary text body":       newMock(t, 5, text, t0),
		"no body":                newMock(t, 6, mock.Definition{Method: "DELETE", Path: "/x", StatusCode: 204}, t0),
		"non-UTC creation times": newMock(t, 7, jsonDef("default", "/zone"), t0.In(time.FixedZone("UTC+5", 5*3600))),
	}
}

// roundTrip encodes m's snapshot, decodes it and rebuilds the mock.
func roundTrip(t *testing.T, m *mock.Mock) *mock.Mock {
	t.Helper()
	data, err := encodeRecord(m.Snapshot())
	if err != nil {
		t.Fatalf("encodeRecord() error = %v", err)
	}
	s, err := decodeRecord(data)
	if err != nil {
		t.Fatalf("decodeRecord(%s) error = %v", data, err)
	}
	got, err := mock.FromSnapshot(s)
	if err != nil {
		t.Fatalf("FromSnapshot() error = %v", err)
	}
	return got
}

// covers: FR-001, AC-001
func TestRecord_RoundTrip_SameMockInEveryState(t *testing.T) {
	for name, m := range recordCases(t) {
		t.Run(name, func(t *testing.T) {
			got := roundTrip(t, m)

			// Times come back in UTC; compare everything else exactly.
			want, err := mock.FromSnapshot(utcSnapshot(m.Snapshot()))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip = %+v, want %+v", got, want)
			}
			if !got.CreatedAt().Equal(m.CreatedAt()) || got.Signature() != m.Signature() {
				t.Fatal("the round trip changed the creation time or the signature")
			}
			if !bytes.Equal(got.Response().Body(), m.Response().Body()) {
				t.Fatalf("body = %q, want %q", got.Response().Body(), m.Response().Body())
			}
		})
	}
}

// utcSnapshot returns s with every time in UTC.
func utcSnapshot(s mock.Snapshot) mock.Snapshot {
	s.CreatedAt, s.UpdatedAt = s.CreatedAt.UTC(), s.UpdatedAt.UTC()
	if s.Deletion != nil {
		d := *s.Deletion
		d.At, d.PurgeAt = d.At.UTC(), d.PurgeAt.UTC()
		s.Deletion = &d
	}
	return s
}

// covers: FR-001, AC-002
func TestRecord_Deletion_KeptAsStoredNotRecomputed(t *testing.T) {
	m := newMock(t, 1, jsonDef("default", "/x"), t0).MarkDeleted("alice", t0, 24*time.Hour)

	got := roundTrip(t, m)

	d, ok := got.Deletion()
	want := mock.Deletion{At: t0, By: "alice", PurgeAt: t0.Add(24 * time.Hour)}
	if !ok || d != want {
		t.Fatalf("Deletion() = %+v, %v; want %+v", d, ok, want)
	}
	if !got.IsRestorable(t0.Add(2 * time.Hour)) {
		t.Fatal("the deleted mock is not restorable two hours later")
	}
}

// covers: FR-001, AC-004
func TestRecord_TTL_ExpiryUnchanged(t *testing.T) {
	def := jsonDef("default", "/x")
	def.TTLSeconds = i64(3600)
	m := newMock(t, 1, def, t0)

	got := roundTrip(t, m)

	exp, ok := got.ExpiresAt()
	if !ok || !exp.Equal(t0.Add(time.Hour)) {
		t.Fatalf("ExpiresAt() = %v, %v; want 11:00:00Z", exp, ok)
	}
	if !got.IsActive(t0.Add(30 * time.Minute)) {
		t.Fatal("the mock is not active at 10:30:00Z")
	}
}

// covers: FR-001
func TestRecord_Encode_DocumentedMembersInUTC(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	m := newMock(t, 1, jsonDef("default", "/x"), t0.In(zone)).MarkDeleted("alice", t0.In(zone), time.Hour)

	data, err := encodeRecord(m.Snapshot())
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"id", "owner", "locked", "created_at", "updated_at", "definition", "deletion"} {
		if _, ok := got[k]; !ok {
			t.Errorf("record lacks %q: %s", k, data)
		}
	}
	if got["created_at"] != "2026-11-25T10:00:00Z" {
		t.Errorf("created_at = %v, want 2026-11-25T10:00:00Z", got["created_at"])
	}
	def := got["definition"].(map[string]any)
	if def["body_kind"] != "json" || def["ttl_seconds"] != nil {
		t.Errorf("definition = %v, want body_kind json and a null ttl_seconds", def)
	}
}

// covers: FR-006
func TestRecord_Decode_InvalidRecordsFail(t *testing.T) {
	data, err := encodeRecord(newMock(t, 1, jsonDef("default", "/x"), t0).MarkDeleted("alice", t0, time.Hour).Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	valid := string(data)
	if _, err := decodeRecord(data); err != nil {
		t.Fatalf("the valid record does not decode: %v", err)
	}
	// edit returns valid with the first occurrence of old replaced by new.
	edit := func(old, new string) string {
		if !strings.Contains(valid, old) {
			t.Fatalf("%q not in %s", old, valid)
		}
		return strings.Replace(valid, old, new, 1)
	}
	tests := map[string]struct {
		data    string
		missing bool
	}{
		"not JSON":               {data: "{not json"},
		"unknown member":         {data: edit(`"locked":`, `"extra":1,"locked":`)},
		"unknown nested member":  {data: edit(`"method":`, `"extra":1,"method":`)},
		"duplicate member":       {data: edit(`"locked":`, `"owner":"eve","locked":`)},
		"invalid time":           {data: edit(`"created_at":"2026-11-25T10:00:00Z"`, `"created_at":"yesterday"`)},
		"wrong type":             {data: edit(`"locked":false`, `"locked":"no"`)},
		"unknown body kind":      {data: edit(`"body_kind":"json"`, `"body_kind":"yaml"`)},
		"missing id":             {data: regexp.MustCompile(`"id":"[^"]*",`).ReplaceAllString(valid, ""), missing: true},
		"missing locked":         {data: strings.Replace(valid, `"locked":false,`, ``, 1), missing: true},
		"missing updated_at":     {data: edit(`"updated_at":"2026-11-25T10:00:00Z",`, ``), missing: true},
		"missing definition":     {data: `{"id":"a","owner":"bob","locked":false,"created_at":"2026-11-25T10:00:00Z","updated_at":"2026-11-25T10:00:00Z"}`, missing: true},
		"missing status code":    {data: edit(`"status_code":200,`, ``), missing: true},
		"missing deletion by":    {data: edit(`"by":"alice",`, ``), missing: true},
		"null required member":   {data: edit(`"owner":"bob"`, `"owner":null`), missing: true},
		"missing namespace":      {data: edit(`"namespace":"default",`, ``), missing: true},
		"missing purge time":     {data: edit(`,"purge_at":"2026-11-25T11:00:00Z"`, ``), missing: true},
		"missing deletion time":  {data: edit(`"at":"2026-11-25T10:00:00Z",`, ``), missing: true},
		"missing body kind":      {data: edit(`"body_kind":"json",`, ``), missing: true},
		"missing method or path": {data: edit(`"method":"GET",`, ``), missing: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := decodeRecord([]byte(tc.data))

			if err == nil {
				t.Fatalf("decodeRecord(%s) succeeded, want an error", tc.data)
			}
			if tc.missing && !errors.Is(err, errMissing) {
				t.Fatalf("error = %v, want a missing member", err)
			}
		})
	}
}
