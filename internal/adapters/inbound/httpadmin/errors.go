// Package httpadmin is the inbound HTTP adapter of the Admin API. This file
// and auth.go hold the pieces delivered by admin-auth: the authentication
// middleware and the JSON error writer, which admin-api reuses.
package httpadmin

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

// Stable error codes of the Admin API error body (ADR-005). They are part of
// the public contract and must not change once released.
const (
	CodeUnauthenticated = "unauthenticated"
	CodeForbidden       = "forbidden"
	CodeMockLocked      = "mock_locked"
	CodeInternal        = "internal"
)

// errorBody is the JSON error envelope:
// {"error":{"code":"...","message":"...","mock_id":"..."}}.
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	MockID  string `json:"mock_id,omitempty"`
}

// unauthenticatedBody is the single body of every 401, whatever the cause
// (FR-004), so that callers cannot tell a missing key from a wrong one.
var unauthenticatedBody = []byte(`{"error":{"code":"unauthenticated","message":"a valid API key is required"}}`)

// internalBody is the body of every 500. It is also the fallback when a body
// cannot be marshaled, so that writing an error never panics.
var internalBody = []byte(`{"error":{"code":"internal","message":"internal server error"}}`)

// WriteError writes err as a JSON error response:
//
//   - auth.ErrUnauthenticated: 401, WWW-Authenticate: Bearer, fixed body.
//   - auth.ErrForbidden: 403, code "forbidden", with mock_id when known.
//   - auth.ErrMockLocked: 423, code "mock_locked", with mock_id when known.
//   - anything else: 500, code "internal", with no detail.
//
// admin-api adds the mappings of its own errors before the 500 fallback.
func WriteError(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrUnauthenticated) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeBody(w, http.StatusUnauthorized, unauthenticatedBody)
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
