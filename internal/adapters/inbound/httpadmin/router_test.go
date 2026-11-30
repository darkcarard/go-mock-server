package httpadmin

import (
	"bytes"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

// API keys of the handler tests: alice is an admin, bob and carol editors.
var (
	aliceKey = "alice-" + strings.Repeat("a", 40)
	bobKey   = "bob-" + strings.Repeat("b", 40)
	carolKey = "carol-" + strings.Repeat("c", 40)
)

const apiBodyLimit = 4096

// apiStart is the initial time of the handler tests' clock.
var apiStart = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

// testClock is a settable ports.Clock, safe for concurrent use.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t.UTC()
}

// api runs the real handler chain, service and memory repository, with a
// settable clock that starts at apiStart.
type api struct {
	handler http.Handler
	repo    *memory.Repository
	clock   *testClock
	logs    *bytes.Buffer
}

// newAPI logs into a.logs.
func newAPI(t testing.TB) *api {
	t.Helper()
	logs := &bytes.Buffer{}
	a := newAPIWithLogger(t, slog.New(slog.NewJSONHandler(logs, nil)))
	a.logs = logs
	return a
}

func newAPIWithLogger(t testing.TB, logger *slog.Logger) *api {
	t.Helper()
	kr, err := auth.NewKeyring([]auth.KeyEntry{
		{Identity: "alice", Role: "admin", Key: aliceKey},
		{Identity: "bob", Role: "editor", Key: bobKey},
		{Identity: "carol", Role: "editor", Key: carolKey},
	})
	if err != nil {
		t.Fatalf("NewKeyring() error = %v", err)
	}
	cursorKey := make([]byte, 32)
	if _, err := rand.Read(cursorKey); err != nil {
		t.Fatal(err)
	}
	repo := memory.New()
	clk := &testClock{now: apiStart}
	svc := admin.NewService(repo, nil, clk, rand.Reader, admin.Config{
		Limits:    testAPILimits,
		Retention: 24 * time.Hour,
		CursorKey: cursorKey,
	})
	return &api{
		handler: NewHandler(svc, kr, Options{MaxBodyBytes: apiBodyLimit, Logger: logger}),
		repo:    repo,
		clock:   clk,
	}
}

// do sends a request; key may be empty, and a non-empty body is sent as
// application/json.
func (a *api) do(t testing.TB, method, path, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec
}

// create posts body as key and returns the created representation.
func (a *api) create(t testing.TB, key, body string) map[string]jsontext.Value {
	t.Helper()
	rec := a.do(t, http.MethodPost, pathMocks, key, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body %s", rec.Code, rec.Body)
	}
	return object(t, rec.Body.Bytes())
}

func object(t testing.TB, b []byte) map[string]jsontext.Value {
	t.Helper()
	var out map[string]jsontext.Value
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("body %s is not a JSON object: %v", b, err)
	}
	return out
}

func str(t testing.TB, v jsontext.Value) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		t.Fatalf("%s is not a JSON string: %v", v, err)
	}
	return s
}

func assertAPIError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) errorDetail {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body %s", rec.Code, status, rec.Body)
	}
	got := decodeError(t, rec)
	if got.Code != code {
		t.Fatalf("code = %q, want %q; body %s", got.Code, code, rec.Body)
	}
	return got
}

