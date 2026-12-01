package mock

import (
	"bytes"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

func fieldsOf(errs []FieldError) []string {
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		out = append(out, e.Field)
	}
	return out
}

// covers: AC-030
func TestParseResponse_JSONWithLocation_Accepted(t *testing.T) {
	body := []byte(`{"user_id": "{{path.user_id | int}}"}`)
	headers := []Header{{Name: "Location", Value: "/users/1"}}

	r, errs := ParseResponse(201, headers, BodyJSON, body, []string{"user_id"}, true, testLimits)
	if errs != nil {
		t.Fatalf("ParseResponse() errors = %v", errs)
	}
	if r.StatusCode() != 201 || r.BodyKind() != BodyJSON || !bytes.Equal(r.Body(), body) {
		t.Fatalf("ParseResponse() = %+v", r)
	}
	if !reflect.DeepEqual(r.Headers(), headers) {
		t.Fatalf("Headers() = %v, want %v", r.Headers(), headers)
	}
}

// covers: AC-031
func TestParseResponse_StatusOutOfRange_RejectedOnStatusCode(t *testing.T) {
	for _, status := range []int{199, 600, 0, 100, -1} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			_, errs := ParseResponse(status, nil, BodyNone, nil, nil, true, testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"status_code"}) {
				t.Fatalf("ParseResponse(%d) errors = %v, want status_code", status, errs)
			}
		})
	}
	for _, status := range []int{200, 404, 599} {
		if _, errs := ParseResponse(status, nil, BodyNone, nil, nil, true, testLimits); errs != nil {
			t.Fatalf("ParseResponse(%d) errors = %v, want none", status, errs)
		}
	}
}

// covers: AC-032
func TestParseResponse_InvalidJSON_RejectedOnBody(t *testing.T) {
	for _, body := range []string{`{"a":`, `{a: 1}`, ``, `{"a": 1} trailing`} {
		t.Run(body, func(t *testing.T) {
			_, errs := ParseResponse(200, nil, BodyJSON, []byte(body), nil, true, testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
				t.Fatalf("ParseResponse(%q) errors = %v, want body", body, errs)
			}
		})
	}
}

// covers: AC-033
func TestParseResponse_TextWithoutContentType_RejectedOnBody(t *testing.T) {
	_, errs := ParseResponse(200, []Header{{Name: "X-Trace", Value: "1"}}, BodyText, []byte("hello"), nil, true, testLimits)
	if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
		t.Fatalf("ParseResponse() errors = %v, want body", errs)
	}

	r, errs := ParseResponse(200, []Header{{Name: "content-type", Value: "text/xml"}}, BodyText, []byte("<a/>"), nil, true, testLimits)
	if errs != nil || r.ContentType() != "text/xml" {
		t.Fatalf("ParseResponse(text with content-type) = %q, %v; want text/xml, nil", r.ContentType(), errs)
	}
}

// covers: AC-034
func TestParseResponse_JSONContentType_DefaultsOrKeepsDeclared(t *testing.T) {
	r, errs := ParseResponse(200, nil, BodyJSON, []byte(`{}`), nil, true, testLimits)
	if errs != nil || r.ContentType() != ContentTypeJSON {
		t.Fatalf("ContentType() = %q, %v; want %q", r.ContentType(), errs, ContentTypeJSON)
	}

	declared := []Header{{Name: "Content-Type", Value: "application/problem+json"}}
	r, errs = ParseResponse(400, declared, BodyJSON, []byte(`{}`), nil, true, testLimits)
	if errs != nil || r.ContentType() != "application/problem+json" {
		t.Fatalf("ContentType() = %q, %v; want application/problem+json", r.ContentType(), errs)
	}

	r, errs = ParseResponse(204, nil, BodyNone, nil, nil, true, testLimits)
	if errs != nil || r.ContentType() != "" {
		t.Fatalf("ContentType() without body = %q, %v; want empty", r.ContentType(), errs)
	}
}

