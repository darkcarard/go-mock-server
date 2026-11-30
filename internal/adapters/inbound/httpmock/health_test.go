package httpmock

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// reserved serves method path through serveReserved with the given
// readiness and headers.
func reserved(method, path string, ready *Readiness, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	segments, _ := requestSegments(r)
	serveReserved(rec, r, segments, ready)
	return rec
}

func readyFlag(ready bool) *Readiness {
	var r Readiness
	r.Set(ready)
	return &r
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body engineError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s is not an error envelope: %v", rec.Body, err)
	}
	return body.Error.Code
}

// covers: AC-048
func TestServeReserved_Healthz_200OK(t *testing.T) {
	for _, path := range []string{"/_mockserver/healthz", "/_mockserver/health%7A", "//_mockserver//healthz/"} {
		for _, ready := range []bool{true, false} {
			rec := reserved(http.MethodGet, path, readyFlag(ready), nil)

			if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
				t.Fatalf("ready=%v: GET %s = %d %s, want 200 {\"status\":\"ok\"}", ready, path, rec.Code, rec.Body)
			}
			assertEngineHeaders(t, rec.Header())
		}
	}
}

// covers: AC-049
func TestServeReserved_ReadyzWhenReady_200Ready(t *testing.T) {
	rec := reserved(http.MethodGet, "/_mockserver/readyz", readyFlag(true), nil)

	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ready"}` {
		t.Fatalf("readyz = %d %s, want 200 {\"status\":\"ready\"}", rec.Code, rec.Body)
	}
	assertEngineHeaders(t, rec.Header())
}

// covers: AC-050
func TestServeReserved_ReadyzWhenNotReady_503NotReady(t *testing.T) {
	for name, r := range map[string]*Readiness{"cleared": readyFlag(false), "never set": nil} {
		t.Run(name, func(t *testing.T) {
			rec := reserved(http.MethodGet, "/_mockserver/readyz", r, nil)

			if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != `{"status":"not_ready"}` {
				t.Fatalf("readyz = %d %s, want 503 {\"status\":\"not_ready\"}", rec.Code, rec.Body)
			}
			assertEngineHeaders(t, rec.Header())
		})
	}
}

// covers: AC-051
func TestServeReserved_OtherMethod_405AllowGet(t *testing.T) {
	for _, path := range []string{"/_mockserver/healthz", "/_mockserver/readyz"} {
		for _, method := range []string{http.MethodPost, http.MethodHead, http.MethodDelete} {
			rec := reserved(method, path, readyFlag(true), nil)

			if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodGet {
				t.Fatalf("%s %s = %d Allow %q, want 405 Allow GET", method, path, rec.Code, rec.Header().Get("Allow"))
			}
			if method != http.MethodHead {
				if code := errorCode(t, rec); code != codeMethodNotAllowed {
					t.Fatalf("%s %s code = %s, want method_not_allowed", method, path, code)
				}
			}
		}
	}
}

// covers: AC-052
func TestServeReserved_InvalidNamespaceHeader_Ignored(t *testing.T) {
	rec := reserved(http.MethodGet, "/_mockserver/healthz", readyFlag(true), map[string]string{"X-Mock-Namespace": "Suite_42"})

	if rec.Code != http.StatusOK {
		t.Fatalf("healthz with X-Mock-Namespace: Suite_42 = %d, want 200", rec.Code)
	}
}

// covers: AC-047
func TestServeReserved_UnknownReservedPath_404NotFound(t *testing.T) {
	for _, path := range []string{"/_mockserver", "/_mockserver/unknown", "/_mockserver/healthz/extra", "/_mockserver/Healthz"} {
		rec := reserved(http.MethodGet, path, readyFlag(true), nil)

		if rec.Code != http.StatusNotFound || errorCode(t, rec) != codeNotFound {
			t.Fatalf("GET %s = %d %s, want 404 not_found", path, rec.Code, rec.Body)
		}
		assertEngineHeaders(t, rec.Header())
	}
}
