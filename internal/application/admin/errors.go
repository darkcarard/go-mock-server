// Package admin holds the Admin API use cases: create, read, update, delete,
// lock, unlock, restore, list and bulk-delete mocks. It applies the domain
// rules and the authorization policy, and depends on driven ports only.
package admin

import "errors"

// ErrInvalidQuery reports a list or bulk-delete parameter whose value cannot
// be accepted. Inbound adapters map it to 400 invalid_query.
var ErrInvalidQuery = errors.New("invalid query")

// QueryError names the rejected query parameter and why it was rejected. It
// matches ErrInvalidQuery. Reason never echoes secrets; it may quote the
// rejected value only where the parameter is not sensitive.
type QueryError struct {
	// Param is the query parameter as the client wrote it, e.g. "limit".
	Param string
	// Reason says what is wrong with the value.
	Reason string
}

// Error implements error.
func (e *QueryError) Error() string {
	return ErrInvalidQuery.Error() + ": " + e.Param + ": " + e.Reason
}

// Is reports whether target is ErrInvalidQuery.
func (e *QueryError) Is(target error) bool { return target == ErrInvalidQuery }
