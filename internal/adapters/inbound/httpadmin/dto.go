package httpadmin

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strconv"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// mockRequest is the request representation of a mock (FR-007). Read-only
// fields are decoded as raw values and dropped, so a representation returned
// by a read can be sent back unchanged (AC-015, ADR-009). For optional
// fields, null means absent.
type mockRequest struct {
	// Read-only: accepted with any value and ignored.
	ID        jsontext.Value `json:"id"`
	OwnerID   jsontext.Value `json:"owner_id"`
	Locked    jsontext.Value `json:"locked"`
	CreatedAt jsontext.Value `json:"created_at"`
	UpdatedAt jsontext.Value `json:"updated_at"`
	ExpiresAt jsontext.Value `json:"expires_at"`
	DeletedAt jsontext.Value `json:"deleted_at"`
	DeletedBy jsontext.Value `json:"deleted_by"`
	PurgeAt   jsontext.Value `json:"purge_at"`

	Namespace  *string         `json:"namespace"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	Match      matchDTO        `json:"match"`
	Response   responseRequest `json:"response"`
	DelayMs    *int64          `json:"delay_ms"`
	MinDelayMs *int64          `json:"min_delay_ms"`
	MaxDelayMs *int64          `json:"max_delay_ms"`
	TTLSeconds *int64          `json:"ttl_seconds"`
}

// errNullValue reports a null where a string is required: a criterion value
// or a response header name or value. decodeBody turns it into
// malformed_request naming the path.
var errNullValue = errors.New("must not be null")

// nonNullString is a string that rejects JSON null instead of decoding it as
// "", so that a null criterion or header never becomes an empty value.
type nonNullString string

// UnmarshalJSONFrom implements json.UnmarshalerFrom.
func (s *nonNullString) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == 'n' {
		if err := dec.SkipValue(); err != nil {
			return err
		}
		return errNullValue
	}
	var v string
	if err := json.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	*s = nonNullString(v)
	return nil
}

type matchDTO struct {
	Headers map[string]nonNullString `json:"headers"`
	Query   map[string]nonNullString `json:"query"`
}

type headerDTO struct {
	Name  nonNullString `json:"name"`
	Value nonNullString `json:"value"`
}

type responseRequest struct {
	StatusCode int            `json:"status_code"`
	Headers    []*headerDTO   `json:"headers"` // pointers, to detect null elements
	Body       jsontext.Value `json:"body"`
	BodyText   *string        `json:"body_text"`
}

// definition maps the request to an unvalidated mock.Definition. The only
// check here is the body/body_text conflict (ADR-009); every other rule is
// domain validation, which runs after authorization.
func (r *mockRequest) definition() (mock.Definition, error) {
	def := mock.Definition{
		Namespace:       r.Namespace,
		Method:          r.Method,
		Path:            r.Path,
		Headers:         criteria(r.Match.Headers),
		Query:           criteria(r.Match.Query),
		StatusCode:      r.Response.StatusCode,
		ResponseHeaders: make([]mock.Header, len(r.Response.Headers)),
		DelayMs:         r.DelayMs,
		MinDelayMs:      r.MinDelayMs,
		MaxDelayMs:      r.MaxDelayMs,
		TTLSeconds:      r.TTLSeconds,
	}
	for i, h := range r.Response.Headers {
		if h == nil {
			return mock.Definition{}, &RequestError{
				Kind:   errMalformedRequest,
				Detail: "response.headers[" + strconv.Itoa(i) + "] must not be null",
			}
		}
		def.ResponseHeaders[i] = mock.Header{Name: string(h.Name), Value: string(h.Value)}
	}

	hasJSON := len(r.Response.Body) > 0 && r.Response.Body.Kind() != 'n'
	switch {
	case hasJSON && r.Response.BodyText != nil:
		return mock.Definition{}, &mock.ValidationError{Fields: []mock.FieldError{{
			Field:  "body",
			Reason: "use either body or body_text, not both",
		}}}
	case hasJSON:
		body := r.Response.Body.Clone()
		if err := body.Compact(); err != nil {
			return mock.Definition{}, &RequestError{Kind: errMalformedRequest, Detail: "response.body is not valid JSON"}
		}
		def.BodyKind, def.Body = mock.BodyJSON, body
	case r.Response.BodyText != nil:
		def.BodyKind, def.Body = mock.BodyText, []byte(*r.Response.BodyText)
	}
	return def, nil
}

// criteria turns a criteria object into a list; the domain sorts it.
func criteria(m map[string]nonNullString) []mock.Criterion {
	if len(m) == 0 {
		return nil
	}
	out := make([]mock.Criterion, 0, len(m))
	for name, value := range m {
		out = append(out, mock.Criterion{Name: name, Value: string(value)})
	}
	return out
}

// mockResponse is the response representation of a mock (FR-007).
type mockResponse struct {
	ID         string           `json:"id"`
	OwnerID    string           `json:"owner_id"`
	Locked     bool             `json:"locked"`
	CreatedAt  string           `json:"created_at"`
	UpdatedAt  string           `json:"updated_at"`
	ExpiresAt  *string          `json:"expires_at"`
	DeletedAt  *string          `json:"deleted_at"`
	DeletedBy  *string          `json:"deleted_by"`
	PurgeAt    *string          `json:"purge_at"`
	Namespace  string           `json:"namespace"`
	Method     string           `json:"method"`
	Path       string           `json:"path"`
	Match      matchDTO         `json:"match"`
	Response   responseResponse `json:"response"`
	DelayMs    *int64           `json:"delay_ms,omitempty"`
	MinDelayMs *int64           `json:"min_delay_ms,omitempty"`
	MaxDelayMs *int64           `json:"max_delay_ms,omitempty"`
	TTLSeconds *int64           `json:"ttl_seconds,omitempty"`
}

type responseResponse struct {
	StatusCode int            `json:"status_code"`
	Headers    []headerDTO    `json:"headers"`
	Body       jsontext.Value `json:"body,omitzero"`
	BodyText   *string        `json:"body_text,omitempty"`
}

// toMockResponse builds the representation of m.
func toMockResponse(m *mock.Mock) mockResponse {
	resp := m.Response()
	out := mockResponse{
		ID:        string(m.ID()),
		OwnerID:   string(m.Owner()),
		Locked:    m.Locked(),
		CreatedAt: timestamp(m.CreatedAt()),
		UpdatedAt: timestamp(m.UpdatedAt()),
		Namespace: string(m.Namespace()),
		Method:    string(m.Method()),
		Path:      m.Path().String(),
		Match: matchDTO{
			Headers: criteriaMap(m.Criteria().Headers()),
			Query:   criteriaMap(m.Criteria().Query()),
		},
		Response: responseResponse{
			StatusCode: resp.StatusCode(),
			Headers:    make([]headerDTO, 0, len(resp.Headers())),
		},
	}
	if at, ok := m.ExpiresAt(); ok {
		out.ExpiresAt = ptr(timestamp(at))
	}
	if d, ok := m.Deletion(); ok {
		out.DeletedAt = ptr(timestamp(d.At))
		out.DeletedBy = ptr(string(d.By))
		out.PurgeAt = ptr(timestamp(d.PurgeAt))
	}
	for _, h := range resp.Headers() {
		out.Response.Headers = append(out.Response.Headers, headerDTO{Name: nonNullString(h.Name), Value: nonNullString(h.Value)})
	}
	switch resp.BodyKind() {
	case mock.BodyJSON:
		out.Response.Body = jsontext.Value(resp.Body())
	case mock.BodyText:
		out.Response.BodyText = ptr(string(resp.Body()))
	}
	switch d := m.Delay(); d.Kind() {
	case mock.DelayFixed:
		out.DelayMs = ptr(d.MinMs())
	case mock.DelayRange:
		out.MinDelayMs, out.MaxDelayMs = ptr(d.MinMs()), ptr(d.MaxMs())
	}
	if ttl, ok := m.TTLSeconds(); ok {
		out.TTLSeconds = ptr(ttl)
	}
	return out
}

// marshalJSON encodes a response DTO with sorted map keys, so equal mocks
// always produce equal bytes.
func marshalJSON(v any) ([]byte, error) {
	return json.Marshal(v, json.Deterministic(true))
}

func criteriaMap(cs []mock.Criterion) map[string]nonNullString {
	out := make(map[string]nonNullString, len(cs))
	for _, c := range cs {
		out[c.Name] = nonNullString(c.Value)
	}
	return out
}

func timestamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func ptr[T any](v T) *T { return &v }
