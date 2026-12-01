// Package embedded is the embedded storage adapter: a ports.MockRepository
// over a single bbolt file in the data directory, with every stored mock
// held in a memory cache that serves the reads (embedded-storage ADR-001,
// ADR-002).
package embedded

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// formatVersion is the storage format version this server writes
// (embedded-storage/ADR-004). Version 2 adds the optional auth member
// (data-plane-auth ADR-004).
const formatVersion = 2

// readableVersions are the storage format versions this server reads.
// Version 1 records are version 2 records without auth, so they need no
// migration; Open only raises the marker (data-plane-auth ADR-004).
var readableVersions = []int{1, 2}

// record is the JSON form of a mock.Snapshot. Required members are pointers
// so that a missing one is told apart from a zero value; optional members
// are absent or null when unset.
type record struct {
	ID         *string           `json:"id"`
	Owner      *string           `json:"owner"`
	Locked     *bool             `json:"locked"`
	CreatedAt  *time.Time        `json:"created_at"`
	UpdatedAt  *time.Time        `json:"updated_at"`
	Definition *recordDefinition `json:"definition"`
	Deletion   *recordDeletion   `json:"deletion,omitzero"`
}

type recordDefinition struct {
	Namespace       *string         `json:"namespace"`
	Method          *string         `json:"method"`
	Path            *string         `json:"path"`
	Headers         []recordPair    `json:"headers"`
	Query           []recordPair    `json:"query"`
	StatusCode      *int            `json:"status_code"`
	ResponseHeaders []recordPair    `json:"response_headers"`
	BodyKind        *recordBodyKind `json:"body_kind"`
	Body            []byte          `json:"body"`
	DelayMs         *int64          `json:"delay_ms"`
	MinDelayMs      *int64          `json:"min_delay_ms"`
	MaxDelayMs      *int64          `json:"max_delay_ms"`
	TTLSeconds      *int64          `json:"ttl_seconds"`
	Auth            *recordAuth     `json:"auth,omitzero"`
}

// recordAuth is the stored auth block of a protected mock
// (data-plane-auth FR-001).
type recordAuth struct {
	Scheme       *string         `json:"scheme"`
	Header       *string         `json:"header,omitzero"`
	Credentials  []string        `json:"credentials"`
	Unauthorized *recordResponse `json:"unauthorized,omitzero"`
}

// recordResponse is a stored response: the custom rejection of an auth
// block.
type recordResponse struct {
	StatusCode      *int            `json:"status_code"`
	ResponseHeaders []recordPair    `json:"response_headers"`
	BodyKind        *recordBodyKind `json:"body_kind"`
	Body            []byte          `json:"body"`
}

type recordPair struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type recordDeletion struct {
	At      *time.Time `json:"at"`
	By      *string    `json:"by"`
	PurgeAt *time.Time `json:"purge_at"`
}

// recordBodyKind stores a mock.BodyKind by name, so the file does not
// depend on the order of the Go constants.
type recordBodyKind string

var bodyKinds = map[mock.BodyKind]recordBodyKind{
	mock.BodyNone: "none",
	mock.BodyJSON: "json",
	mock.BodyText: "text",
}

// errMissing reports a required member that a record lacks.
var errMissing = errors.New("missing member")

// encodeRecord returns the JSON record of s. Times are written in UTC.
func encodeRecord(s mock.Snapshot) ([]byte, error) {
	kind, ok := bodyKinds[s.Definition.BodyKind]
	if !ok {
		return nil, fmt.Errorf("encoding mock %s: unknown body kind %d", s.ID, s.Definition.BodyKind)
	}
	d := s.Definition
	id, owner := string(s.ID), string(s.Owner)
	created, updated := s.CreatedAt.UTC(), s.UpdatedAt.UTC()
	r := record{
		ID:        &id,
		Owner:     &owner,
		Locked:    &s.Locked,
		CreatedAt: &created,
		UpdatedAt: &updated,
		Definition: &recordDefinition{
			Namespace:       d.Namespace,
			Method:          &d.Method,
			Path:            &d.Path,
			Headers:         pairsOf(d.Headers, func(c mock.Criterion) recordPair { return recordPair(c) }),
			Query:           pairsOf(d.Query, func(c mock.Criterion) recordPair { return recordPair(c) }),
			StatusCode:      &d.StatusCode,
			ResponseHeaders: pairsOf(d.ResponseHeaders, func(h mock.Header) recordPair { return recordPair(h) }),
			BodyKind:        &kind,
			Body:            d.Body,
			DelayMs:         d.DelayMs,
			MinDelayMs:      d.MinDelayMs,
			MaxDelayMs:      d.MaxDelayMs,
			TTLSeconds:      d.TTLSeconds,
		},
	}
	if a := d.Auth; a != nil {
		ra, err := encodeAuth(s.ID, a)
		if err != nil {
			return nil, err
		}
		r.Definition.Auth = ra
	}
	if del := s.Deletion; del != nil {
		at, purgeAt, by := del.At.UTC(), del.PurgeAt.UTC(), string(del.By)
		r.Deletion = &recordDeletion{At: &at, By: &by, PurgeAt: &purgeAt}
	}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encoding mock %s: %w", s.ID, err)
	}
	return data, nil
}

