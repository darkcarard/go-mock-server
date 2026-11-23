package mock

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

func get(path string, attrs RequestAttributes) Request {
	return Request{Namespace: DefaultNamespace, Method: MethodGet, Segments: NormalizeRequestPath(path), Attrs: attrs}
}

func withHeader(name, value string) fakeRequest {
	return fakeRequest{headers: map[string][]string{name: {value}}}
}

func assertWinner(t *testing.T, candidates []*Mock, req Request, now time.Time, want *Mock) Params {
	t.Helper()
	got, params, ok := Select(candidates, req, now)
	if !ok || got != want {
		t.Fatalf("Select() = %v (ok=%v), want %s", describe(got), ok, describe(want))
	}
	return params
}

func describe(m *Mock) string {
	if m == nil {
		return "<nil>"
	}
	return string(m.Method()) + " " + m.Path().String()
}

// covers: AC-022
func TestSelect_StaticBeatsParameter(t *testing.T) {
	me := buildMock(t, mockSpec{id: 1, path: "/users/me"})
	byID := buildMock(t, mockSpec{id: 2, path: "/users/{id}"})

	assertWinner(t, []*Mock{byID, me}, get("/users/me", nil), t0, me)
	params := assertWinner(t, []*Mock{byID, me}, get("/users/42", nil), t0, byID)
	if !reflect.DeepEqual(params, Params{"id": "42"}) {
		t.Fatalf("params = %v, want id=42", params)
	}
}

// covers: AC-023
func TestSelect_FirstDifferingSegmentDecides(t *testing.T) {
	orders := buildMock(t, mockSpec{id: 1, path: "/users/{id}/orders"})
	section := buildMock(t, mockSpec{id: 2, path: "/users/me/{section}"})

	params := assertWinner(t, []*Mock{orders, section}, get("/users/me/orders", nil), t0, section)
	if !reflect.DeepEqual(params, Params{"section": "orders"}) {
		t.Fatalf("params = %v, want section=orders", params)
	}
}

// covers: AC-024
func TestSelect_MoreCriteriaWins(t *testing.T) {
	plain := buildMock(t, mockSpec{id: 1, path: "/items"})
	prod := buildMock(t, mockSpec{id: 2, path: "/items", headers: xEnvProd})

	assertWinner(t, []*Mock{plain, prod}, get("/items", withHeader("x-env", "prod")), t0, prod)
	assertWinner(t, []*Mock{plain, prod}, get("/items", nil), t0, plain)
	assertWinner(t, []*Mock{plain, prod}, get("/items", withHeader("x-env", "staging")), t0, plain)
}

// covers: AC-025
func TestSelect_ParameterNeverMatchesEmptySegment(t *testing.T) {
	byID := buildMock(t, mockSpec{id: 1, path: "/users/{id}"})
	if got, _, ok := Select([]*Mock{byID}, get("/users/", nil), t0); ok {
		t.Fatalf("Select(GET /users/) = %s, want no match", describe(got))
	}
	if got, _, ok := Select([]*Mock{byID}, Request{Namespace: DefaultNamespace, Method: MethodGet, Segments: []string{"users", ""}}, t0); ok {
		t.Fatalf("Select(raw empty segment) = %s, want no match", describe(got))
	}
}

// covers: AC-026
func TestSelect_NoMatchingMock_ReturnsNoMatch(t *testing.T) {
	items := buildMock(t, mockSpec{id: 1, path: "/items", headers: xEnvProd})
	suite := buildMock(t, mockSpec{id: 2, ns: "suite-a", path: "/orders"})
	post := buildMock(t, mockSpec{id: 3, method: "POST", path: "/orders"})

	tests := []struct {
		name       string
		candidates []*Mock
		req        Request
	}{
		{name: "no candidates", req: get("/items", nil)},
		{name: "nil candidate", candidates: []*Mock{nil}, req: get("/items", nil)},
		{name: "unknown path", candidates: []*Mock{items}, req: get("/unknown", withHeader("x-env", "prod"))},
		{name: "criteria not satisfied", candidates: []*Mock{items}, req: get("/items", nil)},
		{name: "other namespace", candidates: []*Mock{suite}, req: get("/orders", nil)},
		{name: "other method", candidates: []*Mock{post}, req: get("/orders", nil)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, params, ok := Select(tt.candidates, tt.req, t0)
			if ok || got != nil || params != nil {
				t.Fatalf("Select() = %s, %v, %v; want no match", describe(got), params, ok)
			}
		})
	}
}

