package mock

import "time"

// Deletion records the logical deletion of a mock: when it happened, which
// identity did it, and when the retention period ends. Until PurgeAt the
// mock can be restored; from PurgeAt onwards it is gone for good.
type Deletion struct {
	At      time.Time
	By      OwnerID
	PurgeAt time.Time
}

// MarkDeleted returns a copy of the mock deleted by by at now, restorable
// until now+retention. The definition, lock state, update time and expiry
// are unchanged, and the receiver is left untouched.
//
// Preconditions, enforced by the caller: m is active (not already deleted),
// and retention is positive. Configuration validation guarantees a positive
// retention, and the Admin service deletes only active mocks.
func (m *Mock) MarkDeleted(by OwnerID, now time.Time, retention time.Duration) *Mock {
	next := *m
	next.deletedAt = now
	next.deletedBy = by
	next.purgeAt = now.Add(retention)
	return &next
}

// Restored returns a copy of the mock with its deletion cleared. Every other
// field, including the update and expiry times, is unchanged.
func (m *Mock) Restored() *Mock {
	next := *m
	next.deletedAt = time.Time{}
	next.deletedBy = ""
	next.purgeAt = time.Time{}
	return &next
}

// Deletion returns the mock's deletion record and true when the mock is
// deleted, or the zero Deletion and false otherwise.
func (m *Mock) Deletion() (Deletion, bool) {
	if !m.IsDeleted() {
		return Deletion{}, false
	}
	return Deletion{At: m.deletedAt, By: m.deletedBy, PurgeAt: m.purgeAt}, true
}

// IsDeleted reports whether the mock has been logically deleted.
func (m *Mock) IsDeleted() bool {
	return !m.deletedAt.IsZero()
}

// IsRestorable reports whether the mock is deleted, its retention period has
// not ended at now, and its own TTL has not run out. An expired mock is
// invisible, so it cannot be restored even within its retention period.
func (m *Mock) IsRestorable(now time.Time) bool {
	return m.IsDeleted() && now.Before(m.purgeAt) && m.notExpired(now)
}

// Purgeable reports whether the background purge may remove m at now: it is
// expired, whether or not it was also deleted, or it is deleted and its
// purge_at has been reached (embedded-storage FR-008). An active mock and a
// deleted mock still within its retention period are never purgeable, so a
// purgeable mock is invisible to every use case and cannot come back.
func (m *Mock) Purgeable(now time.Time) bool {
	if !m.notExpired(now) {
		return true
	}
	return m.IsDeleted() && !now.Before(m.purgeAt)
}
