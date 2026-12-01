// Package template compiles mock response templates once, when a mock is
// registered, and renders them for each request.
//
// A template is plain text with placeholders such as {{path.id}},
// {{query.n | int}} or {{header.X-Request-Id | default:'none'}}. There are
// no expressions: a placeholder names one request value, an optional literal
// default used when a query or header value is missing, and at most one type
// filter, in that order:
//
//	{{ source.name [| default:'literal'] [| int|float|bool] }}
//
// The package depends on the standard library only and knows nothing about
// mocks or transports; request values arrive through the Values interface.
package template

// Source is where a placeholder's value comes from.
type Source uint8

// The placeholder sources.
const (
	// SourcePath is a path parameter of the matched mock path.
	SourcePath Source = iota + 1
	// SourceQuery is the first value of a query parameter, by exact name.
	SourceQuery
	// SourceHeader is the first value of a request header, by name compared
	// case-insensitively.
	SourceHeader
)

// String returns the source as written in a placeholder.
func (s Source) String() string {
	switch s {
	case SourcePath:
		return "path"
	case SourceQuery:
		return "query"
	case SourceHeader:
		return "header"
	default:
		return "unknown"
	}
}

// Filter is a placeholder's type filter.
type Filter uint8

// The type filters.
const (
	// FilterNone inserts the value as text.
	FilterNone Filter = iota
	// FilterInt renders the value as a JSON integer.
	FilterInt
	// FilterFloat renders the value as a JSON number.
	FilterFloat
	// FilterBool renders the value as a JSON boolean.
	FilterBool
)

// String returns the filter as written in a placeholder, or "" for
// FilterNone.
func (f Filter) String() string {
	switch f {
	case FilterInt:
		return "int"
	case FilterFloat:
		return "float"
	case FilterBool:
		return "bool"
	default:
		return ""
	}
}

// emitContext says how a placeholder's value is written to the output.
type emitContext uint8

const (
	// ctxText writes the value unchanged (text bodies).
	ctxText emitContext = iota
	// ctxJSONString writes the value escaped as JSON string content.
	ctxJSONString
	// ctxJSONValue writes the converted value as a bare JSON number or
	// boolean, replacing the whole string token.
	ctxJSONValue
	// ctxHeader writes the value unchanged but rejects CR, LF and NUL.
	ctxHeader
)

// part is one piece of a compiled template: a literal, or a placeholder when
// ph is not nil.
type part struct {
	// literal is written verbatim; it is already JSON-encoded where the
	// context needs it.
	literal string
	ph      *placeholder
}

// placeholder is a parsed {{source.name | default:'x' | filter}} reference.
type placeholder struct {
	source Source
	// name is the name as written, used in errors.
	name string
	// lookup is the name used to read the value: lower-cased for headers.
	lookup string
	filter Filter
	// def is the default literal, without quotes, used when the request
	// does not carry the value; it is meaningful only when hasDefault is
	// true. Compilation guarantees that it converts under filter and, in a
	// header value, holds no CR, LF or NUL (ADR-003).
	def        string
	hasDefault bool
	ctx        emitContext
}

// Template is a compiled template. It is immutable after compilation and
// safe for concurrent use.
type Template struct {
	parts []part
	// literalSize is the number of bytes of all literals.
	literalSize int
	// static is the whole output when the template has no placeholders.
	static   string
	isStatic bool
}

// Values gives access to the request values a template reads. The Data Plane
// implements it over the matched path parameters and the request.
type Values interface {
	// PathParam returns the value of the matched path parameter name.
	PathParam(name string) (string, bool)
	// FirstQuery returns the first value of the query parameter name,
	// compared case-sensitively.
	FirstQuery(name string) (string, bool)
	// FirstHeader returns the first value of the header whose lower-cased
	// name is lowerName.
	FirstHeader(lowerName string) (string, bool)
}

// Problem is one registration-time template error.
type Problem struct {
	// Placeholder is the faulty placeholder, braces included, or "" when the
	// problem is not about one placeholder.
	Placeholder string
	// Reason describes the problem.
	Reason string
}

// String returns the problem as one line, naming the placeholder when there
// is one.
func (p Problem) String() string {
	if p.Placeholder == "" {
		return p.Reason
	}
	return p.Placeholder + ": " + p.Reason
}
