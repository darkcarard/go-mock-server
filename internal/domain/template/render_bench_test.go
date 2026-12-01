package template

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// p99us returns the 99th percentile of the samples in microseconds.
func p99us(samples []time.Duration) float64 {
	slices.Sort(samples)
	idx := (len(samples)*99+99)/100 - 1
	return float64(samples[idx]) / float64(time.Microsecond)
}

// largeJSONTemplate builds a JSON body of exactly size bytes with n
// placeholders: string, int and header placeholders in turn, and filler
// text to reach the size.
func largeJSONTemplate(tb testing.TB, size, n int) string {
	tb.Helper()
	var b strings.Builder
	b.WriteString(`{"items":[`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		switch i % 3 {
		case 0:
			fmt.Fprintf(&b, `{"ref":"user-{{query.q}}-%d"}`, i)
		case 1:
			b.WriteString(`{"id":"{{path.id | int}}"}`)
		default:
			b.WriteString(`{"trace":"{{header.X-Request-Id}}"}`)
		}
	}
	b.WriteString(`],"filler":"`)
	const tail = `"}`
	pad := size - b.Len() - len(tail)
	if pad < 0 {
		tb.Fatalf("template prefix is larger than %d bytes", size)
	}
	b.WriteString(strings.Repeat("x", pad))
	b.WriteString(tail)
	return b.String()
}

var benchValues = fakeValues{
	path:   map[string]string{"id": "123456"},
	query:  map[string]string{"q": `alice "the admin"`},
	header: map[string]string{"x-request-id": "8f14e45f-ceea-467a-9575-7d0f0a5c1b2e"},
}

// BenchmarkAppendRender_64KiBJSON100Placeholders measures NFR-001: p99 <
// 200 µs to render a 64 KiB JSON body with 100 placeholders.
//
// covers: NFR-001
func BenchmarkAppendRender_64KiBJSON100Placeholders(b *testing.B) {
	src := largeJSONTemplate(b, 64*1024, 100)
	tpl, problems := CompileJSON([]byte(src), []string{"id"}, true)
	if problems != nil {
		b.Fatalf("problems = %v", problems)
	}
	if got := len(placeholdersOf(tpl)); got != 100 {
		b.Fatalf("placeholders = %d, want 100", got)
	}
	buf := make([]byte, 0, 128*1024)
	samples := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for b.Loop() {
		start := time.Now()
		out, err := tpl.AppendRender(buf[:0], benchValues, 1<<20)
		samples = append(samples, time.Since(start))
		if err != nil {
			b.Fatal(err)
		}
		buf = out
	}
	b.ReportMetric(p99us(samples), "p99-us")
}

// BenchmarkAppendRender_StaticBody measures NFR-002: a body without
// placeholders adds p99 < 1 µs over serving the stored body. Static()
// hands out the stored string with no copy; AppendRender copies it into a
// reused buffer, which is the most a caller pays.
//
// covers: NFR-002
func BenchmarkAppendRender_StaticBody(b *testing.B) {
	src := strings.Repeat(`{"a":"b"},`, 6553) + `{}`
	tpl, problems := CompileJSON([]byte("["+src+"]"), nil, true)
	if problems != nil {
		b.Fatalf("problems = %v", problems)
	}
	b.Run("Static", func(b *testing.B) {
		samples := make([]time.Duration, 0, b.N)
		for b.Loop() {
			start := time.Now()
			s, ok := tpl.Static()
			samples = append(samples, time.Since(start))
			if !ok || len(s) == 0 {
				b.Fatal("not static")
			}
		}
		b.ReportMetric(p99us(samples), "p99-us")
	})
	b.Run("AppendRender", func(b *testing.B) {
		buf := make([]byte, 0, 128*1024)
		samples := make([]time.Duration, 0, b.N)
		for b.Loop() {
			start := time.Now()
			out, err := tpl.AppendRender(buf[:0], benchValues, 1<<20)
			samples = append(samples, time.Since(start))
			if err != nil {
				b.Fatal(err)
			}
			buf = out
		}
		b.ReportMetric(p99us(samples), "p99-us")
	})
}

// largeDefaultJSONTemplate builds a JSON body of exactly size bytes with n
// placeholders that all have a default: string, int and header defaults in
// turn, and filler text to reach the size.
func largeDefaultJSONTemplate(tb testing.TB, size, n int) string {
	tb.Helper()
	var b strings.Builder
	b.WriteString(`{"items":[`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		switch i % 3 {
		case 0:
			fmt.Fprintf(&b, `{"ref":"user-{{query.q | default:'guest'}}-%d"}`, i)
		case 1:
			b.WriteString(`{"page":"{{query.page | default:'1' | int}}"}`)
		default:
			b.WriteString(`{"trace":"{{header.X-Request-Id | default:'none'}}"}`)
		}
	}
	b.WriteString(`],"filler":"`)
	const tail = `"}`
	pad := size - b.Len() - len(tail)
	if pad < 0 {
		tb.Fatalf("template prefix is larger than %d bytes", size)
	}
	b.WriteString(strings.Repeat("x", pad))
	b.WriteString(tail)
	return b.String()
}

// BenchmarkAppendRender_64KiBJSON100MissingDefaults measures
// template-defaults NFR-001: p99 < 200 µs to render a 64 KiB JSON body with
// 100 placeholders, all with a default and all missing from the request.
//
// covers: NFR-001
func BenchmarkAppendRender_64KiBJSON100MissingDefaults(b *testing.B) {
	src := largeDefaultJSONTemplate(b, 64*1024, 100)
	tpl, problems := CompileJSON([]byte(src), nil, true)
	if problems != nil {
		b.Fatalf("problems = %v", problems)
	}
	if got := len(placeholdersOf(tpl)); got != 100 {
		b.Fatalf("placeholders = %d, want 100", got)
	}
	buf := make([]byte, 0, 128*1024)
	samples := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for b.Loop() {
		start := time.Now()
		out, err := tpl.AppendRender(buf[:0], fakeValues{}, 1<<20)
		samples = append(samples, time.Since(start))
		if err != nil {
			b.Fatal(err)
		}
		buf = out
	}
	b.ReportMetric(p99us(samples), "p99-us")
}

func TestLargeDefaultJSONTemplate_ExactSizeAndDefaultsRendered(t *testing.T) {
	src := largeDefaultJSONTemplate(t, 64*1024, 100)
	if len(src) != 64*1024 {
		t.Fatalf("size = %d", len(src))
	}
	tpl, problems := CompileJSON([]byte(src), nil, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	out := render(t, tpl, fakeValues{})
	for _, want := range []string{`"ref":"user-guest-0"`, `"page":1`, `"trace":"none"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("render lacks %s: %.200s", want, out)
		}
	}
}

func TestLargeJSONTemplate_ExactSizeAndValid(t *testing.T) {
	src := largeJSONTemplate(t, 64*1024, 100)
	if len(src) != 64*1024 {
		t.Fatalf("size = %d", len(src))
	}
	tpl, problems := CompileJSON([]byte(src), []string{"id"}, true)
	if problems != nil {
		t.Fatalf("problems = %v", problems)
	}
	out := render(t, tpl, benchValues)
	if !strings.Contains(out, `"id":123456`) || !strings.Contains(out, `user-alice \"the admin\"-0`) {
		t.Fatalf("unexpected render prefix: %.200s", out)
	}
}
