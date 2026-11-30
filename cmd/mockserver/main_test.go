package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

const runKey = "run-test-key-" + "0123456789abcdefghijklmnopqrstuvwxyz"

var validKeys = `[{"identity":"bob","role":"editor","key":"` + runKey + `"}]`

func envOf(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

func noFiles(string) ([]byte, error) { return nil, io.ErrUnexpectedEOF }

// lockedBuffer is a goroutine-safe stderr.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *lockedBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *lockedBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// runFails runs with vars, expecting exit code 1, and returns stderr. Its
// context ends after 5 seconds, so a run that serves by mistake returns 0
// instead of hanging.
func runFails(t *testing.T, vars map[string]string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var stderr lockedBuffer
	if code := run(ctx, envOf(vars), noFiles, &stderr); code != 1 {
		t.Fatalf("run() = %d, want 1; stderr %s", code, stderr.String())
	}
	return stderr.String()
}

// covers: admin-api/FR-001, admin-api/AC-003
func TestRun_InvalidKeys_Exit1WithCauseAndNoKeyValue(t *testing.T) {
	leaked := "short-secret-key"
	for name, vars := range map[string]map[string]string{
		"no keys":   {},
		"short key": {"MOCKSERVER_ADMIN_KEYS": `[{"identity":"bob","role":"editor","key":"` + leaked + `"}]`},
		"bad JSON":  {"MOCKSERVER_ADMIN_KEYS": `[{"identity":"bob","key":"` + leaked + `"`},
	} {
		t.Run(name, func(t *testing.T) {
			out := runFails(t, vars)
			if !strings.Contains(out, "admin key") {
				t.Errorf("stderr %q does not state the key configuration problem", out)
			}
			if strings.Contains(out, leaked) {
				t.Errorf("stderr %q contains the key value", out)
			}
			if strings.Contains(out, "listening") {
				t.Error("the server listened despite invalid keys")
			}
		})
	}
}

// covers: admin-api/FR-002, admin-api/AC-007, admin-api/AC-008
func TestRun_InvalidLimits_Exit1NamingSettings(t *testing.T) {
	tests := map[string]struct {
		vars  map[string]string
		names []string
	}{
		"zero":     {map[string]string{"MOCKSERVER_MAX_DELAY_MS": "0"}, []string{"MOCKSERVER_MAX_DELAY_MS"}},
		"negative": {map[string]string{"MOCKSERVER_MAX_CRITERIA": "-1"}, []string{"MOCKSERVER_MAX_CRITERIA"}},
		"text":     {map[string]string{"MOCKSERVER_DELETED_RETENTION_SECONDS": "abc"}, []string{"MOCKSERVER_DELETED_RETENTION_SECONDS"}},
		"body below template": {
			map[string]string{"MOCKSERVER_ADMIN_MAX_BODY_BYTES": "32768", "MOCKSERVER_MAX_TEMPLATE_BYTES": "65536"},
			[]string{"MOCKSERVER_ADMIN_MAX_BODY_BYTES", "MOCKSERVER_MAX_TEMPLATE_BYTES"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tt.vars["MOCKSERVER_ADMIN_KEYS"] = validKeys
			out := runFails(t, tt.vars)
			for _, n := range tt.names {
				if !strings.Contains(out, n) {
					t.Errorf("stderr %q does not name %s", out, n)
				}
			}
			if strings.Contains(out, runKey) {
				t.Error("stderr contains a key value")
			}
		})
	}
}

// covers: admin-api/FR-001, admin-api/AC-004
func TestRun_AddressInUse_Exit1NamingAddress(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	addr := busy.Addr().String()

	out := runFails(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": validKeys, "MOCKSERVER_ADMIN_ADDR": addr})

	if !strings.Contains(out, addr) {
		t.Fatalf("stderr %q does not name %s", out, addr)
	}
}

// running is a run started by startRun.
type running struct {
	adminAddr string
	dataAddr  string
	logs      *lockedBuffer
	done      <-chan int
}

// startRun runs runWith in the background with a valid configuration on
// free loopback ports and returns once both listening addresses are logged.
func startRun(t *testing.T, ctx context.Context, opts runOptions) running {
	t.Helper()
	pr, pw := io.Pipe()
	logs := &lockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- runWith(ctx, envOf(map[string]string{
			"MOCKSERVER_ADMIN_KEYS": validKeys,
			"MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0",
			"MOCKSERVER_DATA_ADDR":  "127.0.0.1:0",
		}), noFiles, pw, opts)
		pw.Close()
	}()
	lines := bufio.NewScanner(pr)
	r := running{logs: logs, done: done}
	for (r.adminAddr == "" || r.dataAddr == "") && lines.Scan() {
		_, _ = logs.Write(append(lines.Bytes(), '\n'))
		var rec struct {
			Msg  string `json:"msg"`
			Addr string `json:"addr"`
		}
		if json.Unmarshal(lines.Bytes(), &rec) != nil {
			continue
		}
		switch rec.Msg {
		case "admin API listening":
			r.adminAddr = rec.Addr
		case "data plane listening":
			r.dataAddr = rec.Addr
		}
	}
	if r.adminAddr == "" || r.dataAddr == "" {
		t.Fatalf("run() never logged both listening addresses: %s", logs)
	}
	go func() { _, _ = io.Copy(logs, pr) }() // keep draining the logs
	return r
}

var testClient = &http.Client{Timeout: 5 * time.Second}

// call sends method url with body (if any) as bob and returns the status
// and body.
func call(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+runKey)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := testClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// covers: admin-api/FR-001, admin-api/FR-003
func TestRun_ValidConfig_ServesUntilCancelledThenExit0(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRun(t, ctx, runOptions{budget: shutdownTimeout})

	if status, body := call(t, http.MethodGet, "http://"+r.adminAddr+"/admin/v1/mocks", ""); status != http.StatusOK || body != `{"mocks":[]}` {
		t.Fatalf("GET /admin/v1/mocks = %d %s, want 200 {\"mocks\":[]}", status, body)
	}

	cancel()

	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d after shutdown, want 0", code)
	}
}

