package httpadmin

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

var testAPILimits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 1024, MaxCriteria: 16, MaxResponseHeaders: 32, MaxAuthCredentials: 16}

func minimalMock(path string) string {
	return `{"method":"GET","path":"` + path + `","response":{"status_code":200,"body":{"ok":true}}}`
}

func (a *api) activeCount(t *testing.T) int {
	t.Helper()
	ms, err := a.repo.List(context.Background(), ports.ListQuery{Now: a.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return len(ms)
}

// covers: FR-005, AC-014
func TestCreateHandler_ValidDefinition_201WithLocationAndRepresentation(t *testing.T) {
	a := newAPI(t)

	rec := a.do(t, http.MethodPost, pathMocks, bobKey, minimalMock("/items"))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := object(t, rec.Body.Bytes())
	id := str(t, got["id"])
	if _, err := mock.ParseID(id); err != nil {
		t.Fatalf("id %q is not a server ID", id)
	}
	if loc := rec.Header().Get("Location"); loc != "/admin/v1/mocks/"+id {
		t.Errorf("Location = %q, want /admin/v1/mocks/%s", loc, id)
	}
	if str(t, got["owner_id"]) != "bob" || string(got["locked"]) != "false" {
		t.Errorf("owner_id/locked = %s/%s, want bob/false", got["owner_id"], got["locked"])
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
}

// covers: FR-005, AC-015
func TestCreateHandler_ReadOnlyFieldsInBody_IgnoredForServerValues(t *testing.T) {
	a := newAPI(t)
	body := `{"id":"6f1c2a9e-1b2c-4d3e-8f40-123456789abc","owner_id":"alice","locked":true,
		"created_at":"2000-01-01T00:00:00Z","updated_at":"2000-01-01T00:00:00Z","expires_at":"2000-01-01T00:00:00Z",
		"method":"GET","path":"/items","response":{"status_code":204}}`

	got := a.create(t, bobKey, body)

	if str(t, got["id"]) == "6f1c2a9e-1b2c-4d3e-8f40-123456789abc" || str(t, got["owner_id"]) != "bob" ||
		string(got["locked"]) != "false" || strings.HasPrefix(str(t, got["created_at"]), "2000") || string(got["expires_at"]) != "null" {
		t.Fatalf("representation %v kept client-sent read-only values", got)
	}
}

// covers: FR-005, AC-016
func TestCreateHandler_SameSignature_409DuplicateNamingExisting(t *testing.T) {
	a := newAPI(t)
	existing := str(t, a.create(t, bobKey, minimalMock("/items/{id}"))["id"])

	got := assertAPIError(t, a.do(t, http.MethodPost, pathMocks, carolKey, minimalMock("/items/{other}")), http.StatusConflict, CodeMockDuplicate)

	if got.Code != CodeMockDuplicate || got.MockID != existing {
		t.Fatalf("error = %+v, want mock_duplicate naming %s", got, existing)
	}
}

// covers: FR-005, AC-017
func TestCreateHandler_AmbiguousCriteria_409NamingConflict(t *testing.T) {
	a := newAPI(t)
	existing := str(t, a.create(t, bobKey, `{"method":"GET","path":"/items","match":{"headers":{"X-Env":"prod"}},"response":{"status_code":204}}`)["id"])

	got := assertAPIError(t, a.do(t, http.MethodPost, pathMocks, bobKey,
		`{"method":"GET","path":"/items","match":{"query":{"page":"1"}},"response":{"status_code":204}}`), http.StatusConflict, CodeMockAmbiguous)

	if got.Code != CodeMockAmbiguous || got.MockID != existing {
		t.Fatalf("error = %+v, want mock_ambiguous naming %s", got, existing)
	}
}

// covers: FR-005, AC-018
func TestCreateHandler_InvalidNamespaceAndStatus_400ListingBoth(t *testing.T) {
	a := newAPI(t)

	got := assertAPIError(t, a.do(t, http.MethodPost, pathMocks, bobKey,
		`{"namespace":"Bad_NS","method":"GET","path":"/x","response":{"status_code":99}}`), http.StatusBadRequest, CodeInvalidMock)

	fields := map[string]bool{}
	for _, f := range got.Fields {
		fields[f.Field] = f.Message != ""
	}
	if got.Code != CodeInvalidMock || !fields["namespace"] || !fields["status_code"] {
		t.Fatalf("error = %+v, want invalid_mock naming namespace and status_code", got)
	}
	if a.activeCount(t) != 0 {
		t.Error("an invalid definition was stored")
	}
}

// covers: response-templating/AC-022
func TestCreateMock_FaultyTemplate_ReturnsInvalidMock(t *testing.T) {
	a := newAPI(t)

	got := assertAPIError(t, a.do(t, http.MethodPost, pathMocks, bobKey,
		`{"method":"GET","path":"/users/{id}","response":{"status_code":99,"body":{"a":"{{cookie.sid}}","b":"{{path.user}}"}}}`),
		http.StatusBadRequest, CodeInvalidMock)

	var messages []string
	fields := map[string]int{}
	for _, f := range got.Fields {
		fields[f.Field]++
		messages = append(messages, f.Message)
	}
	all := strings.Join(messages, "\n")
	if fields["status_code"] != 1 || fields["body"] != 2 ||
		!strings.Contains(all, "{{cookie.sid}}") || !strings.Contains(all, "{{path.user}}") {
		t.Fatalf("error = %+v, want invalid_mock listing both placeholders on body and status_code", got)
	}
	if a.activeCount(t) != 0 {
		t.Error("an invalid definition was stored")
	}

	// A valid template is accepted.
	a.create(t, bobKey, `{"method":"GET","path":"/users/{id}","response":{"status_code":200,`+
		`"headers":[{"name":"Location","value":"/users/{{path.id}}"}],"body":{"id":"{{path.id | int}}"}}}`)
}

// covers: FR-006, AC-020
func TestCreateHandler_JSONWithUTF8Charset_Accepted(t *testing.T) {
	a := newAPI(t)
	req := httptest.NewRequest(http.MethodPost, pathMocks, strings.NewReader(minimalMock("/charset")))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+bobKey)
	rec := httptest.NewRecorder()

	a.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
}

// covers: FR-006, AC-019, AC-021, AC-022, AC-023
func TestCreateHandler_RejectedBodies_NothingCreated(t *testing.T) {
	a := newAPI(t)
	tests := []struct {
		name, contentType, body string
		status                  int
		code                    string
	}{
		{"text/plain", "text/plain", minimalMock("/x"), 415, CodeUnsupportedMediaType},
		{"no content type", "", minimalMock("/x"), 415, CodeUnsupportedMediaType},
		{"not JSON", "application/json", `nope`, 400, CodeMalformedRequest},
		{"array", "application/json", `[]`, 400, CodeMalformedRequest},
		{"trailing data", "application/json", minimalMock("/x") + `{}`, 400, CodeMalformedRequest},
		{"unknown field", "application/json", `{"method":"GET","path":"/x","response":{"status_code":200,"bdy":"x"}}`, 400, CodeUnknownField},
		{"one byte over the limit", "application/json", `{"method":"GET","path":"/` + strings.Repeat("x", apiBodyLimit) + `"}`, 413, CodeRequestTooLarge},
		{"body and body_text", "application/json", `{"method":"GET","path":"/x","response":{"status_code":200,"body":{},"body_text":"x"}}`, 400, CodeInvalidMock},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, pathMocks, strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			req.Header.Set("Authorization", "Bearer "+bobKey)
			rec := httptest.NewRecorder()
			a.handler.ServeHTTP(rec, req)

			if got := assertAPIError(t, rec, tt.status, tt.code); got.Code != tt.code {
				t.Fatalf("code = %q, want %q", got.Code, tt.code)
			}
			if a.activeCount(t) != 0 {
				t.Fatal("a rejected body created a mock")
			}
		})
	}
	if got := object(t, a.do(t, http.MethodPost, pathMocks, bobKey, `{"stauts_code":1}`).Body.Bytes()); !strings.Contains(string(got["error"]), "stauts_code") {
		t.Errorf("unknown_field error %s does not name the field", got["error"])
	}
}

