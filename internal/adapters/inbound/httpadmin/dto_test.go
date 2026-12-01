package httpadmin

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

var (
	dtoTime   = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	dtoLimits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32, MaxAuthCredentials: 16}
	dtoID     = mock.ID("6f1c2a9e-1b2c-4d3e-8f40-123456789abc")
)

// requestFrom decodes body as the handlers do.
func requestFrom(t *testing.T, body string) mockRequest {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/mocks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	var dto mockRequest
	if err := decodeBody(httptest.NewRecorder(), req, 1<<20, &dto); err != nil {
		t.Fatalf("decodeBody() error = %v", err)
	}
	return dto
}

func definitionFrom(t *testing.T, body string) mock.Definition {
	t.Helper()
	dto := requestFrom(t, body)
	def, err := dto.definition()
	if err != nil {
		t.Fatalf("definition() error = %v", err)
	}
	return def
}

func mockFrom(t *testing.T, body string) *mock.Mock {
	t.Helper()
	m, err := mock.New(dtoID, "bob", definitionFrom(t, body), dtoTime, dtoLimits)
	if err != nil {
		t.Fatalf("mock.New() error = %v", err)
	}
	return m
}

// representation marshals m and decodes it into a generic object.
func representation(t *testing.T, m *mock.Mock) map[string]jsontext.Value {
	t.Helper()
	b, err := marshalJSON(toMockResponse(m))
	if err != nil {
		t.Fatalf("marshalJSON() error = %v", err)
	}
	var out map[string]jsontext.Value
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("representation %s: %v", b, err)
	}
	return out
}

func field(t *testing.T, obj map[string]jsontext.Value, path ...string) jsontext.Value {
	t.Helper()
	v, ok := obj[path[0]]
	if !ok {
		t.Fatalf("field %q absent", strings.Join(path, "."))
	}
	if len(path) == 1 {
		return v
	}
	var inner map[string]jsontext.Value
	if err := json.Unmarshal(v, &inner); err != nil {
		t.Fatalf("field %q is not an object: %s", path[0], v)
	}
	return field(t, inner, path[1:]...)
}

const fullRequest = `{
	"namespace": "team-a",
	"method": "get",
	"path": "/users/{id}",
	"match": {"headers": {"X-Env": "prod"}, "query": {"page": "1"}},
	"response": {
		"status_code": 200,
		"headers": [{"name": "Set-Cookie", "value": "a=1"}, {"name": "Set-Cookie", "value": "b=2"}],
		"body": { "user_id" : "{{path.id | int}}", "tags": [ "a" ] }
	},
	"min_delay_ms": 10,
	"max_delay_ms": 20,
	"ttl_seconds": 60
}`

// covers: FR-007
func TestDefinitionFromDTO_FullRequest_MapsEveryField(t *testing.T) {
	def := definitionFrom(t, fullRequest)

	if def.Namespace == nil || *def.Namespace != "team-a" || def.Method != "get" || def.Path != "/users/{id}" {
		t.Errorf("namespace/method/path = %v/%q/%q", def.Namespace, def.Method, def.Path)
	}
	if len(def.Headers) != 1 || def.Headers[0] != (mock.Criterion{Name: "X-Env", Value: "prod"}) ||
		len(def.Query) != 1 || def.Query[0] != (mock.Criterion{Name: "page", Value: "1"}) {
		t.Errorf("criteria = %v / %v", def.Headers, def.Query)
	}
	wantHeaders := []mock.Header{{Name: "Set-Cookie", Value: "a=1"}, {Name: "Set-Cookie", Value: "b=2"}}
	if def.StatusCode != 200 || len(def.ResponseHeaders) != 2 || def.ResponseHeaders[0] != wantHeaders[0] || def.ResponseHeaders[1] != wantHeaders[1] {
		t.Errorf("status/headers = %d / %v", def.StatusCode, def.ResponseHeaders)
	}
	if def.BodyKind != mock.BodyJSON || string(def.Body) != `{"user_id":"{{path.id | int}}","tags":["a"]}` {
		t.Errorf("body = %v %s, want the compacted JSON", def.BodyKind, def.Body)
	}
	if def.DelayMs != nil || *def.MinDelayMs != 10 || *def.MaxDelayMs != 20 || *def.TTLSeconds != 60 {
		t.Errorf("delay/ttl = %v %v %v %v", def.DelayMs, def.MinDelayMs, def.MaxDelayMs, def.TTLSeconds)
	}
}

