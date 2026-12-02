//go:build integration

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// binary is the mockserver built once by TestMain.
var binary string

const (
	bobIntKey   = "bob-integration-" + "0123456789abcdefghijklmnopqrstuvwxyz"
	aliceIntKey = "alice-integration-" + "0123456789abcdefghijklmnopqrstuvwxyz"
	carolIntKey = "carol-integration-" + "0123456789abcdefghijklmnopqrstuvwxyz"
	waitLimit   = 15 * time.Second
)

var intKeys = `[
	{"identity":"alice","role":"admin","key":"` + aliceIntKey + `"},
	{"identity":"bob","role":"editor","key":"` + bobIntKey + `"},
	{"identity":"carol","role":"editor","key":"` + carolIntKey + `"}
]`

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "mockserver-it-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binary = filepath.Join(dir, "mockserver")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "building mockserver:", err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// Startup log messages.
const (
	adminListening   = "admin API listening"
	dataListening    = "data plane listening"
	storageLoadedMsg = "storage loaded"
)

// stderrWatch collects the process's stderr, reports the addresses of the
// listening log records and closes loaded at the "storage loaded" record.
type stderrWatch struct {
	mu        sync.Mutex
	all       bytes.Buffer
	partial   []byte
	addr      chan string // admin API
	dataAddr  chan string // data plane
	loaded    chan struct{}
	sawLoaded bool
}

func (w *stderrWatch) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.all.Write(p)
	w.partial = append(w.partial, p...)
	for {
		i := bytes.IndexByte(w.partial, '\n')
		if i < 0 {
			break
		}
		var rec struct {
			Msg  string `json:"msg"`
			Addr string `json:"addr"`
		}
		if json.Unmarshal(w.partial[:i], &rec) == nil {
			var ch chan string
			switch rec.Msg {
			case adminListening:
				ch = w.addr
			case dataListening:
				ch = w.dataAddr
			case storageLoadedMsg:
				if !w.sawLoaded {
					w.sawLoaded = true
					close(w.loaded)
				}
			}
			if ch != nil {
				select {
				case ch <- rec.Addr:
				default:
				}
			}
		}
		w.partial = w.partial[i+1:]
	}
	return len(p), nil
}

func (w *stderrWatch) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.all.String()
}

// proc is a running mockserver.
type proc struct {
	cmd    *exec.Cmd
	stderr *stderrWatch
	exited chan error
}

// start runs the binary with env as its environment, plus a temporary
// MOCKSERVER_DATA_DIR when env sets neither it nor MOCKSERVER_STORAGE, so
// no test writes a data directory into the package.
func start(t *testing.T, env map[string]string) *proc {
	t.Helper()
	_, hasDir := env["MOCKSERVER_DATA_DIR"]
	_, hasStorage := env["MOCKSERVER_STORAGE"]
	if !hasDir && !hasStorage {
		withDir := map[string]string{"MOCKSERVER_DATA_DIR": t.TempDir()}
		for k, v := range env {
			withDir[k] = v
		}
		env = withDir
	}
	return startIn(t, env, "")
}

// startIn runs the binary in working directory wd ("" for the test's own)
// with exactly env as its environment.
func startIn(t *testing.T, env map[string]string, wd string) *proc {
	t.Helper()
	cmd := exec.Command(binary)
	cmd.Dir = wd
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if cmd.Env == nil {
		cmd.Env = []string{}
	}
	w := &stderrWatch{addr: make(chan string, 1), dataAddr: make(chan string, 1), loaded: make(chan struct{})}
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &proc{cmd: cmd, stderr: w, exited: make(chan error, 1)}
	go func() { p.exited <- cmd.Wait() }()
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-p.exited
		}
	})
	return p
}

// listening waits for the Admin listening log record and for the store to
// be loaded, and returns the Admin address.
func (p *proc) listening(t *testing.T) string {
	t.Helper()
	addr := p.await(t, p.stderr.addr)
	p.awaitLoaded(t)
	return addr
}

// dataListening waits for the Data Plane listening log record and for the
// store to be loaded, and returns the Data Plane address. The Admin record
// is logged first.
func (p *proc) dataListening(t *testing.T) string {
	t.Helper()
	addr := p.await(t, p.stderr.dataAddr)
	p.awaitLoaded(t)
	return addr
}

