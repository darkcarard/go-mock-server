package mock

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// authLimits are testLimits with the default credential maximum.
var authLimits = func() Limits {
	l := testLimits
	l.MaxAuthCredentials = 16
	return l
}()

func reasonsOn(errs []FieldError, field string) []string {
	var out []string
	for _, e := range errs {
		if e.Field == field {
			out = append(out, e.Reason)
		}
	}
	return out
}

func TestParseAuth_Nil_Unprotected(t *testing.T) {
	a, ok, errs := ParseAuth(nil, nil, true, authLimits)
	if ok || errs != nil || !reflect.DeepEqual(a, Auth{}) {
		t.Fatalf("ParseAuth(nil) = %+v, %v, %v", a, ok, errs)
	}
}

func TestParseAuth_ValidBlocks_Accepted(t *testing.T) {
	bearer, ok, errs := ParseAuth(&AuthDefinition{Scheme: "bearer", Credentials: []string{"t1", "t2"}}, nil, true, authLimits)
	if !ok || errs != nil {
		t.Fatalf("bearer: ok %v, errs %v", ok, errs)
	}
	if bearer.Scheme() != AuthBearer || bearer.Header() != "" || bearer.lookup != "authorization" ||
		!reflect.DeepEqual(bearer.Credentials(), []string{"t1", "t2"}) {
		t.Fatalf("bearer = %+v", bearer)
	}
	if _, custom := bearer.Unauthorized(); custom {
		t.Fatal("bearer has a custom rejection")
	}

	key, ok, errs := ParseAuth(&AuthDefinition{Scheme: "api_key", Header: strPtr("X-API-Key"), Credentials: []string{"k1"}}, nil, true, authLimits)
	if !ok || errs != nil {
		t.Fatalf("api_key: ok %v, errs %v", ok, errs)
	}
	if key.Scheme() != AuthAPIKey || key.Header() != "X-API-Key" || key.lookup != "x-api-key" {
		t.Fatalf("api_key = %+v", key)
	}

	// Sixteen credentials of 256 visible characters are within the limits.
	creds := make([]string, 16)
	for i := range creds {
		creds[i] = strings.Repeat("~", 255) + string(rune('A'+i))
	}
	if _, ok, errs := ParseAuth(&AuthDefinition{Scheme: "bearer", Credentials: creds}, nil, true, authLimits); !ok || errs != nil {
		t.Fatalf("16 long credentials: ok %v, errs %v", ok, errs)
	}
}

// The credentials are copied: changing the definition afterwards does not
// change the block.
func TestParseAuth_CredentialsCopied(t *testing.T) {
	def := &AuthDefinition{Scheme: "bearer", Credentials: []string{"t1"}}
	a, _, _ := ParseAuth(def, nil, true, authLimits)
	def.Credentials[0] = "changed"
	if got := a.Credentials(); got[0] != "t1" {
		t.Fatalf("credentials = %v", got)
	}
	a.Credentials()[0] = "changed"
	if got := a.Credentials(); got[0] != "t1" {
		t.Fatalf("Credentials() returned the internal slice: %v", got)
	}
}

// covers: AC-010, AC-011, AC-012
func TestParseAuth_InvalidBlocks_ReportedOnAuth(t *testing.T) {
	seventeen := make([]string, 17)
	for i := range seventeen {
		seventeen[i] = "c" + strings.Repeat("x", i)
	}
	tests := []struct {
		name string
		def  AuthDefinition
		want []string
	}{
		{"AC-010 unknown scheme", AuthDefinition{Scheme: "basic", Credentials: []string{"t"}}, []string{"scheme must be bearer or api_key"}},
		{"AC-010 no credentials", AuthDefinition{Scheme: "bearer"}, []string{"credentials must list at least one credential"}},
		{"AC-010 credential with a space", AuthDefinition{Scheme: "bearer", Credentials: []string{"ok", "a b"}},
			[]string{"credentials[1] must be 1 to 256 visible ASCII characters"}},
		{"AC-010 credential of 257 characters", AuthDefinition{Scheme: "bearer", Credentials: []string{strings.Repeat("a", 257)}},
			[]string{"credentials[0] must be 1 to 256 visible ASCII characters"}},
		{"AC-010 empty credential", AuthDefinition{Scheme: "bearer", Credentials: []string{""}},
			[]string{"credentials[0] must be 1 to 256 visible ASCII characters"}},
		{"AC-010 non-ASCII credential", AuthDefinition{Scheme: "bearer", Credentials: []string{"tök"}},
			[]string{"credentials[0] must be 1 to 256 visible ASCII characters"}},
		{"AC-011 too many credentials", AuthDefinition{Scheme: "bearer", Credentials: seventeen},
			[]string{"credentials lists 17 credentials; the maximum is 16"}},
		{"AC-012 header on bearer", AuthDefinition{Scheme: "bearer", Header: strPtr("X-Key"), Credentials: []string{"t"}},
			[]string{"header is only allowed with the api_key scheme"}},
		{"AC-012 api_key without header", AuthDefinition{Scheme: "api_key", Credentials: []string{"k"}},
			[]string{"header is required with the api_key scheme"}},
		{"AC-012 invalid header", AuthDefinition{Scheme: "api_key", Header: strPtr("X Key"), Credentials: []string{"k"}},
			[]string{"header must be a valid header name"}},
		{"AC-012 empty header", AuthDefinition{Scheme: "api_key", Header: strPtr(""), Credentials: []string{"k"}},
			[]string{"header must be a valid header name"}},
		{"AC-012 Authorization header", AuthDefinition{Scheme: "api_key", Header: strPtr("authorization"), Credentials: []string{"k"}},
			[]string{"header must not be authorization"}},
		{"AC-012 namespace header", AuthDefinition{Scheme: "api_key", Header: strPtr("X-Mock-Namespace"), Credentials: []string{"k"}},
			[]string{"header must not be X-Mock-Namespace"}},
		{"several problems at once", AuthDefinition{Scheme: "api_key", Credentials: []string{"a b"}}, []string{
			"header is required with the api_key scheme",
			"credentials[0] must be 1 to 256 visible ASCII characters",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok, errs := ParseAuth(&tt.def, nil, true, authLimits)
			if ok {
				t.Fatal("ok = true, want false")
			}
			if got := reasonsOn(errs, "auth"); !reflect.DeepEqual(got, tt.want) || len(errs) != len(tt.want) {
				t.Fatalf("errors = %v, want auth %v", errs, tt.want)
			}
		})
	}
}