// covers: FR-007, AC-015
func TestDefinitionFromDTO_ReadOnlyFields_AcceptedWithAnyValueAndIgnored(t *testing.T) {
	body := `{"id":"forged","owner_id":{"x":1},"locked":"yes","created_at":1,"updated_at":null,
		"expires_at":[1],"deleted_at":"x","deleted_by":false,"purge_at":2,
		"method":"GET","path":"/x","response":{"status_code":204}}`

	m, err := mock.New(dtoID, "bob", definitionFrom(t, body), dtoTime, dtoLimits)

	if err != nil {
		t.Fatalf("mock.New() error = %v", err)
	}
	if m.ID() != dtoID || m.Owner() != "bob" || m.Locked() || !m.CreatedAt().Equal(dtoTime) || m.IsDeleted() {
		t.Fatalf("read-only fields leaked into the mock: %+v", toMockResponse(m))
	}
	if _, ok := m.ExpiresAt(); ok {
		t.Error("expires_at from the request was applied")
	}
}

// covers: FR-007, AC-026
func TestDefinitionFromDTO_BodyAndBodyText_InvalidMockNamingBody(t *testing.T) {
	dto := requestFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200,"body":{},"body_text":"x"}}`)

	_, err := dto.definition()

	var ve *mock.ValidationError
	if !errors.Is(err, mock.ErrInvalidMock) || !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "body" {
		t.Fatalf("error = %v, want invalid_mock naming body", err)
	}
}

// covers: FR-007
func TestDefinitionFromDTO_NullOrAbsentOptionals_MeanAbsent(t *testing.T) {
	for name, body := range map[string]string{
		"absent": `{"method":"GET","path":"/x","response":{"status_code":204}}`,
		"null": `{"namespace":null,"method":"GET","path":"/x","match":null,"delay_ms":null,"ttl_seconds":null,
			"response":{"status_code":204,"headers":null,"body":null,"body_text":null}}`,
	} {
		t.Run(name, func(t *testing.T) {
			def := definitionFrom(t, body)
			if def.Namespace != nil || def.Headers != nil || def.Query != nil || def.DelayMs != nil || def.TTLSeconds != nil ||
				def.BodyKind != mock.BodyNone || def.Body != nil || len(def.ResponseHeaders) != 0 {
				t.Fatalf("definition = %+v, want every optional field absent", def)
			}
		})
	}
}

// covers: FR-007
func TestDefinitionFromDTO_TextAndScalarJSONBodies(t *testing.T) {
	text := definitionFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200,"body_text":"<ok/>"}}`)
	if text.BodyKind != mock.BodyText || string(text.Body) != "<ok/>" {
		t.Errorf("text body = %v %q", text.BodyKind, text.Body)
	}
	str := definitionFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200,"body":"hello"}}`)
	if str.BodyKind != mock.BodyJSON || string(str.Body) != `"hello"` {
		t.Errorf("JSON string body = %v %s, want the JSON value \"hello\"", str.BodyKind, str.Body)
	}
}

// covers: FR-007, AC-024
func TestMockDTO_JSONBody_ReturnedAsTheSameJSONValue(t *testing.T) {
	m := mockFrom(t, `{"method":"GET","path":"/users/{user_id}","response":{"status_code":200,
		"body":{"user_id": "{{path.user_id | int}}", "tags": ["a"]}}}`)

	rep := representation(t, m)

	body := field(t, rep, "response", "body")
	if body.Kind() != '{' || string(body) != `{"user_id":"{{path.user_id | int}}","tags":["a"]}` {
		t.Fatalf("response.body = %s, want the same JSON object", body)
	}
	var resp map[string]jsontext.Value
	_ = json.Unmarshal(field(t, rep, "response"), &resp)
	if _, ok := resp["body_text"]; ok {
		t.Error("body_text present for a JSON body")
	}
}

// covers: FR-007, AC-025
func TestMockDTO_TextBody_BodyTextAndNoBody(t *testing.T) {
	m := mockFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200,
		"headers":[{"name":"Content-Type","value":"application/xml"}],"body_text":"<ok/>"}}`)

	rep := representation(t, m)

	if got := field(t, rep, "response", "body_text"); string(got) != `"<ok/>"` {
		t.Errorf("response.body_text = %s, want \"<ok/>\"", got)
	}
	var resp map[string]jsontext.Value
	_ = json.Unmarshal(field(t, rep, "response"), &resp)
	if _, ok := resp["body"]; ok {
		t.Error("response.body present for a text body")
	}
}

