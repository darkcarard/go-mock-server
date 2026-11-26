package mock

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

// BodyKind says how a response body is interpreted.
type BodyKind int

// The supported body kinds.
const (
	// BodyNone is a response without a body.
	BodyNone BodyKind = iota
	// BodyJSON is a JSON body; it must be valid JSON and defaults to the
	// application/json content type.
	BodyJSON
	// BodyText is a raw text body (plain text, XML, HTML…); it requires an
	// explicit Content-Type response header.
	BodyText
)

// ContentTypeJSON is the content type of a JSON body without an explicit
// Content-Type response header.
const ContentTypeJSON = "application/json"

const (
	minStatusCode = 200
	maxStatusCode = 599
)

// Header is a response header. Repeated names are allowed and the declared
// order is kept.
type Header struct {
	Name  string
	Value string
}

// Response is a validated response specification. The body is stored
// verbatim, already serialized, next to its compiled template.
type Response struct {
	statusCode  int
	headers     []Header
	bodyKind    BodyKind
	body        []byte
	contentType string
	// bodyTemplate is nil when there is no body.
	bodyTemplate *template.Template
	// headerTemplates holds one compiled value per header, in order.
	headerTemplates []*template.Template
}

// ParseResponse validates a response specification and reports every
// failure: a status code outside 200–599, more headers than
// lim.MaxResponseHeaders, a header without a name, a body larger than
// lim.MaxTemplateBytes, an unknown body kind, a body without a kind, invalid
// JSON, a text body without a Content-Type header, and a body on a 204 or
// 304 response. The headers and body are copied.
//
// It also compiles the templates (response-templating FR-008): each header
// value, and the body once it passed the checks above. A template problem
// is reported on "body" or, for a header, on "response_headers[]" with the
// header name in the reason; a placeholder in a header name is rejected
// (FR-009). pathParams are the mock path's parameter names; checkPathParams
// is false when the path is invalid, so references to path parameters are
// not reported a second time.
func ParseResponse(status int, headers []Header, kind BodyKind, body []byte,
	pathParams []string, checkPathParams bool, lim Limits) (Response, []FieldError) {
	var errs []FieldError

	if status < minStatusCode || status > maxStatusCode {
		errs = append(errs, FieldError{Field: "status_code", Reason: "must be between 200 and 599"})
	}

	if len(headers) > lim.MaxResponseHeaders {
		errs = append(errs, FieldError{
			Field:  "response_headers",
			Reason: "declares " + strconv.Itoa(len(headers)) + " headers; the maximum is " + strconv.Itoa(lim.MaxResponseHeaders),
		})
	}
	contentType, hasContentType := "", false
	headerTemplates := make([]*template.Template, len(headers))
	for i, h := range headers {
		if h.Name == "" {
			errs = append(errs, FieldError{Field: "response_headers[]", Reason: "name is required"})
			continue
		}
		if strings.Contains(h.Name, "{{") {
			errs = append(errs, FieldError{Field: "response_headers[]", Reason: "header " + strconv.Quote(h.Name) + ": placeholders are not allowed in header names"})
		}
		tpl, problems := template.CompileHeaderValue(h.Value, pathParams, checkPathParams)
		for _, p := range problems {
			errs = append(errs, FieldError{Field: "response_headers[]", Reason: "header " + strconv.Quote(h.Name) + ": " + p.String()})
		}
		headerTemplates[i] = tpl
		if !hasContentType && strings.EqualFold(h.Name, "Content-Type") {
			contentType, hasContentType = h.Value, true
		}
	}

	bodyErrs := checkBody(status, kind, body, hasContentType, lim)
	errs = append(errs, bodyErrs...)
	var bodyTemplate *template.Template
	if len(bodyErrs) == 0 && kind != BodyNone {
		var problems []template.Problem
		if kind == BodyJSON {
			bodyTemplate, problems = template.CompileJSON(body, pathParams, checkPathParams)
		} else {
			bodyTemplate, problems = template.CompileText(string(body), pathParams, checkPathParams)
		}
		for _, p := range problems {
			errs = append(errs, FieldError{Field: "body", Reason: p.String()})
		}
	}
	if len(errs) > 0 {
		return Response{}, errs
	}

	if !hasContentType && kind == BodyJSON {
		contentType = ContentTypeJSON
	}
	return Response{
		statusCode:  status,
		headers:     slices.Clone(headers),
		bodyKind:    kind,
		body:        slices.Clone(body),
		contentType: contentType,

		bodyTemplate:    bodyTemplate,
		headerTemplates: headerTemplates,
	}, nil
}

// checkBody returns at most one failure on the body field, the first rule
// that the body breaks.
func checkBody(status int, kind BodyKind, body []byte, hasContentType bool, lim Limits) []FieldError {
	fail := func(reason string) []FieldError {
		return []FieldError{{Field: "body", Reason: reason}}
	}
	switch {
	case len(body) > lim.MaxTemplateBytes:
		return fail("is " + strconv.Itoa(len(body)) + " bytes; the maximum is " + strconv.Itoa(lim.MaxTemplateBytes))
	case (status == 204 || status == 304) && len(body) > 0:
		return fail("must be empty for status " + strconv.Itoa(status))
	}
	switch kind {
	case BodyNone:
		if len(body) > 0 {
			return fail("a body requires a body kind, JSON or text")
		}
	case BodyJSON:
		if !json.Valid(body) {
			return fail("must be valid JSON")
		}
	case BodyText:
		if !hasContentType {
			return fail("a text body requires a Content-Type response header")
		}
	default:
		return fail("has an unknown body kind")
	}
	return nil
}

// StatusCode returns the response status code.
func (r Response) StatusCode() int { return r.statusCode }

// Headers returns a copy of the response headers, in declared order.
func (r Response) Headers() []Header { return slices.Clone(r.headers) }

// BodyKind returns how the body is interpreted.
func (r Response) BodyKind() BodyKind { return r.bodyKind }

// Body returns a copy of the serialized body.
func (r Response) Body() []byte { return slices.Clone(r.body) }

// ContentType returns the Content-Type header when one was declared,
// application/json for a JSON body without one, and "" otherwise.
func (r Response) ContentType() string { return r.contentType }