// No reason quotes a credential: they are reported by index.
//
// covers: AC-010
func TestParseAuth_Reasons_NeverQuoteCredentials(t *testing.T) {
	const secret = "admin-visible-key"
	_, _, errs := ParseAuth(&AuthDefinition{Scheme: "nope", Header: strPtr("X K"), Credentials: []string{secret, secret + " x"}}, nil, true, authLimits)
	if len(errs) == 0 {
		t.Fatal("no errors")
	}
	for _, e := range errs {
		if strings.Contains(e.Reason, secret) {
			t.Fatalf("reason %q quotes the credential", e.Reason)
		}
	}
}

// covers: AC-018
func TestParseAuth_UnauthorizedResponse_RulesOfResponse(t *testing.T) {
	ok403 := &ResponseDefinition{
		StatusCode: 403,
		Headers:    []Header{{Name: "WWW-Authenticate", Value: `Bearer error="invalid_token"`}},
		BodyKind:   BodyJSON,
		Body:       []byte(`{"message":"token {{header.X-Request-Id | default:'none'}} for {{path.id}} rejected"}`),
	}
	a, ok, errs := ParseAuth(&AuthDefinition{Scheme: "bearer", Credentials: []string{"t"}, Unauthorized: ok403}, []string{"id"}, true, authLimits)
	if !ok || errs != nil {
		t.Fatalf("valid rejection: ok %v, errs %v", ok, errs)
	}
	resp, custom := a.Unauthorized()
	if !custom || resp.StatusCode() != 403 || len(resp.Headers()) != 1 {
		t.Fatalf("Unauthorized() = %+v, %v", resp, custom)
	}

	tests := []struct {
		name string
		resp ResponseDefinition
		want []string
	}{
		{"AC-018 status 200", ResponseDefinition{StatusCode: 200}, []string{"unauthorized_response.status_code must be between 400 and 599"}},
		{"status 399", ResponseDefinition{StatusCode: 399}, []string{"unauthorized_response.status_code must be between 400 and 599"}},
		{"status 600", ResponseDefinition{StatusCode: 600}, []string{"unauthorized_response.status_code must be between 400 and 599"}},
		{"AC-018 invalid template", ResponseDefinition{StatusCode: 401, BodyKind: BodyJSON, Body: []byte(`{"a":"{{cookie.sid}}"}`)},
			[]string{`unauthorized_response.body: {{cookie.sid}}: unknown source "cookie"`}},
		{"unknown path parameter", ResponseDefinition{StatusCode: 401, BodyKind: BodyJSON, Body: []byte(`{"a":"{{path.user}}"}`)},
			[]string{`unauthorized_response.body: {{path.user}}: unknown path parameter "user"`}},
		{"header without name", ResponseDefinition{StatusCode: 401, Headers: []Header{{Value: "x"}}},
			[]string{"unauthorized_response.headers: name is required"}},
		{"too many headers", ResponseDefinition{StatusCode: 401, Headers: slices.Repeat([]Header{{Name: "X-A", Value: "1"}}, 33)},
			[]string{"unauthorized_response.headers: declares 33 headers; the maximum is 32"}},
		{"text without content type", ResponseDefinition{StatusCode: 401, BodyKind: BodyText, Body: []byte("no")},
			[]string{"unauthorized_response.body: " + reasonsOn(textWithoutContentType(t), "body")[0]}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok, errs := ParseAuth(&AuthDefinition{Scheme: "bearer", Credentials: []string{"t"}, Unauthorized: &tt.resp}, []string{"id"}, true, authLimits)
			if ok {
				t.Fatal("ok = true, want false")
			}
			if got := reasonsOn(errs, "auth"); !reflect.DeepEqual(got, tt.want) || len(errs) != len(tt.want) {
				t.Fatalf("errors = %v, want auth %v", errs, tt.want)
			}
		})
	}
}

