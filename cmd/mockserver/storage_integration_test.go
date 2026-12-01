//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/embedded"
	"github.com/darkcarard/go-mock-server/internal/ports"
)

// onDir is a valid environment on ephemeral ports with the given data
// directory and extra variables.
func onDir(dir string, extra ...string) map[string]string {
	env := ephemeral()
	env["MOCKSERVER_DATA_DIR"] = dir
	for i := 0; i+1 < len(extra); i += 2 {
		env[extra[i]] = extra[i+1]
	}
	return env
}

// served is a started server with a client per listener.
type served struct {
	p     *proc
	admin client
	data  client
}

// startServed starts a server with env and waits for it to load its store.
func startServed(t *testing.T, env map[string]string) served {
	t.Helper()
	p := start(t, env)
	return served{p: p, admin: client{t, "http://" + p.listening(t)}, data: client{t, "http://" + p.dataListening(t)}}
}

// kill ends the process with SIGKILL, giving it no chance to shut down.
func (p *proc) kill(t *testing.T) {
	t.Helper()
	_ = p.cmd.Process.Signal(syscall.SIGKILL)
	select {
	case <-p.exited:
	case <-time.After(waitLimit):
		t.Fatal("mockserver survived SIGKILL")
	}
}

// awaitLog waits until stderr contains want.
func (p *proc) awaitLog(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for !strings.Contains(p.stderr.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("stderr never contained %q: %s", want, p.stderr)
		}
		<-tick.C
	}
}

// logRecord returns the first stderr record with message msg.
func (p *proc) logRecord(t *testing.T, msg string) map[string]any {
	t.Helper()
	for line := range strings.Lines(p.stderr.String()) {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == msg {
			return rec
		}
	}
	t.Fatalf("no %q record in %s", msg, p.stderr)
	return nil
}

// mockDef is a JSON mock of GET path in namespace ns answering {"at":path}.
func mockDef(ns, path, extra string) string {
	return `{"namespace":"` + ns + `","method":"GET","path":"` + path + `"` + extra +
		`,"response":{"status_code":200,"body":{"at":"` + path + `"}}}`
}

func (s served) create(t *testing.T, key, body string) string {
	t.Helper()
	return unquote(t, s.admin.expect(key, http.MethodPost, "/admin/v1/mocks", body, 201)["id"])
}

// fileState returns every file and its bytes under dir.
func fileState(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	state := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		state[path] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// covers: FR-001, AC-001, AC-002
func TestStorage_Restart_LockedAndDeletedMocksUnchanged(t *testing.T) {
	dir := t.TempDir()
	s := startServed(t, onDir(dir))
	locked := s.create(t, bobIntKey, mockDef("keep", "/locked", ""))
	s.admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks/"+locked+"/lock", "", 200)
	_, _, before := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+locked, "")
	gone := s.create(t, bobIntKey, mockDef("keep", "/gone", ""))
	s.admin.expect(aliceIntKey, http.MethodDelete, "/admin/v1/mocks/"+gone, "", 204)
	_, _, deletedBefore := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=keep&deleted=true", "")
	s.p.stop(t)

	s = startServed(t, onDir(dir))

	if _, _, after := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+locked, ""); after != before {
		t.Fatalf("after restart: %s\nbefore: %s", after, before)
	}
	req, _ := http.NewRequest(http.MethodGet, s.data.base+"/locked", nil)
	req.Header.Set(httpmock.HeaderNamespace, "keep")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != `{"at":"/locked"}` {
		t.Fatalf("the locked mock answers %d %s after restart, want 200", resp.StatusCode, body)
	}
	if _, _, deletedAfter := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=keep&deleted=true", ""); deletedAfter != deletedBefore {
		t.Fatalf("deleted listing after restart: %s\nbefore: %s", deletedAfter, deletedBefore)
	}
	s.admin.expect(bobIntKey, http.MethodPost, "/admin/v1/mocks/"+gone+"/restore", "", 200)
	s.p.stop(t)
}

// covers: FR-001, AC-006
func TestStorage_CursorFromBeforeRestart_400InvalidQuery(t *testing.T) {
	dir := t.TempDir()
	s := startServed(t, onDir(dir))
	for i := range 3 {
		s.create(t, bobIntKey, mockDef("pages", fmt.Sprintf("/p%d", i), ""))
	}
	page := s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=pages&limit=1", "", 200)
	cursor := unquote(t, page["next_cursor"])
	s.p.stop(t)

	s = startServed(t, onDir(dir))

	got := s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=pages&limit=1&cursor="+cursor, "", 400)
	if !strings.Contains(string(got["error"]), `"invalid_query"`) {
		t.Fatalf("error = %s, want invalid_query", got["error"])
	}
	s.p.stop(t)
}

