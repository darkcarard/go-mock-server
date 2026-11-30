package mock

import (
	"errors"

	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

// Rendered is a response rendered for one request.
type Rendered struct {
	// Headers are the response headers in declared order, with their values
	// rendered.
	Headers []Header
	// Body is the rendered body, nil when the response has none.
	Body []byte
}

// Render renders the header values, in declared order, then the body, with
// at most maxRendered bytes in total across them (response-templating
// FR-009, FR-011, ADR-005). bodyBuf is reused for the body when it has
// enough capacity.
//
// A failure returns a *template.RenderError (matched by
// errors.Is(err, template.ErrRenderFailed)) whose Target is "body" or the
// header name, and whose MaxRendered, for a size failure, is maxRendered.
func (r Response) Render(v template.Values, maxRendered int, bodyBuf []byte) (Rendered, error) {
	headers, remaining, err := r.renderHeaders(v, maxRendered)
	if err != nil {
		return Rendered{}, err
	}
	out := Rendered{Headers: headers}
	if r.bodyTemplate == nil {
		return out, nil
	}
	body, err := r.bodyTemplate.AppendRender(bodyBuf[:0], v, remaining)
	if err != nil {
		return Rendered{}, withTarget(err, "body", maxRendered)
	}
	out.Body = body
	return out, nil
}

// RenderHeaders renders only the header values, for a response whose body
// is served unchanged from StaticBody, so the body is never copied
// (mock-engine FR-007, response-templating NFR-002). The static body still
// counts against maxRendered, after the headers, exactly as in Render, and
// failures are reported as Render reports them. It must only be called
// when StaticBody reports true; otherwise it fails with ErrNotStatic.
func (r Response) RenderHeaders(v template.Values, maxRendered int) ([]Header, error) {
	static, ok := r.StaticBody()
	if !ok {
		return nil, ErrNotStatic
	}
	headers, remaining, err := r.renderHeaders(v, maxRendered)
	if err != nil {
		return nil, err
	}
	if len(static) > remaining {
		return nil, withTarget(&template.RenderError{Reason: template.ReasonTooLarge}, "body", maxRendered)
	}
	return headers, nil
}

// ErrNotStatic reports a RenderHeaders call on a response whose body has
// placeholders, a caller bug.
var ErrNotStatic = errors.New("response body is not static")

// renderHeaders renders the header values in declared order within
// maxRendered bytes and returns them with the budget left for the body.
func (r Response) renderHeaders(v template.Values, maxRendered int) ([]Header, int, error) {
	headers := make([]Header, len(r.headers))
	remaining := maxRendered
	for i, h := range r.headers {
		value, err := renderHeaderValue(r.headerTemplates[i], v, remaining)
		if err != nil {
			return nil, 0, withTarget(err, h.Name, maxRendered)
		}
		remaining -= len(value)
		headers[i] = Header{Name: h.Name, Value: value}
	}
	return headers, remaining, nil
}

// StaticBody returns the stored body and true when it has no placeholders,
// so the Data Plane can serve it without rendering or copying
// (response-templating NFR-002). It returns "" and true for a response
// without a body.
func (r Response) StaticBody() (string, bool) {
	if r.bodyTemplate == nil {
		return "", true
	}
	return r.bodyTemplate.Static()
}

// renderHeaderValue renders one header value within budget. A static value
// is returned without copying.
func renderHeaderValue(tpl *template.Template, v template.Values, budget int) (string, error) {
	if s, ok := tpl.Static(); ok {
		if len(s) > budget {
			return "", &template.RenderError{Reason: template.ReasonTooLarge}
		}
		return s, nil
	}
	b, err := tpl.AppendRender(nil, v, budget)
	return string(b), err
}

// withTarget sets the target and the overall maximum on a render error.
func withTarget(err error, target string, maxRendered int) error {
	var re *template.RenderError
	if errors.As(err, &re) {
		re.Target = target
		if re.Reason == template.ReasonTooLarge {
			re.MaxRendered = maxRendered
		}
	}
	return err
}
