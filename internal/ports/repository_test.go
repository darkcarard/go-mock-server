package ports

import (
	"testing"
	"time"
)

// covers: FR-013
func TestPosition_Less_OrdersByCreatedAtThenID(t *testing.T) {
	t0 := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Nanosecond)
	sameInstantOtherZone := t0.In(time.FixedZone("UTC+2", 2*60*60))

	tests := []struct {
		name string
		p, q Position
		want bool
	}{
		{"earlier time first", Position{t0, "b"}, Position{t1, "a"}, true},
		{"later time not before", Position{t1, "a"}, Position{t0, "b"}, false},
		{"same time, smaller id first", Position{t0, "a"}, Position{t0, "b"}, true},
		{"same time, larger id not before", Position{t0, "b"}, Position{t0, "a"}, false},
		{"equal positions not before", Position{t0, "a"}, Position{t0, "a"}, false},
		{"same instant in another zone uses id", Position{sameInstantOtherZone, "a"}, Position{t0, "b"}, true},
		{"same instant in another zone is equal", Position{sameInstantOtherZone, "a"}, Position{t0, "a"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.p.Less(tt.q); got != tt.want {
				t.Errorf("%v.Less(%v) = %v, want %v", tt.p, tt.q, got, tt.want)
			}
		})
	}
}
