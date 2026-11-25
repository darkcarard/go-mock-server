package clock

import (
	"testing"
	"time"
)

// covers: FR-020
func TestSystem_Now_CurrentTimeInUTC(t *testing.T) {
	before := time.Now()
	got := System{}.Now()
	after := time.Now()

	if got.Location() != time.UTC {
		t.Errorf("Now().Location() = %v, want UTC", got.Location())
	}
	if got.Before(before) || got.After(after) {
		t.Errorf("Now() = %v, want between %v and %v", got, before, after)
	}
}
