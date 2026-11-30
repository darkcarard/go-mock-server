package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/embedded"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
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
// instead of hanging. Without MOCKSERVER_STORAGE it runs in memory mode, so
// it never writes a data directory.
func runFails(t *testing.T, vars map[string]string) string {
	t.Helper()
	if _, ok := vars["MOCKSERVER_STORAGE"]; !ok {
		vars["MOCKSERVER_STORAGE"] = "memory"
	}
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
	// loaded is closed once "storage loaded" is logged.
	loaded <-chan struct{}
}

// startRun runs runWith in the background with a valid configuration in
// memory mode on free loopback ports, and returns once the store is loaded.
func startRun(t *testing.T, ctx context.Context, opts runOptions) running {
	t.Helper()
	return startRunEnv(t, ctx, map[string]string{"MOCKSERVER_STORAGE": "memory"}, opts)
}

// startRunEnv is startRun with extra variables. It returns once both
// listening addresses are logged and, unless opts.beforeLoad is set, the
// store is loaded.
func startRunEnv(t *testing.T, ctx context.Context, extra map[string]string, opts runOptions) running {
	t.Helper()
	vars := map[string]string{
		"MOCKSERVER_ADMIN_KEYS": validKeys,
		"MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0",
		"MOCKSERVER_DATA_ADDR":  "127.0.0.1:0",
	}
	for k, v := range extra {
		vars[k] = v
	}
	pr, pw := io.Pipe()
	logs := &lockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- runWith(ctx, envOf(vars), noFiles, pw, opts)
		pw.Close()
	}()
	lines := bufio.NewScanner(pr)
	loadedCh := make(chan struct{})
	r := running{logs: logs, done: done, loaded: loadedCh}
	loaded := opts.beforeLoad != nil // nothing to wait for
	sawLoaded := false
	for (r.adminAddr == "" || r.dataAddr == "" || !loaded) && lines.Scan() {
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
		case "storage loaded":
			loaded, sawLoaded = true, true
		}
	}
	if r.adminAddr == "" || r.dataAddr == "" || !loaded {
		t.Fatalf("run() never logged both listening addresses and the loaded store: %s", logs)
	}
	if sawLoaded {
		close(loadedCh)
	}
	// Keep draining the logs, watching for the loaded store.
	go func() {
		for lines.Scan() {
			_, _ = logs.Write(append(lines.Bytes(), '\n'))
			if !sawLoaded && strings.Contains(lines.Text(), `"msg":"storage loaded"`) {
				sawLoaded = true
				close(loadedCh)
			}
		}
		_, _ = io.Copy(logs, pr)
	}()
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

// storeLimits are the default maximums, for mocks stored directly.
var storeLimits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32}

// seedStore writes active mocks GET /seed/<i> answering {"n":<i>}, and
// deleted ones within their retention, into a new store in dir.
func seedStore(t *testing.T, dir string, active, deleted int) {
	t.Helper()
	store, err := embedded.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ms := make([]*mock.Mock, 0, active+deleted)
	for i := range active + deleted {
		id := mock.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1))
		def := mock.Definition{
			Method:     "GET",
			Path:       fmt.Sprintf("/seed/%d", i),
			StatusCode: 200,
			BodyKind:   mock.BodyJSON,
			Body:       []byte(fmt.Sprintf(`{"n":%d}`, i)),
		}
		m, err := mock.New(id, "bob", def, now, storeLimits)
		if err != nil {
			t.Fatal(err)
		}
		if i >= active {
			m = m.MarkDeleted("bob", now, 24*time.Hour)
		}
		ms = append(ms, m)
	}
	if err := store.Save(context.Background(), ms...); err != nil {
		t.Fatal(err)
	}
}

// storageLoaded returns the "storage loaded" log record, failing unless
// there is exactly one.
func storageLoaded(t *testing.T, logs string) map[string]any {
	t.Helper()
	var found []map[string]any
	for line := range strings.Lines(logs) {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == "storage loaded" {
			found = append(found, rec)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d \"storage loaded\" records, want 1: %s", len(found), logs)
	}
	return found[0]
}