// covers: FR-002, FR-005, AC-007, AC-015
func TestStorage_KilledAfterCreate_MockKeptAndLockReleased(t *testing.T) {
	dir := t.TempDir()
	s := startServed(t, onDir(dir))
	id := s.create(t, bobIntKey, mockDef("kill", "/acked", ""))

	s.p.kill(t)
	s = startServed(t, onDir(dir))

	s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+id, "", 200)
	if rec := s.p.logRecord(t, storageLoadedMsg); rec["mocks"] != float64(1) {
		t.Fatalf("storage loaded = %v, want 1 mock", rec)
	}
	s.p.stop(t)
}

// covers: FR-002, AC-008
func TestStorage_KilledDuringBulkDelete_AllOrNone(t *testing.T) {
	// The kill lands at different points of the bulk delete: before it
	// arrives, while it runs, or after it committed. Each must leave all 50
	// mocks deleted or none.
	outcomes := map[string]int{}
	for _, wait := range []time.Duration{0, time.Millisecond, 3 * time.Millisecond, 10 * time.Millisecond, 50 * time.Millisecond} {
		dir := t.TempDir()
		s := startServed(t, onDir(dir))
		for i := range 50 {
			s.create(t, bobIntKey, mockDef("bulk", fmt.Sprintf("/b%d", i), ""))
		}
		sent := make(chan struct{})
		go func() {
			req, _ := http.NewRequest(http.MethodDelete, s.admin.base+"/admin/v1/mocks?namespace=bulk", nil)
			req.Header.Set("Authorization", "Bearer "+bobIntKey)
			close(sent)
			resp, err := http.DefaultClient.Do(req)
			if err == nil {
				resp.Body.Close()
			}
		}()
		<-sent
		<-time.After(wait)

		s.p.kill(t)
		s = startServed(t, onDir(dir))

		active := s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=bulk&limit=100", "", 200)
		deleted := s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks?namespace=bulk&deleted=true&limit=100", "", 200)
		var a, d []json.RawMessage
		_ = json.Unmarshal(active["mocks"], &a)
		_ = json.Unmarshal(deleted["mocks"], &d)
		switch {
		case len(a) == 50 && len(d) == 0:
			outcomes["none deleted"]++
		case len(a) == 0 && len(d) == 50:
			outcomes["all deleted"]++
		default:
			t.Fatalf("kill after %v: %d active and %d deleted, want 50 and 0 or 0 and 50", wait, len(a), len(d))
		}
		s.p.stop(t)
	}
	t.Logf("outcomes: %v", outcomes)
}

// covers: FR-003, AC-010
func TestStorage_NoDataDir_CreatesDotData(t *testing.T) {
	wd := t.TempDir()
	env := ephemeral()
	p := startIn(t, env, wd)
	s := served{p: p, admin: client{t, "http://" + p.listening(t)}}
	id := s.create(t, bobIntKey, mockDef("dot", "/x", ""))
	p.stop(t)

	if _, err := os.Stat(filepath.Join(wd, "data", "mocks.db")); err != nil {
		t.Fatalf("./data/mocks.db: %v", err)
	}
	p = startIn(t, env, wd)
	s = served{p: p, admin: client{t, "http://" + p.listening(t)}}
	s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+id, "", 200)
	if rec := p.logRecord(t, storageLoadedMsg); rec["data_dir"] != filepath.Join(wd, "data") {
		t.Fatalf("storage loaded = %v, want data_dir %s", rec, filepath.Join(wd, "data"))
	}
	p.stop(t)
}

// covers: FR-003, AC-011
func TestStorage_UnwritableDataDir_ExitsNamingSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(file, "data")

	p := start(t, onDir(dir))

	if code := p.exitCode(t); code == 0 {
		t.Fatal("exit code 0, want non-zero")
	}
	if out := p.stderr.String(); !strings.Contains(out, "MOCKSERVER_DATA_DIR") || !strings.Contains(out, dir) {
		t.Fatalf("stderr %s does not name MOCKSERVER_DATA_DIR and %s", out, dir)
	}
}