// covers: FR-007, AC-027
func TestMockDTO_Timestamps_RFC3339UTCAndNullWhenUnset(t *testing.T) {
	forever := mockFrom(t, `{"method":"GET","path":"/a","response":{"status_code":204}}`)
	short := mockFrom(t, `{"method":"GET","path":"/b","response":{"status_code":204},"ttl_seconds":60}`)

	rep := representation(t, forever)
	for _, name := range []string{"expires_at", "deleted_at", "deleted_by", "purge_at"} {
		if got := field(t, rep, name); string(got) != "null" {
			t.Errorf("%s = %s, want null", name, got)
		}
	}
	if got := field(t, rep, "created_at"); string(got) != `"2026-11-25T10:00:00Z"` {
		t.Errorf("created_at = %s", got)
	}
	if got := field(t, representation(t, short), "expires_at"); string(got) != `"2026-11-25T10:01:00Z"` {
		t.Errorf("expires_at = %s, want \"2026-11-25T10:01:00Z\"", got)
	}

	deleted := representation(t, forever.MarkDeleted("alice", dtoTime.In(time.FixedZone("CET", 3600)), 24*time.Hour))
	want := map[string]string{
		"deleted_at": `"2026-11-25T10:00:00Z"`,
		"deleted_by": `"alice"`,
		"purge_at":   `"2026-11-26T10:00:00Z"`,
	}
	for name, v := range want {
		if got := field(t, deleted, name); string(got) != v {
			t.Errorf("%s = %s, want %s", name, got, v)
		}
	}
}

// covers: FR-007
func TestMockDTO_Representation_EveryFieldAndLowerCasedHeaderNames(t *testing.T) {
	m := mockFrom(t, fullRequest).WithLocked(true)

	rep := representation(t, m)

	checks := map[string]string{
		"id":       `"` + string(dtoID) + `"`,
		"owner_id": `"bob"`,
		"locked":   `true`,
		"method":   `"GET"`,
		"path":     `"/users/{id}"`,
	}
	for name, want := range checks {
		if got := field(t, rep, name); string(got) != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	if got := field(t, rep, "match", "headers"); string(got) != `{"x-env":"prod"}` {
		t.Errorf("match.headers = %s, want lower-cased names", got)
	}
	if got := field(t, rep, "response", "headers"); string(got) != `[{"name":"Set-Cookie","value":"a=1"},{"name":"Set-Cookie","value":"b=2"}]` {
		t.Errorf("response.headers = %s", got)
	}
	if got := field(t, rep, "min_delay_ms"); string(got) != "10" {
		t.Errorf("min_delay_ms = %s", got)
	}
	if _, ok := rep["delay_ms"]; ok {
		t.Error("delay_ms present for a range delay")
	}
}

// covers: FR-007
func TestMockDTO_EmptyCollections_ObjectsAndArraysNotNull(t *testing.T) {
	rep := representation(t, mockFrom(t, `{"method":"GET","path":"/x","response":{"status_code":204}}`))

	if got := field(t, rep, "match"); string(got) != `{"headers":{},"query":{}}` {
		t.Errorf("match = %s, want empty objects", got)
	}
	if got := field(t, rep, "response", "headers"); string(got) != `[]` {
		t.Errorf("response.headers = %s, want []", got)
	}
}

// covers: FR-007, AC-015
func TestMockDTO_ReadRepresentationSentBack_SameDefinition(t *testing.T) {
	m := mockFrom(t, fullRequest)
	b, err := marshalJSON(toMockResponse(m))
	if err != nil {
		t.Fatal(err)
	}

	back, err := m.Replace(definitionFrom(t, string(b)), dtoTime.Add(time.Minute), dtoLimits)

	if err != nil {
		t.Fatalf("Replace() with the read representation: error = %v", err)
	}
	if back.Signature() != m.Signature() || !bytes.Equal(back.Response().Body(), m.Response().Body()) || back.Delay() != m.Delay() {
		t.Fatal("the round trip changed the definition")
	}
}

// covers: FR-006, FR-007
func TestDefinitionFromDTO_NullHeaderElement_MalformedNamingIndex(t *testing.T) {
	dto := requestFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200,"headers":[{"name":"X","value":"1"},null]}}`)

	_, err := dto.definition()

	var re *RequestError
	if !errors.Is(err, errMalformedRequest) || !errors.As(err, &re) || re.Detail != "response.headers[1] must not be null" {
		t.Fatalf("error = %v, want malformed_request naming response.headers[1]", err)
	}
}

// covers: FR-007
func TestDefinitionFromDTO_NullCriteriaObjects_MeanNoCriteria(t *testing.T) {
	def := definitionFrom(t, `{"method":"GET","path":"/x","match":{"headers":null,"query":null},"response":{"status_code":204}}`)
	if def.Headers != nil || def.Query != nil {
		t.Fatalf("criteria = %v / %v, want none", def.Headers, def.Query)
	}
}

const authRequestBody = `{"method":"GET","path":"/orders/{id}","response":{"status_code":200,"body":{"ok":true}},
	"auth":{"scheme":"api_key","header":"X-API-Key","credentials":["k1","k2"],
		"unauthorized_response":{"status_code":401,"headers":[{"name":"WWW-Authenticate","value":"ApiKey"}],"body":{ "order" : "{{path.id}}" }}}}`

// covers: FR-001
func TestDefinitionFromDTO_Auth_MapsEveryField(t *testing.T) {
	def := definitionFrom(t, authRequestBody)
	a := def.Auth
	if a == nil || a.Scheme != "api_key" || a.Header == nil || *a.Header != "X-API-Key" || len(a.Credentials) != 2 || a.Credentials[1] != "k2" {
		t.Fatalf("auth = %+v", a)
	}
	u := a.Unauthorized
	if u == nil || u.StatusCode != 401 || len(u.Headers) != 1 || u.BodyKind != mock.BodyJSON || string(u.Body) != `{"order":"{{path.id}}"}` {
		t.Fatalf("unauthorized = %+v (body %s)", u, u.Body)
	}

	if def := definitionFrom(t, minimalMockBody); def.Auth != nil {
		t.Fatalf("auth = %+v, want nil without an auth member", def.Auth)
	}
	if def := definitionFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200},"auth":null}`); def.Auth != nil {
		t.Fatalf("auth = %+v, want nil for null", def.Auth)
	}
}

