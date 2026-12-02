package httpmock

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// covers: FR-004
func TestRequestRoute_UnprefixedPaths_NormalizedAndDecodedPerSegment(t *testing.T) {
	tests := map[string][]string{
		"/":                nil,
		"//users/42/":      {"users", "42"},
		"/files/a%2Fb":     {"files", "a/b"},
		"/files/a/b":       {"files", "a", "b"},
		"/caf%C3%A9":       {"café"},
		"/search?q=x":      {"search"},
		"/a%20b/c+d":       {"a b", "c+d"},
		"/%5Fmockserver/x": {"_mockserver", "x"},
		"/Users":           {"Users"},
		"/a/%2F%2F/b":      {"a", "//", "b"},
	}
	for target, want := range tests {
		t.Run(target, func(t *testing.T) {
			route := routeRequest(httptest.NewRequest(http.MethodGet, target, nil))
			if route.prefixed || !slices.Equal(route.segments, want) {
				t.Fatalf("routeRequest(%s) = prefixed %v, segments %q; want unprefixed, %q", target, route.prefixed, route.segments, want)
			}
		})
	}
}

// covers: FR-008, FR-015
func TestRequestRoute_UnprefixedDisplayPath_NormalizedStillEscapedWithoutQuery(t *testing.T) {
	tests := map[string]string{
		"/":               "/",
		"//users/42/":     "/users/42",
		"/files/a%2Fb":    "/files/a%2Fb",
		"/caf%C3%A9?q=x":  "/caf%C3%A9",
		"/a%20b/c+d":      "/a%20b/c+d",
		"/a/%2F%2F/b?x=1": "/a/%2F%2F/b",
	}
	for target, want := range tests {
		t.Run(target, func(t *testing.T) {
			got := routeRequest(httptest.NewRequest(http.MethodGet, target, nil)).display
			if got != want {
				t.Fatalf("display path of %s = %q, want %q", target, got, want)
			}
		})
	}
}

// covers: FR-016, AC-059, AC-063
func TestRequestRoute_NamespacePrefix_SplitsNameAndRest(t *testing.T) {
	tests := []struct {
		target   string
		prefixed bool
		name     string
		segments []string
		display  string
	}{
		{"/_mockserver/ns/suite-a/items", true, "suite-a", []string{"items"}, "/items"},
		{"/_mockserver/ns/suite-a/users/42?q=x", true, "suite-a", []string{"users", "42"}, "/users/42"},
		{"/_mockserver/ns/suite-a", true, "suite-a", nil, "/"},
		{"/_mockserver/ns/suite-a/", true, "suite-a", nil, "/"},
		{"//_mockserver//ns/suite-a//items/", true, "suite-a", []string{"items"}, "/items"},
		{"/_mockserver/ns", true, "", nil, "/"},
		{"/_mockserver/ns/", true, "", nil, "/"},
		{"/%5Fmockserver/n%73/suite-a/items", true, "suite-a", []string{"items"}, "/items"},
		{"/_mockserver/ns/Suite_42/items", true, "Suite_42", []string{"items"}, "/items"},
		{"/_mockserver/ns/suite-a/files/a%2Fb", true, "suite-a", []string{"files", "a/b"}, "/files/a%2Fb"},
		{"/_mockserver/ns/suite-a/_mockserver/healthz", true, "suite-a", []string{"_mockserver", "healthz"}, "/_mockserver/healthz"},
		{"/_mockserver/ns/a/_mockserver/ns/b/x", true, "a", []string{"_mockserver", "ns", "b", "x"}, "/_mockserver/ns/b/x"},
		{"/_mockserver/healthz", false, "", []string{"_mockserver", "healthz"}, "/_mockserver/healthz"},
		{"/_mockserver", false, "", []string{"_mockserver"}, "/_mockserver"},
		{"/_mockserver/nsx/suite-a", false, "", []string{"_mockserver", "nsx", "suite-a"}, "/_mockserver/nsx/suite-a"},
		{"/api/_mockserver/ns/suite-a", false, "", []string{"api", "_mockserver", "ns", "suite-a"}, "/api/_mockserver/ns/suite-a"},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			got := routeRequest(httptest.NewRequest(http.MethodGet, tt.target, nil))

			if got.prefixed != tt.prefixed || got.prefixName != tt.name {
				t.Fatalf("prefixed, name = %v, %q; want %v, %q", got.prefixed, got.prefixName, tt.prefixed, tt.name)
			}
			if len(got.segments) != len(tt.segments) || !slices.Equal(got.segments, tt.segments) {
				t.Fatalf("segments = %q, want %q", got.segments, tt.segments)
			}
			if got.display != tt.display {
				t.Fatalf("display = %q, want %q", got.display, tt.display)
			}
		})
	}
}

