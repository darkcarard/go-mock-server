package memory_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/clock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

const preloaded = 10_000

var (
	owner  = auth.Identity{ID: "bob", Role: auth.RoleEditor}
	limits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32}
)

func definition(i int) mock.Definition {
	ns := fmt.Sprintf("ns-%d", i%20)
	return mock.Definition{
		Namespace:  &ns,
		Method:     "GET",
		Path:       fmt.Sprintf("/items/%d/{id}", i),
		Headers:    []mock.Criterion{{Name: "X-Env", Value: "prod"}},
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"id":"{{path.id}}","ok":true}`),
	}
}

// preload returns a service over a real memory repository and the system
// clock, with n active mocks created through the service.
func preload(tb testing.TB, n int) *admin.Service {
	tb.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		tb.Fatal(err)
	}
	svc := admin.NewService(memory.New(), nil, clock.System{}, rand.Reader, admin.Config{
		Limits:    limits,
		Retention: 24 * time.Hour,
		CursorKey: key,
	})
	for i := range n {
		if _, err := svc.CreateMock(context.Background(), owner, definition(i)); err != nil {
			tb.Fatalf("preloading mock %d: %v", i, err)
		}
	}
	return svc
}

// p99 reports the 99th percentile of the samples in milliseconds.
func p99(samples []time.Duration) float64 {
	slices.Sort(samples)
	idx := (len(samples)*99+99)/100 - 1
	return float64(samples[idx]) / float64(time.Millisecond)
}

// covers: NFR-001, NFR-002
func TestServiceWithMemoryRepository_10kMocks_PagesThroughEveryMockOnce(t *testing.T) {
	svc := preload(t, preloaded)
	limit := "500"
	req := admin.ListRequest{Limit: &limit}
	seen := make(map[mock.ID]bool, preloaded)
	pages := 0
	for {
		page, err := svc.ListMocks(context.Background(), owner, req)
		if err != nil {
			t.Fatalf("ListMocks() page %d: %v", pages+1, err)
		}
		pages++
		for _, m := range page.Mocks {
			if seen[m.ID()] {
				t.Fatalf("mock %s listed twice", m.ID())
			}
			seen[m.ID()] = true
		}
		if page.NextCursor == "" {
			break
		}
		req.Cursor = &page.NextCursor
	}
	if len(seen) != preloaded || pages != preloaded/500 {
		t.Fatalf("listed %d mocks in %d pages, want %d in %d", len(seen), pages, preloaded, preloaded/500)
	}
}

// BenchmarkCreateMock_10kMocks measures NFR-001: creating a mock with 10,000
// active mocks registered takes p99 < 5 ms on the CI reference machine.
func BenchmarkCreateMock_10kMocks(b *testing.B) {
	svc := preload(b, preloaded)
	var samples []time.Duration
	i := preloaded
	for b.Loop() {
		start := time.Now()
		if _, err := svc.CreateMock(context.Background(), owner, definition(i)); err != nil {
			b.Fatal(err)
		}
		samples = append(samples, time.Since(start))
		i++
	}
	b.ReportMetric(p99(samples), "p99-ms")
}

// BenchmarkListMocks_Page500_10kMocks measures NFR-002: listing one page of
// 500 mocks with 10,000 active mocks registered takes p99 < 20 ms on the CI
// reference machine.
func BenchmarkListMocks_Page500_10kMocks(b *testing.B) {
	svc := preload(b, preloaded)
	limit := "500"
	req := admin.ListRequest{Limit: &limit}
	var samples []time.Duration
	for b.Loop() {
		start := time.Now()
		page, err := svc.ListMocks(context.Background(), owner, req)
		if err != nil || len(page.Mocks) != 500 {
			b.Fatalf("ListMocks() = %d mocks, error %v", len(page.Mocks), err)
		}
		samples = append(samples, time.Since(start))
	}
	b.ReportMetric(p99(samples), "p99-ms")
}
