package engine

import (
	"errors"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// ErrNoCustomRejection is returned by RenderRejection for a mock that has
// no unauthorized_response: the caller sends the default rejection
// (data-plane-auth FR-005).
var ErrNoCustomRejection = errors.New("engine: the mock has no custom rejection")

// Authorize reports whether the request may receive m's response
// (data-plane-auth FR-007): always for an unprotected mock, and otherwise
// when attrs carries one of the mock's credentials, compared in constant
// time by the domain (ADR-001, ADR-002). It is checked only on the mock
// Resolve chose, so authentication never changes which mock answers.
func (s *Service) Authorize(m Match, attrs mock.RequestAttributes) bool {
	a, protected := m.Mock.Auth()
	return !protected || a.Accepts(attrs)
}

// RenderRejection renders m's custom rejection, its unauthorized_response,
// exactly as Render renders a response: with the matched path parameters
// and the request's values, within the configured maximum rendered size,
// and with a nil Rendered.Body when the rejection's body has no
// placeholders (data-plane-auth FR-006, ADR-003). A failure is the
// domain's *template.RenderError, unchanged. A mock without a custom
// rejection gets ErrNoCustomRejection.
func (s *Service) RenderRejection(m Match, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error) {
	a, protected := m.Mock.Auth()
	if !protected {
		return mock.Rendered{}, ErrNoCustomRejection
	}
	resp, custom := a.Unauthorized()
	if !custom {
		return mock.Rendered{}, ErrNoCustomRejection
	}
	return s.renderResponse(resp, m.Params, attrs, buf)
}

// renderResponse renders resp with the matched path parameters and the
// request's values, within the configured maximum rendered size: headers
// only when the body is static, so the caller serves the stored body
// without a copy. Render and RenderRejection both use it, so a mock's
// response and its rejection follow one path (data-plane-auth ADR-003).
func (s *Service) renderResponse(resp mock.Response, params mock.Params, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error) {
	v := requestValues{params: params, attrs: attrs}
	if _, static := resp.StaticBody(); static {
		headers, err := resp.RenderHeaders(v, s.cfg.MaxRenderedBytes)
		return mock.Rendered{Headers: headers}, err
	}
	return resp.Render(v, s.cfg.MaxRenderedBytes, buf)
}
