// Package httpmock is the Data Plane HTTP adapter (mock-engine). It turns
// requests into engine calls, writes the matched mock's response, and
// answers the responses the server generates itself: no match, render
// failures, invalid or conflicting namespaces and the reserved /_mockserver
// endpoints.
// It never imports httpadmin (mock-engine ADR-008).
package httpmock

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Error codes of engine responses (mock-engine FR-003, FR-008, FR-009,
// FR-012, FR-013, FR-016; embedded-storage FR-007).
const (
	codeInvalidNamespace  = "invalid_namespace"
	codeNamespaceConflict = "namespace_conflict"
	codeNoMockMatched     = "no_mock_matched"
	codeRenderFailed      = "render_failed"
	codeResponseTooLarge  = "response_too_large"
	codeNotFound          = "not_found"
	codeMethodNotAllowed  = "method_not_allowed"
	codeInternal          = "internal"
	codeNotReady          = "not_ready"
	codeUnauthorized      = "unauthorized"
)

// messageUnauthorized is the message of the default rejection. It never
// quotes the presented credential (data-plane-auth AC-016).
const messageUnauthorized = "a valid credential is required"

// messageNotReady is the message of the not_ready response
// (embedded-storage technical spec, Inbound adapters).
const messageNotReady = "the server is loading its mocks"

// engineError is the body of an engine error response. It has the shape of
// the admin-auth error body (admin-auth/ADR-005), extended with the fields
// of the no-match response (FR-008).
type engineError struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	MockID    string `json:"mock_id,omitempty"`
	Method    string `json:"method,omitempty"`
	Path      string `json:"path,omitempty"`
	Namespace string `json:"namespace,omitempty"`
}

// internalBody is the fixed body of an unexpected failure: no detail.
const internalBody = `{"error":{"code":"internal","message":"internal server error"}}`

// writeEngineJSON writes an engine response: status, the JSON body, and the
// headers every engine response carries, Content-Type: application/json and
// Cache-Control: no-store (FR-014), plus the body's Content-Length.
func writeEngineJSON(w http.ResponseWriter, status int, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// writeDefaultRejection writes the default rejection of a protected mock
// (data-plane-auth FR-005): 401, the scheme's WWW-Authenticate challenge,
// and the engine error body with code unauthorized and the mock ID.
func writeDefaultRejection(w http.ResponseWriter, challenge string, id mock.ID) {
	w.Header().Set("WWW-Authenticate", challenge)
	writeEngineError(w, http.StatusUnauthorized, errorDetail{
		Code:    codeUnauthorized,
		Message: messageUnauthorized,
		MockID:  string(id),
	})
}

// writeEngineError writes an engine error response with the given status
// and detail. An encoding failure, which cannot happen for these string
// fields, becomes the fixed internal error.
func writeEngineError(w http.ResponseWriter, status int, d errorDetail) {
	body, err := json.Marshal(engineError{Error: d})
	if err != nil {
		writeEngineJSON(w, http.StatusInternalServerError, []byte(internalBody))
		return
	}
	writeEngineJSON(w, status, body)
}
