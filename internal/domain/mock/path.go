package mock

import "strings"

// Segment is one segment of a path template: either static text or a
// parameter that captures a whole request segment. Exactly one of Static and
// Param is set.
type Segment struct {
	Static string
	Param  string
}

// IsParam reports whether the segment is a parameter.
func (s Segment) IsParam() bool { return s.Param != "" }

// ReservedPrefix is the path prefix of server endpoints on the Data Plane
// (mock-engine FR-012). No mock path may be under it.
const ReservedPrefix = "/_mockserver"

// reservedSegment is ReservedPrefix as a single path segment.
const reservedSegment = "_mockserver"

// IsReservedSegment reports whether first, the first segment of a
// normalized path (percent-decoded for a request path), puts the path under
// ReservedPrefix.
func IsReservedSegment(first string) bool { return first == reservedSegment }

// Params holds the values of path parameters captured by a match, keyed by
// parameter name.
type Params map[string]string

// PathTemplate is a validated, normalized mock path such as
// /api/v1/user/{user_id}. The zero value is the root path "/".
type PathTemplate struct {
	normalized string
	segments   []Segment
	shape      string
	params     []string
}

// ParsePath validates and normalizes a mock path. The path must start with
// '/', must not contain '?' or '#', and every segment containing '{' or '}'
// must be exactly {name}, where name is a letter or '_' followed by letters,
// digits or '_', unique within the path. Repeated '/' are collapsed and a
// trailing '/' is removed, except for the root path. Letter case is kept.
// A path whose first segment is _mockserver is under ReservedPrefix and is
// rejected (mock-engine FR-012, ADR-009).
// On failure it returns a FieldError on the path field.
func ParsePath(s string) (PathTemplate, *FieldError) {
	if s == "" {
		return PathTemplate{}, pathError("is required")
	}
	if s[0] != '/' {
		return PathTemplate{}, pathError("must start with '/'")
	}
	if strings.ContainsAny(s, "?#") {
		return PathTemplate{}, pathError("must not contain a query string or a fragment")
	}

	parts := splitPath(s)
	segments := make([]Segment, 0, len(parts))
	var params []string
	for _, p := range parts {
		if !strings.ContainsAny(p, "{}") {
			segments = append(segments, Segment{Static: p})
			continue
		}
		if len(p) < 2 || p[0] != '{' || p[len(p)-1] != '}' {
			return PathTemplate{}, pathError("a parameter must fill its whole segment, as in /users/{id}: " + p)
		}
		name := p[1 : len(p)-1]
		if !isValidParamName(name) {
			return PathTemplate{}, pathError("invalid parameter name " + p + ": use a letter or '_' followed by letters, digits or '_'")
		}
		for _, existing := range params {
			if existing == name {
				return PathTemplate{}, pathError("repeated parameter name " + p)
			}
		}
		params = append(params, name)
		segments = append(segments, Segment{Param: name})
	}
	if len(segments) > 0 && !segments[0].IsParam() && IsReservedSegment(segments[0].Static) {
		return PathTemplate{}, pathError("is reserved for server endpoints: " + ReservedPrefix)
	}

	return PathTemplate{
		normalized: joinSegments(segments, false),
		segments:   segments,
		shape:      joinSegments(segments, true),
		params:     params,
	}, nil
}

// NormalizeRequestPath applies the mock path normalization to a request path
// and returns its segments: repeated '/' are collapsed and a trailing '/' is
// dropped, so no segment is empty. The root path yields no segments.
// Percent-decoding each segment is the caller's job, after splitting.
func NormalizeRequestPath(p string) []string {
	return splitPath(p)
}

// String returns the normalized path, for example /api/v1/user/{user_id}.
func (t PathTemplate) String() string {
	if t.normalized == "" {
		return "/"
	}
	return t.normalized
}

// Shape returns the normalized path with every parameter written as {}, so
// that /users/{id} and /users/{user_id} have the same shape /users/{}.
func (t PathTemplate) Shape() string {
	if t.shape == "" {
		return "/"
	}
	return t.shape
}

// Segments returns a copy of the template's segments.
func (t PathTemplate) Segments() []Segment {
	return append([]Segment(nil), t.segments...)
}

// ParamNames returns a copy of the parameter names, in path order.
func (t PathTemplate) ParamNames() []string {
	return append([]string(nil), t.params...)
}

// Match reports whether the request segments match the template and, if so,
// returns the captured parameters (nil when the template has none). Static
// segments compare case-sensitively; a parameter never matches an empty
// segment.
func (t PathTemplate) Match(segments []string) (Params, bool) {
	if len(segments) != len(t.segments) {
		return nil, false
	}
	for i, s := range t.segments {
		if s.IsParam() {
			if segments[i] == "" {
				return nil, false
			}
			continue
		}
		if segments[i] != s.Static {
			return nil, false
		}
	}
	if len(t.params) == 0 {
		return nil, true
	}
	params := make(Params, len(t.params))
	for i, s := range t.segments {
		if s.IsParam() {
			params[s.Param] = segments[i]
		}
	}
	return params, true
}

func pathError(reason string) *FieldError {
	return &FieldError{Field: "path", Reason: reason}
}

// splitPath splits p on '/' and drops empty parts.
func splitPath(p string) []string {
	parts := strings.Split(p, "/")
	out := parts[:0]
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func joinSegments(segments []Segment, shape bool) string {
	if len(segments) == 0 {
		return "/"
	}
	var b strings.Builder
	for _, s := range segments {
		b.WriteByte('/')
		switch {
		case !s.IsParam():
			b.WriteString(s.Static)
		case shape:
			b.WriteString("{}")
		default:
			b.WriteString("{" + s.Param + "}")
		}
	}
	return b.String()
}

func isValidParamName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
		if letter || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}
