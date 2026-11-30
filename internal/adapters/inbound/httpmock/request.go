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

// requestSegments returns the request path as matching sees it: the escaped
// path split and normalized by mock.NormalizeRequestPath, then each segment
// percent-decoded, so an encoded '/' stays inside its segment (FR-004,
// mock-domain/ADR-008). net/http already rejects malformed escapes with
// 400; should one get through, the segment is kept undecoded. It also
// returns the display path: the normalized path, still escaped, without the
// query string, as the no-match response and the access log show it
// (FR-008, FR-015). The path is normalized once per request.
func requestSegments(r *http.Request) (segments []string, display string) {
	segments = mock.NormalizeRequestPath(r.URL.EscapedPath())
	display = "/" + strings.Join(segments, "/")
	for i, s := range segments {
		if decoded, err := url.PathUnescape(s); err == nil {
			segments[i] = decoded
		}
	}
	return segments, display
}

// requestNamespace returns the namespace named by the first X-Mock-Namespace
// header, mock.DefaultNamespace when there is none, or the field error of an
// invalid value, including an empty one (FR-003).
func requestNamespace(r *http.Request) (mock.Namespace, *mock.FieldError) {
	values := r.Header.Values(HeaderNamespace)
	if len(values) == 0 {
		return mock.DefaultNamespace, nil
	}
	return mock.ParseNamespace(&values[0])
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
