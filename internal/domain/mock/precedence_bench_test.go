package mock

import (
	"strconv"
	"testing"
)

// fiftyCandidates returns 50 active mocks that share method GET and the
// shape /tenants/{}/items: 49 with a distinct X-Env value and one without
// criteria, plus a request that matches two of them (the last X-Env mock and
// the fallback), so Select has to filter all 50 and compare.
func fiftyCandidates(tb testing.TB) ([]*Mock, Request) {
	tb.Helper()
	candidates := make([]*Mock, 0, 50)
	for i := range 49 {
		def := Definition{
			Method:     "GET",
			Path:       "/tenants/{tenant}/items",
			Headers:    []Criterion{{Name: "X-Env", Value: "env-" + strconv.Itoa(i)}},
			StatusCode: 200,
		}
		candidates = append(candidates, benchMock(tb, byte(i+1), def))
	}
	fallback := Definition{Method: "GET", Path: "/tenants/{tenant_id}/items", StatusCode: 200}
	candidates = append(candidates, benchMock(tb, 50, fallback))

	req := Request{
		Namespace: DefaultNamespace,
		Method:    MethodGet,
		Segments:  NormalizeRequestPath("/tenants/acme/items"),
		Attrs:     fakeRequest{headers: map[string][]string{"x-env": {"env-48"}}},
	}
	return candidates, req
}

func benchMock(tb testing.TB, n byte, def Definition) *Mock {
	tb.Helper()
	id := ID("00000000-0000-4000-8000-0000000000" + strconv.FormatInt(int64(n)+0x10, 16))
	m, err := New(id, testOwner, def, t0, testLimits)
	if err != nil {
		tb.Fatalf("New() error = %v", err)
	}
	return m
}

// BenchmarkSelect_50Candidates measures NFR-002: choosing the winner among
// 50 candidates that share a method and path shape must take p99 < 10 µs.
// Run it with
// `go test -run '^$' -bench BenchmarkSelect_50Candidates ./internal/domain/mock`.
//
// covers: NFR-002
func BenchmarkSelect_50Candidates(b *testing.B) {
	candidates, req := fiftyCandidates(b)
	want := candidates[48]

	b.ReportAllocs()
	for b.Loop() {
		if got, _, ok := Select(candidates, req, t0); !ok || got != want {
			b.Fatalf("Select() = %v, %v; want the env-48 mock", got, ok)
		}
	}
}

// covers: NFR-002
func TestFiftyCandidates_SelectsTheMostSpecificMatch(t *testing.T) {
	candidates, req := fiftyCandidates(t)
	if len(candidates) != 50 {
		t.Fatalf("len(candidates) = %d, want 50", len(candidates))
	}
	shape := candidates[0].Path().Shape()
	for _, m := range candidates {
		if m.Method() != MethodGet || m.Path().Shape() != shape {
			t.Fatalf("candidate %s does not share method and shape", describe(m))
		}
	}
	got, params, ok := Select(candidates, req, t0)
	if !ok || got != candidates[48] || params["tenant"] != "acme" {
		t.Fatalf("Select() = %s %v %v; want the env-48 mock with tenant=acme", describe(got), params, ok)
	}
}