// covers: AC-043
func TestSelect_ExpiredMock_DoesNotTakePart(t *testing.T) {
	expiring := buildMock(t, mockSpec{id: 1, path: "/items", headers: xEnvProd, ttl: i64(60)})
	fallback := buildMock(t, mockSpec{id: 2, path: "/items"})
	req := get("/items", withHeader("x-env", "prod"))

	assertWinner(t, []*Mock{expiring, fallback}, req, t0.Add(59*time.Second), expiring)
	assertWinner(t, []*Mock{expiring, fallback}, req, t0.Add(60*time.Second), fallback)
	if got, _, ok := Select([]*Mock{expiring}, req, t0.Add(60*time.Second)); ok {
		t.Fatalf("Select() = %s, want no match after expiry", describe(got))
	}
}

// covers: NFR-003
func TestSelect_ShuffledCandidates_AlwaysSameWinner(t *testing.T) {
	later := t0.Add(time.Minute)
	tests := []struct {
		name       string
		candidates []*Mock
		req        Request
		wantIndex  int
	}{
		{
			name: "precedence rules",
			candidates: []*Mock{
				buildMock(t, mockSpec{id: 1, path: "/users/{id}/orders"}),
				buildMock(t, mockSpec{id: 2, path: "/users/me/{section}"}),
				buildMock(t, mockSpec{id: 3, path: "/users/me/{section}", headers: xEnvProd}),
				buildMock(t, mockSpec{id: 4, path: "/{a}/{b}/{c}", headers: xEnvProd, query: page1}),
				buildMock(t, mockSpec{id: 5, path: "/users/me/orders", headers: xEnvStaging}),
			},
			req:       get("/users/me/orders", fakeRequest{headers: map[string][]string{"x-env": {"prod"}}, query: map[string][]string{"page": {"1"}}}),
			wantIndex: 2,
		},
		{
			name: "tie broken by creation time",
			candidates: []*Mock{
				buildMock(t, mockSpec{id: 1, path: "/items", query: page1, created: later}),
				buildMock(t, mockSpec{id: 2, path: "/items", headers: xEnvProd, created: t0}),
				buildMock(t, mockSpec{id: 3, path: "/items", headers: []Criterion{{Name: "X-Team", Value: "a"}}, created: later}),
			},
			req:       get("/items", fakeRequest{headers: map[string][]string{"x-env": {"prod"}, "x-team": {"a"}}, query: map[string][]string{"page": {"1"}}}),
			wantIndex: 1,
		},
		{
			name: "tie broken by ID",
			candidates: []*Mock{
				buildMock(t, mockSpec{id: 9, path: "/items", query: page1}),
				buildMock(t, mockSpec{id: 7, path: "/items", headers: xEnvProd}),
				buildMock(t, mockSpec{id: 8, path: "/items", headers: []Criterion{{Name: "X-Team", Value: "a"}}}),
			},
			req:       get("/items", fakeRequest{headers: map[string][]string{"x-env": {"prod"}, "x-team": {"a"}}, query: map[string][]string{"page": {"1"}}}),
			wantIndex: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := tt.candidates[tt.wantIndex]
			rng := rand.New(rand.NewPCG(42, 7))
			shuffled := append([]*Mock(nil), tt.candidates...)
			for run := range 10000 {
				rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
				got, _, ok := Select(shuffled, tt.req, t0.Add(2*time.Minute))
				if !ok || got != want {
					t.Fatalf("run %d: Select() = %s (ID %v), want %s (ID %s)", run, describe(got), idOf(got), describe(want), want.ID())
				}
			}
		})
	}
}

func idOf(m *Mock) ID {
	if m == nil {
		return ""
	}
	return m.ID()
}

// covers: FR-007
func TestSelect_PathMatchesAgreesWithMatch(t *testing.T) {
	templates := []string{"/", "/users", "/users/{id}", "/users/me/{section}", "/{a}/{b}"}
	requests := [][]string{nil, {"users"}, {"users", "1"}, {"users", ""}, {"users", "me", "x"}, {"a", "b"}, {"users", "me"}}
	for _, tpl := range templates {
		p := mustParsePath(t, tpl)
		for _, segs := range requests {
			_, want := p.Match(segs)
			if got := pathMatches(p, segs); got != want {
				t.Fatalf("pathMatches(%s, %q) = %v, Match = %v", tpl, segs, got, want)
			}
		}
	}
}