// decodeRecord parses a JSON record into a snapshot. Unknown or duplicate
// members, a missing required member, a wrong type, an invalid time and an
// unknown body kind are errors. It does not validate the snapshot itself:
// mock.FromSnapshot does.
func decodeRecord(data []byte) (mock.Snapshot, error) {
	var r record
	if err := json.Unmarshal(data, &r, json.RejectUnknownMembers(true)); err != nil {
		return mock.Snapshot{}, err
	}
	if err := r.check(); err != nil {
		return mock.Snapshot{}, err
	}
	d := r.Definition
	kind, err := d.BodyKind.parse()
	if err != nil {
		return mock.Snapshot{}, err
	}
	s := mock.Snapshot{
		ID:        mock.ID(*r.ID),
		Owner:     mock.OwnerID(*r.Owner),
		Locked:    *r.Locked,
		CreatedAt: *r.CreatedAt,
		UpdatedAt: *r.UpdatedAt,
		Definition: mock.Definition{
			Namespace:       d.Namespace,
			Method:          *d.Method,
			Path:            *d.Path,
			Headers:         pairsOf(d.Headers, func(p recordPair) mock.Criterion { return mock.Criterion(p) }),
			Query:           pairsOf(d.Query, func(p recordPair) mock.Criterion { return mock.Criterion(p) }),
			StatusCode:      *d.StatusCode,
			ResponseHeaders: pairsOf(d.ResponseHeaders, func(p recordPair) mock.Header { return mock.Header(p) }),
			BodyKind:        kind,
			Body:            emptyAsNil(d.Body),
			DelayMs:         d.DelayMs,
			MinDelayMs:      d.MinDelayMs,
			MaxDelayMs:      d.MaxDelayMs,
			TTLSeconds:      d.TTLSeconds,
		},
	}
	if a := d.Auth; a != nil {
		ad, err := a.decode()
		if err != nil {
			return mock.Snapshot{}, err
		}
		s.Definition.Auth = ad
	}
	if del := r.Deletion; del != nil {
		s.Deletion = &mock.Deletion{At: *del.At, By: mock.OwnerID(*del.By), PurgeAt: *del.PurgeAt}
	}
	return s, nil
}

// encodeAuth returns the stored form of an auth block.
func encodeAuth(id mock.ID, a *mock.AuthDefinition) (*recordAuth, error) {
	scheme := a.Scheme
	ra := &recordAuth{Scheme: &scheme, Header: a.Header, Credentials: a.Credentials}
	if u := a.Unauthorized; u != nil {
		kind, ok := bodyKinds[u.BodyKind]
		if !ok {
			return nil, fmt.Errorf("encoding mock %s: unknown body kind %d", id, u.BodyKind)
		}
		status := u.StatusCode
		ra.Unauthorized = &recordResponse{
			StatusCode:      &status,
			ResponseHeaders: pairsOf(u.Headers, func(h mock.Header) recordPair { return recordPair(h) }),
			BodyKind:        &kind,
			Body:            u.Body,
		}
	}
	return ra, nil
}

// decode returns the auth block of a stored record.
func (a *recordAuth) decode() (*mock.AuthDefinition, error) {
	def := &mock.AuthDefinition{Scheme: *a.Scheme, Header: a.Header, Credentials: a.Credentials}
	if u := a.Unauthorized; u != nil {
		kind, err := u.BodyKind.parse()
		if err != nil {
			return nil, err
		}
		def.Unauthorized = &mock.ResponseDefinition{
			StatusCode: *u.StatusCode,
			Headers:    pairsOf(u.ResponseHeaders, func(p recordPair) mock.Header { return mock.Header(p) }),
			BodyKind:   kind,
			Body:       emptyAsNil(u.Body),
		}
	}
	return def, nil
}

// check reports the first required member the record lacks.
func (r *record) check() error {
	missing := func(name string) error { return fmt.Errorf("%w %q", errMissing, name) }
	switch {
	case r.ID == nil:
		return missing("id")
	case r.Owner == nil:
		return missing("owner")
	case r.Locked == nil:
		return missing("locked")
	case r.CreatedAt == nil:
		return missing("created_at")
	case r.UpdatedAt == nil:
		return missing("updated_at")
	case r.Definition == nil:
		return missing("definition")
	}
	d := r.Definition
	switch {
	case d.Namespace == nil:
		return missing("definition.namespace")
	case d.Method == nil:
		return missing("definition.method")
	case d.Path == nil:
		return missing("definition.path")
	case d.StatusCode == nil:
		return missing("definition.status_code")
	case d.BodyKind == nil:
		return missing("definition.body_kind")
	}
	if a := d.Auth; a != nil {
		switch {
		case a.Scheme == nil:
			return missing("definition.auth.scheme")
		case a.Unauthorized != nil && a.Unauthorized.StatusCode == nil:
			return missing("definition.auth.unauthorized.status_code")
		case a.Unauthorized != nil && a.Unauthorized.BodyKind == nil:
			return missing("definition.auth.unauthorized.body_kind")
		}
	}
	if del := r.Deletion; del != nil {
		switch {
		case del.At == nil:
			return missing("deletion.at")
		case del.By == nil:
			return missing("deletion.by")
		case del.PurgeAt == nil:
			return missing("deletion.purge_at")
		}
	}
	return nil
}

// parse returns the body kind named by k.
func (k *recordBodyKind) parse() (mock.BodyKind, error) {
	for kind, name := range bodyKinds {
		if name == *k {
			return kind, nil
		}
	}
	return 0, fmt.Errorf("unknown body kind %q", string(*k))
}

// pairsOf converts a list of name-value pairs; an empty list becomes nil,
// as the domain accessors return it.
func pairsOf[From, To any](in []From, conv func(From) To) []To {
	if len(in) == 0 {
		return nil
	}
	out := make([]To, len(in))
	for i, v := range in {
		out[i] = conv(v)
	}
	return out
}

func emptyAsNil(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}
