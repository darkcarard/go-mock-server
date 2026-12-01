package mock

import (
	"crypto/subtle"
	"strconv"
	"strings"
)

// AuthScheme says how a protected mock's credential travels.
type AuthScheme uint8

// The authentication schemes (data-plane-auth FR-002, FR-003).
const (
	// AuthBearer reads the token from "Authorization: Bearer <token>".
	AuthBearer AuthScheme = iota + 1
	// AuthAPIKey reads the key from a named request header.
	AuthAPIKey
)

// String returns the scheme as written in a definition.
func (s AuthScheme) String() string {
	switch s {
	case AuthBearer:
		return "bearer"
	case AuthAPIKey:
		return "api_key"
	default:
		return ""
	}
}

// Credential and rejection limits (data-plane-auth FR-004, FR-006).
const (
	maxCredentialBytes     = 256
	minRejectionStatusCode = 400
)

// authField is the field every auth problem is reported on.
const authField = "auth"

// Auth is a validated, immutable auth block (data-plane-auth ADR-001). The
// zero value is not a valid block: a mock without auth has none, see
// Mock.Auth.
type Auth struct {
	scheme AuthScheme
	// header is the API key header as registered, for the representation
	// and the challenge; empty for bearer.
	header string
	// lookup is the lower-cased name of the header the credential is read
	// from.
	lookup      string
	credentials []string
	// credentialBytes holds the credentials as bytes, so Accepts converts
	// only the presented value.
	credentialBytes [][]byte
	// unauthorized is the custom rejection; nil means the default one.
	unauthorized *Response
}

// ParseAuth validates an auth block and reports every failure on the field
// "auth" (data-plane-auth FR-004): an unknown scheme, no credentials, more
// than lim.MaxAuthCredentials, a credential that is not 1 to 256 visible
// ASCII characters, a header on the bearer scheme, and on the api_key
// scheme a missing or invalid header or the header Authorization or
// X-Mock-Namespace. A credential is named by its index, never its value.
//
// The custom rejection is compiled with ParseResponse, with a status from
// 400 to 599 (FR-006, ADR-003); its problems are reported on "auth" with an
// "unauthorized_response." prefix. pathParams and checkPathParams are
// passed to ParseResponse.
//
// It returns ok=false without errors when def is nil: the mock is
// unprotected.
func ParseAuth(def *AuthDefinition, pathParams []string, checkPathParams bool, lim Limits) (Auth, bool, []FieldError) {
	if def == nil {
		return Auth{}, false, nil
	}
	var errs []FieldError
	fail := func(reason string) { errs = append(errs, FieldError{Field: authField, Reason: reason}) }

	a := Auth{}
	switch def.Scheme {
	case "bearer":
		a.scheme, a.lookup = AuthBearer, "authorization"
		if def.Header != nil {
			fail("header is only allowed with the api_key scheme")
		}
	case "api_key":
		a.scheme = AuthAPIKey
		switch {
		case def.Header == nil:
			fail("header is required with the api_key scheme")
		case !validHeaderName(*def.Header):
			fail("header must be a valid header name")
		case strings.EqualFold(*def.Header, "Authorization"), strings.EqualFold(*def.Header, "X-Mock-Namespace"):
			fail("header must not be " + *def.Header)
		default:
			a.header, a.lookup = *def.Header, strings.ToLower(*def.Header)
		}
	default:
		fail("scheme must be bearer or api_key")
	}

	switch n := len(def.Credentials); {
	case n == 0:
		fail("credentials must list at least one credential")
	case n > lim.MaxAuthCredentials:
		fail("credentials lists " + strconv.Itoa(n) + " credentials; the maximum is " + strconv.Itoa(lim.MaxAuthCredentials))
	}
	for i, c := range def.Credentials {
		if !validCredential(c) {
			fail("credentials[" + strconv.Itoa(i) + "] must be 1 to 256 visible ASCII characters")
		}
	}
	a.credentials = append([]string(nil), def.Credentials...)
	a.credentialBytes = make([][]byte, len(a.credentials))
	for i, c := range a.credentials {
		a.credentialBytes[i] = []byte(c)
	}

	if u := def.Unauthorized; u != nil {
		resp, rerrs := ParseResponse(u.StatusCode, u.Headers, u.BodyKind, u.Body, pathParams, checkPathParams, lim)
		if u.StatusCode < minRejectionStatusCode || u.StatusCode > maxStatusCode {
			fail("unauthorized_response.status_code must be between 400 and 599")
		}
		for _, e := range rerrs {
			if e.Field == "status_code" {
				continue // reported above with the rejection's own range
			}
			fail("unauthorized_response." + representationField(e.Field) + ": " + e.Reason)
		}
		a.unauthorized = &resp
	}

	if len(errs) > 0 {
		return Auth{}, false, errs
	}
	return a, true, nil
}

