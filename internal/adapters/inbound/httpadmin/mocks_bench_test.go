package httpadmin

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const benchClients = 50

// getBenchFixture returns the full Admin handler with one mock and a request
// factory for getting it as bob.
func getBenchFixture(tb testing.TB) (http.Handler, func() *http.Request) {
	tb.Helper()
	a := newAPIWithLogger(tb, slog.New(slog.DiscardHandler)) // no growing log buffer
	id := str(tb, a.create(tb, bobKey, minimalMock("/bench/{id}"))["id"])
	path := pathMocks + "/" + id
	return a.handler, func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+bobKey)
		return req
	}
}

// covers: NFR-003
func TestGetHandlerBenchFixture_ServesTheMock(t *testing.T) {
	h, newReq := getBenchFixture(t)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, newReq())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
}

// BenchmarkGetHandler_Parallel50 measures NFR-003: single-mock gets through
// the full handler chain (security headers, access log, authentication,
// routing, service, memory repository, encoding) from 50 concurrent clients
// sustain at least 5,000 requests per second on the CI reference machine.
func BenchmarkGetHandler_Parallel50(b *testing.B) {
	h, newReq := getBenchFixture(b)
	var (
		next   atomic.Int64
		failed atomic.Int64
		wg     sync.WaitGroup
	)
	b.ResetTimer()
	start := time.Now()
	for range benchClients {
		wg.Go(func() {
			for next.Add(1) <= int64(b.N) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, newReq())
				if rec.Code != http.StatusOK {
					failed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)
	b.StopTimer()
	if n := failed.Load(); n > 0 {
		b.Fatalf("%d of %d gets failed", n, b.N)
	}
	b.ReportMetric(float64(b.N)/elapsed.Seconds(), "req/s")
}
