package httpmock

import (
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// HeaderNamespace selects the namespace of a Data Plane request (FR-003).
const HeaderNamespace = "X-Mock-Namespace"

// namespacePrefixSegment is the segment after the reserved prefix that
// starts a namespace prefix, /_mockserver/ns/<namespace> (FR-016).
const namespacePrefixSegment = "ns"

// requestRoute is a Data Plane request path as routing and matching see it.
type requestRoute struct {
	// prefixed reports whether the path starts with the namespace prefix
	// /_mockserver/ns (FR-016).
	prefixed bool
	// prefixName is the percent-decoded segment after /_mockserver/ns, empty
	// when the path ends there. It is not validated.
	prefixName string
	// segments are the normalized, percent-decoded segments to match: the
	// whole path, or the rest after the namespace prefix.
	segments []string
	// display is the matched path, normalized, still escaped, without the
	// query string, as the no-match response and the access log show it
	// (FR-008, FR-015); "/" when there are no segments.
	display string
}

// routeRequest splits the escaped request path with
// mock.NormalizeRequestPath and percent-decodes each segment, so an encoded
// '/' stays inside its segment (FR-004, mock-domain/ADR-008). net/http
// already rejects malformed escapes with 400; should one get through, the
// segment is kept undecoded. A path whose first two decoded segments are
// _mockserver and ns carries the namespace prefix: the next segment names
// the namespace and the rest is the path to match (FR-016, ADR-011). The
// prefix is recognized once, so a rest under /_mockserver is matched as a
// mock path, never routed to a server endpoint (AC-063). The path is
// normalized once per request.
func routeRequest(r *http.Request) requestRoute {
	segments := mock.NormalizeRequestPath(r.URL.EscapedPath())
	var route requestRoute
	if len(segments) >= 2 && mock.IsReservedSegment(unescapeSegment(segments[0])) &&
		unescapeSegment(segments[1]) == namespacePrefixSegment {
		route.prefixed = true
		segments = segments[2:]
		if len(segments) > 0 {
			route.prefixName = unescapeSegment(segments[0])
			segments = segments[1:]
		}
	}
	route.display = "/" + strings.Join(segments, "/")
	for i, s := range segments {
		segments[i] = unescapeSegment(s)
	}
	route.segments = segments
	return route
}

// unescapeSegment percent-decodes one path segment, or returns it unchanged
// when its escapes are malformed.
func unescapeSegment(s string) string {
	if decoded, err := url.PathUnescape(s); err == nil {
		return decoded
	}
	return s
}

// requestNamespace returns the namespace named by the first X-Mock-Namespace
// header, mock.DefaultNamespace when there is none, or the field error of an
// invalid value, including an empty one (FR-003). present reports whether
// the request carries the header at all.
func requestNamespace(r *http.Request) (ns mock.Namespace, present bool, ferr *mock.FieldError) {
	values := r.Header.Values(HeaderNamespace)
	if len(values) == 0 {
		return mock.DefaultNamespace, false, nil
	}
	ns, ferr = mock.ParseNamespace(&values[0])
	return ns, true, ferr
}

// requestAttrs exposes a request's first header and query values to match
// criteria and templates, verbatim, with no trimming (FR-006). The query is
// parsed once, on first use. It is used by one request at a time.
type requestAttrs struct {
	header   http.Header
	rawQuery string
	query    url.Values
	parsed   bool
}

var _ mock.RequestAttributes = (*requestAttrs)(nil)

func newRequestAttrs(r *http.Request) *requestAttrs {
	return &requestAttrs{header: r.Header, rawQuery: r.URL.RawQuery}
}

// FirstHeader returns the first value of the header whose lower-cased name
// is lowerName. net/http stores header names in canonical form, so the name
// is canonicalized before the lookup.
func (a *requestAttrs) FirstHeader(lowerName string) (string, bool) {
	values := a.header[textproto.CanonicalMIMEHeaderKey(lowerName)]
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}

// FirstQuery returns the first value of the query parameter name, compared
// case-sensitively. '+' and percent escapes are decoded as in any query
// string; pairs the parser rejects are skipped.
func (a *requestAttrs) FirstQuery(name string) (string, bool) {
	if !a.parsed {
		a.query, _ = url.ParseQuery(a.rawQuery)
		a.parsed = true
	}
	values := a.query[name]
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}