// covers: FR-008, AC-029
func TestGetHandler_MockOfAnotherOwner_200WithRepresentation(t *testing.T) {
	a := newAPI(t)
	created := a.create(t, aliceKey, minimalMock("/alice"))
	id := str(t, created["id"])

	rec := a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := object(t, rec.Body.Bytes())
	if str(t, got["id"]) != id || str(t, got["owner_id"]) != "alice" || string(got["response"]) != string(created["response"]) {
		t.Fatalf("representation %v differs from the created one %v", got, created)
	}
}

// covers: FR-008
func TestGetHandler_Head_200WithoutBody(t *testing.T) {
	a := newAPI(t)
	id := str(t, a.create(t, bobKey, minimalMock("/head"))["id"])
	srv := httptest.NewServer(a.handler)
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodHead, srv.URL+pathMocks+"/"+id, nil)
	req.Header.Set("Authorization", "Bearer "+bobKey)

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", resp.StatusCode)
	}
}

// covers: FR-008, AC-030
func TestGetHandler_NotActiveOrMalformed_404NamingRequestedID(t *testing.T) {
	a := newAPI(t)
	deletedID := str(t, a.create(t, bobKey, minimalMock("/deleted"))["id"])
	m, err := a.repo.Get(context.Background(), mock.ID(deletedID))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.repo.Save(context.Background(), m.MarkDeleted("bob", a.clock.Now(), time.Hour)); err != nil {
		t.Fatal(err)
	}
	expiredID := str(t, a.create(t, bobKey, `{"method":"GET","path":"/expired","response":{"status_code":204},"ttl_seconds":1}`)["id"])
	a.clock.Set(apiStart.Add(time.Second)) // the TTL ends; the deleted mock is still within its retention

	for name, id := range map[string]string{
		"never created": "6f1c2a9e-1b2c-4d3e-8f40-123456789abc",
		"deleted":       deletedID,
		"expired":       expiredID,
		"malformed":     "not-an-id",
	} {
		t.Run(name, func(t *testing.T) {
			got := assertAPIError(t, a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, ""), http.StatusNotFound, CodeMockNotFound)
			if got.Code != CodeMockNotFound || got.MockID != id {
				t.Fatalf("error = %+v, want mock_not_found naming %q", got, id)
			}
		})
	}
}

