package httpadmin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decodeTarget mirrors the nesting of the mock DTO without depending on it.
type decodeTarget struct {
	Method   string `json:"method"`
	Locked   bool   `json:"locked"`
	Response struct {
		StatusCode int               `json:"status_code"`
		DelayMs    *int64            `json:"delay_ms"`
		Match      map[string]string `json:"match"`
		Headers    []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"headers"`
	} `json:"response"`
}

const decodeLimit = 256

func decodeRequest(t *testing.T, contentType, body string) (decodeTarget, error) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/mocks", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	var dst decodeTarget
	err := decodeBody(httptest.NewRecorder(), req, decodeLimit, &dst)
	return dst, err
}

func assertDecodeError(t *testing.T, err, kind error, detail string) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Fatalf("error = %v, want %v", err, kind)
	}
	if detail == "" {
		return
	}
	var re *RequestError
	if !errors.As(err, &re) || re.Detail != detail {
		t.Fatalf("error = %v, want detail %q", err, detail)
	}
}

const validBody = `{"method":"GET","response":{"status_code":200,"delay_ms":5,"match":{"a":"b"},"headers":[{"name":"X","value":"1"}]}}`

// covers: FR-006, AC-019
func TestDecodeBody_NotJSONContentType_UnsupportedMediaType(t *testing.T) {
	for _, ct := range []string{"", "text/plain", "application/xml", "application/json-patch+json", "application/json; charset=latin1", "application/json; boundary=x", "not a media type;;"} {
		t.Run(ct, func(t *testing.T) {
			_, err := decodeRequest(t, ct, validBody)
			assertDecodeError(t, err, errUnsupportedMediaType, "")
		})
	}
}

// covers: FR-006, AC-020
func TestDecodeBody_JSONContentTypes_Accepted(t *testing.T) {
	for _, ct := range []string{"application/json", "application/json; charset=utf-8", "Application/JSON; Charset=UTF-8"} {
		t.Run(ct, func(t *testing.T) {
			got, err := decodeRequest(t, ct, validBody)
			if err != nil {
				t.Fatalf("decodeBody() error = %v", err)
			}
			if got.Method != "GET" || got.Response.StatusCode != 200 || got.Response.DelayMs == nil || *got.Response.DelayMs != 5 ||
				got.Response.Match["a"] != "b" || len(got.Response.Headers) != 1 || got.Response.Headers[0].Name != "X" {
				t.Fatalf("decoded %+v, want every field of the body", got)
			}
		})
	}
}

// covers: FR-006, AC-021
func TestDecodeBody_NotASingleObject_MalformedRequest(t *testing.T) {
	bodies := map[string]string{
		"empty":            ``,
		"not JSON":         `method=GET`,
		"truncated":        `{"method":"GET"`,
		"array":            `[{"method":"GET"}]`,
		"string":           `"GET"`,
		"null":             `null`,
		"trailing data":    `{"method":"GET"} {}`,
		"trailing text":    `{"method":"GET"} x`,
		"duplicate names":  `{"method":"GET","method":"POST"}`,
		"nested duplicate": `{"response":{"status_code":200,"status_code":201}}`,
		"invalid UTF-8":    "{\"method\":\"\xff\"}",
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			_, err := decodeRequest(t, "application/json", body)
			assertDecodeError(t, err, errMalformedRequest, "the body must be a single JSON object")
		})
	}
}

// covers: FR-006, AC-021
func TestDecodeBody_TypeMismatch_MalformedRequestNamingPath(t *testing.T) {
	tests := map[string]struct{ body, detail string }{
		"top-level string for number": {`{"response":{"status_code":"200"}}`, "response.status_code has the wrong type"},
		"bool as string":              {`{"locked":"yes"}`, "locked has the wrong type"},
		"number in array element":     {`{"response":{"headers":[{"name":1}]}}`, "response.headers[0].name has the wrong type"},
		"object for scalar map value": {`{"response":{"match":{"a":{}}}}`, "response.match.a has the wrong type"},
		"number for object":           {`{"response":5}`, "response has the wrong type"},
		"string for array":            {`{"response":{"headers":"x"}}`, "response.headers has the wrong type"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := decodeRequest(t, "application/json", tt.body)
			assertDecodeError(t, err, errMalformedRequest, tt.detail)
		})
	}
}

// covers: FR-006, AC-022
func TestDecodeBody_UnknownMember_UnknownFieldWithDottedPath(t *testing.T) {
	tests := map[string]struct{ body, detail string }{
		"top level":                    {`{"stauts_code":200}`, "unknown field stauts_code"},
		"nested":                       {`{"response":{"bdy":"x"}}`, "unknown field response.bdy"},
		"in array element":             {`{"response":{"headers":[{"nme":"X"}]}}`, "unknown field response.headers[0].nme"},
		"after type mismatch":          {`{"method":1,"response":{"bdy":"x"}}`, "unknown field response.bdy"},
		"slash in name":                {`{"a/b~c":1}`, "unknown field a/b~c"},
		"after object given as string": {`{"response":"x","stauts":1}`, "unknown field stauts"},
		"after array given as string":  {`{"response":{"headers":"x"},"zz":1}`, "unknown field zz"},
		"after scalar map value":       {`{"response":{"match":{"a":1}},"zz":1}`, "unknown field zz"},
		"after pointer mismatch":       {`{"response":{"delay_ms":"5"},"zz":1}`, "unknown field zz"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := decodeRequest(t, "application/json", tt.body)
			assertDecodeError(t, err, errUnknownField, tt.detail)
		})
	}
}

// covers: FR-006, AC-023
func TestDecodeBody_SizeLimit_OneByteOverIs413(t *testing.T) {
	pad := func(n int) string {
		prefix, suffix := `{"method":"`, `"}`
		return prefix + strings.Repeat("G", n-len(prefix)-len(suffix)) + suffix
	}
	if _, err := decodeRequest(t, "application/json", pad(decodeLimit)); err != nil {
		t.Fatalf("a body of exactly the limit: error = %v, want nil", err)
	}
	_, err := decodeRequest(t, "application/json", pad(decodeLimit+1))
	var tooLarge *http.MaxBytesError
	if !errors.As(err, &tooLarge) {
		t.Fatalf("error = %v, want *http.MaxBytesError", err)
	}
}

// covers: FR-006
func TestDecodeBody_ContentTypeCheckedBeforeSizeAndSyntax(t *testing.T) {
	_, err := decodeRequest(t, "text/plain", strings.Repeat("x", decodeLimit*2))
	assertDecodeError(t, err, errUnsupportedMediaType, "")
}

// covers: FR-006
func TestDecodeBody_ErrorsNeverQuoteTheBody(t *testing.T) {
	for _, body := range []string{`{"method":"s3cr3t-value"`, `{"locked":"s3cr3t-value"}`, `{"s3cr3t-value":1}`} {
		_, err := decodeRequest(t, "application/json", body)
		var re *RequestError
		if errors.As(err, &re) && strings.Contains(re.Detail, "s3cr3t-value") && !strings.HasPrefix(re.Detail, "unknown field") {
			t.Errorf("detail %q quotes a value of the body", re.Detail)
		}
	}
}

// covers: FR-006
func TestDecodeBody_NullCriterionOrHeader_MalformedNamingPath(t *testing.T) {
	type target struct {
		Match    matchDTO        `json:"match"`
		Response responseRequest `json:"response"`
	}
	tests := map[string]struct{ body, detail string }{
		"header criterion": {`{"match":{"headers":{"X-Env":null}}}`, "match.headers.X-Env must not be null"},
		"query criterion":  {`{"match":{"query":{"page":null}}}`, "match.query.page must not be null"},
		"header name":      {`{"response":{"headers":[{"name":null,"value":"1"}]}}`, "response.headers[0].name must not be null"},
		"header value":     {`{"response":{"headers":[{"name":"X","value":null}]}}`, "response.headers[0].value must not be null"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/admin/v1/mocks", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			var dst target
			err := decodeBody(httptest.NewRecorder(), req, decodeLimit, &dst)
			assertDecodeError(t, err, errMalformedRequest, tt.detail)
		})
	}
}
