package httpmock

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func assertEngineHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if got := h.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := h.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

// covers: FR-014
func TestWriteEngineJSON_AnyBody_JSONAndNoStore(t *testing.T) {
	rec := httptest.NewRecorder()

	writeEngineJSON(rec, http.StatusServiceUnavailable, []byte(`{"status":"not_ready"}`))

	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != `{"status":"not_ready"}` {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	assertEngineHeaders(t, rec.Header())
	if got := rec.Header().Get("Content-Length"); got != "22" {
		t.Errorf("Content-Length = %q, want 22", got)
	}
}

// covers: FR-014
func TestWriteEngineError_Envelope_ShapePinned(t *testing.T) {
	tests := map[string]struct {
		d    errorDetail
		want string
	}{
		"code and message only": {
			errorDetail{Code: codeInvalidNamespace, Message: "bad"},
			`{"error":{"code":"invalid_namespace","message":"bad"}}`,
		},
		"with mock id": {
			errorDetail{Code: codeRenderFailed, Message: "m", MockID: "id-1"},
			`{"error":{"code":"render_failed","message":"m","mock_id":"id-1"}}`,
		},
		"no match fields": {
			errorDetail{Code: codeNoMockMatched, Message: "m", Method: "POST", Path: "/orders", Namespace: "suite-a"},
			`{"error":{"code":"no_mock_matched","message":"m","method":"POST","path":"/orders","namespace":"suite-a"}}`,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()

			writeEngineError(rec, http.StatusTeapot, tt.d)

			if rec.Code != http.StatusTeapot {
				t.Errorf("status = %d, want 418", rec.Code)
			}
			if got := rec.Body.String(); got != tt.want {
				t.Errorf("body = %s\nwant   %s", got, tt.want)
			}
			assertEngineHeaders(t, rec.Header())
		})
	}
}

// covers: FR-014
func TestWriteEngineError_HTMLInValues_EscapedAsJSON(t *testing.T) {
	rec := httptest.NewRecorder()

	writeEngineError(rec, http.StatusNotFound, errorDetail{Code: codeNoMockMatched, Message: "m", Path: `/<script>"x"`})

	want := `{"error":{"code":"no_mock_matched","message":"m","path":"/\u003cscript\u003e\"x\""}}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %s", got)
	}
}

// covers: FR-013
func TestReadiness_ZeroValueAndNil_NotReady(t *testing.T) {
	var r Readiness
	if r.Ready() {
		t.Error("the zero Readiness is ready")
	}
	var nilReadiness *Readiness
	if nilReadiness.Ready() {
		t.Error("a nil Readiness is ready")
	}
}

// covers: FR-013
func TestReadiness_SetTrueThenFalse_Reported(t *testing.T) {
	var r Readiness
	r.Set(true)
	if !r.Ready() {
		t.Fatal("Ready() = false after Set(true)")
	}
	r.Set(false)
	if r.Ready() {
		t.Fatal("Ready() = true after Set(false)")
	}
}

// covers: FR-013
func TestReadiness_ConcurrentUse_RaceFree(t *testing.T) {
	var r Readiness
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for range 100 {
				r.Set(i%2 == 0)
				_ = r.Ready()
			}
		})
	}
	wg.Wait()
}