// covers: AC-035
func TestParseResponse_BodyOnNoContentStatus_RejectedOnBody(t *testing.T) {
	for _, status := range []int{204, 304} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			_, errs := ParseResponse(status, nil, BodyJSON, []byte(`{}`), nil, true, testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
				t.Fatalf("ParseResponse(%d with body) errors = %v, want body", status, errs)
			}
			if _, errs := ParseResponse(status, nil, BodyNone, nil, nil, true, testLimits); errs != nil {
				t.Fatalf("ParseResponse(%d without body) errors = %v, want none", status, errs)
			}
		})
	}
}

// covers: AC-044
func TestParseResponse_BodySize_LimitIsInclusive(t *testing.T) {
	lim := testLimits
	lim.MaxTemplateBytes = 64 << 10

	atLimit := bytes.Repeat([]byte("a"), lim.MaxTemplateBytes)
	if _, errs := ParseResponse(200, []Header{{Name: "Content-Type", Value: "text/plain"}}, BodyText, atLimit, nil, true, lim); errs != nil {
		t.Fatalf("64 KiB body errors = %v, want none", errs)
	}

	overLimit := append(atLimit, 'a')
	_, errs := ParseResponse(200, []Header{{Name: "Content-Type", Value: "text/plain"}}, BodyText, overLimit, nil, true, lim)
	if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
		t.Fatalf("64 KiB + 1 body errors = %v, want body", errs)
	}
}

// covers: FR-012
func TestParseResponse_TooManyHeaders_RejectedOnResponseHeaders(t *testing.T) {
	headers := make([]Header, testLimits.MaxResponseHeaders+1)
	for i := range headers {
		headers[i] = Header{Name: "X-H" + strconv.Itoa(i), Value: "v"}
	}
	_, errs := ParseResponse(200, headers, BodyNone, nil, nil, true, testLimits)
	if !reflect.DeepEqual(fieldsOf(errs), []string{"response_headers"}) {
		t.Fatalf("errors = %v, want response_headers", errs)
	}
	if _, errs := ParseResponse(200, headers[:testLimits.MaxResponseHeaders], BodyNone, nil, nil, true, testLimits); errs != nil {
		t.Fatalf("errors at the maximum = %v, want none", errs)
	}
}

// covers: FR-009, FR-013
func TestParseResponse_SeveralFailures_AllReported(t *testing.T) {
	headers := []Header{{Name: "", Value: "x"}}
	_, errs := ParseResponse(600, headers, BodyJSON, []byte("{"), nil, true, testLimits)
	want := []string{"status_code", "response_headers[]", "body"}
	if !reflect.DeepEqual(fieldsOf(errs), want) {
		t.Fatalf("errors = %v, want %v", fieldsOf(errs), want)
	}
}

// covers: FR-009
func TestParseResponse_BodyKinds_RejectsMismatch(t *testing.T) {
	tests := []struct {
		name string
		kind BodyKind
		body []byte
	}{
		{name: "body without kind", kind: BodyNone, body: []byte("x")},
		{name: "unknown kind", kind: BodyKind(42), body: []byte("x")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := ParseResponse(200, nil, tt.kind, tt.body, nil, true, testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
				t.Fatalf("errors = %v, want body", errs)
			}
		})
	}
}

// covers: FR-009
func TestParseResponse_RepeatedHeaders_KeptInOrder(t *testing.T) {
	headers := []Header{{Name: "Set-Cookie", Value: "a=1"}, {Name: "Set-Cookie", Value: "b=2"}}
	r, errs := ParseResponse(200, headers, BodyNone, nil, nil, true, testLimits)
	if errs != nil || !reflect.DeepEqual(r.Headers(), headers) {
		t.Fatalf("Headers() = %v, %v; want %v", r.Headers(), errs, headers)
	}
}