// covers: FR-003
func TestRequestNamespace_Header_DefaultFirstOrError(t *testing.T) {
	tests := []struct {
		name    string
		values  []string
		want    mock.Namespace
		invalid bool
	}{
		{"absent", nil, mock.DefaultNamespace, false},
		{"valid", []string{"suite-a"}, "suite-a", false},
		{"repeated takes first", []string{"suite-a", "suite-b"}, "suite-a", false},
		{"first invalid", []string{"Suite_42", "suite-b"}, "", true},
		{"empty", []string{""}, "", true},
		{"trailing space", []string{"suite-a "}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			for _, v := range tt.values {
				r.Header.Add(HeaderNamespace, v)
			}

			got, present, ferr := requestNamespace(r)

			if present != (len(tt.values) > 0) {
				t.Fatalf("present = %v with %d header values", present, len(tt.values))
			}
			if tt.invalid {
				if ferr == nil || ferr.Field != "namespace" {
					t.Fatalf("requestNamespace = %q, %v; want a namespace field error", got, ferr)
				}
				return
			}
			if ferr != nil || got != tt.want {
				t.Fatalf("requestNamespace = %q, %v; want %q", got, ferr, tt.want)
			}
		})
	}
}

// covers: FR-006
func TestRequestAttrs_Headers_FirstValueVerbatimCaseInsensitiveName(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Add("x-tag", "a")
	r.Header.Add("X-Tag", "b")
	r.Header.Set("X-Env", "prod ")
	a := newRequestAttrs(r)

	if v, ok := a.FirstHeader("x-tag"); !ok || v != "a" {
		t.Errorf("FirstHeader(x-tag) = %q, %v; want a", v, ok)
	}
	if v, ok := a.FirstHeader("x-env"); !ok || v != "prod " {
		t.Errorf("FirstHeader(x-env) = %q, %v; want the value with its trailing space", v, ok)
	}
	if _, ok := a.FirstHeader("x-missing"); ok {
		t.Error("FirstHeader found a missing header")
	}
}

// covers: FR-006
func TestRequestAttrs_Query_FirstValueDecodedCaseSensitive(t *testing.T) {
	a := newRequestAttrs(httptest.NewRequest(http.MethodGet, "/?tag=a&tag=b&name=a+b&sp=a%20b&Page=1&empty=&tr=x%20", nil))

	tests := []struct {
		name  string
		want  string
		found bool
	}{
		{"tag", "a", true},
		{"name", "a b", true},
		{"sp", "a b", true},
		{"Page", "1", true},
		{"page", "", false},
		{"empty", "", true},
		{"tr", "x ", true},
		{"missing", "", false},
	}
	for _, tt := range tests {
		if v, ok := a.FirstQuery(tt.name); ok != tt.found || v != tt.want {
			t.Errorf("FirstQuery(%s) = %q, %v; want %q, %v", tt.name, v, ok, tt.want, tt.found)
		}
	}
}

// covers: FR-006
func TestRequestAttrs_Query_ParsedOnceAndOnlyWhenUsed(t *testing.T) {
	a := newRequestAttrs(httptest.NewRequest(http.MethodGet, "/?q=1", nil))
	if a.parsed {
		t.Fatal("the query was parsed before any lookup")
	}
	a.FirstQuery("q")
	parsed := a.query
	a.rawQuery = "q=2" // a second parse would see this
	if v, _ := a.FirstQuery("q"); v != "1" || !a.parsed || len(parsed) == 0 {
		t.Fatalf("FirstQuery re-parsed the query: got %q", v)
	}
}

// covers: FR-006
func TestRequestAttrs_MalformedPair_SkippedOthersKept(t *testing.T) {
	a := newRequestAttrs(httptest.NewRequest(http.MethodGet, "/?a=1&b=%zz&c=3", nil))

	if v, ok := a.FirstQuery("a"); !ok || v != "1" {
		t.Errorf("FirstQuery(a) = %q, %v; want 1", v, ok)
	}
	if v, ok := a.FirstQuery("c"); !ok || v != "3" {
		t.Errorf("FirstQuery(c) = %q, %v; want 3", v, ok)
	}
	if _, ok := a.FirstQuery("b"); ok {
		t.Error("the malformed pair was kept")
	}
}

// FirstHeader canonicalizes the lower-cased name before the lookup. A name
// with a byte outside the HTTP token set has no canonical form, so
// textproto.CanonicalMIMEHeaderKey returns it unchanged and only a key
// stored exactly in lower case is found. net/http rejects such names in
// requests with 400 before any handler runs, so this cannot happen in
// production; the test documents the behavior (mock-engine technical spec,
// Risks).
//
// covers: FR-006
func TestRequestAttrs_NonCanonicalHeaderName_FoundOnlyInLowerCase(t *testing.T) {
	h := http.Header{}
	h["x env"] = []string{"lower"}
	h["X Other"] = []string{"mixed"}
	a := &requestAttrs{header: h}

	if v, ok := a.FirstHeader("x env"); !ok || v != "lower" {
		t.Errorf("FirstHeader(x env) = %q, %v; want the lower-case key's value", v, ok)
	}
	if _, ok := a.FirstHeader("x other"); ok {
		t.Error("FirstHeader matched a non-canonical key stored in mixed case")
	}
}
