// Package clock provides the production ports.Clock.
package clock

import (
	"time"

	"github.com/darkcarard/go-mock-server/internal/ports"
)

// System reads the operating system clock. The zero value is ready to use.
type System struct{}

var _ ports.Clock = System{}

// Now returns the current time in UTC.
func (System) Now() time.Time { return time.Now().UTC() }
