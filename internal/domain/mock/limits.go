package mock

// Limits holds the server-wide maximums that a definition is validated
// against. The values come from configuration; this package defines no
// defaults.
type Limits struct {
	// MaxDelayMs is the largest accepted delay_ms, min_delay_ms or
	// max_delay_ms, in milliseconds.
	MaxDelayMs int64
	// MaxTTLSeconds is the largest accepted ttl_seconds.
	MaxTTLSeconds int64
	// MaxTemplateBytes is the largest accepted response body, in bytes.
	MaxTemplateBytes int
	// MaxCriteria is the largest accepted number of match criteria, headers
	// and query combined.
	MaxCriteria int
	// MaxResponseHeaders is the largest accepted number of response headers.
	MaxResponseHeaders int
	// MaxAuthCredentials is the largest accepted number of credentials in
	// an auth block (data-plane-auth FR-004).
	MaxAuthCredentials int
}
