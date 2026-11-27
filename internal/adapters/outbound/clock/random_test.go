package clock

import "testing"

// covers: FR-010
func TestRandom_Int64N_StaysInRangeAndCoversIt(t *testing.T) {
	const n = 5
	seen := make(map[int64]bool, n)
	for range 1000 {
		v := Random{}.Int64N(n)
		if v < 0 || v >= n {
			t.Fatalf("Int64N(%d) = %d, outside [0, %d)", n, v, n)
		}
		seen[v] = true
	}
	if len(seen) != n {
		t.Fatalf("1,000 draws of Int64N(%d) produced only %v", n, seen)
	}
}

// covers: FR-010
func TestRandom_Int64NOfOne_AlwaysZero(t *testing.T) {
	for range 100 {
		if v := (Random{}).Int64N(1); v != 0 {
			t.Fatalf("Int64N(1) = %d, want 0", v)
		}
	}
}
