package mock

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// sixteenCredentials returns 16 distinct credentials of 32 bytes.
func sixteenCredentials() []string {
	creds := make([]string, 16)
	for i := range creds {
		creds[i] = strings.Repeat(string(rune('a'+i)), 31) + "z"
	}
	return creds
}

// p99 returns the 99th percentile of samples.
func p99(samples []time.Duration) time.Duration {
	slices.Sort(samples)
	return samples[(len(samples)*99+99)/100-1]
}

// median returns the median of samples, sorting them.
func median(samples []time.Duration) time.Duration {
	slices.Sort(samples)
	return samples[len(samples)/2]
}

// BenchmarkAuthAccepts measures data-plane-auth NFR-001: checking a request
// against a mock with 16 credentials must add p99 < 10 µs. Run it with
// `go test -run '^$' -bench BenchmarkAuthAccepts ./internal/domain/mock`.
//
// covers: NFR-001
func BenchmarkAuthAccepts(b *testing.B) {
	creds := sixteenCredentials()
	a := mustAuth(b, AuthDefinition{Scheme: "bearer", Credentials: creds})
	cases := []struct {
		name string
		req  fakeRequest
		want bool
	}{
		{"Accepted", headers("authorization", "Bearer "+creds[15]), true},
		{"Rejected", headers("authorization", "Bearer "+strings.Repeat("q", 32)), false},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			samples := make([]time.Duration, 0, b.N)
			b.ReportAllocs()
			for b.Loop() {
				start := time.Now()
				ok := a.Accepts(c.req)
				samples = append(samples, time.Since(start))
				if ok != c.want {
					b.Fatalf("Accepts() = %v, want %v", ok, c.want)
				}
			}
			b.ReportMetric(float64(p99(samples))/float64(time.Microsecond), "p99-us")
		})
	}
}

// TestAuthAccepts_RejectionTimeIndependentOfSharedPrefix measures
// data-plane-auth NFR-002: over 10,000 rejections per shared prefix length,
// the median times differ by less than 5%. The measurements are
// interleaved across prefix lengths so that drift affects them equally.
// The spread is always logged; it is asserted only on the CI reference
// machine (MOCKSERVER_CI_REFERENCE=1), like the load tests, because timing
// on a shared machine is noisy.
//
// covers: NFR-002
func TestAuthAccepts_RejectionTimeIndependentOfSharedPrefix(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	creds := sixteenCredentials()
	a := mustAuth(t, AuthDefinition{Scheme: "bearer", Credentials: creds})
	target := creds[0]
	prefixes := []int{0, 8, 16, 24, 31}
	reqs := make([]fakeRequest, len(prefixes))
	for i, p := range prefixes {
		wrong := target[:p] + strings.Repeat("Q", len(target)-p)
		reqs[i] = headers("authorization", "Bearer "+wrong)
	}

	const attempts = 10_000
	samples := make([][]time.Duration, len(prefixes))
	for i := range samples {
		samples[i] = make([]time.Duration, 0, attempts)
	}
	for range attempts {
		for i, req := range reqs {
			start := time.Now()
			ok := a.Accepts(req)
			samples[i] = append(samples[i], time.Since(start))
			if ok {
				t.Fatalf("prefix %d accepted", prefixes[i])
			}
		}
	}

	medians := make([]time.Duration, len(prefixes))
	for i := range samples {
		medians[i] = median(samples[i])
	}
	lo, hi := slices.Min(medians), slices.Max(medians)
	spread := float64(hi-lo) / float64(lo)
	t.Logf("medians by shared prefix %v: %v (spread %.1f%%)", prefixes, medians, spread*100)
	if os.Getenv("MOCKSERVER_CI_REFERENCE") != "1" {
		t.Log("MOCKSERVER_CI_REFERENCE is not 1: spread logged, not asserted")
		return
	}
	if spread >= 0.05 {
		t.Fatalf("median rejection times differ by %.1f%%, want < 5%%", spread*100)
	}
}