// covers: FR-009
func TestParseResponse_InputMutated_ResponseUnchanged(t *testing.T) {
	headers := []Header{{Name: "Location", Value: "/users/1"}}
	body := []byte(`{"a":1}`)
	r, errs := ParseResponse(201, headers, BodyJSON, body, nil, true, testLimits)
	if errs != nil {
		t.Fatalf("errors = %v", errs)
	}

	headers[0].Value = "mutated"
	body[0] = 'X'
	r.Headers()[0].Value = "mutated"
	r.Body()[0] = 'X'

	if r.Headers()[0].Value != "/users/1" || string(r.Body()) != `{"a":1}` {
		t.Fatalf("Response shares memory with its input or its getters: %v %q", r.Headers(), r.Body())
	}
}

func fieldErrorsOn(errs []FieldError, field string) []string {
	var out []string
	for _, e := range errs {
		if e.Field == field {
			out = append(out, e.Reason)
		}
	}
	return out
}

// covers: AC-006
func TestParseResponse_UnknownPathParameter_RejectedOnBody(t *testing.T) {
	_, errs := ParseResponse(200, nil, BodyJSON, []byte(`{"u": "{{path.user}}"}`), []string{"id"}, true, testLimits)
	want := []string{`{{path.user}}: unknown path parameter "user"`}
	if got := fieldErrorsOn(errs, "body"); !reflect.DeepEqual(got, want) || len(errs) != 1 {
		t.Fatalf("errors = %v, want body %v", errs, want)
	}

	// A path without parameters (nil names) is still checked.
	if _, errs := ParseResponse(200, nil, BodyJSON, []byte(`"{{path.id}}"`), nil, true, testLimits); len(fieldErrorsOn(errs, "body")) != 1 {
		t.Fatalf("path without parameters: errors = %v", errs)
	}
	// An invalid path skips the check.
	if _, errs := ParseResponse(200, nil, BodyJSON, []byte(`"{{path.id}}"`), nil, false, testLimits); errs != nil {
		t.Fatalf("invalid path: errors = %v", errs)
	}
}

// covers: AC-002, AC-015
func TestParseResponse_FaultyTextTemplate_EveryProblemOnBody(t *testing.T) {
	headers := []Header{{Name: "Content-Type", Value: "text/plain"}}
	_, errs := ParseResponse(200, headers, BodyText, []byte("{{cookie.sid}} {{path.id | int}} {{query.q"), []string{"id"}, true, testLimits)
	want := []string{
		`{{cookie.sid}}: unknown source "cookie"`,
		"{{path.id | int}}: type filters are only allowed in JSON bodies",
		"{{query.q: unclosed placeholder",
	}
	if got := fieldErrorsOn(errs, "body"); !reflect.DeepEqual(got, want) {
		t.Fatalf("body errors = %v, want %v", got, want)
	}
}

// Template compilation runs only on a body that passed its other checks.
func TestParseResponse_InvalidJSONWithPlaceholders_OneBodyError(t *testing.T) {
	_, errs := ParseResponse(200, nil, BodyJSON, []byte(`{"a": "{{cookie.x}}"`), nil, true, testLimits)
	if got := fieldErrorsOn(errs, "body"); !reflect.DeepEqual(got, []string{"must be valid JSON"}) {
		t.Fatalf("body errors = %v", got)
	}
}

// covers: AC-025
func TestParseResponse_HeaderTemplates_ValidatedOnResponseHeaders(t *testing.T) {
	headers := []Header{
		{Name: "Location", Value: "/users/{{path.id}}"},
		{Name: "X-{{path.id}}", Value: "1"},
		{Name: "X-Count", Value: "{{path.id | int}}"},
		{Name: "X-Other", Value: "{{path.user}}"},
	}
	_, errs := ParseResponse(201, headers, BodyNone, nil, []string{"id"}, true, testLimits)
	want := []string{
		`header "X-{{path.id}}": placeholders are not allowed in header names`,
		`header "X-Count": {{path.id | int}}: type filters are only allowed in JSON bodies`,
		`header "X-Other": {{path.user}}: unknown path parameter "user"`,
	}
	if got := fieldErrorsOn(errs, "response_headers[]"); !reflect.DeepEqual(got, want) || len(errs) != len(want) {
		t.Fatalf("errors = %v, want response_headers[] %v", errs, want)
	}

	r, errs := ParseResponse(201, headers[:1], BodyNone, nil, []string{"id"}, true, testLimits)
	if errs != nil || len(r.headerTemplates) != 1 || !r.headerTemplates[0].HasPlaceholders() {
		t.Fatalf("ParseResponse(Location) = %+v, %v", r, errs)
	}
}