// awaitLoaded waits for the "storage loaded" log record.
func (p *proc) awaitLoaded(t *testing.T) {
	t.Helper()
	select {
	case <-p.stderr.loaded:
	case err := <-p.exited:
		t.Fatalf("mockserver exited before loading its store: %v; stderr %s", err, p.stderr)
	case <-time.After(waitLimit):
		t.Fatalf("mockserver did not load its store; stderr %s", p.stderr)
	}
}

func (p *proc) await(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case addr := <-ch:
		return addr
	case err := <-p.exited:
		t.Fatalf("mockserver exited before listening: %v; stderr %s", err, p.stderr)
	case <-time.After(waitLimit):
		t.Fatalf("mockserver did not start listening; stderr %s", p.stderr)
	}
	return ""
}

// exitCode waits for the process to end and returns its exit status.
func (p *proc) exitCode(t *testing.T) int {
	t.Helper()
	select {
	case err := <-p.exited:
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		if err != nil {
			t.Fatalf("waiting for mockserver: %v", err)
		}
		return 0
	case <-time.After(waitLimit):
		t.Fatalf("mockserver did not exit; stderr %s", p.stderr)
	}
	return -1
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

type client struct {
	t    *testing.T
	base string
}

func (c client) call(key, method, path, body string) (int, map[string]json.RawMessage, string) {
	c.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(raw, &obj)
	return resp.StatusCode, obj, string(raw)
}

func (c client) expect(key, method, path, body string, status int) map[string]json.RawMessage {
	c.t.Helper()
	got, obj, raw := c.call(key, method, path, body)
	if got != status {
		c.t.Fatalf("%s %s = %d, want %d; body %s", method, path, got, status, raw)
	}
	return obj
}

func unquote(t *testing.T, v json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(v, &s); err != nil {
		t.Fatalf("%s is not a string", v)
	}
	return s
}

// covers: admin-api/AC-001
func TestMockserver_DefaultAddress_LoopbackPort8081Only(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:8081")
	if err != nil {
		t.Skipf("127.0.0.1:8081 is busy on this machine (%v); skipping the default-address check", err)
	}
	probe.Close()

	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_DATA_ADDR": "127.0.0.1:0"})
	if addr := p.listening(t); addr != "127.0.0.1:8081" {
		t.Fatalf("listening on %s, want 127.0.0.1:8081", addr)
	}
	client{t, "http://127.0.0.1:8081"}.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks", "", 200)

	for _, ip := range nonLoopbackIPs(t) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, "8081"), time.Second)
		if err == nil {
			conn.Close()
			t.Errorf("the Admin API accepted a connection on %s", ip)
		}
	}
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	p.exitCode(t)
}

func nonLoopbackIPs(t *testing.T) []string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Logf("cannot list interfaces: %v", err)
		return nil
	}
	var out []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		// Link-local addresses need a zone to dial; every other address of
		// either family is checked.
		if ok && !ipNet.IP.IsLoopback() && !ipNet.IP.IsLinkLocalUnicast() {
			out = append(out, ipNet.IP.String())
		}
	}
	return out
}

// covers: admin-api/AC-002
func TestMockserver_ConfiguredAddress_ListensThere(t *testing.T) {
	addr := freeAddr(t)
	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": addr, "MOCKSERVER_DATA_ADDR": "127.0.0.1:0"})

	if got := p.listening(t); got != addr {
		t.Fatalf("listening on %s, want %s", got, addr)
	}
	client{t, "http://" + addr}.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks", "", 200)
}

