package embedded

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Errors of the embedded store. Open and Load wrap them with the data
// directory, so callers inspect them with errors.Is and errors.As.
var (
	// ErrInUse reports a data directory whose store another process (or
	// another Open in this process) holds (embedded-storage FR-005).
	ErrInUse = errors.New("data directory is in use by another mockserver process")
	// ErrUnreadable reports stored data that cannot be read: a damaged
	// file, a missing bucket or a record that does not decode or rebuild
	// (embedded-storage FR-006). Nothing is written when it is returned.
	ErrUnreadable = errors.New("stored data cannot be read")
)

// UnsupportedVersionError reports a storage format version this server
// cannot read (embedded-storage FR-006, ADR-004).
type UnsupportedVersionError struct {
	// Found is the version as stored.
	Found string
	// Supported lists the versions this server reads.
	Supported []int
}

// Error implements error.
func (e *UnsupportedVersionError) Error() string {
	vs := make([]string, len(e.Supported))
	for i, v := range e.Supported {
		vs[i] = strconv.Itoa(v)
	}
	return fmt.Sprintf("storage format version %s is not supported (supported: %s)", e.Found, strings.Join(vs, ", "))
}

// UnreadableError reports a stored record that cannot be decoded or rebuilt.
// ID is the record's key as stored. It matches ErrUnreadable.
type UnreadableError struct {
	ID  string
	Err error
}

// Error implements error.
func (e *UnreadableError) Error() string {
	return fmt.Sprintf("%s: mock %s: %v", ErrUnreadable, strconv.Quote(e.ID), e.Err)
}

// Is reports whether target is ErrUnreadable.
func (e *UnreadableError) Is(target error) bool { return target == ErrUnreadable }

// Unwrap returns the decoding or validation error.
func (e *UnreadableError) Unwrap() error { return e.Err }
