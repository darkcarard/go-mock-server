package index

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

const (
	benchNamespaces = 100
	benchPerNS      = 100 // 10,000 mocks in total
)

// populated returns an index with 10,000 mocks over 100 namespaces. Each
// namespace mixes static and parameter segments at the same depths:
// /api/v1/r<i>/{id}, /api/v1/r<i>/me and /api/v1/r<i>/{id}/items.
func populated(b *testing.B) *Index {
	b.Helper()
	x := New()
	id := 0
	for n := range benchNamespaces {
		ns := fmt.Sprintf("suite-%d", n)
		ms := make([]*mock.Mock, 0, benchPerNS)
		for i := range benchPerNS {
			id++
			var path string
			switch i % 3 {
			case 0:
				path = fmt.Sprintf("/api/v1/r%d/{id}", i)
			case 1:
				path = fmt.Sprintf("/api/v1/r%d/me", i)
			default:
				path = fmt.Sprintf("/api/v1/r%d/{id}/items", i)
			}
			ms = append(ms, newMock(b, id, ns, "GET", path))
		}
		x.Apply(ms...)
	}
	return x
}

// benchRequest asks for /api/v1/r<i>/42 in namespace suite-<n>; i must be a
// multiple of 3, so that /api/v1/r<i>/{id} matches.
func benchRequest(n, i int) mock.Request {
	return mock.Request{
		Namespace: mock.Namespace(fmt.Sprintf("suite-%d", n)),
		Method:    "GET",
		Segments:  []string{"api", "v1", fmt.Sprintf("r%d", i), "42"},
	}
}

// resolve is what the engine does per request: candidates, then Select.
func resolve(x *Index, req mock.Request, buf []*mock.Mock) bool {
	cands := x.Candidates(req.Namespace, req.Method, req.Segments, buf[:0])
	_, _, ok := mock.Select(cands, req, t0)
	return ok
}

// BenchmarkResolve_10kMocks100Namespaces measures Candidates plus
// mock.Select for the NFR-001 workload, in parallel.
//
// covers: NFR-001
func BenchmarkResolve_10kMocks100Namespaces(b *testing.B) {
	x := populated(b)
	reqs := make([]mock.Request, 64)
	for i := range reqs {
		reqs[i] = benchRequest(i%benchNamespaces, (i*3)%(benchPerNS-1))
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var buf [8]*mock.Mock
		i := 0
		for pb.Next() {
			if !resolve(x, reqs[i%len(reqs)], buf[:]) {
				b.Error("no match")
				return
			}
			i++
		}
	})
}

// BenchmarkApply_10kMocksOneKey measures one update when a single namespace
// and method hold 10,000 mocks, the worst case of the per-key rebuild.
//
// covers: NFR-002
func BenchmarkApply_10kMocksOneKey(b *testing.B) {
	x := New()
	ms := make([]*mock.Mock, 0, benchNamespaces*benchPerNS)
	for i := range benchNamespaces * benchPerNS {
		ms = append(ms, newMock(b, i+1, "", "GET", fmt.Sprintf("/r%d/{id}", i)))
	}
	x.Apply(ms...)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		x.Apply(ms[i%len(ms)])
	}
}

// BenchmarkResolve_DuringWrites measures resolution for the NFR-001
// workload while a writer applies an update every 10 ms (100 writes per
// second), as NFR-002 describes.
//
// covers: NFR-002
func BenchmarkResolve_DuringWrites(b *testing.B) {
	x := populated(b)
	writes := []*mock.Mock{newMock(b, 1_000_001, "suite-0", "GET", "/api/v1/r0/{id}")}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				x.Apply(writes...)
			}
		}
	})
	reqs := make([]mock.Request, 64)
	for i := range reqs {
		reqs[i] = benchRequest(i%benchNamespaces, (i*3)%(benchPerNS-1))
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var buf [8]*mock.Mock
		i := 0
		for pb.Next() {
			if !resolve(x, reqs[i%len(reqs)], buf[:]) {
				b.Error("no match")
				return
			}
			i++
		}
	})
	b.StopTimer()
	close(stop)
	wg.Wait()
}

// BenchmarkResolve_DuringPurge measures resolution for the NFR-001 workload
// while a writer removes 10,000 purged mocks from the same namespaces in
// batches of 1,000, then indexes them again, over and over, as a purge pass
// does (embedded-storage ADR-006).
//
// covers: NFR-003
func BenchmarkResolve_DuringPurge(b *testing.B) {
	x := populated(b)
	purged := make([]*mock.Mock, 0, benchNamespaces*benchPerNS)
	for n := range benchNamespaces {
		for i := range benchPerNS {
			purged = append(purged, newMock(b, 2_000_000+n*benchPerNS+i, fmt.Sprintf("suite-%d", n), "GET", fmt.Sprintf("/purged/r%d/{id}", i)))
		}
	}
	x.Apply(purged...)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		ids := make([]mock.ID, 0, 1000)
		for {
			for start := 0; start < len(purged); start += 1000 {
				select {
				case <-stop:
					return
				default:
				}
				ids = ids[:0]
				for _, m := range purged[start : start+1000] {
					ids = append(ids, m.ID())
				}
				x.Remove(ids...)
			}
			x.Apply(purged...)
		}
	})
	reqs := make([]mock.Request, 64)
	for i := range reqs {
		reqs[i] = benchRequest(i%benchNamespaces, (i*3)%(benchPerNS-1))
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var buf [8]*mock.Mock
		i := 0
		for pb.Next() {
			if !resolve(x, reqs[i%len(reqs)], buf[:]) {
				b.Error("no match")
				return
			}
			i++
		}
	})
	b.StopTimer()
	close(stop)
	wg.Wait()
}
