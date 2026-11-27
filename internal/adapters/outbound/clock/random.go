package clock

import (
	"math/rand/v2"

	"github.com/darkcarard/go-mock-server/internal/ports"
)

// Random is the system ports.Random, backed by the goroutine-safe top-level
// functions of math/rand/v2 (mock-engine ADR-005). Range delays need no
// cryptographic randomness. The zero value is ready to use.
type Random struct{}

var _ ports.Random = Random{}

// Int64N returns a uniformly distributed value in [0, n). n must be
// positive.
func (Random) Int64N(n int64) int64 { return rand.Int64N(n) }
