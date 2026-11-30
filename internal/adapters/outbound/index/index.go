// Package index is the in-memory routing index of the Data Plane
// (mock-engine ADR-002). It keeps one trie of path segments per namespace
// and method. Published tries are immutable: a write builds new tries for
// the keys it touches and swaps the whole snapshot atomically, so readers
// never take a lock and never see half a write.
package index

import (
	"sync"
	"sync/atomic"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// key selects one trie.
type key struct {
	ns     mock.Namespace
	method mock.Method
}

// node is one trie node. A node is never modified once it is published.
type node struct {
	// static holds a child per static segment text.
	static map[string]*node
	// param is the child for a parameter segment, nil when there is none.
	param *node
	// mocks are the mocks whose path ends at this node.
	mocks []*mock.Mock
}

// snapshot is one published state of the index.
type snapshot struct {
	tries map[key]*node
}

// Index is a ports.MockIndex. Create one with New. It is safe for
// concurrent use: Candidates is lock-free, Apply and Remove calls are
// serialized.
type Index struct {
	current atomic.Pointer[snapshot]

	mu    sync.Mutex                     // serializes Apply and Remove
	byKey map[key]map[mock.ID]*mock.Mock // writer-side source of truth
	keyOf map[mock.ID]key                // where each indexed mock lives
}

var _ ports.MockIndex = (*Index)(nil)

// New returns an empty index.
func New() *Index {
	x := &Index{
		byKey: make(map[key]map[mock.ID]*mock.Mock),
		keyOf: make(map[mock.ID]key),
	}
	x.current.Store(&snapshot{tries: map[key]*node{}})
	return x
}

// Apply indexes each mock that is not deleted and removes each deleted one,
// replacing any earlier version with the same ID, also when it was indexed
// under another namespace or method. Only the tries of the affected keys
// are rebuilt; the new snapshot is published with one atomic store, so a
// reader sees all of the call's changes or none.
func (x *Index) Apply(ms ...*mock.Mock) {
	if len(ms) == 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()

	dirty := make(map[key]struct{}, len(ms))
	for _, m := range ms {
		id := m.ID()
		if old, ok := x.keyOf[id]; ok {
			delete(x.byKey[old], id)
			delete(x.keyOf, id)
			dirty[old] = struct{}{}
		}
		if m.IsDeleted() {
			continue
		}
		k := key{ns: m.Namespace(), method: m.Method()}
		set := x.byKey[k]
		if set == nil {
			set = make(map[mock.ID]*mock.Mock)
			x.byKey[k] = set
		}
		set[id] = m
		x.keyOf[id] = k
		dirty[k] = struct{}{}
	}
	x.publish(dirty)
}

// Remove drops the mocks with the given IDs; unknown IDs are ignored. Only
// the tries of the affected keys are rebuilt, and the new snapshot is
// published with one atomic store, as in Apply.
func (x *Index) Remove(ids ...mock.ID) {
	if len(ids) == 0 {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()

	dirty := make(map[key]struct{})
	for _, id := range ids {
		if k, ok := x.keyOf[id]; ok {
			delete(x.byKey[k], id)
			delete(x.keyOf, id)
			dirty[k] = struct{}{}
		}
	}
	x.publish(dirty)
}

// publish rebuilds the tries of the dirty keys from the writer-side maps and
// swaps in a new snapshot that shares every other trie. It must be called
// with x.mu held; no dirty key publishes nothing.
func (x *Index) publish(dirty map[key]struct{}) {
	if len(dirty) == 0 {
		return
	}
	prev := x.current.Load()
	tries := make(map[key]*node, len(prev.tries)+len(dirty))
	for k, root := range prev.tries {
		if _, changed := dirty[k]; !changed {
			tries[k] = root
		}
	}
	for k := range dirty {
		set := x.byKey[k]
		if len(set) == 0 {
			delete(x.byKey, k)
			continue
		}
		tries[k] = build(set)
	}
	x.current.Store(&snapshot{tries: tries})
}

// build returns a new trie holding every mock of set.
func build(set map[mock.ID]*mock.Mock) *node {
	root := &node{}
	for _, m := range set {
		n := root
		for _, seg := range m.Path().Segments() {
			n = n.child(seg)
		}
		n.mocks = append(n.mocks, m)
	}
	return root
}

// child returns the child of n for seg, creating it. Only build calls it,
// on nodes that are not published yet.
func (n *node) child(seg mock.Segment) *node {
	if seg.IsParam() {
		if n.param == nil {
			n.param = &node{}
		}
		return n.param
	}
	if n.static == nil {
		n.static = make(map[string]*node)
	}
	c := n.static[seg.Static]
	if c == nil {
		c = &node{}
		n.static[seg.Static] = c
	}
	return c
}

// Candidates appends to dst every indexed mock of the namespace and method
// whose path shape matches segments, following both the static and the
// parameter branch at every depth, and returns dst. A parameter never
// matches an empty segment. Expiry and criteria are left to mock.Select.
func (x *Index) Candidates(ns mock.Namespace, method mock.Method, segments []string, dst []*mock.Mock) []*mock.Mock {
	root := x.current.Load().tries[key{ns: ns, method: method}]
	if root == nil {
		return dst
	}
	return root.collect(segments, dst)
}

func (n *node) collect(segments []string, dst []*mock.Mock) []*mock.Mock {
	if len(segments) == 0 {
		return append(dst, n.mocks...)
	}
	seg, rest := segments[0], segments[1:]
	if c := n.static[seg]; c != nil {
		dst = c.collect(rest, dst)
	}
	if n.param != nil && seg != "" {
		dst = n.param.collect(rest, dst)
	}
	return dst
}
