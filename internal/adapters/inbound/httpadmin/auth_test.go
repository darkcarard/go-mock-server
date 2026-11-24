package httpadmin

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

var (
	adminKey  = "admin/" + strings.Repeat("A", 40)
	editorKey = "editor/" + strings.Repeat("e", 40)
	wrongKey  = "wrong/" + strings.Repeat("w", 40)
)

// fixture wires RequireAuth with a real keyring, a captured debug-level log
// and a mux that registers one read route. The handler records the identity
// it was given.
type fixture struct {
	handler http.Handler
	logs    *bytes.Buffer
	reached *auth.Identity
}

func newFixture(t *testing.T, mux *http.ServeMux) *fixture {
	t.Helper()
	kr, err := auth.NewKeyring([]auth.KeyEntry{
		{Identity: "alice", Role: "admin", Key: adminKey},
		{Identity: "ci-orders", Role: "editor", Key: editorKey},
	})
	if err != nil {
		t.Fatalf("NewKeyring() error = %v", err)
	}
	f := &fixture{logs: &bytes.Buffer{}}
	if mux == nil {
		mux = http.NewServeMux()
		mux.HandleFunc("GET /mocks", func(w http.ResponseWriter, r *http.Request) {
			who, ok := IdentityFrom(r.Context())
			if !ok {
				t.Error("handler reached without an identity")
			}
			f.reached = &who
			w.WriteHeader(http.StatusOK)
		})
	}
	logger := slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f.handler = RequireAuth(kr, logger)(mux)
	return f
}

// reference401 is the uniform 401 body, produced once by WriteError
// independently of any request.
func reference401(t *testing.T) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	WriteError(rec, auth.ErrUnauthenticated)
	return rec.Body.Bytes()
}

func (f *fixture) do(method, path string, authorization ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for _, v := range authorization {
		req.Header.Add("Authorization", v)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

// covers: AC-010, AC-013, AC-018
func TestRequireAuth_ValidBearerKey_ReachesHandlerWithIdentity(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   auth.Identity
	}{
		{"admin", "Bearer " + adminKey, auth.Identity{ID: "alice", Role: auth.RoleAdmin}},
		{"editor", "Bearer " + editorKey, auth.Identity{ID: "ci-orders", Role: auth.RoleEditor}},
		{"lower-case scheme", "bearer " + adminKey, auth.Identity{ID: "alice", Role: auth.RoleAdmin}},
		{"upper-case scheme", "BEARER " + editorKey, auth.Identity{ID: "ci-orders", Role: auth.RoleEditor}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, nil)
			rec := f.do(http.MethodGet, "/mocks", tt.header)
			if rec.Code != http.StatusOK || f.reached == nil || *f.reached != tt.want {
				t.Fatalf("status %d, identity %+v; want 200 and %+v", rec.Code, f.reached, tt.want)
			}
			logs := f.logs.String()
			if !strings.Contains(logs, `"identity":"`+string(tt.want.ID)+`"`) {
				t.Fatalf("logs %q do not identify the caller", logs)
			}
			token := strings.SplitN(tt.header, " ", 2)[1]
			if strings.Contains(logs, token) || strings.Contains(logs, "Authorization") {
				t.Fatalf("logs %q disclose the credential", logs)
			}
		})
	}
}

// covers: AC-011, AC-012, AC-013, AC-015, AC-016, AC-017
func TestRequireAuth_InvalidCredentials_Uniform401(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
	}{
		{"missing header", nil},
		{"basic scheme", []string{"Basic " + adminKey}},
		{"no scheme", []string{adminKey}},
		{"scheme only", []string{"Bearer"}},
		{"empty token", []string{"Bearer "}},
		{"extra part", []string{"Bearer " + adminKey + " extra"}},
		{"double space", []string{"Bearer  " + adminKey}},
		{"tab separator", []string{"Bearer\t" + adminKey}},
		{"unknown key", []string{"Bearer " + wrongKey}},
		{"key differs in case", []string{"Bearer " + strings.ToUpper(adminKey)}},
		{"two headers with valid keys", []string{"Bearer " + adminKey, "Bearer " + editorKey}},
		{"merged headers", []string{"Bearer " + adminKey + ", Bearer " + editorKey}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, nil)
			rec := f.do(http.MethodGet, "/mocks", tt.headers...)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if f.reached != nil {
				t.Fatal("handler was reached")
			}
			if rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("WWW-Authenticate = %q", rec.Header().Get("WWW-Authenticate"))
			}
			body := rec.Body.Bytes()
			if !bytes.Equal(body, reference401(t)) {
				t.Fatalf("body %s differs from %s", body, reference401(t))
			}
			for _, secret := range []string{adminKey, editorKey, wrongKey, strings.ToUpper(adminKey)} {
				if bytes.Contains(body, []byte(secret)) || strings.Contains(f.logs.String(), secret) {
					t.Fatalf("response or logs disclose a submitted key")
				}
			}
			logs := f.logs.String()
			for _, want := range []string{`"level":"INFO"`, `"outcome":"unauthenticated"`, `"method":"GET"`, `"path":"/mocks"`, `"remote_addr"`} {
				if !strings.Contains(logs, want) {
					t.Fatalf("logs %q lack %s", logs, want)
				}
			}
		})
	}
}

