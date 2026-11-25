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

// runFails runs with vars and an already-cancelled context, expecting exit
// code 1, and returns stderr.
func runFails(t *testing.T, vars map[string]string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stderr lockedBuffer
	if code := run(ctx, envOf(vars), noFiles, &stderr); code != 1 {
		t.Fatalf("run() = %d, want 1; stderr %s", code, stderr.String())
	}
	return stderr.String()
}

// covers: FR-001, AC-003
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

// covers: FR-002, AC-007, AC-008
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

// covers: FR-001, AC-004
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

// startRun runs runWith in the background with a valid configuration on a
// free loopback port and returns the bound address, a stderr copy and the
// exit code channel.
func startRun(t *testing.T, ctx context.Context, budget time.Duration) (string, *lockedBuffer, <-chan int) {
	t.Helper()
	pr, pw := io.Pipe()
	logs := &lockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- runWith(ctx, envOf(map[string]string{"MOCKSERVER_ADMIN_KEYS": validKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0"}), noFiles, pw, budget)
		pw.Close()
	}()
	lines := bufio.NewScanner(pr)
	addr := ""
	for addr == "" && lines.Scan() {
		_, _ = logs.Write(append(lines.Bytes(), '\n'))
		var rec struct {
			Msg  string `json:"msg"`
			Addr string `json:"addr"`
		}
		if json.Unmarshal(lines.Bytes(), &rec) == nil && rec.Msg == "admin API listening" {
			addr = rec.Addr
		}
	}
	if addr == "" {
		t.Fatal("run() never logged the listening address")
	}
	go func() { _, _ = io.Copy(logs, pr) }() // keep draining the logs
	return addr, logs, done
}

// covers: FR-001, FR-003
func TestRun_ValidConfig_ServesUntilCancelledThenExit0(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr, _, done := startRun(t, ctx, shutdownTimeout)

	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/admin/v1/mocks", nil)
	req.Header.Set("Authorization", "Bearer "+runKey)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != `{"mocks":[]}` {
		t.Fatalf("GET /admin/v1/mocks = %d %s, want 200 {\"mocks\":[]}", resp.StatusCode, body)
	}

	cancel()

	if code := <-done; code != 0 {
		t.Fatalf("run() = %d after shutdown, want 0", code)
	}
}

// covers: FR-003
func TestRun_InFlightOutlivesShutdownBudget_WarnsAndExits0(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr, logs, done := startRun(t, ctx, 50*time.Millisecond)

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

// covers: FR-001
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
