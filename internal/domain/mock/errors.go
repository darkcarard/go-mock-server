// Package mock holds the mock domain model: the mock entity, its value
// objects, its signature, the registration rules and the match precedence.
//
// The package uses only the standard library and never imports a transport
// package or an adapter.
package mock

import (
	"errors"
	"strings"
)

// Sentinel errors of the mock domain. Inbound adapters map them to transport
// status codes; callers inspect them with errors.Is.
var (
	// ErrInvalidMock reports a definition that breaks a validation rule.
	ErrInvalidMock = errors.New("invalid mock")
	// ErrMockAlreadyExists reports a registration whose signature equals the
	// signature of an active mock.
	ErrMockAlreadyExists = errors.New("mock already exists")
	// ErrMockAmbiguous reports a registration that would let a single request
	// match two mocks with equal precedence.
	ErrMockAmbiguous = errors.New("mock is ambiguous")
)

// FieldError is one validation failure. Field is the name of the offending
// field as the user wrote it (for example "namespace" or "headers[X-Env]").
type FieldError struct {
	Field  string
	Reason string
}

// Error implements error.
func (e FieldError) Error() string {
	return e.Field + ": " + e.Reason
}

// ValidationError carries every validation failure of a definition, in the
// order in which the rules were evaluated. It matches ErrInvalidMock.
type ValidationError struct {
	Fields []FieldError
}

// Error implements error.
func (e *ValidationError) Error() string {
	var b strings.Builder
	b.WriteString(ErrInvalidMock.Error())
	for i, f := range e.Fields {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		b.WriteString(f.Error())
	}
	return b.String()
}

// Is reports whether target is ErrInvalidMock.
func (e *ValidationError) Is(target error) bool {
	return target == ErrInvalidMock
}

// validationError returns nil when fields is empty, and a *ValidationError
// holding a copy of fields otherwise.
func validationError(fields []FieldError) error {
	if len(fields) == 0 {
		return nil
	}
	return &ValidationError{Fields: append([]FieldError(nil), fields...)}
}

// ConflictError reports a registration that conflicts with an active mock.
// Kind is ErrMockAlreadyExists or ErrMockAmbiguous; ConflictingID is the ID
// of the active mock it conflicts with.
type ConflictError struct {
	Kind          error
	ConflictingID ID
}

// Error implements error. A nil Kind is reported as a generic conflict
// instead of panicking.
func (e *ConflictError) Error() string {
	kind := "mock conflict"
	if e.Kind != nil {
		kind = e.Kind.Error()
	}
	return kind + ": conflicts with mock " + string(e.ConflictingID)
}

// Unwrap returns Kind, so that errors.Is(err, ErrMockAlreadyExists) and
// errors.Is(err, ErrMockAmbiguous) work.
func (e *ConflictError) Unwrap() error {
	return e.Kind
}