// covers: FR-004, AC-012
func TestStorage_MemoryMode_NothingKeptNothingWritten(t *testing.T) {
	dir := t.TempDir()
	env := onDir(dir, "MOCKSERVER_STORAGE", "memory")
	s := startServed(t, env)
	s.create(t, bobIntKey, mockDef("mem", "/x", ""))
	s.p.stop(t)

	s = startServed(t, env)

	if got := s.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks", "", 200); string(got["mocks"]) != "[]" {
		t.Fatalf("mocks after restart = %s, want []", got["mocks"])
	}
	s.p.stop(t)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("memory mode wrote %v into the data directory", entries)
	}
}

// covers: FR-005, AC-014
func TestStorage_SecondProcess_RefusedAndFirstKeepsServing(t *testing.T) {
	dir := t.TempDir()
	first := startServed(t, onDir(dir))
	id := first.create(t, bobIntKey, mockDef("one", "/x", ""))

	second := start(t, onDir(dir))

	if code := second.exitCode(t); code == 0 {
		t.Fatal("the second process exited 0, want non-zero")
	}
	if out := second.stderr.String(); !strings.Contains(out, "is in use by another mockserver process") || !strings.Contains(out, dir) {
		t.Fatalf("second stderr %s does not name %s as in use", out, dir)
	}
	first.admin.expect(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+id, "", 200)
	first.create(t, bobIntKey, mockDef("one", "/y", ""))
	first.p.stop(t)
}

// covers: FR-006, AC-016
func TestStorage_DamagedStore_ExitsAndFilesUnchanged(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mocks.db"), bytes.Repeat([]byte("damaged "), 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	before := fileState(t, dir)

	p := start(t, onDir(dir))

	if code := p.exitCode(t); code == 0 {
		t.Fatal("exit code 0, want non-zero")
	}
	if out := p.stderr.String(); !strings.Contains(out, "stored data cannot be read") || !strings.Contains(out, dir) {
		t.Fatalf("stderr %s does not say the data in %s cannot be read", out, dir)
	}
	after := fileState(t, dir)
	if len(after) != len(before) {
		t.Fatalf("files changed: %d before, %d after", len(before), len(after))
	}
	for path, b := range before {
		if !bytes.Equal(after[path], b) {
			t.Fatalf("%s changed", path)
		}
	}
}

// covers: FR-007, AC-020
func TestStorage_HundredMocks_LoadedAndEachAnswers(t *testing.T) {
	dir := t.TempDir()
	s := startServed(t, onDir(dir))
	for i := range 100 {
		s.create(t, bobIntKey, mockDef("default", fmt.Sprintf("/m%d", i), ""))
	}
	s.p.stop(t)

	s = startServed(t, onDir(dir))

	if status, _, body := s.data.get("/_mockserver/readyz"); status != 200 {
		t.Fatalf("readyz = %d %s, want 200", status, body)
	}
	for i := range 100 {
		path := fmt.Sprintf("/m%d", i)
		if status, _, body := s.data.get(path); status != 200 || body != `{"at":"`+path+`"}` {
			t.Fatalf("GET %s = %d %s", path, status, body)
		}
	}
	if rec := s.p.logRecord(t, storageLoadedMsg); rec["mode"] != "embedded" || rec["mocks"] != float64(100) {
		t.Fatalf("storage loaded = %v, want embedded with 100 mocks", rec)
	}
	s.p.stop(t)
}

// covers: FR-008, AC-021
func TestStorage_PurgeAcrossRestart_OnlyActiveAndRestorableKept(t *testing.T) {
	dir := t.TempDir()
	// First run: retention of 1 s, so two deletions reach purge_at soon,
	// and three mocks with a 1 s TTL. The default 60 s interval purges
	// nothing during this run.
	s := startServed(t, onDir(dir, "MOCKSERVER_DELETED_RETENTION_SECONDS", "1"))
	for i := range 3 {
		s.create(t, bobIntKey, mockDef("purge", fmt.Sprintf("/expired%d", i), `,"ttl_seconds":1`))
	}
	for i := range 2 {
		id := s.create(t, bobIntKey, mockDef("purge", fmt.Sprintf("/deleted%d", i), ""))
		s.admin.expect(bobIntKey, http.MethodDelete, "/admin/v1/mocks/"+id, "", 204)
	}
	s.p.stop(t)

	// Second run: a long retention for the deletion made now, and a 1 s
	// purge interval. The stored purge_at of the earlier deletions stays.
	s = startServed(t, onDir(dir, "MOCKSERVER_PURGE_INTERVAL_SECONDS", "1"))
	active := s.create(t, bobIntKey, mockDef("purge", "/active", ""))
	restorable := s.create(t, bobIntKey, mockDef("purge", "/restorable", ""))
	s.admin.expect(bobIntKey, http.MethodDelete, "/admin/v1/mocks/"+restorable, "", 204)
	s.p.awaitLog(t, `"msg":"purge pass"`)
	if rec := s.p.logRecord(t, "purge pass"); rec["expired"] != float64(3) || rec["deleted"] != float64(2) {
		t.Fatalf("purge pass = %v, want 3 expired and 2 deleted", rec)
	}
	s.p.stop(t)

	store, err := embedded.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if n, err := store.Load(context.Background()); err != nil || n != 2 {
		t.Fatalf("stored after the purge = %d mocks, %v; want 2", n, err)
	}
	now := time.Now()
	if ms, _ := store.List(context.Background(), ports.ListQuery{Now: now}); len(ms) != 1 || string(ms[0].ID()) != active {
		t.Fatalf("active mocks = %v, want only %s", ms, active)
	}
	if ms, _ := store.List(context.Background(), ports.ListQuery{Now: now, Deleted: true}); len(ms) != 1 || string(ms[0].ID()) != restorable {
		t.Fatalf("restorable mocks = %v, want only %s", ms, restorable)
	}
}