// textWithoutContentType returns the errors ParseResponse reports for a text
// body without a Content-Type header, so the test does not copy its wording.
func textWithoutContentType(t *testing.T) []FieldError {
	t.Helper()
	_, errs := ParseResponse(401, nil, BodyText, []byte("no"), nil, true, authLimits)
	if len(errs) != 1 {
		t.Fatalf("ParseResponse errors = %v", errs)
	}
	return errs
}

func mustAuth(t testing.TB, def AuthDefinition) Auth {
	t.Helper()
	a, ok, errs := ParseAuth(&def, nil, true, authLimits)
	if !ok {
		t.Fatalf("ParseAuth(%+v) errors = %v", def, errs)
	}
	return a
}

func headers(pairs ...string) fakeRequest {
	h := map[string][]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		h[pairs[i]] = append(h[pairs[i]], pairs[i+1])
	}
	return fakeRequest{headers: h}
}

// covers: AC-005, AC-006
func TestAuthAccepts_Bearer(t *testing.T) {
	a := mustAuth(t, AuthDefinition{Scheme: "bearer", Credentials: []string{"t1", "t2"}})
	tests := []struct {
		name string
		req  fakeRequest
		want bool
	}{
		{"AC-005 second token", headers("authorization", "Bearer t2"), true},
		{"AC-005 lower-case scheme", headers("authorization", "bearer t1"), true},
		{"AC-005 upper-case scheme", headers("authorization", "BEARER t1"), true},
		{"AC-006 no header", headers(), false},
		{"AC-006 unknown token", headers("authorization", "Bearer t3"), false},
		{"AC-006 token case differs", headers("authorization", "Bearer T1"), false},
		{"AC-006 basic scheme", headers("authorization", "Basic dDE6eA=="), false},
		{"AC-006 scheme without token", headers("authorization", "Bearer"), false},
		{"AC-006 scheme and space only", headers("authorization", "Bearer "), false},
		{"AC-006 token without scheme", headers("authorization", "t1"), false},
		{"two spaces", headers("authorization", "Bearer  t1"), false},
		{"token prefix", headers("authorization", "Bearer t"), false},
		{"token suffix", headers("authorization", "Bearer t1x"), false},
		{"first value counts", headers("authorization", "Bearer bad", "authorization", "Bearer t1"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := a.Accepts(tt.req); got != tt.want {
				t.Fatalf("Accepts() = %v, want %v", got, tt.want)
			}
		})
	}
	if a.Accepts(nil) {
		t.Fatal("Accepts(nil) = true")
	}
}

// covers: AC-007, AC-008, AC-009
func TestAuthAccepts_APIKey(t *testing.T) {
	a := mustAuth(t, AuthDefinition{Scheme: "api_key", Header: strPtr("X-API-Key"), Credentials: []string{"k1", "k2"}})
	tests := []struct {
		name string
		req  fakeRequest
		want bool
	}{
		{"AC-007 second key", headers("x-api-key", "k2"), true},
		{"AC-007 first key", headers("x-api-key", "k1"), true},
		{"AC-008 no header", headers(), false},
		{"AC-008 unknown key", headers("x-api-key", "k3"), false},
		{"AC-008 key case differs", headers("x-api-key", "K1"), false},
		{"AC-008 key in Authorization", headers("authorization", "Bearer k1"), false},
		{"AC-009 first value counts", headers("x-api-key", "k3", "x-api-key", "k1"), false},
		{"empty value", headers("x-api-key", ""), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := a.Accepts(tt.req); got != tt.want {
				t.Fatalf("Accepts() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAuthChallenge_PerScheme(t *testing.T) {
	if got := mustAuth(t, AuthDefinition{Scheme: "bearer", Credentials: []string{"t"}}).Challenge(); got != `Bearer realm="mockserver"` {
		t.Fatalf("bearer Challenge() = %q", got)
	}
	key := mustAuth(t, AuthDefinition{Scheme: "api_key", Header: strPtr("X-API-Key"), Credentials: []string{"k"}})
	if got := key.Challenge(); got != `ApiKey header="X-API-Key"` {
		t.Fatalf("api_key Challenge() = %q", got)
	}
}
