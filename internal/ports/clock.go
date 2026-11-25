package ports

import "time"

// Clock tells the current time. The application never calls time.Now
// directly, so tests can control expiry, retention and timestamps.
type Clock interface {
	// Now returns the current time in UTC.
	Now() time.Time
}