// covers: admin-api/FR-003
func TestRun_InFlightOutlivesShutdownBudget_WarnsAndExits0(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRun(t, ctx, runOptions{budget: 50 * time.Millisecond})
	addr, logs, done := r.adminAddr, r.logs, r.done

	// A create whose body never arrives keeps its handler running. Asking for
	// 100-continue proves the handler is reading the body before shutdown.
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = io.WriteString(conn, "POST /admin/v1/mocks HTTP/1.1\r\nHost: test\r\nAuthorization: Bearer "+runKey+
		"\r\nContent-Type: application/json\r\nContent-Length: 100\r\nExpect: 100-continue\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	status, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.Contains(status, "100 Continue") {
		t.Fatalf("interim response %q, %v; want 100 Continue", status, err)
	}

	cancel()

	if code := <-done; code != 0 {
		t.Fatalf("run() = %d, want 0 even when the shutdown budget runs out; logs %s", code, logs)
	}
	if out := logs.String(); !strings.Contains(out, `"level":"WARN"`) || !strings.Contains(out, "shutdown budget exhausted") {
		t.Errorf("logs %s do not warn about the exhausted budget", out)
	}
}

// covers: admin-api/FR-001
func TestRun_StartupFailure_LoggedAsJSONError(t *testing.T) {
	out := runFails(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": validKeys, "MOCKSERVER_MAX_DELAY_MS": "0"})
	for line := range strings.Lines(out) {
		var rec struct {
			Level string `json:"level"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("stderr line %q is not JSON: %v", line, err)
		}
		if rec.Level != "ERROR" || !strings.Contains(rec.Error, "MOCKSERVER_MAX_DELAY_MS") {
			t.Errorf("record %+v, want an ERROR naming MOCKSERVER_MAX_DELAY_MS", rec)
		}
	}
}

// covers: FR-001, FR-011, FR-013
func TestRun_BothListeners_MockRegisteredThenServedAndReady(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRun(t, ctx, runOptions{budget: shutdownTimeout})

	if r.adminAddr == r.dataAddr {
		t.Fatalf("both listeners on %s", r.adminAddr)
	}
	if status, body := call(t, http.MethodGet, "http://"+r.dataAddr+"/_mockserver/readyz", ""); status != http.StatusOK || body != `{"status":"ready"}` {
		t.Fatalf("readyz = %d %s, want 200 ready", status, body)
	}
	if status, body := call(t, http.MethodPost, "http://"+r.adminAddr+"/admin/v1/mocks",
		`{"method":"GET","path":"/hello/{name}","response":{"status_code":200,"body":{"hi":"{{path.name}}"}}}`); status != http.StatusCreated {
		t.Fatalf("create = %d %s, want 201", status, body)
	}
	if status, body := call(t, http.MethodGet, "http://"+r.dataAddr+"/hello/ana", ""); status != http.StatusOK || body != `{"hi":"ana"}` {
		t.Fatalf("GET /hello/ana = %d %s, want 200 {\"hi\":\"ana\"}", status, body)
	}
	if status, _ := call(t, http.MethodGet, "http://"+r.dataAddr+"/admin/v1/mocks", ""); status != http.StatusNotFound {
		t.Fatalf("Admin path on the Data Plane = %d, want the 404 no-match response", status)
	}

	cancel()

	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	for _, msg := range []string{"admin API stopped", "data plane stopped"} {
		if !strings.Contains(r.logs.String(), msg) {
			t.Errorf("logs do not contain %q: %s", msg, r.logs)
		}
	}
}

// covers: AC-050
func TestRun_Signal_ReadinessClearedBeforeShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readyAtShutdown := make(chan bool, 1)
	r := startRun(t, ctx, runOptions{budget: shutdownTimeout, onShutdown: func(ready bool) { readyAtShutdown <- ready }})

	cancel()

	if ready := <-readyAtShutdown; ready {
		t.Fatal("readiness still true once the shutdown began, want false")
	}
	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
}

// The connection is closed at the end of the budget either way, so this
// end-to-end check cannot tell whether the delay was cancelled before
// Close; TestServe_HandlerWaitingOnContext_CancelledAtEndOfBudget pins
// that part of AC-006.
//
// covers: FR-002
func TestRun_DelayedRequestDuringShutdown_CancelledAndExit0(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startRun(t, ctx, runOptions{budget: 50 * time.Millisecond})
	if status, body := call(t, http.MethodPost, "http://"+r.adminAddr+"/admin/v1/mocks",
		`{"method":"GET","path":"/slow","delay_ms":30000,"response":{"status_code":200,"body":{}}}`); status != http.StatusCreated {
		t.Fatalf("create = %d %s, want 201", status, body)
	}
	// The delayed request goes over its own connection. Serve accepts
	// connections in order, so once a later request has been answered, this
	// one is in flight.
	conn, err := net.Dial("tcp", r.dataAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, "GET /slow HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if status, _ := call(t, http.MethodGet, "http://"+r.dataAddr+"/_mockserver/healthz", ""); status != http.StatusOK {
		t.Fatalf("healthz = %d, want 200", status)
	}

	cancel()

	select {
	case code := <-r.done:
		if code != 0 {
			t.Fatalf("run() = %d, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run() waited for the 30-second delay")
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if got, _ := io.ReadAll(conn); len(got) != 0 {
		t.Fatalf("the delayed request got %q, want its connection closed without a response", got)
	}
}

// covers: AC-003
func TestRun_DataAddressInUse_Exit1NamingSettingAndAdminReleased(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	adminAddr := free.Addr().String()
	free.Close()

	out := runFails(t, map[string]string{
		"MOCKSERVER_ADMIN_KEYS": validKeys,
		"MOCKSERVER_ADMIN_ADDR": adminAddr,
		"MOCKSERVER_DATA_ADDR":  busy.Addr().String(),
	})

	if !strings.Contains(out, "MOCKSERVER_DATA_ADDR") || !strings.Contains(out, busy.Addr().String()) {
		t.Fatalf("stderr %q does not name MOCKSERVER_DATA_ADDR and %s", out, busy.Addr())
	}
	if strings.Contains(out, "listening\"") {
		t.Errorf("stderr %q logs a listener as ready", out)
	}
	again, err := net.Listen("tcp", adminAddr)
	if err != nil {
		t.Fatalf("the Admin address %s is still bound after the failure: %v", adminAddr, err)
	}
	again.Close()
}

// covers: AC-003
func TestRun_DataAddressEqualsAdmin_Exit1NamingSetting(t *testing.T) {
	out := runFails(t, map[string]string{
		"MOCKSERVER_ADMIN_KEYS": validKeys,
		"MOCKSERVER_ADMIN_ADDR": "127.0.0.1:18080",
		"MOCKSERVER_DATA_ADDR":  "127.0.0.1:18080",
	})
	if !strings.Contains(out, "MOCKSERVER_DATA_ADDR") {
		t.Fatalf("stderr %q does not name MOCKSERVER_DATA_ADDR", out)
	}
}

// covers: AC-032
func TestRun_InvalidNoMatchStatus_Exit1NamingSetting(t *testing.T) {
	for _, v := range []string{"200", "600", "abc"} {
		t.Run(v, func(t *testing.T) {
			out := runFails(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": validKeys, "MOCKSERVER_NO_MATCH_STATUS": v})
			if !strings.Contains(out, "MOCKSERVER_NO_MATCH_STATUS") {
				t.Fatalf("stderr %q does not name MOCKSERVER_NO_MATCH_STATUS", out)
			}
		})
	}
}