// covers: AC-023
func TestParseResponse_BodyWithoutPlaceholders_TemplateIsRegisteredBody(t *testing.T) {
	body := []byte("{ \"a\" : [1, 2.50] }")
	r, errs := ParseResponse(200, nil, BodyJSON, body, nil, true, testLimits)
	if errs != nil {
		t.Fatalf("errors = %v", errs)
	}
	s, ok := r.bodyTemplate.Static()
	if !ok || s != string(body) {
		t.Fatalf("Static() = %q, %v", s, ok)
	}
	if r, _ := ParseResponse(204, nil, BodyNone, nil, nil, true, testLimits); r.bodyTemplate != nil {
		t.Fatal("a response without body has a body template")
	}
}

// renderValues is a map-backed template.Values; header keys are lower-cased.
type renderValues struct {
	path, query, header map[string]string
}

func (v renderValues) PathParam(n string) (string, bool)  { s, ok := v.path[n]; return s, ok }
func (v renderValues) FirstQuery(n string) (string, bool) { s, ok := v.query[n]; return s, ok }
func (v renderValues) FirstHeader(n string) (string, bool) {
	s, ok := v.header[n]
	return s, ok
}

func mustResponse(t *testing.T, status int, headers []Header, kind BodyKind, body string, params ...string) Response {
	t.Helper()
	var b []byte
	if body != "" {
		b = []byte(body)
	}
	r, errs := ParseResponse(status, headers, kind, b, params, true, testLimits)
	if errs != nil {
		t.Fatalf("ParseResponse() errors = %v", errs)
	}
	return r
}

// covers: AC-024
func TestResponseRender_HeaderAndBody_Rendered(t *testing.T) {
	r := mustResponse(t, 201,
		[]Header{{Name: "Location", Value: "/users/{{path.id}}"}, {Name: "X-Static", Value: "1"}},
		BodyJSON, `{"id": "{{path.id | int}}"}`, "id")
	got, err := r.Render(renderValues{path: map[string]string{"id": "42"}}, 1<<20, nil)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	wantHeaders := []Header{{Name: "Location", Value: "/users/42"}, {Name: "X-Static", Value: "1"}}
	if !reflect.DeepEqual(got.Headers, wantHeaders) || string(got.Body) != `{"id": 42}` {
		t.Fatalf("Render() = %+v %s", got.Headers, got.Body)
	}
	// The stored headers are not changed by rendering.
	if r.Headers()[0].Value != "/users/{{path.id}}" {
		t.Fatalf("stored header changed: %v", r.Headers())
	}
}

// covers: AC-026
func TestResponseRender_HeaderValueWithLineBreak_FailsNamingHeader(t *testing.T) {
	r := mustResponse(t, 302, []Header{{Name: "Location", Value: "/next?{{query.next}}"}}, BodyNone, "")
	for _, value := range []string{"a\rb", "a\nSet-Cookie: x=1", "a\x00b"} {
		_, err := r.Render(renderValues{query: map[string]string{"next": value}}, 1<<20, nil)
		var re *template.RenderError
		if !errors.As(err, &re) || re.Reason != template.ReasonForbiddenChar || re.Target != "Location" {
			t.Fatalf("value %q: error = %v", value, err)
		}
		if msg := err.Error(); !strings.Contains(msg, "query.next") || !strings.Contains(msg, "Location") {
			t.Fatalf("message %q does not name query.next and the header", msg)
		}
	}
}