// failingService fails every call with a storage error, to exercise the 500
// path of the handlers.
type failingService struct{ MockService }

var errStorageDown = errors.New("storage down: mongodb://user:hunter2@db")

func (failingService) GetMock(context.Context, auth.Identity, string) (*mock.Mock, error) {
	return nil, errStorageDown
}

// covers: FR-015, AC-063
func TestGetHandler_InternalFailure_Fixed500AndCauseLoggedAtError(t *testing.T) {
	kr, _ := auth.NewKeyring([]auth.KeyEntry{{Identity: "bob", Role: "editor", Key: bobKey}})
	var logs bytes.Buffer
	h := NewHandler(failingService{}, kr, Options{MaxBodyBytes: apiBodyLimit, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	req := httptest.NewRequest(http.MethodGet, pathMocks+"/6f1c2a9e-1b2c-4d3e-8f40-123456789abc", nil)
	req.Header.Set("Authorization", "Bearer "+bobKey)
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError || rec.Body.String() != string(internalBody) {
		t.Fatalf("status %d body %s, want the fixed 500", rec.Code, rec.Body)
	}
	if !strings.Contains(logs.String(), `"level":"ERROR"`) || !strings.Contains(logs.String(), "admin request failed") {
		t.Errorf("the cause was not logged at ERROR: %s", logs.String())
	}
	if strings.Contains(logs.String(), bobKey) {
		t.Error("logs contain the API key")
	}
}

func (a *api) get(t *testing.T, id string) map[string]jsontext.Value {
	t.Helper()
	rec := a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get %s: status = %d, body %s", id, rec.Code, rec.Body)
	}
	return object(t, rec.Body.Bytes())
}

// stored returns the repository record, in any state.
func (a *api) stored(t *testing.T, id string) *mock.Mock {
	t.Helper()
	m, err := a.repo.Get(context.Background(), mock.ID(id))
	if err != nil {
		t.Fatalf("repo.Get(%s) error = %v", id, err)
	}
	return m
}

const fullMockBody = `{"namespace":"team-a","method":"GET","path":"/users/{id}",
	"match":{"headers":{"X-Env":"prod"},"query":{"v":"2"}},
	"response":{"status_code":200,"headers":[{"name":"X-A","value":"1"},{"name":"X-A","value":"2"}],"body":{"id":"{{path.id}}","n":[1,2]}},
	"min_delay_ms":5,"max_delay_ms":10,"ttl_seconds":3600}`

// covers: FR-009
func TestUpdateHandler_Owner_200WithUpdatedRepresentation(t *testing.T) {
	a := newAPI(t)
	id := str(t, a.create(t, bobKey, minimalMock("/old"))["id"])

	rec := a.do(t, http.MethodPut, pathMocks+"/"+id, bobKey, minimalMock("/new"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := object(t, rec.Body.Bytes())
	if str(t, got["id"]) != id || str(t, got["path"]) != "/new" || str(t, got["owner_id"]) != "bob" {
		t.Fatalf("representation = %v, want the same mock with path /new", got)
	}
	if str(t, a.get(t, id)["path"]) != "/new" {
		t.Error("a following get does not show the update")
	}
}

// covers: FR-007, FR-009, AC-028
func TestUpdateHandler_ReadRepresentationSentBack_AcceptedAndUnchanged(t *testing.T) {
	a := newAPI(t)
	id := str(t, a.create(t, bobKey, fullMockBody)["id"])
	readRec := a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, "")
	before := a.stored(t, id)

	rec := a.do(t, http.MethodPut, pathMocks+"/"+id, bobKey, readRec.Body.String())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	after := a.stored(t, id)
	if after.Signature() != before.Signature() || !bytes.Equal(after.Response().Body(), before.Response().Body()) ||
		after.Delay() != before.Delay() || after.Response().StatusCode() != before.Response().StatusCode() ||
		len(after.Response().Headers()) != 2 {
		t.Fatal("sending the read representation back changed the definition")
	}
	sent, got := object(t, readRec.Body.Bytes()), object(t, rec.Body.Bytes())
	for _, name := range []string{"namespace", "method", "path", "match", "response", "min_delay_ms", "max_delay_ms", "ttl_seconds", "created_at", "owner_id"} {
		if string(sent[name]) != string(got[name]) {
			t.Errorf("%s = %s, want %s", name, got[name], sent[name])
		}
	}
}

// covers: FR-009, AC-032, AC-033, AC-035, AC-037
func TestUpdateHandler_Rejections_StatusCodeAndMockUnchanged(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		locked bool
		body   string
		status int
		code   string
	}{
		{"other editor", carolKey, false, minimalMock("/new"), 403, CodeForbidden},
		{"owner, locked", bobKey, true, minimalMock("/new"), 423, CodeMockLocked},
		{"other editor, invalid definition", carolKey, false, `{"method":"FETCH","path":"/x","response":{"status_code":1}}`, 403, CodeForbidden},
		{"owner, invalid definition", bobKey, false, `{"method":"FETCH","path":"/x","response":{"status_code":200}}`, 400, CodeInvalidMock},
		{"owner, malformed body", bobKey, false, `{"method":`, 400, CodeMalformedRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newAPI(t)
			id := str(t, a.create(t, bobKey, minimalMock("/old"))["id"])
			if tt.locked {
				if rec := a.do(t, http.MethodPost, pathMocks+"/"+id+"/lock", bobKey, ""); rec.Code != 200 {
					t.Fatalf("lock: %d", rec.Code)
				}
			}
			before := a.stored(t, id)

			rec := a.do(t, http.MethodPut, pathMocks+"/"+id, tt.key, tt.body)

			got := assertAPIError(t, rec, tt.status, tt.code)
			if tt.status != 400 && got.MockID != id {
				t.Errorf("mock_id = %q, want %s", got.MockID, id)
			}
			if a.stored(t, id) != before {
				t.Error("the mock changed")
			}
		})
	}
	t.Run("unknown ID", func(t *testing.T) {
		a := newAPI(t)
		assertAPIError(t, a.do(t, http.MethodPut, pathMocks+"/6f1c2a9e-1b2c-4d3e-8f40-123456789abc", bobKey, minimalMock("/x")), 404, CodeMockNotFound)
		if a.activeCount(t) != 0 {
			t.Error("an update of an unknown ID created a mock")
		}
	})
}

