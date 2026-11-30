package mock

import (
	"reflect"
	"testing"
	"time"
)

var deletedAt = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

// covers: admin-api/FR-010, admin-api/AC-038
func TestMock_MarkDeleted_RecordsDeletionAndKeepsEverythingElse(t *testing.T) {
	original := mustNew(t, validDefinition(), t0)

	deleted := original.MarkDeleted("alice", deletedAt, day)

	got, ok := deleted.Deletion()
	if !ok {
		t.Fatalf("Deletion() ok = false, want true")
	}
	want := Deletion{
		At:      deletedAt,
		By:      "alice",
		PurgeAt: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC),
	}
	if got != want {
		t.Fatalf("Deletion() = %+v, want %+v", got, want)
	}
	if !deleted.IsDeleted() {
		t.Fatalf("IsDeleted() = false, want true")
	}
	if deleted.UpdatedAt() != original.UpdatedAt() || deleted.Owner() != original.Owner() ||
		deleted.Signature() != original.Signature() || deleted.Locked() != original.Locked() {
		t.Fatalf("MarkDeleted changed fields other than the deletion")
	}
	if original.IsDeleted() {
		t.Fatalf("MarkDeleted modified the receiver")
	}
	if _, ok := original.Deletion(); ok {
		t.Fatalf("receiver Deletion() ok = true, want false")
	}
}

// covers: admin-api/FR-020, admin-api/AC-077
func TestMock_MarkDeleted_Retention3600_PurgeAtOneHourLater(t *testing.T) {
	m := mustNew(t, validDefinition(), t0).MarkDeleted("bob", deletedAt, 3600*time.Second)

	d, _ := m.Deletion()
	if want := time.Date(2026, 11, 25, 11, 0, 0, 0, time.UTC); !d.PurgeAt.Equal(want) {
		t.Fatalf("PurgeAt = %v, want %v", d.PurgeAt, want)
	}
}

// covers: admin-api/FR-018, admin-api/AC-070
func TestMock_Restored_ClearsDeletionAndRestoresTheOriginal(t *testing.T) {
	ttl := int64(3600)
	def := validDefinition()
	def.TTLSeconds = &ttl
	original := mustNew(t, def, t0).WithLocked(false)

	restored := original.MarkDeleted("bob", deletedAt, day).Restored()

	if restored.IsDeleted() {
		t.Fatalf("IsDeleted() = true after Restored, want false")
	}
	if _, ok := restored.Deletion(); ok {
		t.Fatalf("Deletion() ok = true after Restored, want false")
	}
	if !reflect.DeepEqual(restored, original) {
		t.Fatalf("Restored() = %+v, want the original %+v", restored, original)
	}
}

// covers: admin-api/FR-018, admin-api/FR-020, admin-api/AC-073, admin-api/AC-076
func TestMock_IsRestorable_RetentionAndOwnExpiry_Table(t *testing.T) {
	noTTL := mustNew(t, validDefinition(), t0)

	ttl := int64(60)
	withTTLDef := validDefinition()
	withTTLDef.TTLSeconds = &ttl
	createdAt := deletedAt.Add(-30 * time.Second) // expires at deletedAt + 30 s
	withTTL, err := New(testID, testOwner, withTTLDef, createdAt, testLimits)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tests := []struct {
		name string
		m    *Mock
		now  time.Time
		want bool
	}{
		{name: "not deleted", m: noTTL, now: deletedAt, want: false},
		{name: "just deleted", m: noTTL.MarkDeleted("bob", deletedAt, day), now: deletedAt, want: true},
		{name: "one second before purge", m: noTTL.MarkDeleted("bob", deletedAt, day), now: time.Date(2026, 11, 26, 9, 59, 59, 0, time.UTC), want: true},
		{name: "at purge time", m: noTTL.MarkDeleted("bob", deletedAt, day), now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC), want: false},
		{name: "own TTL still running", m: withTTL.MarkDeleted("bob", deletedAt, day), now: deletedAt.Add(29 * time.Second), want: true},
		{name: "own TTL passed within retention", m: withTTL.MarkDeleted("bob", deletedAt, day), now: deletedAt.Add(30 * time.Second), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.IsRestorable(tt.now); got != tt.want {
				t.Fatalf("IsRestorable(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

// covers: FR-008
func TestMock_Purgeable_States_OnlyExpiredOrRetentionEnded(t *testing.T) {
	withTTL := validDefinition()
	withTTL.TTLSeconds = i64(3600) // created at 10:00, expires at 11:00
	day := 24 * time.Hour
	tests := []struct {
		name string
		mock *Mock
		now  time.Time
		want bool
	}{
		{"active, no TTL", mustNew(t, validDefinition(), at(10, 0, 0)), at(23, 0, 0), false},
		{"active before expiry", mustNew(t, withTTL, at(10, 0, 0)), at(10, 59, 59), false},
		{"expired at expiry", mustNew(t, withTTL, at(10, 0, 0)), at(11, 0, 0), true},
		{"deleted within retention", mustNew(t, validDefinition(), at(10, 0, 0)).MarkDeleted("bob", at(10, 0, 0), time.Hour), at(10, 59, 59), false},
		{"deleted at purge_at", mustNew(t, validDefinition(), at(10, 0, 0)).MarkDeleted("bob", at(10, 0, 0), time.Hour), at(11, 0, 0), true},
		{"deleted and expired within retention", mustNew(t, withTTL, at(10, 0, 0)).MarkDeleted("bob", at(10, 30, 0), day), at(11, 0, 0), true},
		{"restored after deletion", mustNew(t, validDefinition(), at(10, 0, 0)).MarkDeleted("bob", at(10, 0, 0), time.Hour).Restored(), at(12, 0, 0), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.mock.Purgeable(tt.now); got != tt.want {
				t.Fatalf("Purgeable(%v) = %v, want %v", tt.now.Format(time.TimeOnly), got, tt.want)
			}
		})
	}
}
