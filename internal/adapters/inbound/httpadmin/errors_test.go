package httpadmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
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

// covers: admin-auth/AC-035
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

// covers: admin-auth/AC-036
func TestWriteError_Locked_423NamingMockAndUnlockFirst(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, &auth.DeniedError{Kind: auth.ErrMockLocked, MockID: testMockID})
	if rec.Code != http.StatusLocked {
		t.Fatalf("status = %d, want 423", rec.Code)
	}
	got := decodeError(t, rec)
	want := errorDetail{Code: CodeMockLocked, Message: "the mock is locked; unlock it first", MockID: testMockID}
	if !reflect.DeepEqual(got, want) {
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
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("WriteError(%v) body = %+v, want %+v", err, got, want)
		}
	}
}

// covers: admin-api/FR-015
func TestWriteError_AdminAPIErrors_MapToStatusCodeAndMockID(t *testing.T) {
	const otherID = "0f1c2a9e-1b2c-4d3e-8f40-123456789abc"
	tests := []struct {
		name   string
		err    error
		status int
		code   string
		mockID string
	}{
		{"not found", &mock.NotFoundError{ID: testMockID}, 404, CodeMockNotFound, testMockID},
		{"wrapped not found", fmt.Errorf("getting: %w", &mock.NotFoundError{ID: "nope"}), 404, CodeMockNotFound, "nope"},
		{"duplicate", &mock.ConflictError{Kind: mock.ErrMockAlreadyExists, ConflictingID: otherID}, 409, CodeMockDuplicate, otherID},
		{"ambiguous", &mock.ConflictError{Kind: mock.ErrMockAmbiguous, ConflictingID: otherID}, 409, CodeMockAmbiguous, otherID},
		{"invalid query", &admin.QueryError{Param: "limit", Reason: "must be between 1 and 500"}, 400, CodeInvalidQuery, ""},
		{"malformed", &RequestError{Kind: errMalformedRequest}, 400, CodeMalformedRequest, ""},
		{"unknown field", &RequestError{Kind: errUnknownField, Detail: "unknown field response.bdy"}, 400, CodeUnknownField, ""},
		{"unsupported media type", errUnsupportedMediaType, 415, CodeUnsupportedMediaType, ""},
		{"too large", fmt.Errorf("reading body: %w", &http.MaxBytesError{Limit: 10}), 413, CodeRequestTooLarge, ""},
		{"route not found", errRouteNotFound, 404, CodeNotFound, ""},
		{"method not allowed", &MethodNotAllowedError{Allow: "GET, PUT, DELETE"}, 405, CodeMethodNotAllowed, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteError(rec, tt.err)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			got := decodeError(t, rec)
			if got.Code != tt.code || got.MockID != tt.mockID || got.Message == "" {
				t.Fatalf("body = %+v, want code %s, mock_id %q and a message", got, tt.code, tt.mockID)
			}
			if got.Fields != nil {
				t.Errorf("fields = %v, want absent", got.Fields)
			}
			if rec.Header().Get("WWW-Authenticate") != "" {
				t.Error("only 401 carries an authentication challenge")
			}
		})
	}
}

// covers: admin-api/FR-015
func TestWriteError_MessagesNameTheProblem(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{&admin.QueryError{Param: "limit", Reason: "must be between 1 and 500"}, "invalid query parameter limit: must be between 1 and 500"},
		{&RequestError{Kind: errUnknownField, Detail: "unknown field response.bdy"}, "unknown field response.bdy"},
		{&RequestError{Kind: errMalformedRequest, Detail: "response.status_code must be a number"}, "response.status_code must be a number"},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		WriteError(rec, tt.err)
		if got := decodeError(t, rec).Message; got != tt.want {
			t.Errorf("message = %q, want %q", got, tt.want)
		}
	}
}

// covers: admin-api/FR-015
func TestWriteError_MethodNotAllowed_SetsAllow(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, &MethodNotAllowedError{Allow: "GET, PUT, DELETE"})
	if got := rec.Header().Get("Allow"); got != "GET, PUT, DELETE" {
		t.Fatalf("Allow = %q, want GET, PUT, DELETE", got)
	}
}

// covers: admin-api/FR-015, admin-api/AC-062
func TestWriteError_InvalidMock_ListsEveryFieldWithMessage(t *testing.T) {
	err := fmt.Errorf("creating: %w", &mock.ValidationError{Fields: []mock.FieldError{
		{Field: "namespace", Reason: "must be lowercase"},
		{Field: "response.status_code", Reason: "must be between 200 and 599"},
	}})
	rec := httptest.NewRecorder()

	WriteError(rec, err)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	got := decodeError(t, rec)
	want := []fieldDetail{
		{Field: "namespace", Message: "must be lowercase"},
		{Field: "response.status_code", Message: "must be between 200 and 599"},
	}
	if got.Code != CodeInvalidMock || !reflect.DeepEqual(got.Fields, want) {
		t.Fatalf("body = %+v, want invalid_mock with fields %v", got, want)
	}
}

// covers: admin-api/FR-015
func TestWriteError_LongOrInvalidRequestedID_TruncatedTo64BytesOfUTF8(t *testing.T) {
	long := strings.Repeat("a", 63) + "ñ" + strings.Repeat("b", 100) // ñ spans bytes 64-65
	rec := httptest.NewRecorder()

	WriteError(rec, &mock.NotFoundError{ID: long})

	got := decodeError(t, rec).MockID
	if got != strings.Repeat("a", 63) {
		t.Fatalf("mock_id = %q (%d bytes), want the first 63 bytes without a split rune", got, len(got))
	}
}

// covers: admin-api/FR-015
func TestWriteError_AdminAuthResponses_ByteIdentical(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{auth.ErrUnauthenticated, `{"error":{"code":"unauthenticated","message":"a valid API key is required"}}`},
		{&auth.DeniedError{Kind: auth.ErrForbidden, MockID: testMockID}, `{"error":{"code":"forbidden","message":"only the owner or an admin may modify this mock","mock_id":"` + testMockID + `"}}`},
		{&auth.DeniedError{Kind: auth.ErrMockLocked, MockID: testMockID}, `{"error":{"code":"mock_locked","message":"the mock is locked; unlock it first","mock_id":"` + testMockID + `"}}`},
		{auth.ErrForbidden, `{"error":{"code":"forbidden","message":"only the owner or an admin may modify this mock"}}`},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		WriteError(rec, tt.err)
		if got := rec.Body.String(); got != tt.want {
			t.Errorf("body = %s\nwant   %s", got, tt.want)
		}
	}
}

// covers: admin-api/FR-015, admin-api/AC-063
func TestWriteError_InternalFailure_FixedBodyWithoutDetail(t *testing.T) {
	secret := "mongodb://admin:hunter2@db/mocks: stored body {\"card\":\"4111\"}"
	for _, err := range []error{
		errors.New(secret),
		fmt.Errorf("saving mock: %w", errors.New(secret)),
		&mock.ConflictError{Kind: errors.New("unknown kind " + secret)},
	} {
		rec := httptest.NewRecorder()
		WriteError(rec, err)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		if got := rec.Body.String(); got != string(internalBody) {
			t.Fatalf("body = %s, want the fixed internal body", got)
		}
	}
}
