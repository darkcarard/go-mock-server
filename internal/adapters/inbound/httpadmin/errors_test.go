package httpadmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

const testMockID = "6f1c2a9e-1b2c-4d3e-8f40-123456789abc"

// decodeError decodes a recorded error response body.
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var body errorBody
	dec := json.NewDecoder(rec.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	return body.Error
}

func TestWriteError_Unauthenticated_401WithChallengeAndFixedBody(t *testing.T) {
	for _, err := range []error{auth.ErrUnauthenticated, fmt.Errorf("checking key: %w", auth.ErrUnauthenticated)} {
		rec := httptest.NewRecorder()
		WriteError(rec, err)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
			t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
		}
		if got := rec.Body.String(); got != `{"error":{"code":"unauthenticated","message":"a valid API key is required"}}` {
			t.Fatalf("body = %s", got)
		}
		if rec.Header().Get("Content-Type") != "application/json" {
			t.Fatal("missing JSON content type")
		}
	}
}

// covers: AC-035
func TestWriteError_Forbidden_403NamingMock(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, fmt.Errorf("updating mock: %w", &auth.DeniedError{Kind: auth.ErrForbidden, MockID: testMockID}))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	got := decodeError(t, rec)
	if got.Code != CodeForbidden || got.MockID != testMockID || got.Message == "" {
		t.Fatalf("body = %+v, want code forbidden naming %s", got, testMockID)
	}
	if rec.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("403 must not carry an authentication challenge")
	}
}

// covers: AC-036
func TestWriteError_Locked_423NamingMockAndUnlockFirst(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, &auth.DeniedError{Kind: auth.ErrMockLocked, MockID: testMockID})
	if rec.Code != http.StatusLocked {
		t.Fatalf("status = %d, want 423", rec.Code)
	}
	got := decodeError(t, rec)
	want := errorDetail{Code: CodeMockLocked, Message: "the mock is locked; unlock it first", MockID: testMockID}
	if got != want {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
}

func TestWriteError_SentinelWithoutMock_OmitsMockID(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, auth.ErrForbidden)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := decodeError(t, rec); got.MockID != "" {
		t.Fatalf("mock_id = %q, want omitted", got.MockID)
	}
}

func TestWriteError_FixedBodies_AreValidEnvelopes(t *testing.T) {
	for _, body := range [][]byte{unauthenticatedBody, internalBody} {
		var decoded errorBody
		if err := json.Unmarshal(body, &decoded); err != nil || decoded.Error.Code == "" || decoded.Error.Message == "" {
			t.Fatalf("fixed body %s is not a valid error envelope: %v", body, err)
		}
	}
}

func TestWriteError_UnknownError_500WithoutDetail(t *testing.T) {
	for _, err := range []error{
		errors.New("database password=hunter2 rejected"),
		&auth.DeniedError{MockID: testMockID},
		nil,
	} {
		rec := httptest.NewRecorder()
		WriteError(rec, err)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("WriteError(%v) status = %d, want 500", err, rec.Code)
		}
		got := decodeError(t, rec)
		want := errorDetail{Code: CodeInternal, Message: "internal server error"}
		if got != want {
			t.Fatalf("WriteError(%v) body = %+v, want %+v", err, got, want)
		}
	}
}
