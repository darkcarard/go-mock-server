package httpmock

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// logBuffer is a goroutine-safe log destination.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// records decodes every JSON log record written so far.
func (l *logBuffer) records(t *testing.T) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for line := range strings.Lines(l.b.String()) {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func loggedHarness(t *testing.T) (*harness, *logBuffer) {
	t.Helper()
	logs := &logBuffer{}
	h := newHarness(t, Options{Logger: slog.New(slog.NewJSONHandler(logs, nil))})
	return h, logs
}

// onlyRecord returns the single log record, failing otherwise.
func onlyRecord(t *testing.T, logs *logBuffer) map[string]any {
	t.Helper()
	recs := logs.records(t)
	if len(recs) != 1 {
		t.Fatalf("%d log records, want 1: %s", len(recs), logs)
	}
	return recs[0]
}

// covers: AC-055
func TestAccessLog_MatchedRequest_FieldsWithoutSecrets(t *testing.T) {
	h, logs := loggedHarness(t)
	d := labelled("suite-a", "GET", "/users/{id}", "")
	d.Body = []byte(`{"auth":"{{header.Authorization}}"}`)
	m := h.add(d)

	rec := h.serve("GET", "/users/42?token=s3cr3t", nsHeader("suite-a"), [2]string{"Authorization", "Bearer abc"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}

	got := onlyRecord(t, logs)
	want := map[string]any{
		"msg": "data plane request", "namespace": "suite-a", "method": "GET", "path": "/users/42",
		"mock_id": string(m.ID()), "status": float64(200), "outcome": outcomeMatched,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("record[%s] = %v, want %v", k, got[k], v)
		}
	}
	if _, ok := got["duration_ms"].(float64); !ok {
		t.Errorf("record has no numeric duration_ms: %v", got)
	}
	for _, secret := range []string{"s3cr3t", "abc", "token"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the log contains %q: %s", secret, logs)
		}
	}
}

// covers: AC-056
func TestAccessLog_ClientGoneDuringDelay_ClientGoneWithoutStatus(t *testing.T) {
	h, logs := loggedHarness(t)
	d := labelled("", "GET", "/slow", "slow")
	d.DelayMs = i64p(30000)
	m := h.add(d)
	h.blockSleeper()
	ctx, disconnect := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)
		serveAborting(h.handler, httptest.NewRecorder(), httptest.NewRequest("GET", "/slow", nil).WithContext(ctx))
	}()
	<-h.sleeper.waiting
	disconnect()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler did not return after the disconnect")
	}

	got := onlyRecord(t, logs)
	if got["outcome"] != outcomeClientGone || got["mock_id"] != string(m.ID()) {
		t.Fatalf("record = %v, want outcome client_gone for %s", got, m.ID())
	}
	if _, ok := got["status"]; ok {
		t.Fatalf("record = %v, want no status", got)
	}
}

// covers: FR-015
func TestAccessLog_Outcomes_OneRecordEach(t *testing.T) {
	tests := []struct {
		name    string
		target  string
		headers [][2]string
		outcome string
		status  float64
	}{
		{"no match", "/nothing", nil, outcomeNoMatch, 404},
		{"invalid namespace", "/x", [][2]string{nsHeader("Bad_NS")}, outcomeInvalidNamespace, 400},
		{"reserved", "/_mockserver/healthz", nil, outcomeReserved, 200},
		{"render failed", "/search", nil, outcomeRenderFailed, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, logs := loggedHarness(t)
			d := labelled("", "GET", "/search", "")
			d.Body = []byte(`{"q":"{{query.q}}"}`)
			h.add(d)

			h.serve("GET", tt.target, tt.headers...)

			got := onlyRecord(t, logs)
			if got["outcome"] != tt.outcome || got["status"] != tt.status {
				t.Fatalf("record = %v, want outcome %s and status %v", got, tt.outcome, tt.status)
			}
			if strings.Contains(logs.String(), "Bad_NS") {
				t.Error("the log contains the header value")
			}
		})
	}
}

// covers: FR-015
func TestAccessLog_StatusWriter_UnwrapsForDeadlines(t *testing.T) {
	inner := newDeadlineRecorder()
	sw := &statusWriter{ResponseWriter: inner}

	if err := http.NewResponseController(sw).SetWriteDeadline(time.Now()); err != nil {
		t.Fatalf("SetWriteDeadline through statusWriter = %v", err)
	}
	if len(inner.deadlines) != 1 {
		t.Fatal("the deadline did not reach the underlying writer")
	}
}

// covers: AC-024
func TestLog_AuthRejected_OutcomeUnauthorizedWithoutCredential(t *testing.T) {
	h, logs := loggedHarness(t)
	m := h.add(protected(labelled("", "GET", "/orders", "orders"), bearerAuth("accepted-token")))

	rec := h.serve("GET", "/orders", [2]string{"Authorization", "Bearer secret-token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d %s, want 401", rec.Code, rec.Body)
	}

	got := onlyRecord(t, logs)
	want := map[string]any{"mock_id": string(m.ID()), "status": float64(401), "outcome": outcomeUnauthorized}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("record[%s] = %v, want %v", k, got[k], v)
		}
	}
	for _, secret := range []string{"secret-token", "accepted-token"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the log contains %q: %s", secret, logs)
		}
	}
}

// covers: AC-064
func TestAccessLog_NamespacePrefix_PrefixNamespaceAndRestOfPath(t *testing.T) {
	h, logs := loggedHarness(t)
	m := h.add(labelled("suite-a", "GET", "/users/{id}", "user"))

	rec := h.serve("GET", "/_mockserver/ns/suite-a/users/42?token=s3cr3t")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}

	got := onlyRecord(t, logs)
	want := map[string]any{
		"namespace": "suite-a", "method": "GET", "path": "/users/42",
		"mock_id": string(m.ID()), "status": float64(200), "outcome": outcomeMatched,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("record[%s] = %v, want %v", k, got[k], v)
		}
	}
	for _, secret := range []string{"s3cr3t", "token"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the log contains %q: %s", secret, logs)
		}
	}
}

// covers: FR-016, FR-015
func TestAccessLog_NamespaceConflict_OutcomeAndStatus(t *testing.T) {
	h, logs := loggedHarness(t)

	rec := h.serve("GET", "/_mockserver/ns/suite-a/items", nsHeader("suite-b"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d %s, want 400", rec.Code, rec.Body)
	}

	got := onlyRecord(t, logs)
	want := map[string]any{
		"outcome": outcomeNamespaceConflict, "status": float64(http.StatusBadRequest),
		"path": "/items", "namespace": "suite-a",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("record[%s] = %v, want %v", k, got[k], v)
		}
	}
}