const minimalMockBody = `{"method":"GET","path":"/x","response":{"status_code":200}}`

// A body/body_text conflict in the rejection is reported on auth.
//
// covers: FR-004
func TestDefinitionFromDTO_AuthRejectionBodyConflict_InvalidMockOnAuth(t *testing.T) {
	dto := requestFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200},
		"auth":{"scheme":"bearer","credentials":["t"],"unauthorized_response":{"status_code":401,"body":{},"body_text":"x"}}}`)
	_, err := dto.definition()
	var ve *mock.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "auth" ||
		ve.Fields[0].Reason != "unauthorized_response: use either body or body_text, not both" {
		t.Fatalf("error = %v, want one invalid_mock field on auth", err)
	}

	dto = requestFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200},
		"auth":{"scheme":"bearer","credentials":["t"],"unauthorized_response":{"status_code":401,"headers":[null]}}}`)
	_, err = dto.definition()
	var re *RequestError
	if !errors.As(err, &re) || re.Detail != "auth.unauthorized_response.headers[0] must not be null" {
		t.Fatalf("error = %v, want malformed_request naming the null header", err)
	}
}

// covers: FR-001
func TestMockDTO_Auth_ReturnedAsRegisteredAndOmittedWhenAbsent(t *testing.T) {
	m := mockFrom(t, authRequestBody)
	got := representation(t, m)
	want := `{"scheme":"api_key","header":"X-API-Key","credentials":["k1","k2"],` +
		`"unauthorized_response":{"status_code":401,"headers":[{"name":"WWW-Authenticate","value":"ApiKey"}],"body":{"order":"{{path.id}}"}}}`
	if string(field(t, got, "auth")) != want {
		t.Fatalf("auth = %s, want %s", field(t, got, "auth"), want)
	}

	bearer := mockFrom(t, `{"method":"GET","path":"/x","response":{"status_code":200},"auth":{"scheme":"bearer","credentials":["t1"]}}`)
	if b := string(field(t, representation(t, bearer), "auth")); b != `{"scheme":"bearer","credentials":["t1"]}` {
		t.Fatalf("bearer auth = %s, want no header and no unauthorized_response", b)
	}
	if _, ok := representation(t, mockFrom(t, minimalMockBody))["auth"]; ok {
		t.Fatal("an unprotected mock has an auth member")
	}
}