func TestResponseRender_MissingBodyValue_TargetBody(t *testing.T) {
	r := mustResponse(t, 200, nil, BodyJSON, `{"q":"{{query.q}}"}`)
	_, err := r.Render(renderValues{}, 1<<20, nil)
	var re *template.RenderError
	if !errors.Is(err, template.ErrRenderFailed) || !errors.As(err, &re) || re.Target != "body" || re.Reason != template.ReasonMissing {
		t.Fatalf("error = %v", err)
	}
}

// covers: AC-029
func TestResponseRender_AmplifiedHeader_TooLarge(t *testing.T) {
	r := mustResponse(t, 200, []Header{{Name: "Content-Type", Value: "text/plain"}}, BodyText,
		strings.Repeat("{{header.X-Big}}", 1000))
	v := renderValues{header: map[string]string{"x-big": strings.Repeat("x", 2048)}}
	_, err := r.Render(v, 1<<20, nil)
	var re *template.RenderError
	if !errors.As(err, &re) || re.Reason != template.ReasonTooLarge || re.MaxRendered != 1<<20 || re.Target != "body" {
		t.Fatalf("error = %#v", err)
	}
	if !strings.Contains(err.Error(), "1048576") {
		t.Fatalf("message %q does not name the maximum", err.Error())
	}
}

// covers: AC-030
func TestResponseRender_SharedBudget_ExactFitsOneMoreFails(t *testing.T) {
	const max = 1 << 20
	headerValue := strings.Repeat("h", 1000)
	r := mustResponse(t, 200,
		[]Header{{Name: "X-A", Value: "{{query.a}}"}, {Name: "Content-Type", Value: "text/plain"}},
		BodyText, "{{query.b}}")
	// Header values: 1000 + len("text/plain"); the body fills the rest.
	bodyLen := max - len(headerValue) - len("text/plain")
	v := renderValues{query: map[string]string{"a": headerValue, "b": strings.Repeat("b", bodyLen)}}

	got, err := r.Render(v, max, make([]byte, 0, bodyLen))
	if err != nil {
		t.Fatalf("exactly %d bytes: error = %v", max, err)
	}
	if len(got.Body) != bodyLen {
		t.Fatalf("body = %d bytes, want %d", len(got.Body), bodyLen)
	}

	v.query["b"] += "b"
	_, err = r.Render(v, max, nil)
	var re *template.RenderError
	if !errors.As(err, &re) || re.Reason != template.ReasonTooLarge || re.MaxRendered != max {
		t.Fatalf("one byte over: error = %v", err)
	}

	// A header alone over the budget fails on that header.
	_, err = r.Render(v, 10, nil)
	if !errors.As(err, &re) || re.Reason != template.ReasonTooLarge || re.Target != "X-A" || re.MaxRendered != 10 {
		t.Fatalf("header over budget: error = %#v", err)
	}
	// A static header value counts too.
	rs := mustResponse(t, 204, []Header{{Name: "X-S", Value: "12345"}}, BodyNone, "")
	if _, err := rs.Render(v, 4, nil); !errors.As(err, &re) || re.Target != "X-S" || re.Reason != template.ReasonTooLarge {
		t.Fatalf("static header over budget: error = %v", err)
	}
}

func TestResponse_StaticBody_NoCopyForStaticBodies(t *testing.T) {
	if s, ok := mustResponse(t, 200, nil, BodyJSON, `{"a":1}`).StaticBody(); !ok || s != `{"a":1}` {
		t.Fatalf("StaticBody() = %q, %v", s, ok)
	}
	if _, ok := mustResponse(t, 200, nil, BodyJSON, `"{{query.q}}"`).StaticBody(); ok {
		t.Fatal("StaticBody() true for a templated body")
	}
	if s, ok := mustResponse(t, 204, nil, BodyNone, "").StaticBody(); !ok || s != "" {
		t.Fatalf("StaticBody() without body = %q, %v", s, ok)
	}
}

