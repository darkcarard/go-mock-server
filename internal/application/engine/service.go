// Package engine runs the Data Plane use cases: resolve the mock that
// answers a request, render its response and wait its delay. It knows
// nothing about HTTP, so every protocol adapter can reuse it (mock-engine
// ADR-001). The adapter decides the order of the steps.
package engine

import (
	"context"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// Config holds the settings the engine applies to every request.
type Config struct {
	// MaxRenderedBytes caps the rendered body plus the rendered response
	// header values of one response (response-templating FR-011).
	MaxRenderedBytes int
}

// Match is the mock that answers a request, with the path parameters it
// captured.
type Match struct {
	Mock   *mock.Mock
	Params mock.Params
}

// Service runs the Data Plane use cases. It reads only the in-memory index,
// never storage (CLAUDE.md, brief §3.3). A Service is safe for concurrent
// use.
type Service struct {
	index   ports.MockIndex
	clock   ports.Clock
	sleeper ports.Sleeper
	random  ports.Random
	cfg     Config
}

// NewService returns an engine over idx. clock gives the time expiry is
// evaluated at, sleeper waits delays and random draws range delays.
func NewService(idx ports.MockIndex, clock ports.Clock, sleeper ports.Sleeper, random ports.Random, cfg Config) *Service {
	return &Service{index: idx, clock: clock, sleeper: sleeper, random: random, cfg: cfg}
}

// candidatesHint is the initial capacity of the candidate buffer of
// Resolve; most requests have one or two candidates. The buffer escapes to
// the heap because it is passed through the MockIndex interface, so each
// Resolve allocates it once. Pooling it is left to the benchmarks of the
// index and the handler (mock-engine NFR-001).
const candidatesHint = 8

// Resolve returns the mock that answers req at the clock's current time, as
// chosen by mock.Select among the index candidates, or ok=false when none
// matches. Deleted mocks are not indexed and expired ones are skipped by
// mock.Select, so both behave as absent (FR-005). The only error is
// ctx.Err().
func (s *Service) Resolve(ctx context.Context, req mock.Request) (Match, bool, error) {
	if err := ctx.Err(); err != nil {
		return Match{}, false, err
	}
	var buf [candidatesHint]*mock.Mock
	candidates := s.index.Candidates(req.Namespace, req.Method, req.Segments, buf[:0])
	m, params, ok := mock.Select(candidates, req, s.clock.Now())
	if !ok {
		return Match{}, false, nil
	}
	return Match{Mock: m, Params: params}, true, nil
}
