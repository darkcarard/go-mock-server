package engine

import (
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

// Render renders the response of m for a request whose headers and query
// values attrs exposes, within the configured maximum rendered size. buf is
// reused for the body when it has enough capacity. A failure is the
// *template.RenderError of mock.Response.Render, unchanged (FR-009).
func (s *Service) Render(m Match, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error) {
	return m.Mock.Response().Render(requestValues{params: m.Params, attrs: attrs}, s.cfg.MaxRenderedBytes, buf)
}

// requestValues gives templates the matched path parameters and the
// request's first header and query values.
type requestValues struct {
	params mock.Params
	attrs  mock.RequestAttributes
}

var _ template.Values = requestValues{}

func (v requestValues) PathParam(name string) (string, bool) {
	value, ok := v.params[name]
	return value, ok
}

func (v requestValues) FirstQuery(name string) (string, bool) {
	if v.attrs == nil {
		return "", false
	}
	return v.attrs.FirstQuery(name)
}

func (v requestValues) FirstHeader(lowerName string) (string, bool) {
	if v.attrs == nil {
		return "", false
	}
	return v.attrs.FirstHeader(lowerName)
}
