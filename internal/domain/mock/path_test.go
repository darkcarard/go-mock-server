package mock

import (
	"reflect"
	"strings"
	"testing"
)

func mustParsePath(t *testing.T, s string) PathTemplate {
	t.Helper()
	p, ferr := ParsePath(s)
	if ferr != nil {
		t.Fatalf("ParsePath(%q) error = %v", s, ferr)
	}
	return p
}

// covers: AC-009
func TestParsePath_ParameterizedPath_AcceptedWithOneParameter(t *testing.T) {
	p := mustParsePath(t, "/api/v1/user/{user_id}")

	if got := p.String(); got != "/api/v1/user/{user_id}" {
		t.Fatalf("String() = %q", got)
	}
	if got := p.ParamNames(); !reflect.DeepEqual(got, []string{"user_id"}) {
		t.Fatalf("ParamNames() = %v, want [user_id]", got)
	}
	want := []Segment{{Static: "api"}, {Static: "v1"}, {Static: "user"}, {Param: "user_id"}}
	if got := p.Segments(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Segments() = %v, want %v", got, want)
	}
}

// covers: AC-010
func TestParsePath_RepeatedAndTrailingSlashes_Normalized(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{in: "//api//users/", want: "/api/users"},
		{in: "/api/users", want: "/api/users"},
		{in: "/users/{id}/", want: "/users/{id}"},
		{in: "/", want: "/"},
		{in: "///", want: "/"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := mustParsePath(t, tt.in).String(); got != tt.want {
				t.Fatalf("ParsePath(%q).String() = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// covers: AC-011
func TestParsePath_DifferentCase_RemainsDifferent(t *testing.T) {
	upper := mustParsePath(t, "/Users")
	lower := mustParsePath(t, "/users")
	if upper.String() == lower.String() || upper.Shape() == lower.Shape() {
		t.Fatalf("/Users and /users normalized to the same path: %q, %q", upper, lower)
	}
}

// covers: AC-012
func TestParsePath_InvalidPaths_RejectedOnPathField(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{name: "empty", in: ""},
		{name: "no leading slash", in: "api/users"},
		{name: "query string", in: "/users?page=1"},
		{name: "fragment", in: "/users#top"},
		{name: "param with prefix", in: "/user-{id}"},
		{name: "param with suffix", in: "/{id}.json"},
		{name: "unclosed brace", in: "/users/{id"},
		{name: "stray closing brace", in: "/users/id}"},
		{name: "nested braces", in: "/users/{{id}}"},
		{name: "empty param name", in: "/users/{}"},
		{name: "param name starts with digit", in: "/users/{1id}"},
		{name: "param name with dash", in: "/users/{user-id}"},
		{name: "repeated param name", in: "/users/{id}/orders/{id}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, ferr := ParsePath(tt.in)
			if ferr == nil {
				t.Fatalf("ParsePath(%q) = %q, want error", tt.in, p)
			}
			if ferr.Field != "path" {
				t.Fatalf("ParsePath(%q) field = %q, want path", tt.in, ferr.Field)
			}
		})
	}
}

// covers: AC-009
func TestParsePath_ValidParamNames_Accepted(t *testing.T) {
	for _, in := range []string{"/{_}", "/{a1}", "/{userID}", "/{_user_id_2}"} {
		t.Run(in, func(t *testing.T) {
			mustParsePath(t, in)
		})
	}
}

// covers: FR-004
func TestPathTemplate_Shape_IgnoresParameterNames(t *testing.T) {
	a := mustParsePath(t, "/users/{id}/orders")
	b := mustParsePath(t, "/users/{user_id}/orders")
	c := mustParsePath(t, "/users/me/orders")

	if a.Shape() != "/users/{}/orders" || a.Shape() != b.Shape() {
		t.Fatalf("Shape() = %q and %q, want both /users/{}/orders", a.Shape(), b.Shape())
	}
	if a.Shape() == c.Shape() {
		t.Fatalf("a parameter and a static segment produced the same shape %q", a.Shape())
	}
	if got := mustParsePath(t, "/").Shape(); got != "/" {
		t.Fatalf("root Shape() = %q, want /", got)
	}
}

// covers: FR-004
func TestNormalizeRequestPath_Paths_MirrorMockNormalization(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{in: "/users/me", want: []string{"users", "me"}},
		{in: "//users//me/", want: []string{"users", "me"}},
		{in: "/users/", want: []string{"users"}},
		{in: "/", want: nil},
		{in: "", want: nil},
		{in: "/Users", want: []string{"Users"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := NormalizeRequestPath(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("NormalizeRequestPath(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

// covers: FR-007, AC-025
func TestPathTemplate_Match_Requests_CapturesParamsOrRejects(t *testing.T) {
	tests := []struct {
		name     string
		template string
		request  string
		ok       bool
		params   Params
	}{
		{name: "static", template: "/users/me", request: "/users/me", ok: true},
		{name: "static case sensitive", template: "/users/me", request: "/users/Me"},
		{name: "param captured", template: "/api/v1/user/{user_id}", request: "/api/v1/user/123", ok: true, params: Params{"user_id": "123"}},
		{name: "two params", template: "/users/{id}/orders/{order}", request: "/users/7/orders/9", ok: true, params: Params{"id": "7", "order": "9"}},
		{name: "trailing slash request", template: "/users", request: "/users/", ok: true},
		{name: "param needs a segment", template: "/users/{id}", request: "/users/"},
		{name: "too many segments", template: "/users/{id}", request: "/users/1/orders"},
		{name: "too few segments", template: "/users/{id}/orders", request: "/users/1"},
		{name: "root", template: "/", request: "/", ok: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, ok := mustParsePath(t, tt.template).Match(NormalizeRequestPath(tt.request))
			if ok != tt.ok {
				t.Fatalf("Match(%q) ok = %v, want %v", tt.request, ok, tt.ok)
			}
			if !reflect.DeepEqual(params, tt.params) {
				t.Fatalf("Match(%q) params = %v, want %v", tt.request, params, tt.params)
			}
		})
	}
}

// covers: AC-025
func TestPathTemplate_Match_EmptySegment_NeverMatchesParameter(t *testing.T) {
	if _, ok := mustParsePath(t, "/users/{id}").Match([]string{"users", ""}); ok {
		t.Fatalf("a parameter matched an empty segment")
	}
}

// covers: FR-004
func TestPathTemplate_Segments_ReturnsCopy(t *testing.T) {
	p := mustParsePath(t, "/users/{id}")
	p.Segments()[0].Static = "mutated"
	p.ParamNames()[0] = "mutated"
	if p.String() != "/users/{id}" || p.ParamNames()[0] != "id" || p.Segments()[0].Static != "users" {
		t.Fatalf("mutating returned slices changed the template: %q", p)
	}
}

// covers: AC-045
func TestParsePath_ReservedPrefix_RejectedOnPathField(t *testing.T) {
	for _, path := range []string{
		"/_mockserver",
		"/_mockserver/",
		"/_mockserver/healthz",
		"/_mockserver/x/{id}",
		"//_mockserver/",
		"//_mockserver//readyz",
	} {
		t.Run(path, func(t *testing.T) {
			_, ferr := ParsePath(path)
			if ferr == nil {
				t.Fatalf("ParsePath(%q) accepted a reserved path", path)
			}
			if ferr.Field != "path" || !strings.Contains(ferr.Reason, ReservedPrefix) {
				t.Fatalf("ParsePath(%q) error = %+v, want a path error naming %s", path, ferr, ReservedPrefix)
			}
		})
	}
}

// covers: AC-046
func TestParsePath_ReservedPrefix_LookalikesAccepted(t *testing.T) {
	for _, path := range []string{"/_mockserverx", "/api/_mockserver", "/_MockServer", "/{_mockserver}", "/x/_mockserver/healthz"} {
		t.Run(path, func(t *testing.T) {
			if _, ferr := ParsePath(path); ferr != nil {
				t.Fatalf("ParsePath(%q) error = %v, want accepted", path, ferr)
			}
		})
	}
}

// covers: FR-012
func TestIsReservedSegment_FirstSegment_MatchesOnlyExactName(t *testing.T) {
	tests := map[string]bool{"_mockserver": true, "_mockserverx": false, "_MockServer": false, "": false, "mockserver": false}
	for seg, want := range tests {
		if got := IsReservedSegment(seg); got != want {
			t.Errorf("IsReservedSegment(%q) = %v, want %v", seg, got, want)
		}
	}
}
