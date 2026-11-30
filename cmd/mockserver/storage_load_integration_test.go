//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/clock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/index"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/embedded"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/config"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// The storage load tests follow the load tests of mock-engine: they log
// their distributions and assert the NFR thresholds only on the CI
// reference machine without the race detector (reference). The data
// directories are t.TempDir(), so the fsync cost is that of the machine's
// temporary file system.

// settableClock is a ports.Clock the test moves forward.
type settableClock struct{ now atomic.Pointer[time.Time] }

func newSettableClock(t time.Time) *settableClock {
	c := &settableClock{}
	c.Set(t)
	return c
}

func (c *settableClock) Now() time.Time  { return *c.now.Load() }
func (c *settableClock) Set(t time.Time) { c.now.Store(&t) }

// buildMocks returns n GET mocks owned by bob, created at now. path(i)
// names the i-th mock's path and ns(i) its namespace; ttl, when positive,
// is their TTL in seconds.
func buildMocks(t testing.TB, n int, ns, path func(int) string, body string, ttl int64, now time.Time) []*mock.Mock {
	t.Helper()
	cfg, err := config.LoadServer(envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	ms := make([]*mock.Mock, n)
	for i := range n {
		id, err := mock.NewID(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		namespace := ns(i)
		d := mock.Definition{Namespace: &namespace, Method: "GET", Path: path(i), StatusCode: 200, BodyKind: mock.BodyJSON, Body: []byte(body)}
		if ttl > 0 {
			d.TTLSeconds = &ttl
		}
		if ms[i], err = mock.New(id, "bob", d, now, cfg.Limits); err != nil {
			t.Fatal(err)
		}
	}
	return ms
}

// seedDir stores ms in a new store in dir, in batches of 1,000.
func seedDir(t testing.TB, dir string, ms []*mock.Mock) {
	t.Helper()
	store, err := embedded.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	for start := 0; start < len(ms); start += 1000 {
		if err := store.Save(context.Background(), ms[start:min(start+1000, len(ms))]...); err != nil {
			t.Fatal(err)
		}
	}
}

// dirSize returns the total size of the files under dir.
func dirSize(t *testing.T, dir string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			total += info.Size()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return total
}

func nsOf(n int) func(int) string { return func(i int) string { return fmt.Sprintf("suite-%d", i%n) } }

// covers: NFR-001, NFR-002
func TestStorageLoad_TenThousandStored_ReadyWithin2sAndCreateP99Below20ms(t *testing.T) {
	const stored = 10_000
	dir := t.TempDir()
	seedDir(t, dir, buildMocks(t, stored, nsOf(100), func(i int) string { return fmt.Sprintf("/api/v1/r%d/{id}", i/100) },
		loadBody, 0, time.Now().UTC()))

	// NFR-002: from process start to the first readyz 200.
	begin := time.Now()
	p := start(t, onDir(dir))
	data := client{t, "http://" + p.await(t, p.stderr.dataAddr)}
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for {
		if status, _, _ := data.get("/_mockserver/readyz"); status == http.StatusOK {
			break
		}
		if time.Since(begin) > waitLimit {
			t.Fatalf("readyz never answered 200; stderr %s", p.stderr)
		}
		<-poll.C
	}
	ready := time.Since(begin)
	t.Logf("readyz 200 after %v with %d stored mocks", ready, stored)
	if rec := p.logRecord(t, storageLoadedMsg); rec["mocks"] != float64(stored) {
		t.Fatalf("storage loaded = %v, want %d mocks", rec, stored)
	}

	// NFR-001: creates through the Admin API, one at a time.
	admin := client{t, "http://" + p.listening(t)}
	const creates = 500
	ds := make([]time.Duration, 0, creates)
	for i := range creates {
		body := mockDef("writes", fmt.Sprintf("/w%d", i), "")
		begin := time.Now()
		status, _, raw := admin.call(bobIntKey, http.MethodPost, "/admin/v1/mocks", body)
		ds = append(ds, time.Since(begin))
		if status != http.StatusCreated {
			t.Fatalf("create %d = %d %s", i, status, raw)
		}
	}
	p99 := distribution(t, "create latency", ds)
	p.stop(t)

	if reference(t) {
		if ready >= 2*time.Second {
			t.Errorf("readyz 200 after %v with %d stored mocks, want < 2s (NFR-002)", ready, stored)
		}
		if p99 >= 20*time.Millisecond {
			t.Errorf("p99 create latency %v with %d stored mocks, want < 20ms (NFR-001)", p99, stored)
		}
	}
}

// covers: NFR-003
func TestStorageLoad_ResolutionDuringPurgeOf10k_P99Below1ms(t *testing.T) {
	const (
		namespaces = 100
		perNS      = 100 // the mock-engine/NFR-001 workload: 10,000 mocks
		purged     = 10_000
	)
	t0 := time.Now().UTC()
	clk := newSettableClock(t0)
	dir := t.TempDir()
	workload := buildMocks(t, namespaces*perNS, nsOf(namespaces), func(i int) string { return fmt.Sprintf("/api/v1/r%d/{id}", i/namespaces) }, loadBody, 0, t0)
	// The purged mocks share the namespaces and expire a minute in.
	expiring := buildMocks(t, purged, nsOf(namespaces), func(i int) string { return fmt.Sprintf("/purged/r%d/{id}", i/namespaces) }, `{}`, 60, t0)
	seedDir(t, dir, slices.Concat(workload, expiring))

	store, err := embedded.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	idx := index.New()
	if err := engine.RebuildIndex(context.Background(), store, idx, t0); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadServer(envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	cursorKey := make([]byte, 32)
	_, _ = rand.Read(cursorKey)
	svc := admin.NewService(store, idx, clk, rand.Reader, admin.Config{Limits: cfg.Limits, Retention: cfg.Retention, CursorKey: cursorKey})
	eng := engine.NewService(idx, clock.System{}, clock.Sleeper{}, clock.Random{}, engine.Config{MaxRenderedBytes: cfg.MaxRenderedBytes})
	data := httpmock.NewHandler(eng, httpmock.Options{NoMatchStatus: cfg.NoMatchStatus})
	clk.Set(t0.Add(2 * time.Minute)) // every expiring mock is now purgeable

	var purging atomic.Bool
	purging.Store(true)
	var res admin.PurgeResult
	var purgeTook time.Duration
	purgeDone := make(chan error, 1)
	readers := 4
	samples := make([][]time.Duration, readers)
	var wg sync.WaitGroup
	for r := range readers {
		wg.Go(func() {
			w := &discard{header: make(http.Header)}
			for i := 0; purging.Load(); i++ {
				req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/r%d/%d?a=1&c=2", i%perNS, 1000+i), nil)
				req.Header.Set(httpmock.HeaderNamespace, fmt.Sprintf("suite-%d", (i+r)%namespaces))
				req.Header.Set("X-B", "bee")
				clear(w.header)
				w.status = 0
				begin := time.Now()
				data.ServeHTTP(w, req)
				samples[r] = append(samples[r], time.Since(begin))
				if w.status != http.StatusOK {
					t.Errorf("status %d", w.status)
					return
				}
			}
		})
	}
	go func() {
		begin := time.Now()
		var err error
		res, err = svc.Purge(context.Background())
		purgeTook = time.Since(begin)
		purging.Store(false)
		purgeDone <- err
	}()
	if err := <-purgeDone; err != nil {
		t.Fatalf("Purge() error = %v", err)
	}
	wg.Wait()

	if res.Expired != purged {
		t.Fatalf("Purge() = %+v, want %d expired", res, purged)
	}
	t.Logf("purge of %d mocks took %v", purged, purgeTook)
	p99 := distribution(t, "resolution latency during the purge", slices.Concat(samples...))
	if reference(t) && p99 >= time.Millisecond {
		t.Errorf("p99 resolution latency %v during a purge of %d mocks, want < 1ms (NFR-003)", p99, purged)
	}
}

// covers: NFR-004
func TestStorageLoad_TenCreatePurgeCycles_DirAtMostTwiceFirstCycle(t *testing.T) {
	const perCycle = 10_000
	t0 := time.Now().UTC()
	clk := newSettableClock(t0)
	dir := t.TempDir()
	store, err := embedded.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadServer(envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	cursorKey := make([]byte, 32)
	_, _ = rand.Read(cursorKey)
	svc := admin.NewService(store, index.New(), clk, rand.Reader, admin.Config{Limits: cfg.Limits, Retention: cfg.Retention, CursorKey: cursorKey})

	var first int64
	for cycle := range 10 {
		created := t0.Add(time.Duration(cycle) * time.Hour)
		clk.Set(created)
		ms := buildMocks(t, perCycle, nsOf(100), func(i int) string { return fmt.Sprintf("/c%d/r%d/{id}", cycle, i) }, loadBody, 60, created)
		// One transaction per mock, as each Admin create commits its own.
		for _, m := range ms {
			if err := store.Save(context.Background(), m); err != nil {
				t.Fatal(err)
			}
		}
		clk.Set(created.Add(2 * time.Minute))
		res, err := svc.Purge(context.Background())
		if err != nil || res.Expired != perCycle {
			t.Fatalf("cycle %d: Purge() = %+v, %v; want %d expired", cycle, res, err, perCycle)
		}
		size := dirSize(t, dir)
		t.Logf("cycle %d: data directory %d bytes", cycle+1, size)
		if cycle == 0 {
			first = size
		}
	}
	if last := dirSize(t, dir); last > 2*first {
		t.Fatalf("data directory %d bytes after 10 cycles, more than twice the first cycle's %d (NFR-004)", last, first)
	}
}
