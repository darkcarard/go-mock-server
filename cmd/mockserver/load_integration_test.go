//go:build integration

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/clock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/index"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/config"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// The load tests run the real stack in process (repository, index, Admin
// use cases, engine with the real sleeper, Data Plane handler), wired as
// run wires it, and log their distributions. They assert the latency
// thresholds of the NFRs only on the CI reference machine
// (MOCKSERVER_CI_REFERENCE=1) and without the race detector, which slows
// everything down; the correctness checks always apply.

// reference reports whether the latency thresholds are asserted.
func reference(t *testing.T) bool {
	t.Helper()
	if os.Getenv("MOCKSERVER_CI_REFERENCE") != "1" {
		t.Log("MOCKSERVER_CI_REFERENCE is not 1: thresholds logged, not asserted")
		return false
	}
	if raceEnabled() {
		t.Log("built with -race: thresholds logged, not asserted")
		return false
	}
	return true
}

// raceEnabled reports whether the test binary was built with -race.
func raceEnabled() bool {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range bi.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}

var loadEditor = auth.Identity{ID: "bob", Role: auth.RoleEditor}

// stack is the in-process server: the Admin use cases and the Data Plane
// handler over the same repository and index.
type stack struct {
	admin *admin.Service
	data  http.Handler
}

func newStack(t testing.TB) stack {
	t.Helper()
	cfg, err := config.LoadServer(envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	cursorKey := make([]byte, 32)
	if _, err := rand.Read(cursorKey); err != nil {
		t.Fatal(err)
	}
	repo, idx := memory.New(), index.New()
	svc := admin.NewService(repo, idx, clock.System{}, rand.Reader, admin.Config{
		Limits: cfg.Limits, Retention: cfg.Retention, CursorKey: cursorKey,
	})
	eng := engine.NewService(idx, clock.System{}, clock.Sleeper{}, clock.Random{}, engine.Config{MaxRenderedBytes: cfg.MaxRenderedBytes})
	return stack{admin: svc, data: httpmock.NewHandler(eng, httpmock.Options{NoMatchStatus: cfg.NoMatchStatus})}
}

// create registers a GET mock and returns its ID.
func (s stack) create(t testing.TB, ns, path, body string, delayMs int64) mock.ID {
	t.Helper()
	d := mock.Definition{Namespace: &ns, Method: "GET", Path: path, StatusCode: 200, BodyKind: mock.BodyJSON, Body: []byte(body)}
	if delayMs > 0 {
		d.DelayMs = &delayMs
	}
	m, err := s.admin.CreateMock(context.Background(), loadEditor, d)
	if err != nil {
		t.Fatalf("creating %s %s: %v", ns, path, err)
	}
	return m.ID()
}

// distribution logs the percentiles of ds, sorted in place, and returns its
// p99.
func distribution(t *testing.T, name string, ds []time.Duration) time.Duration {
	t.Helper()
	if len(ds) == 0 {
		t.Fatalf("%s: no samples", name)
	}
	slices.Sort(ds)
	pct := func(q float64) time.Duration {
		return ds[max(0, int(math.Ceil(q*float64(len(ds))))-1)]
	}
	t.Logf("%s: n=%d min=%v p50=%v p90=%v p99=%v max=%v", name, len(ds), ds[0], pct(0.50), pct(0.90), pct(0.99), ds[len(ds)-1])
	return pct(0.99)
}

// discard is a minimal http.ResponseWriter, so timings measure the handler
// rather than a recorder.
type discard struct {
	header http.Header
	status int
}

func (w *discard) Header() http.Header               { return w.header }
func (w *discard) WriteHeader(code int)              { w.status = code }
func (w *discard) Write(b []byte) (int, error)       { return len(b), nil }
func (w *discard) WriteString(s string) (int, error) { return len(s), nil }

// loadBody is a JSON body of about 1 KiB with 5 placeholders (NFR-001).
var loadBody = `{"id":"{{path.id}}","n":"{{path.id | int}}","a":"{{query.a}}","c":"{{query.c}}","b":"{{header.X-B}}","pad":"` +
	strings.Repeat("x", 900) + `"}`

// covers: NFR-002
func TestLoad_ResolutionLatencyUnderAdminWrites_P99Below1ms(t *testing.T) {
	const (
		namespaces = 100
		perNS      = 100 // 10,000 mocks
		duration   = 2 * time.Second
		writeEvery = 10 * time.Millisecond // 100 writes per second
	)
	s := newStack(t)
	for n := range namespaces {
		for i := range perNS {
			s.create(t, fmt.Sprintf("suite-%d", n), fmt.Sprintf("/api/v1/r%d/{id}", i), loadBody, 0)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()

	// One write per tick, alternating a create in a namespace the readers
	// use and the delete of that mock, so every write rebuilds a trie being
	// read.
	var writes atomic.Int64
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		tick := time.NewTicker(writeEvery)
		defer tick.Stop()
		var created mock.ID
		for k := 0; ; k++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if created == "" {
				// Not s.create: t.Fatalf must not be called from this
				// goroutine.
				ns := fmt.Sprintf("suite-%d", k%namespaces)
				m, err := s.admin.CreateMock(context.Background(), loadEditor, mock.Definition{
					Namespace: &ns, Method: "GET", Path: fmt.Sprintf("/written/%d", k), StatusCode: 200, BodyKind: mock.BodyJSON, Body: []byte(`{}`),
				})
				if err != nil {
					t.Errorf("creating /written/%d: %v", k, err)
					return
				}
				created = m.ID()
			} else {
				if err := s.admin.DeleteMock(context.Background(), loadEditor, string(created)); err != nil {
					t.Errorf("deleting %s: %v", created, err)
					return
				}
				created = ""
			}
			writes.Add(1)
		}
	}()

	readers := 4
	samples := make([][]time.Duration, readers)
	var wg sync.WaitGroup
	for r := range readers {
		wg.Go(func() {
			w := &discard{header: make(http.Header)}
			for i := 0; ctx.Err() == nil; i++ {
				req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/r%d/%d?a=1&c=2", i%perNS, 1000+i), nil)
				req.Header.Set(httpmock.HeaderNamespace, fmt.Sprintf("suite-%d", (i+r)%namespaces))
				req.Header.Set("X-B", "bee")
				clear(w.header)
				w.status = 0
				start := time.Now()
				s.data.ServeHTTP(w, req)
				samples[r] = append(samples[r], time.Since(start))
				if w.status != http.StatusOK {
					t.Errorf("status %d", w.status)
					return
				}
			}
		})
	}
	wg.Wait()
	<-writerDone

	t.Logf("admin writes during the run: %d (%.0f/s)", writes.Load(), float64(writes.Load())/duration.Seconds())
	p99 := distribution(t, "resolution latency", slices.Concat(samples...))
	if reference(t) && p99 >= time.Millisecond {
		t.Fatalf("p99 resolution latency %v under Admin writes, want < 1ms (NFR-002)", p99)
	}
}

// timed wraps a handler and records, for each request, how long the
// handler took from receiving it to returning, also when it aborts.
type timed struct {
	next     http.Handler
	mu       sync.Mutex
	took     []time.Duration
	entered  atomic.Int64
	released atomic.Int64
	lastDone atomic.Int64 // UnixNano of the latest return
	// allIn is closed when entered reaches target.
	target int64
	allIn  chan struct{}
}

func newTimed(next http.Handler, target int) *timed {
	return &timed{next: next, target: int64(target), allIn: make(chan struct{})}
}

func (h *timed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if h.entered.Add(1) == h.target {
		close(h.allIn)
	}
	defer func() { // runs even when the handler aborts the response
		end := time.Now()
		h.mu.Lock()
		h.took = append(h.took, end.Sub(start))
		h.mu.Unlock()
		for {
			last := h.lastDone.Load()
			if end.UnixNano() <= last || h.lastDone.CompareAndSwap(last, end.UnixNano()) {
				break
			}
		}
		h.released.Add(1)
	}()
	h.next.ServeHTTP(w, r)
}

func (h *timed) durations() []time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.took)
}