// covers: FR-007, FR-009, AC-020, AC-025
func TestRun_StoredMocks_LoadedServedAndReported(t *testing.T) {
	dir := t.TempDir()
	seedStore(t, dir, 90, 10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	r := startRunEnv(t, ctx, map[string]string{"MOCKSERVER_DATA_DIR": dir}, runOptions{budget: shutdownTimeout})

	if status, _ := call(t, http.MethodGet, "http://"+r.dataAddr+"/_mockserver/readyz", ""); status != http.StatusOK {
		t.Fatalf("readyz = %d, want 200 once loaded", status)
	}
	for i := range 90 {
		want := fmt.Sprintf(`{"n":%d}`, i)
		if status, body := call(t, http.MethodGet, fmt.Sprintf("http://%s/seed/%d", r.dataAddr, i), ""); status != http.StatusOK || body != want {
			t.Fatalf("GET /seed/%d = %d %s, want 200 %s", i, status, body, want)
		}
	}
	if status, _ := call(t, http.MethodGet, "http://"+r.dataAddr+"/seed/95", ""); status != http.StatusNotFound {
		t.Fatalf("a deleted mock answered with %d, want the 404 no-match response", status)
	}
	if status, body := call(t, http.MethodGet, "http://"+r.adminAddr+"/admin/v1/mocks?deleted=true&limit=100", ""); status != http.StatusOK || strings.Count(body, `"deleted_by"`) != 10 {
		t.Fatalf("deleted listing = %d, want the 10 restorable mocks: %s", status, body)
	}
	rec := storageLoaded(t, r.logs.String())
	if rec["mode"] != "embedded" || rec["data_dir"] != dir || rec["mocks"] != float64(100) {
		t.Fatalf("storage loaded record = %v, want mode embedded, data_dir %s, 100 mocks", rec, dir)
	}

	cancel()

	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	// The store is closed after shutdown: its lock is free again.
	store, err := embedded.Open(dir)
	if err != nil {
		t.Fatalf("Open() after the run: %v", err)
	}
	_ = store.Close()
}

// covers: FR-007, AC-018, AC-019
func TestRun_WhileLoading_HealthOnlyAndEverythingElse503(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	r := startRunEnv(t, ctx, map[string]string{"MOCKSERVER_DATA_DIR": t.TempDir()},
		runOptions{budget: shutdownTimeout, beforeLoad: func() { <-release }})

	checks := []struct {
		method, url, body string
		status            int
		want              string
	}{
		{http.MethodGet, "http://" + r.dataAddr + "/_mockserver/healthz", "", 200, `{"status":"ok"}`},
		{http.MethodGet, "http://" + r.dataAddr + "/_mockserver/readyz", "", 503, `{"status":"not_ready"}`},
		{http.MethodGet, "http://" + r.dataAddr + "/anything", "", 503, `"code":"not_ready"`},
		{http.MethodGet, "http://" + r.adminAddr + "/admin/v1/mocks", "", 503, `"code":"not_ready"`},
		{http.MethodPost, "http://" + r.adminAddr + "/admin/v1/mocks",
			`{"method":"GET","path":"/x","response":{"status_code":200}}`, 503, `"code":"not_ready"`},
	}
	for _, c := range checks {
		if status, body := call(t, c.method, c.url, c.body); status != c.status || !strings.Contains(body, c.want) {
			t.Fatalf("%s %s = %d %s, want %d %s", c.method, c.url, status, body, c.status, c.want)
		}
	}

	close(release)
	<-r.loaded

	if status, _ := call(t, http.MethodGet, "http://"+r.dataAddr+"/_mockserver/readyz", ""); status != http.StatusOK {
		t.Fatalf("readyz after loading = %d, want 200", status)
	}
	if status, body := call(t, http.MethodGet, "http://"+r.adminAddr+"/admin/v1/mocks", ""); status != http.StatusOK {
		t.Fatalf("list after loading = %d %s, want 200", status, body)
	}
	cancel()
	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
}

// covers: FR-007
func TestRun_SignalWhileLoading_StopsWithoutReportingReady(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	readyAtShutdown := make(chan bool, 1)
	r := startRunEnv(t, ctx, map[string]string{"MOCKSERVER_DATA_DIR": t.TempDir()}, runOptions{
		budget:     shutdownTimeout,
		beforeLoad: func() { <-release },
		onShutdown: func(ready bool) { readyAtShutdown <- ready },
	})

	cancel()
	close(release)

	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if <-readyAtShutdown {
		t.Fatal("readiness was true during the shutdown")
	}
	if strings.Contains(r.logs.String(), "storage loaded") {
		t.Fatal("a cancelled load was reported as loaded")
	}
}

// covers: FR-003, AC-011
func TestRun_DataDirectoryUnusable_Exit1NamingSettingBeforeBinding(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(file, "data")

	out := runFails(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": validKeys, "MOCKSERVER_STORAGE": "embedded", "MOCKSERVER_DATA_DIR": dir})

	if !strings.Contains(out, "MOCKSERVER_DATA_DIR") || !strings.Contains(out, dir) {
		t.Fatalf("stderr %q does not name MOCKSERVER_DATA_DIR and %s", out, dir)
	}
	if strings.Contains(out, "listening") {
		t.Fatal("the server listened with an unusable data directory")
	}
}

// covers: FR-005, FR-006
func TestRun_StoreInUseOrUnreadable_Exit1BeforeBinding(t *testing.T) {
	inUse := t.TempDir()
	held, err := embedded.Open(inUse)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	damaged := t.TempDir()
	if err := os.WriteFile(filepath.Join(damaged, "mocks.db"), []byte(strings.Repeat("garbage ", 1024)), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct{ dir, want string }{
		"in use":  {inUse, "is in use by another mockserver process"},
		"damaged": {damaged, "stored data cannot be read"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			out := runFails(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": validKeys, "MOCKSERVER_STORAGE": "embedded", "MOCKSERVER_DATA_DIR": tc.dir})

			if !strings.Contains(out, tc.want) || !strings.Contains(out, tc.dir) {
				t.Fatalf("stderr %q does not say %q naming %s", out, tc.want, tc.dir)
			}
			if strings.Contains(out, "listening") {
				t.Fatal("the server listened")
			}
		})
	}
}

// covers: FR-006
func TestRun_DamagedRecord_ListenersStoppedAndExit1(t *testing.T) {
	dir := t.TempDir()
	seedStore(t, dir, 3, 0)
	// Replace one record with bytes that do not decode.
	db, err := bolt.Open(filepath.Join(dir, "mocks.db"), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte("mocks")).Put([]byte("00000000-0000-4000-8000-000000000002"), []byte("{broken"))
	})
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "mocks.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var stderr lockedBuffer

	code := runWith(ctx, envOf(map[string]string{
		"MOCKSERVER_ADMIN_KEYS": validKeys,
		"MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0",
		"MOCKSERVER_DATA_ADDR":  "127.0.0.1:0",
		"MOCKSERVER_DATA_DIR":   dir,
	}), noFiles, &stderr, runOptions{budget: shutdownTimeout})

	if code != 1 || ctx.Err() != nil {
		t.Fatalf("run() = %d (ctx %v), want 1 before the deadline; stderr %s", code, ctx.Err(), stderr.String())
	}
	out := stderr.String()
	for _, want := range []string{"stored data cannot be read", "00000000-0000-4000-8000-000000000002", "admin API stopped", "data plane stopped"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stderr does not contain %q: %s", want, out)
		}
	}
	if strings.Contains(out, "storage loaded") {
		t.Fatal("a failed load was reported as loaded")
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "mocks.db")); !bytes.Equal(after, before) {
		t.Fatal("the damaged store changed")
	}
}