// covers: admin-api/AC-003, admin-api/AC-004, admin-api/AC-007, admin-api/AC-008, AC-003, AC-032
func TestMockserver_BadConfiguration_ExitsNonZeroNamingCause(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	leaked := "leaked-short-key"

	tests := map[string]struct {
		env  map[string]string
		want []string
	}{
		"no keys":                   {map[string]string{}, []string{"admin key"}},
		"invalid key":               {map[string]string{"MOCKSERVER_ADMIN_KEYS": `[{"identity":"bob","role":"editor","key":"` + leaked + `"}]`}, []string{"admin key"}},
		"limit zero":                {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_MAX_DELAY_MS": "0"}, []string{"MOCKSERVER_MAX_DELAY_MS"}},
		"limit negative":            {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_MAX_TTL_SECONDS": "-1"}, []string{"MOCKSERVER_MAX_TTL_SECONDS"}},
		"limit text":                {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_MAX_CRITERIA": "abc"}, []string{"MOCKSERVER_MAX_CRITERIA"}},
		"body below template":       {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_MAX_BODY_BYTES": "32768", "MOCKSERVER_MAX_TEMPLATE_BYTES": "65536"}, []string{"MOCKSERVER_ADMIN_MAX_BODY_BYTES", "MOCKSERVER_MAX_TEMPLATE_BYTES"}},
		"address in use":            {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": busy.Addr().String()}, []string{busy.Addr().String()}},
		"data address in use":       {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0", "MOCKSERVER_DATA_ADDR": busy.Addr().String()}, []string{"MOCKSERVER_DATA_ADDR", busy.Addr().String()}},
		"data address equals admin": {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:18181", "MOCKSERVER_DATA_ADDR": "127.0.0.1:18181"}, []string{"MOCKSERVER_DATA_ADDR"}},
		"no-match status 200":       {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_NO_MATCH_STATUS": "200"}, []string{"MOCKSERVER_NO_MATCH_STATUS"}},
		"no-match status 600":       {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_NO_MATCH_STATUS": "600"}, []string{"MOCKSERVER_NO_MATCH_STATUS"}},
		"no-match status abc":       {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_NO_MATCH_STATUS": "abc"}, []string{"MOCKSERVER_NO_MATCH_STATUS"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			p := start(t, tt.env)
			if code := p.exitCode(t); code == 0 {
				t.Fatalf("exit code 0, want non-zero; stderr %s", p.stderr)
			}
			out := p.stderr.String()
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("stderr %q does not contain %q", out, w)
				}
			}
			for _, key := range []string{leaked, bobIntKey, aliceIntKey, carolIntKey} {
				if strings.Contains(out, key) {
					t.Errorf("stderr contains a key value")
				}
			}
			if strings.Contains(out, adminListening) || strings.Contains(out, dataListening) {
				t.Error("the server listened despite the bad configuration")
			}
		})
	}
}

// covers: admin-api/AC-009
func TestMockserver_SIGTERM_StopsListeningAndExits0(t *testing.T) {
	p := start(t, ephemeral())
	addr := p.listening(t)

	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if code := p.exitCode(t); code != 0 {
		t.Fatalf("exit code %d, want 0; stderr %s", code, p.stderr)
	}
	// "stopped" is logged only after serve returned, that is after the
	// listener was closed and the shutdown completed: a killed process or a
	// skipped shutdown would not log it.
	if out := p.stderr.String(); !strings.Contains(out, "admin API stopped") || !strings.Contains(out, addr) {
		t.Fatalf("stderr %s does not show a graceful stop of %s", out, addr)
	}
}

// covers: admin-api/AC-065
func TestMockserver_FullFlow_LifecycleOverHTTP(t *testing.T) {
	p := start(t, ephemeral())
	c := client{t, "http://" + p.listening(t)}
	const def = `{"namespace":"flow","method":"GET","path":"/users/{id}","response":{"status_code":200,"body":{"id":"{{path.id}}"}}}`

	created := c.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", def, 201)
	id := unquote(t, created["id"])
	item := "/admin/v1/mocks/" + id

	got := c.expect(carolIntKey, http.MethodGet, item, "", 200) // admin-api/AC-065: another identity reads it at once
	if unquote(t, got["owner_id"]) != "bob" {
		t.Fatalf("owner_id = %s, want bob", got["owner_id"])
	}
	c.expect(bobIntKey, http.MethodPost, item+"/lock", "", 200)
	c.expect(aliceIntKey, http.MethodDelete, item, "", 423)
	c.expect(aliceIntKey, http.MethodPost, item+"/unlock", "", 200)
	c.expect(aliceIntKey, http.MethodDelete, item, "", 204)
	c.expect(bobIntKey, http.MethodGet, item, "", 404)

	status, _, deleted := c.call(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=flow&deleted=true", "")
	if status != http.StatusOK {
		t.Fatalf("deleted listing = %d %s, want 200", status, deleted)
	}
	if !strings.Contains(deleted, id) || !strings.Contains(deleted, `"deleted_by":"alice"`) {
		t.Fatalf("deleted listing %s does not show %s deleted by alice", deleted, id)
	}

	restored := c.expect(bobIntKey, http.MethodPost, item+"/restore", "", 200)
	if string(restored["deleted_at"]) != "null" {
		t.Fatalf("restored deleted_at = %s, want null", restored["deleted_at"])
	}
	c.expect(carolIntKey, http.MethodGet, item, "", 200)

	bulk := c.expect(bobIntKey, http.MethodDelete, "/admin/v1/mocks?namespace=flow", "", 200)
	if string(bulk["deleted"]) != `["`+id+`"]` || string(bulk["skipped"]) != `[]` {
		t.Fatalf("bulk delete = deleted %s skipped %s, want [%s] and []", bulk["deleted"], bulk["skipped"], id)
	}

	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	if code := p.exitCode(t); code != 0 {
		t.Fatalf("exit code %d, want 0", code)
	}
}

// covers: response-templating/AC-022
func TestMockserver_FaultyTemplate_400InvalidMockListingPlaceholdersAndStatus(t *testing.T) {
	p := start(t, ephemeral())
	c := client{t, "http://" + p.listening(t)}

	status, _, raw := c.call(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/users/{id}","response":{"status_code":99,"body":{"a":"{{cookie.sid}}","b":"{{path.user}}"}}}`)
	if status != http.StatusBadRequest {
		t.Fatalf("POST = %d %s, want 400", status, raw)
	}
	for _, want := range []string{`"invalid_mock"`, `"status_code"`, `{{cookie.sid}}`, `{{path.user}}`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("error body %s does not mention %s", raw, want)
		}
	}

	c.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/users/{id}","response":{"status_code":200,"body":{"id":"{{path.id | int}}"}}}`, 201)

	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	if code := p.exitCode(t); code != 0 {
		t.Fatalf("exit code %d, want 0", code)
	}
}

// ephemeral is a valid environment with both listeners on free loopback
// ports.
func ephemeral() map[string]string {
	return map[string]string{
		"MOCKSERVER_ADMIN_KEYS": intKeys,
		"MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0",
		"MOCKSERVER_DATA_ADDR":  "127.0.0.1:0",
	}
}

// both starts a server on ephemeral ports and returns it with a client for
// each listener.
func both(t *testing.T) (*proc, client, client) {
	t.Helper()
	p := start(t, ephemeral())
	admin := client{t, "http://" + p.listening(t)}
	data := client{t, "http://" + p.dataListening(t)}
	return p, admin, data
}

// stop sends SIGTERM and expects exit status 0.
func (p *proc) stop(t *testing.T) {
	t.Helper()
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	if code := p.exitCode(t); code != 0 {
		t.Fatalf("exit code %d, want 0; stderr %s", code, p.stderr)
	}
}

// get sends an unauthenticated GET, as a Data Plane client does, and
// returns the status, Content-Type and body.
func (c client) get(path string) (int, string, string) {
	c.t.Helper()
	resp, body := c.getWith(path, nil)
	return resp.StatusCode, resp.Header.Get("Content-Type"), body
}

// covers: AC-001
func TestMockserver_DataPlaneDefaultAddress_LoopbackPort8080Only(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:8080")
	if err != nil {
		t.Skipf("127.0.0.1:8080 is busy on this machine (%v); skipping the default-address check", err)
	}
	probe.Close()

	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0"})
	admin := client{t, "http://" + p.listening(t)}
	if addr := p.dataListening(t); addr != "127.0.0.1:8080" {
		t.Fatalf("data plane listening on %s, want 127.0.0.1:8080", addr)
	}
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/here","response":{"status_code":200,"body":{"ok":true}}}`, 201)
	if status, _, body := (client{t, "http://127.0.0.1:8080"}).get("/here"); status != 200 || body != `{"ok":true}` {
		t.Fatalf("GET /here = %d %s, want the mock", status, body)
	}
	for _, ip := range nonLoopbackIPs(t) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, "8080"), time.Second)
		if err == nil {
			conn.Close()
			t.Errorf("the Data Plane accepted a connection on %s", ip)
		}
	}
	p.stop(t)
}

// covers: AC-002
func TestMockserver_DataPlaneOnAllInterfaces_Port9090Everywhere(t *testing.T) {
	probe, err := net.Listen("tcp", "0.0.0.0:9090")
	if err != nil {
		t.Skipf("port 9090 is busy on this machine (%v); skipping the configured-address check", err)
	}
	probe.Close()

	env := ephemeral()
	env["MOCKSERVER_DATA_ADDR"] = "0.0.0.0:9090"
	p := start(t, env)
	admin := client{t, "http://" + p.listening(t)}
	if addr := p.dataListening(t); addr != "0.0.0.0:9090" && addr != "[::]:9090" {
		t.Fatalf("data plane listening on %s, want port 9090 of every interface", addr)
	}
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/here","response":{"status_code":200,"body":{"ok":true}}}`, 201)
	for _, ip := range append([]string{"127.0.0.1"}, nonLoopbackIPs(t)...) {
		if strings.Contains(ip, ":") {
			continue // an IPv4 wildcard does not serve IPv6 addresses
		}
		if status, _, body := (client{t, "http://" + net.JoinHostPort(ip, "9090")}).get("/here"); status != 200 || body != `{"ok":true}` {
			t.Errorf("GET /here on %s = %d %s, want the mock", ip, status, body)
		}
	}
	p.stop(t)
}

// covers: AC-004
func TestMockserver_ListenerSeparation_AdminPathsMockedOnDataPlaneOnly(t *testing.T) {
	p, admin, data := both(t)

	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/admin/v1/mocks","response":{"status_code":200,"body":{"mocked":true}}}`, 201)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/hello","response":{"status_code":200,"body":{"mocked":true}}}`, 201)

	if status, _, body := data.get("/admin/v1/mocks"); status != 200 || body != `{"mocked":true}` {
		t.Fatalf("GET /admin/v1/mocks on the Data Plane = %d %s, want the mock", status, body)
	}
	if _, _, raw := admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks", ""); strings.HasPrefix(raw, `{"mocked"`) {
		t.Fatalf("the Admin listing was answered by a mock: %s", raw)
	}
	if status, _, body := admin.call(bobIntKey, http.MethodGet, "/hello", ""); status == 200 || strings.Contains(body, "mocked") {
		t.Fatalf("GET /hello on the Admin listener = %d %s, want an Admin API error, never the mock", status, body)
	}
	p.stop(t)
}

// covers: AC-025
func TestMockserver_RenderedBody_TypedAndStringPlaceholders(t *testing.T) {
	p, admin, data := both(t)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/api/v1/user/{user_id}","response":{"status_code":200,"body":{"user_id": "{{path.user_id | int}}", "user_ref": "{{path.user_id}}"}}}`, 201)

	status, contentType, body := data.get("/api/v1/user/123")

	if status != 200 || contentType != "application/json" {
		t.Fatalf("GET /api/v1/user/123 = %d %q, want 200 application/json", status, contentType)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("body %s: %v", body, err)
	}
	if got["user_id"] != float64(123) || got["user_ref"] != "123" || len(got) != 2 {
		t.Fatalf("body = %s, want {\"user_id\": 123, \"user_ref\": \"123\"}", body)
	}
	p.stop(t)
}

// covers: AC-036, AC-039
func TestMockserver_Delays_FixedDelayHonouredOthersNotDelayed(t *testing.T) {
	p, admin, data := both(t)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/slow","delay_ms":300,"response":{"status_code":200,"body":{"slow":true}}}`, 201)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/slower","delay_ms":5000,"response":{"status_code":200,"body":{}}}`, 201)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/fast","response":{"status_code":200,"body":{"fast":true}}}`, 201)

	t.Run("fixed delay", func(t *testing.T) { // AC-036
		start := time.Now()
		status, _, body := data.get("/slow")
		if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
			t.Fatalf("response after %v, want no earlier than 300ms", elapsed)
		}
		if status != 200 || body != `{"slow":true}` {
			t.Fatalf("GET /slow = %d %s", status, body)
		}
	})

	t.Run("other requests not delayed", func(t *testing.T) { // AC-039
		// The delayed request goes over its own connection. Serve accepts
		// connections in order: once a later request is answered, the
		// delayed one is in flight.
		conn, err := net.Dial("tcp", strings.TrimPrefix(data.base, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := io.WriteString(conn, "GET /slower HTTP/1.1\r\nHost: test\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		data.get("/_mockserver/healthz")
		start := time.Now()
		status, _, body := data.get("/fast")
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("GET /fast took %v while another request waited, want it undelayed", elapsed)
		}
		if status != 200 || body != `{"fast":true}` {
			t.Fatalf("GET /fast = %d %s", status, body)
		}
		conn.Close() // the client of the delayed request goes away
	})
	p.stop(t)
}

// covers: AC-018, AC-040
func TestMockserver_CreateThenDelete_VisibleAtOnceThenAsIfNeverRegistered(t *testing.T) {
	p, admin, data := both(t)
	neverStatus, _, neverBody := data.get("/new")
	if neverStatus != http.StatusNotFound {
		t.Fatalf("GET /new before any mock = %d %s, want 404", neverStatus, neverBody)
	}

	created := admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/new","response":{"status_code":200,"body":{"new":true}}}`, 201)
	if status, _, body := data.get("/new"); status != 200 || body != `{"new":true}` { // AC-040
		t.Fatalf("GET /new right after the create = %d %s, want the new mock", status, body)
	}

	admin.expect(bobIntKey, http.MethodDelete, "/admin/v1/mocks/"+unquote(t, created["id"]), "", 204)
	if status, _, body := data.get("/new"); status != neverStatus || body != neverBody { // AC-018
		t.Fatalf("GET /new after the delete = %d %s, want %d %s as if it never existed", status, body, neverStatus, neverBody)
	}
	p.stop(t)
}

// covers: AC-048, FR-013
func TestMockserver_HealthAndReadiness_200(t *testing.T) {
	p, _, data := both(t)
	for path, want := range map[string]string{
		"/_mockserver/healthz": `{"status":"ok"}`,
		"/_mockserver/readyz":  `{"status":"ready"}`,
	} {
		if status, _, body := data.get(path); status != 200 || body != want {
			t.Errorf("GET %s = %d %s, want 200 %s", path, status, body, want)
		}
	}
	p.stop(t)
}

// covers: AC-005, FR-002
func TestMockserver_InFlightRequestDuringShutdown_CompletesAndNewConnectionsRefused(t *testing.T) {
	p, admin, data := both(t)
	// net/http drops a request whose headers finish arriving after the
	// shutdown began, so an in-flight request is one whose handler already
	// runs. A short delay, well within the shutdown budget, keeps it running
	// across the signal; its response is still the normal one.
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"method":"GET","path":"/busy","delay_ms":500,"response":{"status_code":200,"body":{"busy":true}}}`, 201)
	dataAddr, adminAddr := strings.TrimPrefix(data.base, "http://"), strings.TrimPrefix(admin.base, "http://")

	conn, err := net.Dial("tcp", dataAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := io.WriteString(conn, "GET /busy HTTP/1.1\r\nHost: test\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	// Serve accepts connections in order: once a later request is answered,
	// the one above has been accepted and its complete headers read.
	data.get("/_mockserver/healthz")

	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{dataAddr, adminAddr} {
		if !refusedSoon(addr) {
			t.Fatalf("%s still accepts connections after the signal", addr)
		}
	}

	_ = conn.SetReadDeadline(time.Now().Add(waitLimit))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("in-flight request: %v; stderr %s", err, p.stderr)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != `{"busy":true}` {
		t.Fatalf("in-flight request = %d %s, want its normal response", resp.StatusCode, body)
	}
	if code := p.exitCode(t); code != 0 {
		t.Fatalf("exit code %d, want 0; stderr %s", code, p.stderr)
	}
}

// refusedSoon reports whether a connection to addr is refused within
// waitLimit. The listener closes as the shutdown begins, shortly after the
// signal is delivered.
func refusedSoon(addr string) bool {
	deadline := time.Now().Add(waitLimit)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return true
		}
		conn.Close()
		time.Sleep(10 * time.Millisecond) // polling another process: no event to wait on
	}
	return false
}

// getWith sends an unauthenticated GET with the given request headers, as a
// Data Plane client does, and returns the response and its body.
func (c client) getWith(path string, headers map[string]string) (*http.Response, string) {
	c.t.Helper()
	req, err := http.NewRequest(http.MethodGet, c.base+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		c.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, string(raw)
}

// covers: template-defaults/AC-005, template-defaults/AC-011
func TestMockserver_Defaults_RenderedWithAndWithoutValues(t *testing.T) {
	p, admin, data := both(t)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/items",
		"response":{"status_code":200,
			"headers":[{"name":"X-Trace","value":"{{header.X-Request-Id | default:'none'}}"}],
			"body":{"trace":"{{header.X-Request-Id | default:'none'}}","page":"{{query.page | default:'1' | int}}"}}}`, 201)

	tests := []struct {
		name      string
		path      string
		headers   map[string]string
		wantTrace string
		wantPage  float64
	}{
		{"values missing", "/items", nil, "none", 1},
		{"values present", "/items?page=3", map[string]string{"X-Request-Id": "abc"}, "abc", 3},
	}
	// The cases share the client's t, so they run in the parent test.
	for _, tt := range tests {
		resp, body := data.getWith(tt.path, tt.headers)
		if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Trace") != tt.wantTrace {
			t.Fatalf("%s: GET %s = %d, X-Trace %q; body %s", tt.name, tt.path, resp.StatusCode, resp.Header.Get("X-Trace"), body)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%s: body %s: %v", tt.name, body, err)
		}
		if got["trace"] != tt.wantTrace || got["page"] != tt.wantPage || len(got) != 2 {
			t.Fatalf("%s: body = %s, want trace %q and page %v", tt.name, body, tt.wantTrace, tt.wantPage)
		}
	}
	p.stop(t)
}