// covers: FR-004, AC-011
func TestNewHandler_NoValidKey_401BeforeRouting(t *testing.T) {
	a := newAPI(t)
	want := reference401(t)
	for _, tc := range []struct{ method, path, key string }{
		{http.MethodGet, "/admin/v1/unknown", ""},
		{http.MethodGet, "/", ""},
		{http.MethodPatch, "/admin/v1/mocks/x", ""},
		{http.MethodGet, "/admin/v1/mocks", "wrong-" + strings.Repeat("w", 40)},
		{http.MethodGet, "//admin//v1/mocks", ""},
	} {
		rec := a.do(t, tc.method, tc.path, tc.key, "")
		if rec.Code != http.StatusUnauthorized || !bytes.Equal(rec.Body.Bytes(), want) {
			t.Errorf("%s %s: status %d body %s, want the uniform 401", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}

// covers: FR-004, AC-012
func TestNewHandler_UnknownRouteWithKey_404NotFound(t *testing.T) {
	a := newAPI(t)
	for _, path := range []string{"/admin/v1/unknown", "/", "/admin/v2/mocks", "/admin/v1/mocks/x/y/z"} {
		got := assertAPIError(t, a.do(t, http.MethodGet, path, bobKey, ""), http.StatusNotFound, CodeNotFound)
		if got.Code != CodeNotFound {
			t.Errorf("GET %s: code = %q, want not_found", path, got.Code)
		}
	}
}

// covers: FR-004, AC-013
func TestNewHandler_UnsupportedMethod_405WithAllow(t *testing.T) {
	a := newAPI(t)
	tests := []struct{ method, path, allow string }{
		{http.MethodPatch, "/admin/v1/mocks/6f1c2a9e-1b2c-4d3e-8f40-123456789abc", "GET, HEAD, PUT, DELETE"},
		{http.MethodPut, pathMocks, "GET, HEAD, POST, DELETE"},
		{http.MethodGet, "/admin/v1/mocks/x/lock", "POST"},
		{http.MethodDelete, "/admin/v1/mocks/x/restore", "POST"},
	}
	for _, tt := range tests {
		rec := a.do(t, tt.method, tt.path, bobKey, "")
		got := assertAPIError(t, rec, http.StatusMethodNotAllowed, CodeMethodNotAllowed)
		if got.Code != CodeMethodNotAllowed || rec.Header().Get("Allow") != tt.allow {
			t.Errorf("%s %s: code %q Allow %q, want method_not_allowed and %q", tt.method, tt.path, got.Code, rec.Header().Get("Allow"), tt.allow)
		}
	}
}

// covers: FR-016, AC-064
func TestNewHandler_GetNotFoundTooLargeAnd401_CarrySecurityHeaders(t *testing.T) {
	a := newAPI(t)
	created := a.create(t, bobKey, minimalMock("/headers"))
	id := str(t, created["id"])

	cases := map[string]*httptest.ResponseRecorder{
		"get":       a.do(t, http.MethodGet, pathMocks+"/"+id, bobKey, ""),
		"404":       a.do(t, http.MethodGet, pathMocks+"/nope", bobKey, ""),
		"413":       a.do(t, http.MethodPost, pathMocks, bobKey, `{"path":"`+strings.Repeat("x", apiBodyLimit)+`"}`),
		"401":       a.do(t, http.MethodGet, pathMocks+"/"+id, "", ""),
		"route 404": a.do(t, http.MethodGet, "/nowhere", bobKey, ""),
	}
	wantStatus := map[string]int{"get": 200, "404": 404, "413": 413, "401": 401, "route 404": 404}
	for name, rec := range cases {
		t.Run(name, func(t *testing.T) {
			if rec.Code != wantStatus[name] {
				t.Fatalf("status = %d, want %d", rec.Code, wantStatus[name])
			}
			assertSecurityHeaders(t, rec.Header())
		})
	}
}

// covers: FR-004
func TestNewHandler_AccessLog_RecordsAuthenticatedIdentity(t *testing.T) {
	a := newAPI(t)
	a.do(t, http.MethodGet, "/admin/v1/mocks/nope?token=query-secret", bobKey, "")

	recs := accessRecords(t, a.logs)
	if len(recs) != 1 || recs[0].Identity == nil || *recs[0].Identity != "bob" || recs[0].Status != 404 || recs[0].Path != "/admin/v1/mocks/nope" {
		t.Fatalf("access records = %+v, want one 404 record for bob without the query", recs)
	}
	for _, secret := range []string{bobKey, "query-secret"} {
		if strings.Contains(a.logs.String(), secret) {
			t.Errorf("logs contain %q", secret)
		}
	}
}

// covers: FR-006
func TestNewHandler_WiringErrors_PanicAtConstruction(t *testing.T) {
	kr, err := auth.NewKeyring([]auth.KeyEntry{{Identity: "bob", Role: "editor", Key: bobKey}})
	if err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func(){
		"zero body limit":     func() { NewHandler(failingService{}, kr, Options{MaxBodyBytes: 0}) },
		"negative body limit": func() { NewHandler(failingService{}, kr, Options{MaxBodyBytes: -1}) },
		"nil service":         func() { NewHandler(nil, kr, Options{MaxBodyBytes: 1}) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("NewHandler did not panic")
				}
			}()
			build()
		})
	}
}