// covers: FR-003, FR-004, FR-009
func TestRun_DefaultDataDirAndMemoryMode_WhereDataGoes(t *testing.T) {
	t.Run("embedded writes ./data", func(t *testing.T) {
		wd := t.TempDir()
		t.Chdir(wd)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		r := startRunEnv(t, ctx, nil, runOptions{budget: shutdownTimeout})

		cancel()
		<-r.done
		if _, err := os.Stat(filepath.Join(wd, "data", "mocks.db")); err != nil {
			t.Fatalf("./data/mocks.db: %v", err)
		}
		if rec := storageLoaded(t, r.logs.String()); rec["data_dir"] != filepath.Join(wd, "data") || rec["mocks"] != float64(0) {
			t.Fatalf("storage loaded record = %v, want the absolute ./data and 0 mocks", rec)
		}
	})
	t.Run("memory writes nothing", func(t *testing.T) {
		wd := t.TempDir()
		t.Chdir(wd)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		r := startRun(t, ctx, runOptions{budget: shutdownTimeout})

		cancel()
		<-r.done
		if entries, _ := os.ReadDir(wd); len(entries) != 0 {
			t.Fatalf("memory mode wrote %v", entries)
		}
		rec := storageLoaded(t, r.logs.String())
		if _, ok := rec["data_dir"]; ok || rec["mode"] != "memory" || rec["mocks"] != float64(0) {
			t.Fatalf("storage loaded record = %v, want mode memory, no data_dir, 0 mocks", rec)
		}
	})
}

// The shutdown begins after the store loaded and before the server is
// marked loaded: the late load must not be reported. The cancellation comes
// from afterLoad, so the check does not depend on the repository honoring
// the context.
//
// covers: FR-007
func TestRun_ShutdownBetweenLoadAndReady_NeverReportsLoaded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readyAtShutdown := make(chan bool, 1)
	r := startRunEnv(t, ctx, map[string]string{"MOCKSERVER_DATA_DIR": t.TempDir()}, runOptions{
		budget:     shutdownTimeout,
		beforeLoad: func() {}, // do not wait for "storage loaded"
		afterLoad:  cancel,
		onShutdown: func(ready bool) { readyAtShutdown <- ready },
	})

	if code := <-r.done; code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if <-readyAtShutdown {
		t.Fatal("readiness was true during the shutdown")
	}
	if out := r.logs.String(); strings.Contains(out, "storage loaded") || strings.Contains(out, `"level":"ERROR"`) {
		t.Fatalf("logs report a late load or an error: %s", out)
	}
}
