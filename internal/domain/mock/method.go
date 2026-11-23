package mock

import "strings"

// Method is an HTTP method accepted for a mock, always in upper case.
type Method string

// The methods a mock may declare.
const (
	MethodGet     Method = "GET"
	MethodHead    Method = "HEAD"
	MethodPost    Method = "POST"
	MethodPut     Method = "PUT"
	MethodPatch   Method = "PATCH"
	MethodDelete  Method = "DELETE"
	MethodOptions Method = "OPTIONS"
)

// ParseMethod accepts one of the supported methods in any letter case and
// returns it in upper case. On failure it returns a FieldError on the method
// field.
func ParseMethod(s string) (Method, *FieldError) {
	switch m := Method(strings.ToUpper(s)); m {
	case MethodGet, MethodHead, MethodPost, MethodPut, MethodPatch, MethodDelete, MethodOptions:
		return m, nil
	}
	if s == "" {
		return "", &FieldError{Field: "method", Reason: "is required"}
	}
	return "", &FieldError{
		Field:  "method",
		Reason: "must be one of GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS",
	}
}
