package mock

import (
	"bytes"
	"reflect"
	"strconv"
	"testing"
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

	r, errs := ParseResponse(201, headers, BodyJSON, body, testLimits)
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
			_, errs := ParseResponse(status, nil, BodyNone, nil, testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"status_code"}) {
				t.Fatalf("ParseResponse(%d) errors = %v, want status_code", status, errs)
			}
		})
	}
	for _, status := range []int{200, 404, 599} {
		if _, errs := ParseResponse(status, nil, BodyNone, nil, testLimits); errs != nil {
			t.Fatalf("ParseResponse(%d) errors = %v, want none", status, errs)
		}
	}
}

// covers: AC-032
func TestParseResponse_InvalidJSON_RejectedOnBody(t *testing.T) {
	for _, body := range []string{`{"a":`, `{a: 1}`, ``, `{"a": 1} trailing`} {
		t.Run(body, func(t *testing.T) {
			_, errs := ParseResponse(200, nil, BodyJSON, []byte(body), testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
				t.Fatalf("ParseResponse(%q) errors = %v, want body", body, errs)
			}
		})
	}
}

// covers: AC-033
func TestParseResponse_TextWithoutContentType_RejectedOnBody(t *testing.T) {
	_, errs := ParseResponse(200, []Header{{Name: "X-Trace", Value: "1"}}, BodyText, []byte("hello"), testLimits)
	if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
		t.Fatalf("ParseResponse() errors = %v, want body", errs)
	}

	r, errs := ParseResponse(200, []Header{{Name: "content-type", Value: "text/xml"}}, BodyText, []byte("<a/>"), testLimits)
	if errs != nil || r.ContentType() != "text/xml" {
		t.Fatalf("ParseResponse(text with content-type) = %q, %v; want text/xml, nil", r.ContentType(), errs)
	}
}

// covers: AC-034
func TestParseResponse_JSONContentType_DefaultsOrKeepsDeclared(t *testing.T) {
	r, errs := ParseResponse(200, nil, BodyJSON, []byte(`{}`), testLimits)
	if errs != nil || r.ContentType() != ContentTypeJSON {
		t.Fatalf("ContentType() = %q, %v; want %q", r.ContentType(), errs, ContentTypeJSON)
	}

	declared := []Header{{Name: "Content-Type", Value: "application/problem+json"}}
	r, errs = ParseResponse(400, declared, BodyJSON, []byte(`{}`), testLimits)
	if errs != nil || r.ContentType() != "application/problem+json" {
		t.Fatalf("ContentType() = %q, %v; want application/problem+json", r.ContentType(), errs)
	}

	r, errs = ParseResponse(204, nil, BodyNone, nil, testLimits)
	if errs != nil || r.ContentType() != "" {
		t.Fatalf("ContentType() without body = %q, %v; want empty", r.ContentType(), errs)
	}
}

// covers: AC-035
func TestParseResponse_BodyOnNoContentStatus_RejectedOnBody(t *testing.T) {
	for _, status := range []int{204, 304} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			_, errs := ParseResponse(status, nil, BodyJSON, []byte(`{}`), testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
				t.Fatalf("ParseResponse(%d with body) errors = %v, want body", status, errs)
			}
			if _, errs := ParseResponse(status, nil, BodyNone, nil, testLimits); errs != nil {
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
	if _, errs := ParseResponse(200, []Header{{Name: "Content-Type", Value: "text/plain"}}, BodyText, atLimit, lim); errs != nil {
		t.Fatalf("64 KiB body errors = %v, want none", errs)
	}

	overLimit := append(atLimit, 'a')
	_, errs := ParseResponse(200, []Header{{Name: "Content-Type", Value: "text/plain"}}, BodyText, overLimit, lim)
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
	_, errs := ParseResponse(200, headers, BodyNone, nil, testLimits)
	if !reflect.DeepEqual(fieldsOf(errs), []string{"response_headers"}) {
		t.Fatalf("errors = %v, want response_headers", errs)
	}
	if _, errs := ParseResponse(200, headers[:testLimits.MaxResponseHeaders], BodyNone, nil, testLimits); errs != nil {
		t.Fatalf("errors at the maximum = %v, want none", errs)
	}
}

// covers: FR-009, FR-013
func TestParseResponse_SeveralFailures_AllReported(t *testing.T) {
	headers := []Header{{Name: "", Value: "x"}}
	_, errs := ParseResponse(600, headers, BodyJSON, []byte("{"), testLimits)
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
			_, errs := ParseResponse(200, nil, tt.kind, tt.body, testLimits)
			if !reflect.DeepEqual(fieldsOf(errs), []string{"body"}) {
				t.Fatalf("errors = %v, want body", errs)
			}
		})
	}
}

// covers: FR-009
func TestParseResponse_RepeatedHeaders_KeptInOrder(t *testing.T) {
	headers := []Header{{Name: "Set-Cookie", Value: "a=1"}, {Name: "Set-Cookie", Value: "b=2"}}
	r, errs := ParseResponse(200, headers, BodyNone, nil, testLimits)
	if errs != nil || !reflect.DeepEqual(r.Headers(), headers) {
		t.Fatalf("Headers() = %v, %v; want %v", r.Headers(), errs, headers)
	}
}

// covers: FR-009
func TestParseResponse_InputMutated_ResponseUnchanged(t *testing.T) {
	headers := []Header{{Name: "Location", Value: "/users/1"}}
	body := []byte(`{"a":1}`)
	r, errs := ParseResponse(201, headers, BodyJSON, body, testLimits)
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
