//go:build integration

package main

import (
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

// stderrWatch collects the process's stderr and reports the address of the
// "admin API listening" log record.
type stderrWatch struct {
	mu      sync.Mutex
	all     bytes.Buffer
	partial []byte
	addr    chan string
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
		if json.Unmarshal(w.partial[:i], &rec) == nil && rec.Msg == "admin API listening" {
			select {
			case w.addr <- rec.Addr:
			default:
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

// start runs the binary with exactly env as its environment.
func start(t *testing.T, env map[string]string) *proc {
	t.Helper()
	cmd := exec.Command(binary)
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if cmd.Env == nil {
		cmd.Env = []string{}
	}
	w := &stderrWatch{addr: make(chan string, 1)}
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

// listening waits for the listening log record and returns its address.
func (p *proc) listening(t *testing.T) string {
	t.Helper()
	select {
	case addr := <-p.stderr.addr:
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

// covers: AC-001
func TestMockserver_DefaultAddress_LoopbackPort8081Only(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:8081")
	if err != nil {
		t.Skipf("127.0.0.1:8081 is busy on this machine (%v); skipping the default-address check", err)
	}
	probe.Close()

	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys})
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

// covers: AC-002
func TestMockserver_ConfiguredAddress_ListensThere(t *testing.T) {
	addr := freeAddr(t)
	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": addr})

	if got := p.listening(t); got != addr {
		t.Fatalf("listening on %s, want %s", got, addr)
	}
	client{t, "http://" + addr}.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks", "", 200)
}

// covers: AC-003, AC-004, AC-007, AC-008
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
		"no keys":             {map[string]string{}, []string{"admin key"}},
		"invalid key":         {map[string]string{"MOCKSERVER_ADMIN_KEYS": `[{"identity":"bob","role":"editor","key":"` + leaked + `"}]`}, []string{"admin key"}},
		"limit zero":          {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_MAX_DELAY_MS": "0"}, []string{"MOCKSERVER_MAX_DELAY_MS"}},
		"limit negative":      {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_MAX_TTL_SECONDS": "-1"}, []string{"MOCKSERVER_MAX_TTL_SECONDS"}},
		"limit text":          {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_MAX_CRITERIA": "abc"}, []string{"MOCKSERVER_MAX_CRITERIA"}},
		"body below template": {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_MAX_BODY_BYTES": "32768", "MOCKSERVER_MAX_TEMPLATE_BYTES": "65536"}, []string{"MOCKSERVER_ADMIN_MAX_BODY_BYTES", "MOCKSERVER_MAX_TEMPLATE_BYTES"}},
		"address in use":      {map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": busy.Addr().String()}, []string{busy.Addr().String()}},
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
			if strings.Contains(out, "admin API listening") {
				t.Error("the server listened despite the bad configuration")
			}
		})
	}
}

// covers: AC-009
func TestMockserver_SIGTERM_StopsListeningAndExits0(t *testing.T) {
	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0"})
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

// covers: AC-065
func TestMockserver_FullFlow_LifecycleOverHTTP(t *testing.T) {
	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0"})
	c := client{t, "http://" + p.listening(t)}
	const def = `{"namespace":"flow","method":"GET","path":"/users/{id}","response":{"status_code":200,"body":{"id":"{{path.id}}"}}}`

	created := c.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks", def, 201)
	id := unquote(t, created["id"])
	item := "/admin/v1/mocks/" + id

	got := c.expect(carolIntKey, http.MethodGet, item, "", 200) // AC-065: another identity reads it at once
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
	p := start(t, map[string]string{"MOCKSERVER_ADMIN_KEYS": intKeys, "MOCKSERVER_ADMIN_ADDR": "127.0.0.1:0"})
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
