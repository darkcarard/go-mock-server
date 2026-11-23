package mock

import (
	"reflect"
	"testing"
)

func i64(v int64) *int64 { return &v }

// covers: AC-036
func TestParseDelay_Fixed_Accepted(t *testing.T) {
	lim := testLimits
	lim.MaxDelayMs = 30000
	for _, v := range []int64{250, 0, 30000} {
		d, errs := ParseDelay(i64(v), nil, nil, lim)
		if errs != nil {
			t.Fatalf("ParseDelay(delay_ms=%d) errors = %v", v, errs)
		}
		if d.Kind() != DelayFixed || d.MinMs() != v || d.MaxMs() != v {
			t.Fatalf("ParseDelay(delay_ms=%d) = %+v, want fixed %d", v, d, v)
		}
	}
}

// covers: AC-037
func TestParseDelay_Range_Accepted(t *testing.T) {
	for _, r := range [][2]int64{{100, 500}, {0, 0}, {200, 200}} {
		d, errs := ParseDelay(nil, i64(r[0]), i64(r[1]), testLimits)
		if errs != nil {
			t.Fatalf("ParseDelay(%d-%d) errors = %v", r[0], r[1], errs)
		}
		if d.Kind() != DelayRange || d.MinMs() != r[0] || d.MaxMs() != r[1] {
			t.Fatalf("ParseDelay(%d-%d) = %+v", r[0], r[1], d)
		}
	}
}

// covers: FR-010
func TestParseDelay_NoValues_ReturnsNone(t *testing.T) {
	d, errs := ParseDelay(nil, nil, nil, testLimits)
	if errs != nil || d.Kind() != DelayNone || d != (Delay{}) {
		t.Fatalf("ParseDelay(nil, nil, nil) = %+v, %v; want DelayNone", d, errs)
	}
}

// covers: AC-038
func TestParseDelay_Invalid_RejectedNamingField(t *testing.T) {
	lim := testLimits
	lim.MaxDelayMs = 30000
	tests := []struct {
		name          string
		fixed, lo, hi *int64
		want          []string
	}{
		{name: "fixed with range", fixed: i64(250), lo: i64(100), hi: i64(500), want: []string{"delay_ms"}},
		{name: "fixed with min only", fixed: i64(250), lo: i64(100), want: []string{"delay_ms", "max_delay_ms"}},
		{name: "min only", lo: i64(100), want: []string{"max_delay_ms"}},
		{name: "max only", hi: i64(500), want: []string{"min_delay_ms"}},
		{name: "min above max", lo: i64(600), hi: i64(500), want: []string{"min_delay_ms"}},
		{name: "negative fixed", fixed: i64(-1), want: []string{"delay_ms"}},
		{name: "negative min", lo: i64(-1), hi: i64(500), want: []string{"min_delay_ms"}},
		{name: "fixed above maximum", fixed: i64(30001), want: []string{"delay_ms"}},
		{name: "max above maximum", lo: i64(100), hi: i64(30001), want: []string{"max_delay_ms"}},
		{name: "both bounds invalid", lo: i64(-5), hi: i64(40000), want: []string{"min_delay_ms", "max_delay_ms"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, errs := ParseDelay(tt.fixed, tt.lo, tt.hi, lim)
			if got := fieldsOf(errs); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ParseDelay() error fields = %v, want %v", got, tt.want)
			}
			if d != (Delay{}) {
				t.Fatalf("ParseDelay() = %+v on error, want zero Delay", d)
			}
		})
	}
}
