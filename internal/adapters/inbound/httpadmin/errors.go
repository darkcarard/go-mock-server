// Package httpadmin is the inbound HTTP adapter of the Admin API: routing,
// authentication, strict request decoding, the wire representation of mocks
// and the JSON error writer. It translates HTTP to use case calls and errors
// to responses, and holds no business rules.
package httpadmin

import (
	"encoding/json"
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Stable error codes of the Admin API error body (ADR-005). They are part of
// the public contract and must not change once released.
const (
	CodeUnauthenticated      = "unauthenticated"
	CodeForbidden            = "forbidden"
	CodeMockLocked           = "mock_locked"
	CodeInternal             = "internal"
	CodeMalformedRequest     = "malformed_request"
	CodeUnknownField         = "unknown_field"
	CodeInvalidMock          = "invalid_mock"
	CodeInvalidQuery         = "invalid_query"
	CodeMockNotFound         = "mock_not_found"
	CodeNotFound             = "not_found"
	CodeMethodNotAllowed     = "method_not_allowed"
	CodeMockDuplicate        = "mock_duplicate"
	CodeMockAmbiguous        = "mock_ambiguous"
	CodeRequestTooLarge      = "request_too_large"
	CodeUnsupportedMediaType = "unsupported_media_type"
	// CodeNotReady answers every request while the stored mocks are
	// loading (embedded-storage FR-007).
	CodeNotReady = "not_ready"
)

// maxEchoedIDBytes caps the requested ID echoed in a 404 mock_id, because
// that value comes from the client.
const maxEchoedIDBytes = 64

// Request-shape errors raised inside this adapter. Wrap them in a
// *RequestError to add the detail shown in the error message.
var (
	errMalformedRequest     = errors.New("malformed request")
	errUnknownField         = errors.New("unknown field")
	errUnsupportedMediaType = errors.New("unsupported media type")
	errRouteNotFound        = errors.New("route not found")
	errMethodNotAllowed     = errors.New("method not allowed")
	errNotReady             = errors.New("not ready")
)

// RequestError is a request-shape error with a client-facing detail, such as
// the JSON path of an unknown field. Detail must never contain secrets or
// request bodies.
type RequestError struct {
	// Kind is one of the adapter's request-shape sentinels.
	Kind error
	// Detail replaces the default message when not empty.
	Detail string
}

// Error implements error.
func (e *RequestError) Error() string {
	if e.Detail == "" {
		return e.Kind.Error()
	}
	return e.Kind.Error() + ": " + e.Detail
}

// Unwrap returns Kind.
func (e *RequestError) Unwrap() error { return e.Kind }

// MethodNotAllowedError reports a known route requested with a method it
// does not serve. Allow is the value of the Allow header, e.g. "GET, PUT".
type MethodNotAllowedError struct {
	Allow string
}

// Error implements error.
func (e *MethodNotAllowedError) Error() string { return errMethodNotAllowed.Error() }

// Unwrap returns errMethodNotAllowed.
func (e *MethodNotAllowedError) Unwrap() error { return errMethodNotAllowed }

// errorBody is the JSON error envelope:
// {"error":{"code":"...","message":"...","mock_id":"..."}}.
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	MockID  string        `json:"mock_id,omitempty"`
	Fields  []fieldDetail `json:"fields,omitempty"`
}

// fieldDetail is one invalid field of a rejected definition (AC-062).
type fieldDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// unauthenticatedBody is the single body of every 401, whatever the cause
// (FR-004), so that callers cannot tell a missing key from a wrong one.
var unauthenticatedBody = []byte(`{"error":{"code":"unauthenticated","message":"a valid API key is required"}}`)

// internalBody is the body of every 500. It is also the fallback when a body
// cannot be marshaled, so that writing an error never panics.
var internalBody = []byte(`{"error":{"code":"internal","message":"internal server error"}}`)

// WriteError writes err as a JSON error response, following the error table
// of the admin-api technical spec:
//
//   - auth.ErrUnauthenticated: 401, WWW-Authenticate: Bearer, fixed body.
//   - auth.ErrForbidden: 403 forbidden, with mock_id when known.
//   - auth.ErrMockLocked: 423 mock_locked, with mock_id when known.
//   - mock.ErrMockNotFound: 404 mock_not_found, mock_id = requested ID
//     (at most 64 bytes).
//   - mock.ErrMockAlreadyExists / ErrMockAmbiguous: 409 mock_duplicate /
//     mock_ambiguous, mock_id = conflicting mock.
//   - mock.ErrInvalidMock: 400 invalid_mock, with fields.
//   - admin.ErrInvalidQuery: 400 invalid_query, naming the parameter.
//   - malformed body, unknown field, unsupported media type, body too large:
//     400, 400, 415, 413.
//   - unknown route: 404 not_found; known route, wrong method: 405
//     method_not_allowed with Allow.
//   - stored mocks still loading: 503 not_ready (embedded-storage FR-007).
//   - anything else: 500 internal, with no detail. Callers log the cause.
func WriteError(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrUnauthenticated) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeBody(w, http.StatusUnauthorized, unauthenticatedBody)
		return
	}

	if writeAdminAPIError(w, err) {
		return
	}

	var mockID string
	var denied *auth.DeniedError
	if errors.As(err, &denied) {
		mockID = string(denied.MockID)
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorDetail{
			Code:    CodeForbidden,
			Message: "only the owner or an admin may modify this mock",
			MockID:  mockID,
		})
	case errors.Is(err, auth.ErrMockLocked):
		writeJSON(w, http.StatusLocked, errorDetail{
			Code:    CodeMockLocked,
			Message: "the mock is locked; unlock it first",
			MockID:  mockID,
		})
	default:
		writeBody(w, http.StatusInternalServerError, internalBody)
	}
}