// A mock with defaults and a mock without them are returned verbatim and
// render the same after a restart of the embedded store.
//
// covers: template-defaults/AC-017, template-defaults/AC-018
func TestStorage_Restart_DefaultsKeptAndRendersUnchanged(t *testing.T) {
	dir := t.TempDir()
	s := startServed(t, onDir(dir))
	defaulted := s.create(t, bobIntKey, `{"method":"GET","path":"/items",
		"response":{"status_code":200,"body":{"page":"{{query.page | default:'1' | int}}"}}}`)
	plain := s.create(t, bobIntKey, `{"method":"GET","path":"/users/{id}",
		"response":{"status_code":200,"body":{"id":"{{path.id | int}}","q":"{{query.q}}"}}}`)

	type snapshot struct{ defaulted, plain, rendered, renderedPlain, missing string }
	take := func(s served) snapshot {
		t.Helper()
		_, _, d := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+defaulted, "")
		_, _, p := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+plain, "")
		_, _, rendered := s.data.get("/items")
		_, _, renderedPlain := s.data.get("/users/7?q=x")
		status, _, missing := s.data.get("/users/7")
		return snapshot{d, p, rendered, renderedPlain, fmt.Sprint(status, " ", missing)}
	}
	before := take(s)
	if !strings.Contains(before.defaulted, `{{query.page | default:'1' | int}}`) {
		t.Fatalf("GET defaulted mock = %s, want the template as registered", before.defaulted)
	}
	if before.rendered != `{"page":1}` || before.renderedPlain != `{"id":7,"q":"x"}` || !strings.HasPrefix(before.missing, "500 ") {
		t.Fatalf("before restart: %+v", before)
	}
	s.p.stop(t)

	s = startServed(t, onDir(dir))
	if after := take(s); after != before {
		t.Fatalf("after restart:\n%+v\nbefore:\n%+v", after, before)
	}
	s.p.stop(t)
}

// covers: data-plane-auth/AC-003
func TestStorage_Restart_AuthKeptAndStillRejects(t *testing.T) {
	dir := t.TempDir()
	s := startServed(t, onDir(dir))
	id := s.create(t, bobIntKey, `{"method":"GET","path":"/keys",
		"response":{"status_code":200,"body":{"ok":true}},
		"auth":{"scheme":"api_key","header":"X-API-Key","credentials":["k1"],
			"unauthorized_response":{"status_code":401,"headers":[{"name":"Content-Type","value":"text/plain"}],"body_text":"denied"}}}`)
	_, before, _ := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+id, "")
	s.p.stop(t)

	s = startServed(t, onDir(dir))
	_, after, _ := s.admin.call(bobIntKey, http.MethodGet, "/admin/v1/mocks/"+id, "")
	if string(after["auth"]) != string(before["auth"]) || len(after["auth"]) == 0 {
		t.Fatalf("auth after restart = %s, before %s", after["auth"], before["auth"])
	}
	if resp, body := s.data.getWith("/keys", nil); resp.StatusCode != http.StatusUnauthorized || body != "denied" {
		t.Fatalf("without a key after restart: %d %s, want 401 denied", resp.StatusCode, body)
	}
	if resp, body := s.data.getWith("/keys", map[string]string{"X-API-Key": "k1"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("with the key after restart: %d %s, want 200", resp.StatusCode, body)
	}
	s.p.stop(t)
}