// covers: AC-014, AC-016
func TestRequireAuth_UnknownRoute_401NotFound404(t *testing.T) {
	f := newFixture(t, http.NewServeMux())
	rec := f.do(http.MethodDelete, "/does/not/exist")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
	if rec.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("WWW-Authenticate = %q, want Bearer", rec.Header().Get("WWW-Authenticate"))
	}
	if !bytes.Equal(rec.Body.Bytes(), reference401(t)) {
		t.Fatalf("body %s differs from the uniform 401 body", rec.Body.Bytes())
	}
	if rec := f.do(http.MethodDelete, "/does/not/exist", "Bearer "+adminKey); rec.Code != http.StatusNotFound {
		t.Fatalf("authenticated status = %d, want 404 from the mux", rec.Code)
	}
}

// acceptAll is an Authenticator that accepts every token, so that tests can
// prove which rejections the middleware makes on its own.
type acceptAll struct{ tokens []string }

func (a *acceptAll) Authenticate(token string) (auth.Identity, bool) {
	a.tokens = append(a.tokens, token)
	return auth.Identity{ID: "anyone", Role: auth.RoleEditor}, true
}

// covers: AC-012, AC-015
func TestRequireAuth_MalformedHeader_RejectedBeforeAuthenticator(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
	}{
		{"missing header", nil},
		{"other scheme", []string{"Basic token"}},
		{"no scheme", []string{"token"}},
		{"scheme only", []string{"Bearer"}},
		{"empty token", []string{"Bearer "}},
		{"extra part", []string{"Bearer token extra"}},
		{"double space", []string{"Bearer  token"}},
		{"tab in token", []string{"Bearer tok\ten"}},
		{"tab separator", []string{"Bearer\ttoken"}},
		{"two headers", []string{"Bearer token", "Bearer token"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			authn := &acceptAll{}
			reached := false
			h := RequireAuth(authn, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			req := httptest.NewRequest(http.MethodGet, "/mocks", nil)
			for _, v := range tt.headers {
				req.Header.Add("Authorization", v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || reached {
				t.Fatalf("status %d, reached %v; want 401 and not reached", rec.Code, reached)
			}
			if len(authn.tokens) != 0 {
				t.Fatalf("Authenticator was called with %q; the middleware must reject first", authn.tokens)
			}
		})
	}

	authn := &acceptAll{}
	h := RequireAuth(authn, nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	req := httptest.NewRequest(http.MethodGet, "/mocks", nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || len(authn.tokens) != 1 || authn.tokens[0] != "token" {
		t.Fatalf("well-formed header: status %d, tokens %q; want 204 and [token]", rec.Code, authn.tokens)
	}
}

func TestRequireAuth_NilAuthenticator_PanicsAtConstruction(t *testing.T) {
	for name, authn := range map[string]Authenticator{"nil interface": nil, "nil keyring": (*auth.Keyring)(nil)} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("RequireAuth did not panic")
				}
			}()
			RequireAuth(authn, nil)
		})
	}
}

func TestRequireAuth_NilLogger_StillAuthenticates(t *testing.T) {
	kr, err := auth.NewKeyring([]auth.KeyEntry{{Identity: "alice", Role: "admin", Key: adminKey}})
	if err != nil {
		t.Fatal(err)
	}
	h := RequireAuth(kr, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for header, want := range map[string]int{"Bearer " + adminKey: http.StatusNoContent, "": http.StatusUnauthorized} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("header %q: status = %d, want %d", header, rec.Code, want)
		}
	}
}

func TestIdentityFrom_WithoutMiddleware_NotFound(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if who, ok := IdentityFrom(req.Context()); ok || who != (auth.Identity{}) {
		t.Fatalf("IdentityFrom() = %+v, %v; want zero, false", who, ok)
	}
}