// writeAdminAPIError writes the errors that admin-api added to the table and
// reports whether err was one of them. The admin-auth mappings and the 500
// fallback stay in WriteError, byte for byte.
func writeAdminAPIError(w http.ResponseWriter, err error) bool {
	var (
		notFound   *mock.NotFoundError
		conflict   *mock.ConflictError
		invalid    *mock.ValidationError
		query      *admin.QueryError
		request    *RequestError
		notAllowed *MethodNotAllowedError
		tooLarge   *http.MaxBytesError
	)
	switch {
	case errors.As(err, &notFound):
		writeJSON(w, http.StatusNotFound, errorDetail{
			Code:    CodeMockNotFound,
			Message: "no active mock has this ID",
			MockID:  truncateUTF8(notFound.ID, maxEchoedIDBytes),
		})
	case errors.As(err, &conflict) && errors.Is(err, mock.ErrMockAlreadyExists):
		writeJSON(w, http.StatusConflict, errorDetail{
			Code:    CodeMockDuplicate,
			Message: "an active mock already has this signature",
			MockID:  string(conflict.ConflictingID),
		})
	case errors.As(err, &conflict) && errors.Is(err, mock.ErrMockAmbiguous):
		writeJSON(w, http.StatusConflict, errorDetail{
			Code:    CodeMockAmbiguous,
			Message: "a request could match this mock and an active mock with equal precedence",
			MockID:  string(conflict.ConflictingID),
		})
	case errors.As(err, &invalid):
		fields := make([]fieldDetail, len(invalid.Fields))
		for i, f := range invalid.Fields {
			fields[i] = fieldDetail{Field: f.Field, Message: f.Reason}
		}
		writeJSON(w, http.StatusBadRequest, errorDetail{
			Code:    CodeInvalidMock,
			Message: "the mock definition is invalid",
			Fields:  fields,
		})
	case errors.As(err, &query):
		writeJSON(w, http.StatusBadRequest, errorDetail{
			Code:    CodeInvalidQuery,
			Message: "invalid query parameter " + query.Param + ": " + query.Reason,
		})
	case errors.As(err, &tooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, errorDetail{
			Code:    CodeRequestTooLarge,
			Message: "the request body is too large",
		})
	case errors.As(err, &notAllowed):
		w.Header().Set("Allow", notAllowed.Allow)
		writeJSON(w, http.StatusMethodNotAllowed, errorDetail{
			Code:    CodeMethodNotAllowed,
			Message: "this method is not allowed on this resource",
		})
	case errors.Is(err, errNotReady):
		writeJSON(w, http.StatusServiceUnavailable, errorDetail{
			Code:    CodeNotReady,
			Message: "the server is loading its mocks",
		})
	case errors.Is(err, errRouteNotFound):
		writeJSON(w, http.StatusNotFound, errorDetail{Code: CodeNotFound, Message: "no such route"})
	case errors.Is(err, errUnsupportedMediaType):
		writeJSON(w, http.StatusUnsupportedMediaType, errorDetail{
			Code:    CodeUnsupportedMediaType,
			Message: "the request body must be application/json",
		})
	case errors.Is(err, errUnknownField):
		writeJSON(w, http.StatusBadRequest, errorDetail{
			Code:    CodeUnknownField,
			Message: detailOr(err, &request, "the body has an unknown field"),
		})
	case errors.Is(err, errMalformedRequest):
		writeJSON(w, http.StatusBadRequest, errorDetail{
			Code:    CodeMalformedRequest,
			Message: detailOr(err, &request, "the body is not a valid JSON object"),
		})
	default:
		return false
	}
	return true
}

// detailOr returns the detail of a *RequestError in err, or fallback.
func detailOr(err error, target **RequestError, fallback string) string {
	if errors.As(err, target) && (*target).Detail != "" {
		return (*target).Detail
	}
	return fallback
}

// truncateUTF8 cuts s to at most n bytes without splitting a UTF-8 sequence.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 {
		r, size := utf8.DecodeLastRuneInString(s)
		if r != utf8.RuneError || size > 1 {
			break
		}
		s = s[:len(s)-1]
	}
	return s
}

// writeJSON writes d with status. If d cannot be marshaled, which cannot
// happen for a struct of strings, it writes the fixed 500 body instead of
// panicking.
func writeJSON(w http.ResponseWriter, status int, d errorDetail) {
	body, err := json.Marshal(errorBody{Error: d})
	if err != nil {
		writeBody(w, http.StatusInternalServerError, internalBody)
		return
	}
	writeBody(w, status, body)
}

func writeBody(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
