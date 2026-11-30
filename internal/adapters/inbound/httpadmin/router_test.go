package httpadmin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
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

// spyService is a MockService that counts every call and returns empty
// results.
type spyService struct {
	mu    sync.Mutex
	calls int
}

func (s *spyService) called() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
}

func (s *spyService) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *spyService) CreateMock(context.Context, auth.Identity, mock.Definition) (*mock.Mock, error) {
	s.called()
	return nil, errors.New("spy")
}

func (s *spyService) GetMock(context.Context, auth.Identity, string) (*mock.Mock, error) {
	s.called()
	return nil, errors.New("spy")
}

func (s *spyService) UpdateMock(context.Context, auth.Identity, string, mock.Definition) (*mock.Mock, error) {
	s.called()
	return nil, errors.New("spy")
}

func (s *spyService) DeleteMock(context.Context, auth.Identity, string) error {
	s.called()
	return errors.New("spy")
}

func (s *spyService) SetLocked(context.Context, auth.Identity, string, bool) (*mock.Mock, error) {
	s.called()
	return nil, errors.New("spy")
}

func (s *spyService) RestoreMock(context.Context, auth.Identity, string) (*mock.Mock, error) {
	s.called()
	return nil, errors.New("spy")
}

func (s *spyService) ListMocks(context.Context, auth.Identity, admin.ListRequest) (admin.Page, error) {
	s.called()
	return admin.Page{Mocks: []*mock.Mock{}}, nil
}

func (s *spyService) BulkDelete(context.Context, auth.Identity, string, *string) (admin.BulkResult, error) {
	s.called()
	return admin.BulkResult{}, errors.New("spy")
}

// spyAuth accepts aliceKey as an admin and counts every call.
type spyAuth struct {
	mu    sync.Mutex
	calls int
}

func (a *spyAuth) Authenticate(token string) (auth.Identity, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return auth.Identity{ID: "alice", Role: auth.RoleAdmin}, token == aliceKey
}

func (a *spyAuth) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

// covers: FR-007, AC-019
func TestRouter_NotLoaded_EveryRequest503BeforeAuthentication(t *testing.T) {
	svc, authn := &spyService{}, &spyAuth{}
	logs := &bytes.Buffer{}
	h := NewHandler(svc, authn, Options{
		MaxBodyBytes: apiBodyLimit,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
		Loaded:       func() bool { return false },
	})
	id := "00000000-0000-4000-8000-000000000001"
	requests := []struct{ method, path, body string }{
		{http.MethodPost, pathMocks, `{"method":"GET","path":"/x","status_code":200}`},
		{http.MethodGet, pathMocks, ""},
		{http.MethodDelete, pathMocks + "?namespace=default", ""},
		{http.MethodGet, pathMocks + "/" + id, ""},
		{http.MethodPut, pathMocks + "/" + id, `{"method":"GET","path":"/x","status_code":200}`},
		{http.MethodDelete, pathMocks + "/" + id, ""},
		{http.MethodPost, pathMocks + "/" + id + "/lock", ""},
		{http.MethodPost, pathMocks + "/" + id + "/unlock", ""},
		{http.MethodPost, pathMocks + "/" + id + "/restore", ""},
		{http.MethodGet, "/no/such/route", ""},
		{http.MethodPatch, pathMocks, ""},
	}
	for _, key := range []string{aliceKey, "wrong-key", ""} {
		for _, rq := range requests {
			req := httptest.NewRequest(rq.method, rq.path, strings.NewReader(rq.body))
			req.Header.Set("Content-Type", "application/json")
			if key != "" {
				req.Header.Set("Authorization", "Bearer "+key)
			}
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			got := assertAPIError(t, rec, http.StatusServiceUnavailable, CodeNotReady)
			if got.Message != "the server is loading its mocks" {
				t.Fatalf("%s %s: message = %q", rq.method, rq.path, got.Message)
			}
			if rec.Header().Get("WWW-Authenticate") != "" {
				t.Fatalf("%s %s: a 503 carries WWW-Authenticate", rq.method, rq.path)
			}
			for _, kv := range securityHeaderValues {
				if rec.Header().Get(kv[0]) != kv[1] {
					t.Fatalf("%s %s: header %s = %q, want %q", rq.method, rq.path, kv[0], rec.Header().Get(kv[0]), kv[1])
				}
			}
		}
	}

	if n := authn.count(); n != 0 {
		t.Fatalf("Authenticate called %d times while loading, want 0", n)
	}
	if n := svc.count(); n != 0 {
		t.Fatalf("service called %d times while loading, want 0", n)
	}
	if strings.Contains(logs.String(), aliceKey) || strings.Contains(logs.String(), "wrong-key") {
		t.Fatal("the access log contains a key")
	}
	if n := strings.Count(logs.String(), "\n"); n != 3*len(requests) {
		t.Fatalf("%d access log records, want one per request (%d)", n, 3*len(requests))
	}
	for line := range strings.Lines(logs.String()) {
		rec := object(t, []byte(line))
		if str(t, rec["identity"]) != "" || string(rec["status"]) != "503" {
			t.Fatalf("access log record %s, want status 503 and no identity", line)
		}
	}
}

// covers: FR-007
func TestRouter_NotLoaded_ServesOnceLoadedOrWithoutGate(t *testing.T) {
	var loaded atomic.Bool
	gated := NewHandler(&spyService{}, &spyAuth{}, Options{MaxBodyBytes: apiBodyLimit, Loaded: loaded.Load})
	ungated := NewHandler(&spyService{}, &spyAuth{}, Options{MaxBodyBytes: apiBodyLimit})
	list := func(h http.Handler, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, pathMocks, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	assertAPIError(t, list(gated, aliceKey), http.StatusServiceUnavailable, CodeNotReady)
	loaded.Store(true)

	if rec := list(gated, aliceKey); rec.Code != http.StatusOK {
		t.Fatalf("list once loaded = %d %s, want 200", rec.Code, rec.Body)
	}
	assertAPIError(t, list(gated, "wrong-key"), http.StatusUnauthorized, CodeUnauthenticated)
	if rec := list(ungated, aliceKey); rec.Code != http.StatusOK {
		t.Fatalf("list without a gate = %d %s, want 200", rec.Code, rec.Body)
	}
}