// covers: FR-010, AC-038
func TestDeleteHandler_AdminDeletes_204ThenOnlyVisibleAsDeleted(t *testing.T) {
	a := newAPI(t)
	id := str(t, a.create(t, bobKey, minimalMock("/items"))["id"])
	a.clock.Set(time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC))

	rec := a.do(t, http.MethodDelete, pathMocks+"/"+id, aliceKey, "")

	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("status = %d, body %q; want 204 with no body", rec.Code, rec.Body)
	}
	assertAPIError(t, a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, ""), 404, CodeMockNotFound)
	if active, _ := a.list(t, bobKey, ""); len(active.Mocks) != 0 {
		t.Fatalf("the deleted mock is still listed as active: %v", active.Mocks)
	}
	deleted, _ := a.list(t, bobKey, "?deleted=true")
	if len(deleted.Mocks) != 1 || str(t, deleted.Mocks[0]["id"]) != id {
		t.Fatalf("deleted=true listed %v, want only %s", deleted.Mocks, id)
	}
	want := map[string]string{
		"deleted_at": `"2026-11-25T10:00:00Z"`,
		"deleted_by": `"alice"`,
		"purge_at":   `"2026-11-26T10:00:00Z"`,
	}
	for name, v := range want {
		if got := string(deleted.Mocks[0][name]); got != v {
			t.Errorf("%s = %s, want %s", name, got, v)
		}
	}
}

