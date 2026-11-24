// Package auth holds the Admin authentication and authorization model:
// roles, identities, the keyring of configured API keys and the policy that
// decides who may read, change, lock or delete a mock.
//
// The package uses only the standard library and never imports a transport
// package or an adapter.
package auth

import (
	"errors"
	"strconv"
	"strings"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Sentinel errors of the auth domain. Inbound adapters map them to transport
// status codes; callers inspect them with errors.Is.
var (
	// ErrUnauthenticated reports a request without a valid API key.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrForbidden reports an authenticated identity that may not perform
	// the operation on the mock.
	ErrForbidden = errors.New("forbidden")
	// ErrMockLocked reports an update or deletion of a locked mock.
	ErrMockLocked = errors.New("mock is locked")
)

// DeniedError reports an authorization rejection on one mock. Kind is
// ErrForbidden or ErrMockLocked; MockID is the mock concerned.
type DeniedError struct {
	Kind   error
	MockID mock.ID
}

// Error implements error. A nil Kind is reported as a generic denial instead
// of panicking.
func (e *DeniedError) Error() string {
	kind := "access denied"
	if e.Kind != nil {
		kind = e.Kind.Error()
	}
	return kind + ": mock " + string(e.MockID)
}

// Unwrap returns Kind, so that errors.Is(err, ErrForbidden) and
// errors.Is(err, ErrMockLocked) work.
func (e *DeniedError) Unwrap() error {
	return e.Kind
}

// EntryProblem is one invalid entry of the API key configuration. Index is
// the zero-based position of the entry, or -1 for a problem with the
// configuration as a whole. Identity is the entry's identity ID, or empty
// when that identity is itself invalid, so that a key pasted into the wrong
// field is never echoed. It never holds a key value.
type EntryProblem struct {
	Index    int
	Identity string
	Reason   string
}

// String renders the problem as `admin_keys[i] (identity "x"): reason`,
// `admin_keys[i]: reason` when Identity is empty, or `admin_keys: reason`
// when Index is -1.
func (p EntryProblem) String() string {
	if p.Index < 0 {
		return "admin_keys: " + p.Reason
	}
	return entryRef(p.Index, p.Identity) + ": " + p.Reason
}

// entryRef names a configuration entry by position, and by identity when
// identity is not empty.
func entryRef(index int, identity string) string {
	ref := "admin_keys[" + strconv.Itoa(index) + "]"
	if identity != "" {
		ref += " (identity " + strconv.Quote(identity) + ")"
	}
	return ref
}

// ConfigError reports an invalid API key configuration with every problem
// found, in input order.
type ConfigError struct {
	Problems []EntryProblem
}

// Error implements error.
func (e *ConfigError) Error() string {
	var b strings.Builder
	b.WriteString("invalid admin key configuration")
	for i, p := range e.Problems {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		b.WriteString(p.String())
	}
	return b.String()
}
