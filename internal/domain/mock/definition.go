package mock

// OwnerID identifies the authenticated identity that owns a mock. It is an
// opaque, non-empty string here; identities are defined by the admin-auth
// feature.
type OwnerID string

// Definition is the unvalidated description of a mock, built by inbound
// adapters from a request. It deliberately has no ID or owner field: those
// come from the server and the authenticated identity, never from the
// request (AC-002). Optional numeric fields are pointers so that "absent"
// differs from 0.
type Definition struct {
	// Namespace is nil when the definition declares none (the mock then
	// belongs to DefaultNamespace); an empty string is invalid.
	Namespace *string
	Method    string
	Path      string

	// Headers and Query are the match criteria.
	Headers []Criterion
	Query   []Criterion

	StatusCode      int
	ResponseHeaders []Header
	BodyKind        BodyKind
	Body            []byte

	// DelayMs is a fixed delay; MinDelayMs and MaxDelayMs a random range.
	DelayMs    *int64
	MinDelayMs *int64
	MaxDelayMs *int64

	// TTLSeconds makes the mock expire that many seconds after its creation
	// or last update; nil means it never expires.
	TTLSeconds *int64

	// Auth protects the mock with a credential (data-plane-auth); nil
	// means the mock is unprotected.
	Auth *AuthDefinition
}

// AuthDefinition is the unvalidated auth block of a Definition.
type AuthDefinition struct {
	// Scheme is "bearer" or "api_key".
	Scheme string
	// Header names the API key header; nil when absent.
	Header *string
	// Credentials are the accepted tokens or keys.
	Credentials []string
	// Unauthorized is the custom rejection response; nil means the default
	// rejection.
	Unauthorized *ResponseDefinition
}

// ResponseDefinition is an unvalidated response: the fields ParseResponse
// takes, grouped.
type ResponseDefinition struct {
	StatusCode int
	Headers    []Header
	BodyKind   BodyKind
	Body       []byte
}
