package httpmock

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/index"
	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

const (
	benchNamespaces = 100
	benchPerNS      = 100 // 10,000 mocks in total
)

// discardWriter is a minimal http.ResponseWriter, so the benchmarks measure
// the handler rather than a recorder.
type discardWriter struct {
	header http.Header
	status int
}

func (w *discardWriter) Header() http.Header         { return w.header }
func (w *discardWriter) WriteHeader(code int)        { w.status = code }
func (w *discardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *discardWriter) WriteString(s string) (int, error) {
	return len(s), nil
}

// templatedBody is a JSON body of about 1 KiB with 5 placeholders.
var templatedBody = `{"id":"{{path.id}}","n":"{{path.id | int}}","a":"{{query.a}}","c":"{{query.c}}","b":"{{header.X-B}}","pad":"` +
	strings.Repeat("x", 900) + `"}`

// staticBody is a JSON body of about 1 KiB without placeholders.
var staticBody = `{"pad":"` + strings.Repeat("y", 1000) + `"}`

// benchHandler returns a handler over 10,000 mocks in 100 namespaces: in
// each, GET /api/v1/r<i>/{id} with body, plus a static GET /static.
func benchHandler(b *testing.B, body string) http.Handler {
	b.Helper()
	idx := index.New()
	id := 0
	newMock := func(ns, path, body string) *mock.Mock {
		id++
		m, err := mock.New(mock.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", id)), "bob", mock.Definition{
			Namespace: &ns, Method: "GET", Path: path, StatusCode: 200, BodyKind: mock.BodyJSON, Body: []byte(body),
		}, t0, testLimits)
		if err != nil {
			b.Fatal(err)
		}
		return m
	}
	for n := range benchNamespaces {
		ns := fmt.Sprintf("suite-%d", n)
		ms := make([]*mock.Mock, 0, benchPerNS)
		for i := range benchPerNS - 1 {
			ms = append(ms, newMock(ns, fmt.Sprintf("/api/v1/r%d/{id}", i), body))
		}
		ms = append(ms, newMock(ns, "/static", staticBody))
		idx.Apply(ms...)
	}
	eng := engine.NewService(idx, fixedClock{}, &fakeSleeper{}, firstRandom{}, engine.Config{MaxRenderedBytes: 1 << 20})
	return NewHandler(eng, Options{})
}

// serveBench serves the requests round-robin in parallel and checks each
// status.
func serveBench(b *testing.B, h http.Handler, reqs []*http.Request) {
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		w := &discardWriter{header: make(http.Header)}
		i := 0
		for pb.Next() {
			clear(w.header)
			w.status = 0
			h.ServeHTTP(w, reqs[i%len(reqs)])
			if w.status != http.StatusOK {
				b.Errorf("status %d", w.status)
				return
			}
			i++
		}
	})
}

// templatedRequests returns requests for templated mocks spread over the
// namespaces of benchHandler.
func templatedRequests() []*http.Request {
	reqs := make([]*http.Request, 64)
	for i := range reqs {
		r := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/r%d/%d?a=1&c=2", i%(benchPerNS-1), 1000+i), nil)
		r.Header.Set(HeaderNamespace, fmt.Sprintf("suite-%d", i%benchNamespaces))
		r.Header.Set("X-B", "bee")
		reqs[i] = r
	}
	return reqs
}

// BenchmarkHandler_Templated1KiB_10kMocks measures resolving and rendering a
// 1 KiB body with 5 placeholders among 10,000 mocks in 100 namespaces, one
// request at a time, so ns/op is the latency of one request.
//
// covers: NFR-001
func BenchmarkHandler_Templated1KiB_10kMocks(b *testing.B) {
	h := benchHandler(b, templatedBody)
	reqs := templatedRequests()
	w := &discardWriter{header: make(http.Header)}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		clear(w.header)
		w.status = 0
		h.ServeHTTP(w, reqs[i%len(reqs)])
		if w.status != http.StatusOK {
			b.Fatalf("status %d", w.status)
		}
		i++
	}
}

// BenchmarkHandler_Templated1KiB_10kMocks_Parallel is the workload of
// NFR-001 with parallel clients; its ns/op is throughput, not latency.
//
// covers: NFR-001
func BenchmarkHandler_Templated1KiB_10kMocks_Parallel(b *testing.B) {
	serveBench(b, benchHandler(b, templatedBody), templatedRequests())
}

// BenchmarkHandler_Static1KiB_Parallel measures a static 1 KiB body with
// parallel clients (run with -cpu or GOMAXPROCS to vary them).
//
// covers: NFR-003
func BenchmarkHandler_Static1KiB_Parallel(b *testing.B) {
	h := benchHandler(b, templatedBody)
	reqs := make([]*http.Request, benchNamespaces)
	for i := range reqs {
		r := httptest.NewRequest("GET", "/static", nil)
		r.Header.Set(HeaderNamespace, fmt.Sprintf("suite-%d", i))
		reqs[i] = r
	}
	serveBench(b, h, reqs)
}