// covers: template-defaults/AC-012
func TestMockserver_DefaultNotConverting_400InvalidMockNamingPlaceholderAndFilter(t *testing.T) {
	p, admin, _ := both(t)
	status, _, raw := admin.call(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/items",
		"response":{"status_code":200,"body":{
			"page":"{{query.page | default:'first' | int}}",
			"p":"{{query.p | default:'' | float}}",
			"ok":"{{query.ok | default:'yes' | bool}}"}}}`)
	if status != http.StatusBadRequest {
		t.Fatalf("POST = %d %s, want 400", status, raw)
	}
	for _, want := range []string{
		`"invalid_mock"`, `"body"`,
		`{{query.page | default:'first' | int}}`, "the default is not a valid int",
		`{{query.p | default:'' | float}}`, "the default is not a valid float",
		`{{query.ok | default:'yes' | bool}}`, "the default is not a valid bool",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("error body %s does not mention %s", raw, want)
		}
	}
	p.stop(t)
}

// covers: data-plane-auth/AC-001, data-plane-auth/AC-014, data-plane-auth/AC-016, data-plane-auth/AC-017, data-plane-auth/AC-020, data-plane-auth/AC-024
func TestMockserver_Auth_ProtectsRejectsAndLogsWithoutToken(t *testing.T) {
	p, admin, data := both(t)

	// AC-001: the auth block is returned as registered.
	created := admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/users/me",
		"response":{"status_code":200,"body":{"user":"me"}},
		"auth":{"scheme":"bearer","credentials":["t1","t2"]}}`, 201)
	if got, want := string(created["auth"]), `{"scheme":"bearer","credentials":["t1","t2"]}`; got != want {
		t.Fatalf("created auth = %s, want %s", got, want)
	}
	meID := unquote(t, created["id"])
	if _, read, _ := admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+meID, ""); string(read["auth"]) != string(created["auth"]) {
		t.Fatalf("read auth = %s, want %s", read["auth"], created["auth"])
	}
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/users/{id}",
		"response":{"status_code":200,"body":{"user":"{{path.id}}"}}}`, 201)

	// An accepted token gets the response.
	resp, body := data.getWith("/users/me", map[string]string{"Authorization": "Bearer t2"})
	if resp.StatusCode != http.StatusOK || body != `{"user":"me"}` {
		t.Fatalf("accepted token: %d %s", resp.StatusCode, body)
	}

	// defaultRejection fails unless the response is the default 401 of
	// /users/me, not the answer of /users/{id}.
	defaultRejection := func(what string, resp *http.Response, body string) {
		t.Helper()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: %d %s, want 401", what, resp.StatusCode, body)
		}
		for name, want := range map[string]string{
			"WWW-Authenticate": `Bearer realm="mockserver"`,
			"Content-Type":     "application/json",
			"Cache-Control":    "no-store",
		} {
			if got := resp.Header.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", what, name, got, want)
			}
		}
		var rejection struct {
			Error struct {
				Code   string `json:"code"`
				MockID string `json:"mock_id"`
			}
		}
		if err := json.Unmarshal([]byte(body), &rejection); err != nil || rejection.Error.Code != "unauthorized" || rejection.Error.MockID != meID {
			t.Fatalf("%s: rejection body %s, want unauthorized for %s", what, body, meID)
		}
	}

	// AC-014, AC-020: no credential gets the default 401 of /users/me, not
	// the answer of /users/{id}.
	resp, body = data.getWith("/users/me", nil)
	defaultRejection("no credential", resp, body)

	// AC-016, AC-024: a wrong token gets the same rejection, which never
	// quotes it.
	resp, body = data.getWith("/users/me", map[string]string{"Authorization": "Bearer secret-token"})
	defaultRejection("wrong token", resp, body)
	if strings.Contains(body, "secret-token") {
		t.Fatalf("rejection body %s quotes the token", body)
	}

	// AC-017: a custom rejection renders its template.
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", `{"method":"GET","path":"/orders",
		"response":{"status_code":200,"body":{"ok":true}},
		"auth":{"scheme":"bearer","credentials":["t1"],"unauthorized_response":{"status_code":403,
			"headers":[{"name":"WWW-Authenticate","value":"Bearer error=\"invalid_token\""}],
			"body":{"message":"token {{header.X-Request-Id | default:'none'}} rejected"}}}}`, 201)
	resp, body = data.getWith("/orders", map[string]string{"Authorization": "Bearer wrong", "X-Request-Id": "r1"})
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get("WWW-Authenticate") != `Bearer error="invalid_token"` ||
		body != `{"message":"token r1 rejected"}` {
		t.Fatalf("custom rejection = %d %q %s", resp.StatusCode, resp.Header.Get("WWW-Authenticate"), body)
	}

	// AC-024: the rejection is logged as unauthorized, without the token.
	p.stop(t)
	var found bool
	for line := range strings.Lines(p.stderr.String()) {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == "data plane request" &&
			rec["outcome"] == "unauthorized" && rec["mock_id"] == meID && rec["status"] == float64(401) {
			found = true
		}
	}
	if !found {
		t.Errorf("no unauthorized log record for %s: %s", meID, p.stderr)
	}
	if strings.Contains(p.stderr.String(), "secret-token") {
		t.Errorf("the log contains the token")
	}
}

// covers: AC-057, FR-016
func TestMockserver_NamespacePrefix_SelectsNamespaceWithoutHeader(t *testing.T) {
	p, admin, data := both(t)
	admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks",
		`{"namespace":"suite-a","method":"GET","path":"/items","response":{"status_code":200,"body":{"from":"suite-a"}}}`, 201)

	if status, _, body := data.get("/_mockserver/ns/suite-a/items"); status != http.StatusOK || body != `{"from":"suite-a"}` {
		t.Fatalf("GET /_mockserver/ns/suite-a/items = %d %s, want the suite-a mock", status, body)
	}

	status, contentType, body := data.get("/_mockserver/ns/suite-b/items")
	var noMatch struct {
		Error struct {
			Code      string `json:"code"`
			Path      string `json:"path"`
			Namespace string `json:"namespace"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &noMatch); err != nil || status != http.StatusNotFound ||
		contentType != "application/json" || noMatch.Error.Code != "no_mock_matched" ||
		noMatch.Error.Path != "/items" || noMatch.Error.Namespace != "suite-b" {
		t.Fatalf("GET /_mockserver/ns/suite-b/items = %d %s %s, want 404 no_mock_matched for /items in suite-b", status, contentType, body)
	}

	resp, conflict := data.getWith("/_mockserver/ns/suite-a/items", map[string]string{"X-Mock-Namespace": "suite-b"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(conflict, `"namespace_conflict"`) {
		t.Fatalf("prefix suite-a with header suite-b = %d %s, want 400 namespace_conflict", resp.StatusCode, conflict)
	}
	p.stop(t)
}
