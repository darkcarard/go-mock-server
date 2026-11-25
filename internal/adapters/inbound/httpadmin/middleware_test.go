package httpadmin

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

// tokenAuth accepts exactly one token, for bob.
type tokenAuth struct{ token string }

func (a tokenAuth) Authenticate(token string) (auth.Identity, bool) {
	if token == a.token {
		return auth.Identity{ID: "bob", Role: auth.RoleEditor}, true
	}
	return auth.Identity{}, false
}

const middlewareToken = "s3cr3t-token-that-must-never-be-logged-0123456789"

// chain builds the production order: securityHeaders → accessLog →
// RequireAuth → recordIdentity → inner.
func chain(logger *slog.Logger, inner http.Handler) http.Handler {
	authed := RequireAuth(tokenAuth{token: middlewareToken}, nil)(recordIdentity(inner))
	return securityHeaders(accessLog(logger)(authed))
}

func assertSecurityHeaders(t *testing.T, h http.Header) {
	t.Helper()
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "no-store",
		"X-Frame-Options":         "DENY",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
		"Referrer-Policy":         "no-referrer",
	}
	for name, value := range want {
		if got := h.Values(name); len(got) != 1 || got[0] != value {
			t.Errorf("%s = %q, want exactly %q", name, got, value)
		}
	}
}

// covers: FR-016, AC-064
func TestSecurityHeaders_EveryOutcome_CarriesAllFive(t *testing.T) {
	inners := map[string]http.HandlerFunc{
		"success": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		},
		"not found":      func(w http.ResponseWriter, _ *http.Request) { WriteError(w, errRouteNotFound) },
		"too large":      func(w http.ResponseWriter, _ *http.Request) { WriteError(w, &http.MaxBytesError{Limit: 1}) },
		"internal error": func(w http.ResponseWriter, _ *http.Request) { WriteError(w, errors.New("boom")) },
		"no body":        func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	}
	for name, inner := range inners {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin/v1/mocks", nil)
			req.Header.Set("Authorization", "Bearer "+middlewareToken)
			rec := httptest.NewRecorder()
			chain(nil, inner).ServeHTTP(rec, req)
			assertSecurityHeaders(t, rec.Header())
		})
	}
	t.Run("unauthenticated", func(t *testing.T) {
		rec := httptest.NewRecorder()
		chain(nil, http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/anything", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		assertSecurityHeaders(t, rec.Header())
	})
}

type accessRecord struct {
	Level      string   `json:"level"`
	Msg        string   `json:"msg"`
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Status     int      `json:"status"`
	Identity   *string  `json:"identity"`
	DurationMS *float64 `json:"duration_ms"`
}

func accessRecords(t *testing.T, buf *bytes.Buffer) []accessRecord {
	t.Helper()
	var out []accessRecord
	for line := range strings.Lines(buf.String()) {
		var r accessRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if r.Msg == "admin request" {
			out = append(out, r)
		}
	}
	return out
}

func TestAccessLog_AuthenticatedRequest_OneRecordWithoutSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/mocks?cursor=query-secret", strings.NewReader(`{"body":"body-secret"}`))
	req.Header.Set("Authorization", "Bearer "+middlewareToken)

	chain(logger, inner).ServeHTTP(httptest.NewRecorder(), req)

	recs := accessRecords(t, &buf)
	if len(recs) != 1 {
		t.Fatalf("%d access records, want 1: %s", len(recs), buf.String())
	}
	r := recs[0]
	if r.Level != "INFO" || r.Method != "POST" || r.Path != "/admin/v1/mocks" || r.Status != 201 ||
		r.Identity == nil || *r.Identity != "bob" || r.DurationMS == nil || *r.DurationMS < 0 {
		t.Fatalf("record = %+v, want INFO POST /admin/v1/mocks 201 bob with a duration", r)
	}
	for _, secret := range []string{middlewareToken, "query-secret", "body-secret", "Bearer", "Authorization"} {
		if strings.Contains(buf.String(), secret) {
			t.Errorf("log contains %q: %s", secret, buf.String())
		}
	}
}

func TestAccessLog_Unauthenticated_RecordsStatusWithEmptyIdentity(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/mocks/x", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")

	chain(logger, http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), req)

	recs := accessRecords(t, &buf)
	if len(recs) != 1 || recs[0].Status != 401 || recs[0].Identity == nil || *recs[0].Identity != "" {
		t.Fatalf("records = %+v, want one 401 record with an empty identity", recs)
	}
	if strings.Contains(buf.String(), "wrong-token") {
		t.Errorf("log contains the rejected token: %s", buf.String())
	}
}

func TestAccessLog_HandlerWritesNothing_Logs200(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/mocks", nil)
	req.Header.Set("Authorization", "Bearer "+middlewareToken)

	chain(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(httptest.NewRecorder(), req)

	if recs := accessRecords(t, &buf); len(recs) != 1 || recs[0].Status != 200 {
		t.Fatalf("records = %+v, want one 200 record", recs)
	}
}

func TestAccessLog_StatusWriter_FirstFinalStatusWinsAndUnwraps(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	sw.WriteHeader(http.StatusContinue)
	sw.WriteHeader(http.StatusAccepted)
	sw.WriteHeader(http.StatusTeapot)
	if sw.status() != http.StatusAccepted {
		t.Fatalf("status() = %d, want 202", sw.status())
	}
	if sw.Unwrap() != rec {
		t.Fatal("Unwrap() does not return the wrapped writer")
	}
}
