package mock

import "time"

// Request is what a Data Plane adapter supplies for matching. Segments is
// the request path after NormalizeRequestPath, each segment already
// percent-decoded by the adapter. Attrs may be nil for a request without
// headers or query.
type Request struct {
	Namespace Namespace
	Method    Method
	Segments  []string
	Attrs     RequestAttributes
}

// Select returns the mock that answers req at now, with the path parameters
// it captures, or ok=false when no mock matches. Candidates may be any
// superset of the relevant mocks: Select itself skips nil entries, mocks of
// another namespace or method, expired mocks, and mocks whose path or
// criteria do not match.
//
// Among the matching mocks it picks the maximum under a total order
// (ADR-007), so the result does not depend on the order of candidates:
//  1. at the first segment where one path is static and the other a
//     parameter, the static one wins;
//  2. more criteria wins;
//  3. the earlier creation time wins;
//  4. the smaller ID wins.
//
// It is a single linear pass; only the winner's parameters are captured.
func Select(candidates []*Mock, req Request, now time.Time) (*Mock, Params, bool) {
	var best *Mock
	for _, m := range candidates {
		if m == nil || m.namespace != req.Namespace || m.method != req.Method {
			continue
		}
		if !pathMatches(m.path, req.Segments) || !m.IsActive(now) || !m.criteria.Satisfied(req.Attrs) {
			continue
		}
		if best == nil || beats(m, best) {
			best = m
		}
	}
	if best == nil {
		return nil, nil, false
	}
	params, _ := best.path.Match(req.Segments)
	return best, params, true
}

// pathMatches reports whether t matches segments, without capturing
// parameters. It agrees with PathTemplate.Match.
func pathMatches(t PathTemplate, segments []string) bool {
	if len(segments) != len(t.segments) {
		return false
	}
	for i, s := range t.segments {
		if s.IsParam() {
			if segments[i] == "" {
				return false
			}
		} else if segments[i] != s.Static {
			return false
		}
	}
	return true
}

// beats reports whether a has strictly higher precedence than b, for two
// mocks that match the same request (so their paths have the same length).
func beats(a, b *Mock) bool {
	for i := range a.path.segments {
		aParam, bParam := a.path.segments[i].IsParam(), b.path.segments[i].IsParam()
		if aParam != bParam {
			return !aParam
		}
	}
	if la, lb := a.criteria.Len(), b.criteria.Len(); la != lb {
		return la > lb
	}
	if !a.createdAt.Equal(b.createdAt) {
		return a.createdAt.Before(b.createdAt)
	}
	return a.id < b.id
}
