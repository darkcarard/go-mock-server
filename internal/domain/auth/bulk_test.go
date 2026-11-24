package auth

import (
	"reflect"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

func ids(ms []*mock.Mock) []mock.ID {
	out := make([]mock.ID, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.ID())
	}
	return out
}

// covers: AC-032, AC-033
func TestPartitionDeletion_MixedNamespace_DeletesOnlyAllowed(t *testing.T) {
	bobUnlocked := newMock(t, "0101", "bob", false)
	bobLocked := newMock(t, "0102", "bob", true)
	carolUnlocked := newMock(t, "0103", "carol", false)
	selected := []*mock.Mock{bobUnlocked, bobLocked, carolUnlocked}

	tests := []struct {
		name          string
		who           Identity
		wantDeletable []mock.ID
		wantSkipped   []Skipped
	}{
		{
			name:          "editor bob",
			who:           bob,
			wantDeletable: []mock.ID{bobUnlocked.ID()},
			wantSkipped: []Skipped{
				{MockID: bobLocked.ID(), Reason: SkipLocked},
				{MockID: carolUnlocked.ID(), Reason: SkipForbidden},
			},
		},
		{
			name:          "admin alice",
			who:           alice,
			wantDeletable: []mock.ID{bobUnlocked.ID(), carolUnlocked.ID()},
			wantSkipped:   []Skipped{{MockID: bobLocked.ID(), Reason: SkipLocked}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deletable, skipped := PartitionDeletion(tt.who, selected)
			if got := ids(deletable); !reflect.DeepEqual(got, tt.wantDeletable) {
				t.Fatalf("deletable = %v, want %v", got, tt.wantDeletable)
			}
			if !reflect.DeepEqual(skipped, tt.wantSkipped) {
				t.Fatalf("skipped = %v, want %v", skipped, tt.wantSkipped)
			}
		})
	}
}

// covers: AC-034
func TestPartitionDeletion_EverythingSkipped_EmptyDeletableAndAllListed(t *testing.T) {
	locked := newMock(t, "0201", "carol", true)
	foreign := newMock(t, "0202", "alice", false)

	deletable, skipped := PartitionDeletion(carol, []*mock.Mock{locked, foreign})
	if len(deletable) != 0 {
		t.Fatalf("deletable = %v, want none", ids(deletable))
	}
	want := []Skipped{
		{MockID: locked.ID(), Reason: SkipLocked},
		{MockID: foreign.ID(), Reason: SkipForbidden},
	}
	if !reflect.DeepEqual(skipped, want) {
		t.Fatalf("skipped = %v, want %v", skipped, want)
	}
}

func TestPartitionDeletion_EmptyOrNilEntries_ReturnsNothing(t *testing.T) {
	deletable, skipped := PartitionDeletion(alice, []*mock.Mock{nil})
	if len(deletable) != 0 || len(skipped) != 0 {
		t.Fatalf("got deletable %v, skipped %v; want none", deletable, skipped)
	}
	deletable, skipped = PartitionDeletion(alice, nil)
	if len(deletable) != 0 || len(skipped) != 0 {
		t.Fatalf("got deletable %v, skipped %v; want none", deletable, skipped)
	}
}