// covers: FR-010, AC-039, AC-040, AC-041
func TestDeleteHandler_Rejections(t *testing.T) {
	a := newAPI(t)
	open := str(t, a.create(t, bobKey, minimalMock("/open"))["id"])
	locked := str(t, a.create(t, bobKey, minimalMock("/locked"))["id"])
	a.do(t, http.MethodPost, pathMocks+"/"+locked+"/lock", bobKey, "")

	assertAPIError(t, a.do(t, http.MethodDelete, pathMocks+"/"+open, carolKey, ""), 403, CodeForbidden)
	assertAPIError(t, a.do(t, http.MethodDelete, pathMocks+"/"+locked, aliceKey, ""), 423, CodeMockLocked)
	if a.activeCount(t) != 2 {
		t.Fatal("a rejected delete removed a mock")
	}
	if rec := a.do(t, http.MethodDelete, pathMocks+"/"+open, bobKey, ""); rec.Code != 204 {
		t.Fatalf("owner delete: %d", rec.Code)
	}
	assertAPIError(t, a.do(t, http.MethodDelete, pathMocks+"/"+open, bobKey, ""), 404, CodeMockNotFound)
}

// covers: FR-011, AC-042, AC-043, AC-044
func TestLockHandler_LockUnlock_200WithRepresentation(t *testing.T) {
	a := newAPI(t)
	created := a.create(t, bobKey, minimalMock("/items"))
	id := str(t, created["id"])

	assertAPIError(t, a.do(t, http.MethodPost, pathMocks+"/"+id+"/lock", carolKey, ""), 403, CodeForbidden)

	rec := a.do(t, http.MethodPost, pathMocks+"/"+id+"/lock", bobKey, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("lock: status = %d, body %s", rec.Code, rec.Body)
	}
	locked := object(t, rec.Body.Bytes())
	if string(locked["locked"]) != "true" || string(locked["updated_at"]) != string(created["updated_at"]) {
		t.Fatalf("lock representation = %v, want locked with updated_at unchanged", locked)
	}
	again := a.do(t, http.MethodPost, pathMocks+"/"+id+"/lock", bobKey, "")
	if again.Code != http.StatusOK || string(object(t, again.Body.Bytes())["locked"]) != "true" {
		t.Fatalf("second lock: status %d", again.Code)
	}

	rec = a.do(t, http.MethodPost, pathMocks+"/"+id+"/unlock", aliceKey, "")
	if rec.Code != http.StatusOK || string(object(t, rec.Body.Bytes())["locked"]) != "false" {
		t.Fatalf("unlock: status = %d, body %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, http.MethodPut, pathMocks+"/"+id, bobKey, minimalMock("/new")); rec.Code != http.StatusOK {
		t.Fatalf("update after unlock: status = %d", rec.Code)
	}
	assertAPIError(t, a.do(t, http.MethodPost, pathMocks+"/nope/unlock", bobKey, ""), 404, CodeMockNotFound)
}

// covers: FR-018, AC-070, AC-071
func TestRestoreHandler_OwnerRestores_200WithEveryFieldAsBefore(t *testing.T) {
	a := newAPI(t)
	id := str(t, a.create(t, bobKey, fullMockBody)["id"])
	before := a.get(t, id)
	if rec := a.do(t, http.MethodDelete, pathMocks+"/"+id, bobKey, ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	assertAPIError(t, a.do(t, http.MethodPost, pathMocks+"/"+id+"/restore", carolKey, ""), 403, CodeForbidden)

	rec := a.do(t, http.MethodPost, pathMocks+"/"+id+"/restore", bobKey, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := object(t, rec.Body.Bytes())
	if len(got) != len(before) {
		t.Fatalf("representation has %d fields, want %d", len(got), len(before))
	}
	for name, want := range before {
		if string(got[name]) != string(want) {
			t.Errorf("%s = %s, want %s", name, got[name], want)
		}
	}
	for _, name := range []string{"deleted_at", "deleted_by", "purge_at"} {
		if string(got[name]) != "null" {
			t.Errorf("%s = %s, want null", name, got[name])
		}
	}
	a.get(t, id)
	assertAPIError(t, a.do(t, http.MethodPost, pathMocks+"/"+id+"/restore", bobKey, ""), 404, CodeMockNotFound)
}

type listBody struct {
	Mocks      []map[string]jsontext.Value `json:"mocks"`
	NextCursor *string                     `json:"next_cursor"`
}

func (a *api) list(t *testing.T, key, query string) (listBody, string) {
	t.Helper()
	rec := a.do(t, http.MethodGet, pathMocks+query, key, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list %s: status = %d, body %s", query, rec.Code, rec.Body)
	}
	var out listBody
	if err := json.Unmarshal(rec.Body.Bytes(), &out, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf("list body %s: %v", rec.Body, err)
	}
	return out, rec.Body.String()
}

// covers: FR-012, FR-013
func TestListHandler_FiltersAndCursor_PagesThroughMatches(t *testing.T) {
	a := newAPI(t)
	var want []string
	for i := range 5 {
		a.clock.Set(apiStart.Add(time.Duration(i) * time.Second)) // creation order, not ID order
		want = append(want, str(t, a.create(t, bobKey, `{"namespace":"a","method":"GET","path":"/p/`+string(rune('a'+i))+`","response":{"status_code":204}}`)["id"]))
	}
	a.create(t, bobKey, `{"namespace":"b","method":"GET","path":"/other","response":{"status_code":204}}`)

	var got []string
	query := "?namespace=a&method=get&limit=2"
	for range 10 {
		page, _ := a.list(t, carolKey, query)
		for _, m := range page.Mocks {
			got = append(got, str(t, m["id"]))
		}
		if page.NextCursor == nil {
			break
		}
		query = "?namespace=a&method=get&limit=2&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("listed %v, want %v in creation order", got, want)
	}
}

// covers: FR-012, AC-053
func TestListHandler_NoMatch_EmptyArrayWithoutCursor(t *testing.T) {
	a := newAPI(t)

	_, raw := a.list(t, bobKey, "?namespace=empty")

	if raw != `{"mocks":[]}` {
		t.Fatalf("body = %s, want {\"mocks\":[]}", raw)
	}
}

// covers: FR-012, FR-013, AC-052, AC-056
func TestListHandler_BadParameters_InvalidQueryNamingIt(t *testing.T) {
	a := newAPI(t)
	tests := map[string]string{
		"?colour=red":                 "colour",
		"?namespace=a&namespace=b":    "namespace",
		"?method=FETCH":               "method",
		"?status_code=abc":            "status_code",
		"?locked=yes":                 "locked",
		"?limit=0":                    "limit",
		"?limit=501":                  "limit",
		"?cursor=not-issued":          "cursor",
		"?deleted=true&deleted=false": "deleted",
		"?%zz":                        "query",
	}
	for query, param := range tests {
		t.Run(query, func(t *testing.T) {
			got := assertAPIError(t, a.do(t, http.MethodGet, pathMocks+query, bobKey, ""), 400, CodeInvalidQuery)
			if !strings.Contains(got.Message, param) {
				t.Fatalf("message %q does not name %q", got.Message, param)
			}
		})
	}
}

// covers: mock-engine/FR-012
func TestListHandler_ReservedPathFilter_400InvalidQueryNamingPrefix(t *testing.T) {
	a := newAPI(t)
	for _, path := range reservedPaths {
		t.Run(path, func(t *testing.T) {
			got := assertAPIError(t, a.do(t, http.MethodGet, pathMocks+"?path="+path, bobKey, ""), 400, CodeInvalidQuery)
			if !strings.Contains(got.Message, "path") || !strings.Contains(got.Message, "reserved for server endpoints") {
				t.Fatalf("message %q does not name the path parameter and the reserved prefix", got.Message)
			}
		})
	}
}

// covers: FR-012, FR-010
func TestListHandler_DeletedTrue_ShowsDeletionFields(t *testing.T) {
	a := newAPI(t)
	id := str(t, a.create(t, bobKey, minimalMock("/gone"))["id"])
	a.do(t, http.MethodDelete, pathMocks+"/"+id, aliceKey, "")

	active, _ := a.list(t, bobKey, "")
	deleted, _ := a.list(t, bobKey, "?deleted=true")

	if len(active.Mocks) != 0 || len(deleted.Mocks) != 1 {
		t.Fatalf("active %d, deleted %d; want 0 and 1", len(active.Mocks), len(deleted.Mocks))
	}
	m := deleted.Mocks[0]
	if str(t, m["deleted_by"]) != "alice" || string(m["deleted_at"]) == "null" || string(m["purge_at"]) == "null" {
		t.Fatalf("deleted mock = %v, want deleted_by alice with deleted_at and purge_at", m)
	}
}

type bulkBody struct {
	Deleted []string `json:"deleted"`
	Skipped []struct {
		MockID string `json:"mock_id"`
		Reason string `json:"reason"`
	} `json:"skipped"`
}

// covers: FR-014, AC-058
func TestBulkDeleteHandler_MixedNamespace_DeletedAndSkippedWithReasons(t *testing.T) {
	a := newAPI(t)
	open := str(t, a.create(t, bobKey, `{"namespace":"ns","method":"GET","path":"/1","response":{"status_code":204}}`)["id"])
	locked := str(t, a.create(t, bobKey, `{"namespace":"ns","method":"GET","path":"/2","response":{"status_code":204}}`)["id"])
	a.do(t, http.MethodPost, pathMocks+"/"+locked+"/lock", bobKey, "")
	carols := str(t, a.create(t, carolKey, `{"namespace":"ns","method":"GET","path":"/3","response":{"status_code":204}}`)["id"])

	rec := a.do(t, http.MethodDelete, pathMocks+"?namespace=ns", bobKey, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got bulkBody
	if err := json.Unmarshal(rec.Body.Bytes(), &got, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if len(got.Deleted) != 1 || got.Deleted[0] != open {
		t.Errorf("deleted = %v, want [%s]", got.Deleted, open)
	}
	reasons := map[string]string{}
	for _, s := range got.Skipped {
		reasons[s.MockID] = s.Reason
	}
	if len(got.Skipped) != 2 || reasons[locked] != "locked" || reasons[carols] != "forbidden" {
		t.Errorf("skipped = %+v, want %s locked and %s forbidden", got.Skipped, locked, carols)
	}
}

// covers: FR-014, AC-059
func TestBulkDeleteHandler_AdminWithOwner_OnlyThatOwner(t *testing.T) {
	a := newAPI(t)
	a.create(t, bobKey, `{"namespace":"ns","method":"GET","path":"/1","response":{"status_code":204}}`)
	carols := str(t, a.create(t, carolKey, `{"namespace":"ns","method":"GET","path":"/3","response":{"status_code":204}}`)["id"])

	rec := a.do(t, http.MethodDelete, pathMocks+"?namespace=ns&owner=carol", aliceKey, "")

	if rec.Body.String() != `{"deleted":["`+carols+`"],"skipped":[]}` {
		t.Fatalf("body = %s", rec.Body)
	}
}

// covers: FR-014, AC-060
func TestBulkDeleteHandler_EmptyOrAllSkipped_ArraysNeverNull(t *testing.T) {
	a := newAPI(t)
	if rec := a.do(t, http.MethodDelete, pathMocks+"?namespace=empty", bobKey, ""); rec.Code != 200 || rec.Body.String() != `{"deleted":[],"skipped":[]}` {
		t.Fatalf("empty namespace: status %d body %s", rec.Code, rec.Body)
	}
	carols := str(t, a.create(t, carolKey, `{"namespace":"ns","method":"GET","path":"/3","response":{"status_code":204}}`)["id"])
	rec := a.do(t, http.MethodDelete, pathMocks+"?namespace=ns", bobKey, "")
	if rec.Code != 200 || rec.Body.String() != `{"deleted":[],"skipped":[{"mock_id":"`+carols+`","reason":"forbidden"}]}` {
		t.Fatalf("all skipped: status %d body %s", rec.Code, rec.Body)
	}
}

// covers: FR-014, AC-061
func TestBulkDeleteHandler_MissingOrBadParameters_InvalidQueryAndNothingDeleted(t *testing.T) {
	a := newAPI(t)
	a.create(t, bobKey, `{"namespace":"ns","method":"GET","path":"/1","response":{"status_code":204}}`)
	for query, param := range map[string]string{
		"":                          "namespace",
		"?namespace=Bad_NS":         "namespace",
		"?namespace=ns&namespace=x": "namespace",
		"?namespace=ns&owner=b%20b": "owner",
		"?namespace=ns&limit=5":     "limit",
	} {
		got := assertAPIError(t, a.do(t, http.MethodDelete, pathMocks+query, bobKey, ""), 400, CodeInvalidQuery)
		if !strings.Contains(got.Message, param) {
			t.Errorf("%q: message %q does not name %q", query, got.Message, param)
		}
	}
	if a.activeCount(t) != 1 {
		t.Fatal("a rejected bulk delete deleted something")
	}
}

// reservedPaths are mock paths under the Data Plane's reserved prefix.
var reservedPaths = []string{"/_mockserver/healthz", "/_mockserver/x/{id}"}

// assertReservedPathRejected fails unless rec is 400 invalid_mock with a
// path entry in fields.
func assertReservedPathRejected(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	got := assertAPIError(t, rec, http.StatusBadRequest, CodeInvalidMock)
	for _, f := range got.Fields {
		if f.Field == "path" && strings.Contains(f.Message, "/_mockserver") {
			return
		}
	}
	t.Fatalf("error = %+v, want a path field naming the reserved prefix", got)
}

// covers: mock-engine/AC-045
func TestCreateMock_ReservedPath_400InvalidMockNamingPath(t *testing.T) {
	for _, path := range reservedPaths {
		t.Run(path, func(t *testing.T) {
			a := newAPI(t)

			assertReservedPathRejected(t, a.do(t, http.MethodPost, pathMocks, bobKey, minimalMock(path)))

			if a.activeCount(t) != 0 {
				t.Error("a mock under the reserved prefix was stored")
			}
		})
	}
}

// covers: mock-engine/AC-045
func TestUpdateMock_ReservedPath_400InvalidMockAndMockUnchanged(t *testing.T) {
	for _, path := range reservedPaths {
		t.Run(path, func(t *testing.T) {
			a := newAPI(t)
			id := str(t, a.create(t, bobKey, minimalMock("/items"))["id"])

			assertReservedPathRejected(t, a.do(t, http.MethodPut, pathMocks+"/"+id, bobKey, minimalMock(path)))

			if got := str(t, a.get(t, id)["path"]); got != "/items" {
				t.Fatalf("path after the rejected update = %s, want /items", got)
			}
		})
	}
}

const protectedMockBody = `{"method":"GET","path":"/orders","response":{"status_code":200,"body":{"ok":true}},
	"auth":{"scheme":"bearer","credentials":["t1","t2"]}}`

// covers: AC-001
func TestCreateHandler_Auth_201AndReadReturnsItUnchanged(t *testing.T) {
	a := newAPI(t)
	created := a.create(t, bobKey, protectedMockBody)
	want := `{"scheme":"bearer","credentials":["t1","t2"]}`
	if got := string(created["auth"]); got != want {
		t.Fatalf("created auth = %s, want %s", got, want)
	}
	if got := string(a.get(t, str(t, created["id"]))["auth"]); got != want {
		t.Fatalf("read auth = %s, want %s", got, want)
	}
}

// covers: AC-002
func TestUpdateHandler_AuthReadRepresentationSentBack_AcceptedAndUnchanged(t *testing.T) {
	a := newAPI(t)
	body := `{"method":"GET","path":"/orders/{id}","response":{"status_code":200,"body":{"ok":true}},
		"auth":{"scheme":"api_key","header":"X-API-Key","credentials":["k1"],
			"unauthorized_response":{"status_code":403,"headers":[{"name":"Content-Type","value":"text/plain"}],"body_text":"no {{path.id}}"}}}`
	id := str(t, a.create(t, bobKey, body)["id"])
	readRec := a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, "")
	before, _ := a.stored(t, id).Auth()

	rec := a.do(t, http.MethodPut, pathMocks+"/"+id, bobKey, readRec.Body.String())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	after, ok := a.stored(t, id).Auth()
	if !ok || !reflect.DeepEqual(after, before) {
		t.Fatalf("auth after the round trip = %+v, want %+v", after, before)
	}
	if sent, got := object(t, readRec.Body.Bytes())["auth"], object(t, rec.Body.Bytes())["auth"]; string(sent) != string(got) {
		t.Fatalf("auth = %s, want %s", got, sent)
	}
}

// covers: AC-025
func TestCreateHandler_InvalidAuthAndStatus_400NeverQuotesCredential(t *testing.T) {
	a := newAPI(t)
	const secret = "admin-visible-key"
	rec := a.do(t, http.MethodPost, pathMocks, bobKey,
		`{"method":"GET","path":"/x","response":{"status_code":99},"auth":{"scheme":"bearer","credentials":["`+secret+`","bad key"]}}`)

	got := assertAPIError(t, rec, http.StatusBadRequest, CodeInvalidMock)
	fields := map[string]bool{}
	for _, f := range got.Fields {
		fields[f.Field] = true
	}
	if !fields["auth"] || !fields["status_code"] {
		t.Fatalf("error = %+v, want invalid_mock naming auth and status_code", got)
	}
	for where, text := range map[string]string{"response": rec.Body.String(), "log": a.logs.String()} {
		if strings.Contains(text, secret) {
			t.Errorf("the %s contains the credential: %s", where, text)
		}
	}
}