// covers: NFR-004
func TestLoad_ConcurrentDelayedRequests_NotEarlyP99Within550ms(t *testing.T) {
	const (
		clients = 1000
		delay   = 500 * time.Millisecond
	)
	s := newStack(t)
	s.create(t, "default", "/delayed", `{"ok":true}`, delay.Milliseconds())
	h := newTimed(s.data, clients)
	srv := httptest.NewServer(h)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	conns := make([]net.Conn, clients)
	for i := range conns {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatalf("dial %d: %v", i, err)
		}
		defer c.Close()
		conns[i] = c
	}

	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Go(func() {
			if _, err := io.WriteString(c, "GET /delayed HTTP/1.1\r\nHost: load\r\n\r\n"); err != nil {
				t.Errorf("write: %v", err)
				return
			}
			_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil {
				t.Errorf("read: %v", err)
				return
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || string(body) != `{"ok":true}` {
				t.Errorf("response %d %s", resp.StatusCode, body)
			}
		})
	}
	wg.Wait()

	took := h.durations()
	if len(took) != clients {
		t.Fatalf("%d requests served, want %d", len(took), clients)
	}
	p99 := distribution(t, "delayed response time", took)
	if took[0] < delay { // sorted by distribution
		t.Fatalf("a response was sent after %v, before its %v delay (NFR-004)", took[0], delay)
	}
	if reference(t) && p99 > delay+50*time.Millisecond {
		t.Fatalf("p99 %v, want no later than %v (NFR-004)", p99, delay+50*time.Millisecond)
	}
}

// covers: NFR-005
func TestLoad_DisconnectedDelayedRequests_AllReleasedWithin1s(t *testing.T) {
	clients := 10000
	if raceEnabled() {
		// The race detector allows 8,128 live goroutines, and each waiting
		// request holds two on the server.
		clients = 2000
		t.Logf("built with -race: %d clients instead of 10,000", clients)
	}
	s := newStack(t)
	s.create(t, "default", "/held", `{}`, 30000)
	h := newTimed(s.data, clients)
	srv := httptest.NewServer(h)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	conns := make([]net.Conn, 0, clients)
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()
	for i := range clients {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatalf("dial %d: %v", i, err)
		}
		conns = append(conns, c)
		if _, err := io.WriteString(c, "GET /held HTTP/1.1\r\nHost: load\r\n\r\n"); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	select {
	case <-h.allIn:
	case <-time.After(60 * time.Second):
		t.Fatalf("only %d of %d requests reached the handler", h.entered.Load(), clients)
	}

	for _, c := range conns {
		c.Close()
	}
	closed := time.Now()

	// Every request must be released well before its 30-second delay ends.
	deadline := time.Now().Add(10 * time.Second)
	for h.released.Load() < int64(clients) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond) // polling a counter: no event to wait on
	}
	if n := h.released.Load(); n < int64(clients) {
		t.Fatalf("%d of %d waiting requests released 10s after their clients disconnected (NFR-005)", n, clients)
	}
	last := time.Unix(0, h.lastDone.Load()).Sub(closed)
	t.Logf("all %d requests released %v after the last disconnect", clients, last)
	if reference(t) && last > time.Second {
		t.Fatalf("requests released %v after the disconnects, want within 1s (NFR-005)", last)
	}
}