// representationField maps a ParseResponse field to the name of the member
// in the Admin API representation of unauthorized_response, which uses the
// members of response: its headers are "headers", not "response_headers".
func representationField(field string) string {
	switch field {
	case "response_headers", "response_headers[]":
		return "headers"
	default:
		return field
	}
}

// validCredential reports whether c is 1 to 256 bytes of visible ASCII
// (0x21–0x7E): no spaces, no control characters.
func validCredential(c string) bool {
	if len(c) == 0 || len(c) > maxCredentialBytes {
		return false
	}
	for i := 0; i < len(c); i++ {
		if c[i] < 0x21 || c[i] > 0x7e {
			return false
		}
	}
	return true
}

// validHeaderName reports whether name is an RFC 9110 token.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !isAlnum && !strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			return false
		}
	}
	return true
}

// Scheme returns the authentication scheme.
func (a Auth) Scheme() AuthScheme { return a.scheme }

// Header returns the API key header as registered, or "" for bearer.
func (a Auth) Header() string { return a.header }

// Credentials returns a copy of the accepted credentials.
func (a Auth) Credentials() []string { return append([]string(nil), a.credentials...) }

// Unauthorized returns the custom rejection response and true, or false
// when the mock uses the default rejection.
func (a Auth) Unauthorized() (Response, bool) {
	if a.unauthorized == nil {
		return Response{}, false
	}
	return *a.unauthorized, true
}

// bearerPrefix is the scheme name and the single space that precede a
// Bearer token; the name is compared case-insensitively (FR-002).
const bearerPrefix = "bearer "

// Accepts reports whether attrs carries one of the accepted credentials
// (data-plane-auth FR-002, FR-003). For bearer, the first Authorization
// value must be "Bearer", in any case, one space and the token; for
// api_key, the first value of the named header is the key.
//
// The presented value is compared with every credential, and the results
// are combined without returning early, so the time does not depend on
// which credential it is closest to (ADR-002). A length difference is not
// hidden: subtle.ConstantTimeCompare returns at once for it.
func (a Auth) Accepts(attrs RequestAttributes) bool {
	if attrs == nil {
		return false
	}
	value, ok := attrs.FirstHeader(a.lookup)
	if !ok {
		return false
	}
	if a.scheme == AuthBearer {
		if len(value) <= len(bearerPrefix) || !strings.EqualFold(value[:len(bearerPrefix)], bearerPrefix) {
			return false
		}
		value = value[len(bearerPrefix):]
	}
	presented := []byte(value)
	match := 0
	for _, c := range a.credentialBytes {
		match |= subtle.ConstantTimeCompare(presented, c)
	}
	return match == 1
}

// Challenge returns the WWW-Authenticate value of the default rejection
// (data-plane-auth FR-005).
func (a Auth) Challenge() string {
	if a.scheme == AuthAPIKey {
		return `ApiKey header="` + a.header + `"`
	}
	return `Bearer realm="mockserver"`
}
