package template

import (
	"errors"
	"strconv"
)

// ErrRenderFailed is matched, with errors.Is, by every *RenderError.
var ErrRenderFailed = errors.New("render failed")

// RenderReason says why a rendering failed.
type RenderReason uint8

// The render failure reasons.
const (
	// ReasonMissing: the request does not carry the value.
	ReasonMissing RenderReason = iota + 1
	// ReasonConversion: the value cannot be converted by the type filter.
	ReasonConversion
	// ReasonForbiddenChar: a value inserted into a header holds CR, LF or
	// NUL.
	ReasonForbiddenChar
	// ReasonTooLarge: the rendered response would exceed the maximum
	// rendered size.
	ReasonTooLarge
)

// RenderError is a rendering failure. Its message names the placeholder and,
// for ReasonTooLarge, the maximum; it never contains the request value,
// which may hold secrets.
type RenderError struct {
	Reason RenderReason
	// Source, Name and Filter identify the failing placeholder; they are
	// zero for ReasonTooLarge.
	Source Source
	Name   string
	Filter Filter
	// Target is "body" or the name of the response header being rendered,
	// or "" when unknown.
	Target string
	// MaxRendered is the maximum rendered size, set for ReasonTooLarge.
	MaxRendered int
}

// Error describes the failure.
func (e *RenderError) Error() string {
	msg := "render failed: "
	if e.Target != "" {
		if e.Target == "body" {
			msg += "body: "
		} else {
			msg += "header " + e.Target + ": "
		}
	}
	ref := e.Source.String() + "." + e.Name
	switch e.Reason {
	case ReasonMissing:
		return msg + ref + " is missing from the request"
	case ReasonConversion:
		return msg + ref + " is not a valid " + e.Filter.String()
	case ReasonForbiddenChar:
		return msg + ref + " contains a forbidden character (CR, LF or NUL)"
	case ReasonTooLarge:
		return msg + "the rendered response exceeds the maximum rendered size of " + strconv.Itoa(e.MaxRendered) + " bytes"
	default:
		return msg + ref
	}
}

// Is reports whether target is ErrRenderFailed.
func (e *RenderError) Is(target error) bool { return target == ErrRenderFailed }