// covers: mock-engine/FR-007
func TestResponseRenderHeaders_StaticBody_HeadersRenderedBodyNotCopied(t *testing.T) {
	r := mustResponse(t, 201, []Header{{Name: "Location", Value: "/users/{{path.id}}"}}, BodyJSON, `{"ok":true}`, "id")

	got, err := r.RenderHeaders(renderValues{path: map[string]string{"id": "9"}}, 1<<20)

	if err != nil || !reflect.DeepEqual(got, []Header{{Name: "Location", Value: "/users/9"}}) {
		t.Fatalf("RenderHeaders() = %v, %v", got, err)
	}
}

// covers: mock-engine/FR-007
func TestResponseRenderHeaders_SameBudgetAsRender(t *testing.T) {
	body := strings.Repeat("b", 90)
	r := mustResponse(t, 200, []Header{{Name: "Content-Type", Value: "text/plain"}, {Name: "X-A", Value: "{{query.a}}"}}, BodyText, body)
	// 10 (text/plain) + 1 (a) + 90 (body) = 101 bytes.
	v := renderValues{query: map[string]string{"a": "a"}}

	for _, max := range []int{101, 100, 5} {
		_, renderErr := r.Render(v, max, nil)
		_, headersErr := r.RenderHeaders(v, max)
		var want, got *template.RenderError
		switch {
		case renderErr == nil && headersErr == nil:
		case errors.As(renderErr, &want) && errors.As(headersErr, &got):
			if *got != *want {
				t.Errorf("max %d: RenderHeaders error %+v, Render error %+v", max, *got, *want)
			}
		default:
			t.Errorf("max %d: Render error %v, RenderHeaders error %v", max, renderErr, headersErr)
		}
	}
}

// covers: mock-engine/FR-007
func TestResponseRenderHeaders_NoBody_Allowed(t *testing.T) {
	r := mustResponse(t, 204, []Header{{Name: "X-S", Value: "1"}}, BodyNone, "")

	if got, err := r.RenderHeaders(renderValues{}, 1<<20); err != nil || len(got) != 1 {
		t.Fatalf("RenderHeaders() = %v, %v", got, err)
	}
}

// covers: mock-engine/FR-007
func TestResponseRenderHeaders_TemplatedBody_ErrNotStatic(t *testing.T) {
	r := mustResponse(t, 200, nil, BodyJSON, `{"q":"{{query.q}}"}`)

	if _, err := r.RenderHeaders(renderValues{}, 1<<20); !errors.Is(err, ErrNotStatic) {
		t.Fatalf("RenderHeaders() error = %v, want ErrNotStatic", err)
	}
}

// covers: template-defaults/AC-004, template-defaults/AC-012
func TestParseResponse_FaultyDefaults_RejectedOnBody(t *testing.T) {
	body := []byte(`{"id": "{{path.id | default:'0'}}", "page": "{{query.page | default:'first' | int}}"}`)
	_, errs := ParseResponse(200, nil, BodyJSON, body, []string{"id"}, true, testLimits)
	want := []string{
		"{{path.id | default:'0'}}: path placeholders cannot have a default",
		"{{query.page | default:'first' | int}}: the default is not a valid int",
	}
	if got := fieldErrorsOn(errs, "body"); !reflect.DeepEqual(got, want) || len(errs) != len(want) {
		t.Fatalf("errors = %v, want body %v", errs, want)
	}
}

// covers: template-defaults/AC-015
func TestParseResponse_HeaderDefaultWithLineFeed_RejectedOnResponseHeaders(t *testing.T) {
	headers := []Header{
		{Name: "X-Trace", Value: "{{header.X-Request-Id | default:'a\nb'}}"},
		{Name: "X-Env", Value: "{{header.X-Env | default:'dev'}}"},
	}
	_, errs := ParseResponse(200, headers, BodyNone, nil, nil, true, testLimits)
	want := []string{
		"header \"X-Trace\": {{header.X-Request-Id | default:'a\nb'}}: the default contains a forbidden character (CR, LF or NUL)",
	}
	if got := fieldErrorsOn(errs, "response_headers[]"); !reflect.DeepEqual(got, want) || len(errs) != len(want) {
		t.Fatalf("errors = %q, want response_headers[] %q", errs, want)
	}
}
