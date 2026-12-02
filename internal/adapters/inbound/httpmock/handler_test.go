package httpmock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/index"
	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

var (
	t0         = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	testLimits = mock.Limits{MaxDelayMs: 30000, MaxTTLSeconds: 86400, MaxTemplateBytes: 65536, MaxCriteria: 16, MaxResponseHeaders: 32, MaxAuthCredentials: 16}
)

// fixedClock always tells t0.
type fixedClock struct{}

func (fixedClock) Now() time.Time { return t0 }

// fakeSleeper records requested delays. It returns at once, or, while
// blocked is set, signals on waiting and returns when release is closed or
// ctx ends, whichever comes first. Like the port, it returns ctx.Err() when
// ctx has already ended.
type fakeSleeper struct {
	mu      sync.Mutex
	calls   []time.Duration
	blocked bool
	waiting chan struct{}
	release chan struct{}
}

func (s *fakeSleeper) Sleep(ctx context.Context, d time.Duration) error {
	s.mu.Lock()
	s.calls = append(s.calls, d)
	blocked := s.blocked
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !blocked {
		return nil
	}
	s.waiting <- struct{}{}
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *fakeSleeper) Calls() []time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Duration(nil), s.calls...)
}

// firstRandom always draws 0.
type firstRandom struct{}

func (firstRandom) Int64N(int64) int64 { return 0 }

// harness is a Data Plane handler over a real index and engine.
type harness struct {
	t       *testing.T
	idx     *index.Index
	sleeper *fakeSleeper
	handler http.Handler
	nextID  atomic.Int64
}

func newHarness(t *testing.T, opts Options) *harness {
	t.Helper()
	h := &harness{t: t, idx: index.New(), sleeper: &fakeSleeper{}}
	eng := engine.NewService(h.idx, fixedClock{}, h.sleeper, firstRandom{}, engine.Config{MaxRenderedBytes: 1 << 20})
	h.handler = NewHandler(eng, opts)
	return h
}

// add registers a mock built from d and returns it.
func (h *harness) add(d mock.Definition) *mock.Mock {
	h.t.Helper()
	id := mock.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", h.nextID.Add(1)))
	m, err := mock.New(id, "bob", d, t0, testLimits)
	if err != nil {
		h.t.Fatalf("mock.New(%s %s): %v", d.Method, d.Path, err)
	}
	h.idx.Apply(m)
	return m
}

// serve sends method target with the given headers (each value added in
// order) and returns the recorded response.
func (h *harness) serve(method, target string, headers ...[2]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for _, kv := range headers {
		r.Header.Add(kv[0], kv[1])
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	return rec
}

// serveAborting calls h.ServeHTTP and reports whether it aborted the
// response with http.ErrAbortHandler, as net/http expects; any other panic
// is re-raised.
func serveAborting(h http.Handler, w http.ResponseWriter, r *http.Request) (aborted bool) {
	defer func() {
		if v := recover(); v != nil {
			if v != http.ErrAbortHandler {
				panic(v)
			}
			aborted = true
		}
	}()
	h.ServeHTTP(w, r)
	return false
}

// labelled is a JSON mock of method path in namespace ns (empty: none)
// answering {"from":"<label>"}.
func labelled(ns, method, path, label string) mock.Definition {
	d := mock.Definition{
		Method:     method,
		Path:       path,
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"from":"` + label + `"}`),
	}
	if ns != "" {
		d.Namespace = &ns
	}
	return d
}

func nsHeader(v string) [2]string { return [2]string{HeaderNamespace, v} }

// answeredBy fails unless rec is a 200 from the mock labelled label.
func answeredBy(t *testing.T, rec *httptest.ResponseRecorder, label string) {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Body.String() != `{"from":"`+label+`"}` {
		t.Fatalf("response = %d %s, want 200 from mock %q", rec.Code, rec.Body, label)
	}
}

// noMatchBody decodes a no-match response.
func noMatchBody(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	var body engineError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != codeNoMockMatched {
		t.Fatalf("response %d %s is not a no-match response (%v)", rec.Code, rec.Body, err)
	}
	return body.Error
}

// isNoMatch fails unless rec is the default no-match response.
func isNoMatch(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d %s, want the 404 no-match response", rec.Code, rec.Body)
	}
	noMatchBody(t, rec)
}

// covers: AC-007
func TestHandler_NamespaceHeader_SelectsNamespace(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("suite-a", "GET", "/items", "a"))

	answeredBy(t, h.serve("GET", "/items", nsHeader("suite-a")), "a")
	isNoMatch(t, h.serve("GET", "/items", nsHeader("suite-b")))
	isNoMatch(t, h.serve("GET", "/items"))
}

// covers: AC-008
func TestHandler_NoNamespaceHeader_DefaultNamespaceAnswers(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("suite-a", "GET", "/items", "a"))
	h.add(labelled("", "GET", "/items", "default"))

	answeredBy(t, h.serve("GET", "/items"), "default")
}

// covers: AC-009
func TestHandler_InvalidNamespace_400InvalidNamespace(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/items", "default"))

	for _, v := range []string{"Suite_42", ""} {
		rec := h.serve("GET", "/items", nsHeader(v))

		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != codeInvalidNamespace {
			t.Fatalf("X-Mock-Namespace %q = %d %s, want 400 invalid_namespace", v, rec.Code, rec.Body)
		}
		assertEngineHeaders(t, rec.Header())
	}
}

// covers: AC-010
func TestHandler_RepeatedNamespaceHeader_FirstValueUsed(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("suite-a", "GET", "/items", "a"))
	h.add(labelled("suite-b", "GET", "/items", "b"))

	answeredBy(t, h.serve("GET", "/items", nsHeader("suite-a"), nsHeader("suite-b")), "a")
}

// covers: AC-011
func TestHandler_RepeatedAndTrailingSlashes_MatchWithParameter(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/users/{id}", "")
	d.Body = []byte(`{"id":"{{path.id}}"}`)
	h.add(d)

	rec := h.serve("GET", "//users/42/")

	if rec.Code != http.StatusOK || rec.Body.String() != `{"id":"42"}` {
		t.Fatalf("GET //users/42/ = %d %s, want 200 {\"id\":\"42\"}", rec.Code, rec.Body)
	}
}

// covers: AC-012
func TestHandler_PathCase_Significant(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/Users", "upper"))

	isNoMatch(t, h.serve("GET", "/users"))
	answeredBy(t, h.serve("GET", "/Users"), "upper")
}

// covers: AC-013
func TestHandler_EncodedSlash_StaysInParameter(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/files/{name}", "")
	d.Body = []byte(`{"name":"{{path.name}}"}`)
	h.add(d)

	rec := h.serve("GET", "/files/a%2Fb")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"name":"a/b"}` {
		t.Fatalf("GET /files/a%%2Fb = %d %s, want 200 {\"name\":\"a/b\"}", rec.Code, rec.Body)
	}
	isNoMatch(t, h.serve("GET", "/files/a/b"))
}

// covers: AC-014
func TestHandler_PercentEncodedStaticSegment_Matches(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/café", "cafe"))

	answeredBy(t, h.serve("GET", "/caf%C3%A9"), "cafe")
}

// covers: AC-015
func TestHandler_QueryString_NotPartOfPath(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/search", "search"))

	answeredBy(t, h.serve("GET", "/search?q=x"), "search")
}

// covers: AC-017
func TestHandler_HeadWithoutHeadMock_NoMatch(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/items", "get"))

	isNoMatch(t, h.serve("HEAD", "/items"))
}

// covers: AC-020
func TestHandler_UndeclarableMethod_NoMatch(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/items", "get"))

	for _, method := range []string{"TRACE", "FETCH", "get"} {
		isNoMatch(t, h.serve(method, "/items"))
	}
}

// covers: AC-030
func TestHandler_NoMatch_404NamingMethodPathAndNamespace(t *testing.T) {
	h := newHarness(t, Options{})

	rec := h.serve("POST", "/orders?x=1", nsHeader("suite-a"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	assertEngineHeaders(t, rec.Header())
	got := noMatchBody(t, rec)
	if got.Method != "POST" || got.Path != "/orders" || got.Namespace != "suite-a" || got.Message == "" {
		t.Fatalf("no-match body = %+v, want method POST, path /orders, namespace suite-a and a message", got)
	}
}

// covers: AC-031
func TestHandler_ConfiguredNoMatchStatus_UsedWithSameBody(t *testing.T) {
	h := newHarness(t, Options{NoMatchStatus: http.StatusNotImplemented})

	rec := h.serve("POST", "/orders?x=1", nsHeader("suite-a"))

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
	if got := noMatchBody(t, rec); got.Method != "POST" || got.Path != "/orders" || got.Namespace != "suite-a" {
		t.Fatalf("no-match body = %+v", got)
	}
}

// covers: AC-047
func TestHandler_UnknownReservedPath_404NotFoundWhateverNoMatchStatus(t *testing.T) {
	h := newHarness(t, Options{NoMatchStatus: http.StatusNotImplemented})

	for _, target := range []string{"/_mockserver/unknown", "/%5Fmockserver/unknown"} {
		rec := h.serve("GET", target)

		if rec.Code != http.StatusNotFound || errorCode(t, rec) != codeNotFound {
			t.Fatalf("GET %s = %d %s, want 404 not_found", target, rec.Code, rec.Body)
		}
	}
}

// covers: AC-052
func TestHandler_HealthzWithInvalidNamespace_200(t *testing.T) {
	h := newHarness(t, Options{})

	rec := h.serve("GET", "/_mockserver/healthz", nsHeader("Suite_42"))

	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("healthz with X-Mock-Namespace: Suite_42 = %d %s, want 200", rec.Code, rec.Body)
	}
}

// covers: FR-005
func TestHandler_CancelledRequest_NothingWritten(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/items", "x"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest("GET", "/items", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	aborted := serveAborting(h.handler, rec, r)

	if !aborted {
		t.Fatal("the response of a request whose client was gone was not aborted")
	}
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Fatalf("a request whose client was gone got %d %s", rec.Code, rec.Body)
	}
}

func i64p(v int64) *int64 { return &v }

// renderFailure decodes a 500 render failure and returns its detail.
func renderFailure(t *testing.T, rec *httptest.ResponseRecorder) errorDetail {
	t.Helper()
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d %s, want 500", rec.Code, rec.Body)
	}
	var body engineError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	return body.Error
}

// covers: AC-021
func TestHandler_RepeatedQueryParameter_FirstValueForCriterionAndTemplate(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/items", "")
	d.Query = []mock.Criterion{{Name: "tag", Value: "a"}}
	d.Body = []byte(`{"tag":"{{query.tag}}"}`)
	h.add(d)

	if rec := h.serve("GET", "/items?tag=a&tag=b"); rec.Code != http.StatusOK || rec.Body.String() != `{"tag":"a"}` {
		t.Fatalf("?tag=a&tag=b = %d %s, want 200 {\"tag\":\"a\"}", rec.Code, rec.Body)
	}
	isNoMatch(t, h.serve("GET", "/items?tag=b&tag=a"))
}

// covers: AC-022
func TestHandler_RepeatedHeader_FirstValueRenderedAndNameCaseInsensitive(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/items", "")
	d.Headers = []mock.Criterion{{Name: "X-Env", Value: "prod"}}
	d.Body = []byte(`{"tag":"{{header.X-Tag}}"}`)
	h.add(d)

	rec := h.serve("GET", "/items", [2]string{"x-env", "prod"}, [2]string{"X-Tag", "a"}, [2]string{"X-Tag", "b"})

	if rec.Code != http.StatusOK || rec.Body.String() != `{"tag":"a"}` {
		t.Fatalf("response = %d %s, want 200 {\"tag\":\"a\"}", rec.Code, rec.Body)
	}
}

// covers: AC-023
func TestHandler_HeaderValueWithTrailingSpace_CriterionNotSatisfied(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/items", "prod")
	d.Headers = []mock.Criterion{{Name: "X-Env", Value: "prod"}}
	h.add(d)

	isNoMatch(t, h.serve("GET", "/items", [2]string{"X-Env", "prod "}))
	answeredBy(t, h.serve("GET", "/items", [2]string{"X-Env", "prod"}), "prod")
}

// covers: AC-024
func TestHandler_EncodedSpaceInQuery_CriterionSatisfied(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/items", "spaced")
	d.Query = []mock.Criterion{{Name: "name", Value: "a b"}}
	h.add(d)

	answeredBy(t, h.serve("GET", "/items?name=a%20b"), "spaced")
	answeredBy(t, h.serve("GET", "/items?name=a+b"), "spaced")
}

// covers: AC-025
func TestHandler_TypedAndStringPlaceholders_RenderedJSON(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(mock.Definition{
		Method:     "GET",
		Path:       "/api/v1/user/{user_id}",
		StatusCode: 200,
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"user_id": "{{path.user_id | int}}", "user_ref": "{{path.user_id}}"}`),
	})

	rec := h.serve("GET", "/api/v1/user/123")

	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" ||
		rec.Body.String() != `{"user_id": 123, "user_ref": "123"}` {
		t.Fatalf("response = %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
}

// covers: AC-026
func TestHandler_TextBodyWithLocation_StatusHeadersAndBodyRendered(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(mock.Definition{
		Method:          "POST",
		Path:            "/users/{id}",
		StatusCode:      201,
		ResponseHeaders: []mock.Header{{Name: "Location", Value: "/users/{{path.id}}"}, {Name: "Content-Type", Value: "text/plain"}},
		BodyKind:        mock.BodyText,
		Body:            []byte("created user {{path.id}}"),
	})

	rec := h.serve("POST", "/users/9")

	if rec.Code != http.StatusCreated || rec.Header().Get("Location") != "/users/9" ||
		rec.Header().Get("Content-Type") != "text/plain" || rec.Body.String() != "created user 9" {
		t.Fatalf("response = %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
}

// covers: AC-027
func TestHandler_TemplatedContentType_TakenFromRenderedHeaders(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(mock.Definition{
		Method:          "GET",
		Path:            "/doc",
		StatusCode:      200,
		ResponseHeaders: []mock.Header{{Name: "Content-Type", Value: "application/{{query.fmt}}"}},
		BodyKind:        mock.BodyText,
		Body:            []byte("<doc/>"),
	})

	rec := h.serve("GET", "/doc?fmt=xml")

	if got := rec.Header().Values("Content-Type"); !slices.Equal(got, []string{"application/xml"}) {
		t.Fatalf("Content-Type = %q, want exactly application/xml", got)
	}
	if rec.Body.String() != "<doc/>" {
		t.Fatalf("body = %q", rec.Body)
	}
}

// covers: AC-028
func TestHandler_NoContent_204WithoutBody(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(mock.Definition{Method: "DELETE", Path: "/items/{id}", StatusCode: 204})

	rec := h.serve("DELETE", "/items/1")

	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Fatalf("response = %d %v %q, want a bare 204", rec.Code, rec.Header(), rec.Body)
	}
}

// covers: AC-029
func TestHandler_StaticBody_ByteForByte(t *testing.T) {
	h := newHarness(t, Options{})
	body := "{\n  \"a\" : [1, 2.50, \"\\u00e9\"] , \"b\":null }\n"
	h.add(mock.Definition{Method: "GET", Path: "/raw/{id}", StatusCode: 200, BodyKind: mock.BodyJSON, Body: []byte(body)})

	for _, target := range []string{"/raw/1", "/raw/2?x=y"} {
		if rec := h.serve("GET", target); rec.Body.String() != body {
			t.Fatalf("GET %s body = %q, want %q", target, rec.Body, body)
		}
	}
}

// covers: AC-033
func TestHandler_MissingQueryValue_500RenderFailedWithoutDelay(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/search", "")
	d.Body = []byte(`{"q":"{{query.q}}"}`)
	d.DelayMs = i64p(2000)
	m := h.add(d)

	got := renderFailure(t, h.serve("GET", "/search"))

	if got.Code != codeRenderFailed || got.MockID != string(m.ID()) || !strings.Contains(got.Message, "query.q") {
		t.Fatalf("render failure = %+v, want render_failed naming query.q and %s", got, m.ID())
	}
	if calls := h.sleeper.Calls(); len(calls) != 0 {
		t.Fatalf("the delay was applied before a render failure: %v", calls)
	}
}

// covers: AC-034
func TestHandler_InvalidIntConversion_500RenderFailedNamingPlaceholder(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/users/{id}", "")
	d.Body = []byte(`{"id":"{{path.id | int}}"}`)
	h.add(d)

	got := renderFailure(t, h.serve("GET", "/users/abc"))

	if got.Code != codeRenderFailed || !strings.Contains(got.Message, "path.id") || strings.Contains(got.Message, "abc") {
		t.Fatalf("render failure = %+v, want render_failed naming path.id without the value", got)
	}
}

// covers: AC-035
func TestHandler_RenderedOverMax_500ResponseTooLarge(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/big", "")
	d.BodyKind = mock.BodyText
	d.ResponseHeaders = []mock.Header{{Name: "Content-Type", Value: "text/plain"}}
	d.Body = []byte(strings.Repeat("{{header.X-Big}}", 1000))
	h.add(d)

	got := renderFailure(t, h.serve("GET", "/big", [2]string{"X-Big", strings.Repeat("x", 2048)}))

	if got.Code != codeResponseTooLarge || !strings.Contains(got.Message, "1048576") {
		t.Fatalf("render failure = %+v, want response_too_large naming the maximum", got)
	}
}

// covers: AC-053
func TestHandler_EngineResponses_JSONAndNoStore(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/search", "")
	d.Body = []byte(`{"q":"{{query.q}}"}`)
	h.add(d)

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"no match":          h.serve("GET", "/nothing"),
		"invalid namespace": h.serve("GET", "/search", nsHeader("Suite_42")),
		"render failed":     h.serve("GET", "/search"),
	} {
		t.Run(name, func(t *testing.T) { assertEngineHeaders(t, rec.Header()) })
	}
}

// covers: AC-054
func TestHandler_MockResponse_OnlyDeclaredHeaders(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(mock.Definition{
		Method:          "GET",
		Path:            "/plain",
		StatusCode:      200,
		ResponseHeaders: []mock.Header{{Name: "Content-Type", Value: "text/plain"}},
		BodyKind:        mock.BodyText,
		Body:            []byte("hello"),
	})

	rec := h.serve("GET", "/plain")

	var names []string
	for name := range rec.Header() {
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"Content-Type"}) {
		t.Fatalf("response headers = %v, want only Content-Type", rec.Header())
	}
}

// covers: FR-007
func TestHandler_RepeatedResponseHeader_KeptInDeclaredOrder(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(mock.Definition{
		Method:          "GET",
		Path:            "/cookies",
		StatusCode:      200,
		ResponseHeaders: []mock.Header{{Name: "Set-Cookie", Value: "a=1"}, {Name: "Set-Cookie", Value: "b={{query.b}}"}},
	})

	rec := h.serve("GET", "/cookies?b=2")

	if got := rec.Header().Values("Set-Cookie"); !slices.Equal(got, []string{"a=1", "b=2"}) {
		t.Fatalf("Set-Cookie = %q, want [a=1 b=2]", got)
	}
}

// deadlineRecorder is an httptest.ResponseRecorder that records write
// deadlines and every WriteHeader and Write call, as http.ResponseController
// sees it.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	mu        sync.Mutex
	deadlines []time.Time
	writes    int
}

func newDeadlineRecorder() *deadlineRecorder {
	return &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deadlines = append(d.deadlines, t)
	return nil
}

func (d *deadlineRecorder) WriteHeader(code int) {
	d.mu.Lock()
	d.writes++
	d.mu.Unlock()
	d.ResponseRecorder.WriteHeader(code)
}

func (d *deadlineRecorder) Write(b []byte) (int, error) {
	d.mu.Lock()
	d.writes++
	d.mu.Unlock()
	return d.ResponseRecorder.Write(b)
}

func (d *deadlineRecorder) WriteString(s string) (int, error) {
	d.mu.Lock()
	d.writes++
	d.mu.Unlock()
	return d.ResponseRecorder.WriteString(s)
}

func (d *deadlineRecorder) writeCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.writes
}

// blockSleeper makes the harness sleeper block until released or cancelled.
func (h *harness) blockSleeper() {
	h.sleeper.mu.Lock()
	defer h.sleeper.mu.Unlock()
	h.sleeper.blocked = true
	h.sleeper.waiting = make(chan struct{}, 1)
	h.sleeper.release = make(chan struct{})
}

// covers: AC-036
func TestHandler_DelayFixed_WaitsThenAnswersWithExtendedDeadline(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/slow", "slow")
	d.DelayMs = i64p(300)
	h.add(d)
	h.blockSleeper()
	rec := newDeadlineRecorder()
	before := time.Now()
	done := make(chan struct{})

	go func() {
		defer close(done)
		h.handler.ServeHTTP(rec, httptest.NewRequest("GET", "/slow", nil))
	}()
	<-h.sleeper.waiting
	if n := rec.writeCount(); n != 0 {
		t.Fatalf("%d writes while the delay was pending, want none before it ends", n)
	}
	close(h.sleeper.release)
	<-done

	if calls := h.sleeper.Calls(); !slices.Equal(calls, []time.Duration{300 * time.Millisecond}) {
		t.Fatalf("sleeper calls = %v, want [300ms]", calls)
	}
	answeredBy(t, rec.ResponseRecorder, "slow")
	if len(rec.deadlines) != 1 {
		t.Fatalf("write deadlines = %v, want one", rec.deadlines)
	}
	if lo, hi := before.Add(300*time.Millisecond+writeGrace), time.Now().Add(300*time.Millisecond+writeGrace); rec.deadlines[0].Before(lo) || rec.deadlines[0].After(hi) {
		t.Fatalf("deadline %v, want now + 300ms + %v", rec.deadlines[0], writeGrace)
	}
}

// covers: FR-010
func TestHandler_DelayNone_NoWaitNoDeadline(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/fast", "fast"))
	rec := newDeadlineRecorder()

	h.handler.ServeHTTP(rec, httptest.NewRequest("GET", "/fast", nil))

	answeredBy(t, rec.ResponseRecorder, "fast")
	if len(h.sleeper.Calls()) != 0 || len(rec.deadlines) != 0 {
		t.Fatalf("sleeper calls %v, deadlines %v; want none", h.sleeper.Calls(), rec.deadlines)
	}
}

// covers: FR-010
func TestHandler_DelayWithRecorderWithoutDeadlines_StillAnswers(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/slow", "slow")
	d.DelayMs = i64p(10)
	h.add(d)

	answeredBy(t, h.serve("GET", "/slow"), "slow")
}

// covers: AC-038
func TestHandler_DelayClientDisconnects_StopsWaitingWritesNothing(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("", "GET", "/slow", "slow")
	d.DelayMs = i64p(30000)
	h.add(d)
	h.blockSleeper()
	ctx, disconnect := context.WithCancel(context.Background())
	rec := newDeadlineRecorder()
	aborted := make(chan bool, 1)

	go func() {
		aborted <- serveAborting(h.handler, rec, httptest.NewRequest("GET", "/slow", nil).WithContext(ctx))
	}()
	<-h.sleeper.waiting
	disconnect()

	select {
	case a := <-aborted:
		if !a {
			t.Fatal("the response was not aborted after the client disconnected")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the handler kept waiting after the client disconnected")
	}
	if n := rec.writeCount(); n != 0 {
		t.Fatalf("%d writes after the client disconnected, want none", n)
	}
}

// covers: AC-006, AC-038
func TestHandler_ServerShutdownDuringDelay_ConnectionAbortedNoImplicit200(t *testing.T) {
	h, logs := loggedHarness(t)
	d := labelled("", "GET", "/slow", "slow")
	d.DelayMs = i64p(30000)
	h.add(d)
	h.blockSleeper()
	base, shutdown := context.WithCancelCause(context.Background())
	defer shutdown(nil)
	srv := httptest.NewUnstartedServer(h.handler)
	srv.Config.BaseContext = func(net.Listener) context.Context { return base }
	srv.Start()
	defer srv.Close()
	type result struct {
		resp *http.Response
		err  error
	}
	got := make(chan result, 1)

	go func() {
		resp, err := srv.Client().Get(srv.URL + "/slow")
		got <- result{resp, err}
	}()
	<-h.sleeper.waiting
	shutdown(ErrServerShutdown)

	select {
	case r := <-got:
		if r.err == nil {
			r.resp.Body.Close()
			t.Fatalf("the client got %s after the server cancelled the delay, want the connection aborted", r.resp.Status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request kept waiting after the server cancelled it")
	}
	srv.Close() // waits for the handler, so its log record is written
	rec := onlyRecord(t, logs)
	if rec["outcome"] != outcomeServerShutdown {
		t.Fatalf("record = %v, want outcome %s", rec, outcomeServerShutdown)
	}
	if _, ok := rec["status"]; ok {
		t.Fatalf("record = %v, want no status", rec)
	}
}

// failingRender is an Engine whose Render fails with an error that is not a
// template.RenderError.
type failingRender struct {
	Engine
	err error
}

func (f failingRender) Render(engine.Match, mock.RequestAttributes, []byte) (mock.Rendered, error) {
	return mock.Rendered{}, f.err
}

// covers: FR-009
func TestHandler_UnexpectedRenderError_500InternalLoggedAtErrorLevel(t *testing.T) {
	h := newHarness(t, Options{})
	m := h.add(labelled("", "GET", "/x", "x"))
	logs := &logBuffer{}
	eng := engine.NewService(h.idx, fixedClock{}, h.sleeper, firstRandom{}, engine.Config{MaxRenderedBytes: 1 << 20})
	handler := NewHandler(failingRender{Engine: eng, err: errors.New("boom with request value s3cr3t")},
		Options{Logger: slog.New(slog.NewJSONHandler(logs, nil))})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))

	if rec.Code != http.StatusInternalServerError || rec.Body.String() != internalBody {
		t.Fatalf("response = %d %s, want 500 %s", rec.Code, rec.Body, internalBody)
	}
	var found bool
	for _, r := range logs.records(t) {
		if r["level"] == "ERROR" && r["mock_id"] == string(m.ID()) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no error-level record naming mock %s: %s", m.ID(), logs)
	}
	if strings.Contains(logs.String(), "s3cr3t") {
		t.Fatalf("the log contains the error message: %s", logs)
	}
}

// covers: AC-044
func TestHandler_DelayMockChangesDuringWait_ResolvedResponseSent(t *testing.T) {
	for _, change := range []string{"updated", "deleted"} {
		t.Run(change, func(t *testing.T) {
			h := newHarness(t, Options{})
			d := labelled("", "GET", "/slow", "before")
			d.DelayMs = i64p(1000)
			m := h.add(d)
			h.blockSleeper()
			rec := newDeadlineRecorder()
			done := make(chan struct{})

			go func() {
				defer close(done)
				h.handler.ServeHTTP(rec, httptest.NewRequest("GET", "/slow", nil))
			}()
			<-h.sleeper.waiting
			if change == "updated" {
				updated, err := m.Replace(labelled("", "GET", "/slow", "after"), t0, testLimits)
				if err != nil {
					t.Fatal(err)
				}
				h.idx.Apply(updated)
			} else {
				h.idx.Apply(m.MarkDeleted("bob", t0, time.Hour))
			}
			close(h.sleeper.release)
			<-done

			answeredBy(t, rec.ResponseRecorder, "before")
		})
	}
}

// countingEngine is an Engine that counts Resolve calls and never matches.
type countingEngine struct {
	resolves atomic.Int64
}

func (e *countingEngine) Resolve(context.Context, mock.Request) (engine.Match, bool, error) {
	e.resolves.Add(1)
	return engine.Match{}, false, nil
}

func (e *countingEngine) Render(engine.Match, mock.RequestAttributes, []byte) (mock.Rendered, error) {
	return mock.Rendered{}, errors.New("unused")
}

func (e *countingEngine) Authorize(engine.Match, mock.RequestAttributes) bool { return true }

func (e *countingEngine) RenderRejection(engine.Match, mock.RequestAttributes, []byte) (mock.Rendered, error) {
	return mock.Rendered{}, errors.New("unused")
}

func (e *countingEngine) DelayFor(engine.Match) time.Duration { return 0 }

func (e *countingEngine) Wait(context.Context, time.Duration) error { return nil }

// notReady fails unless rec is the 503 not_ready engine response.
func notReady(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	var body engineError
	if rec.Code != http.StatusServiceUnavailable || json.Unmarshal(rec.Body.Bytes(), &body) != nil ||
		body.Error.Code != "not_ready" || body.Error.Message != "the server is loading its mocks" {
		t.Fatalf("response = %d %s, want 503 not_ready", rec.Code, rec.Body)
	}
	if rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v, want the engine response headers", rec.Header())
	}
}

// covers: FR-007, AC-018
func TestHandler_NotLoaded_HealthEndpointsServed(t *testing.T) {
	ready := &Readiness{}
	h := newHarness(t, Options{Readiness: ready, Loaded: func() bool { return false }})

	healthz := h.serve("GET", "/_mockserver/healthz")
	readyz := h.serve("GET", "/_mockserver/readyz")
	ready.Set(true)
	readyzSet := h.serve("GET", "/_mockserver/readyz")

	if healthz.Code != http.StatusOK || healthz.Body.String() != `{"status":"ok"}` {
		t.Fatalf("healthz = %d %s, want 200 {\"status\":\"ok\"}", healthz.Code, healthz.Body)
	}
	if readyz.Code != http.StatusServiceUnavailable || readyz.Body.String() != `{"status":"not_ready"}` {
		t.Fatalf("readyz = %d %s, want 503 {\"status\":\"not_ready\"}", readyz.Code, readyz.Body)
	}
	if readyzSet.Code != http.StatusOK {
		t.Fatalf("readyz once readiness is set = %d, want 200 (it answers per readiness)", readyzSet.Code)
	}
	if rec := h.serve("GET", "/_mockserver/unknown"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown reserved path = %d, want 404 as before", rec.Code)
	}
}

// covers: FR-007, AC-019
func TestHandler_NotLoaded_EveryOtherRequest503WithoutResolving(t *testing.T) {
	eng := &countingEngine{}
	logs := &logBuffer{}
	handler := NewHandler(eng, Options{
		Loaded: func() bool { return false },
		Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})
	requests := []*http.Request{
		httptest.NewRequest("GET", "/items", nil),
		httptest.NewRequest("POST", "/items/1?x=1", strings.NewReader(`{"a":1}`)),
		httptest.NewRequest("DELETE", "/", nil),
	}
	invalidNS := httptest.NewRequest("GET", "/items", nil)
	invalidNS.Header.Set(HeaderNamespace, "Not Valid!")
	requests = append(requests, invalidNS)

	for _, r := range requests {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		notReady(t, rec)
	}

	if n := eng.resolves.Load(); n != 0 {
		t.Fatalf("Resolve called %d times while loading, want 0", n)
	}
	recs := logs.records(t)
	if len(recs) != len(requests) {
		t.Fatalf("%d log records, want one per request (%d)", len(recs), len(requests))
	}
	for _, rec := range recs {
		if rec["outcome"] != "not_ready" || rec["status"] != float64(http.StatusServiceUnavailable) {
			t.Fatalf("log record = %v, want outcome not_ready and status 503", rec)
		}
	}
}

// covers: FR-007
func TestHandler_NotLoaded_ServesOnceLoadedOrWithoutGate(t *testing.T) {
	var loaded atomic.Bool
	gated := newHarness(t, Options{Loaded: loaded.Load})
	gated.add(labelled("", "GET", "/items", "a"))
	ungated := newHarness(t, Options{})
	ungated.add(labelled("", "GET", "/items", "a"))

	notReady(t, gated.serve("GET", "/items"))
	loaded.Store(true)

	answeredBy(t, gated.serve("GET", "/items"), "a")
	answeredBy(t, ungated.serve("GET", "/items"), "a")
}

// protected returns d protected by auth.
func protected(d mock.Definition, auth mock.AuthDefinition) mock.Definition {
	d.Auth = &auth
	return d
}

func bearerAuth(creds ...string) mock.AuthDefinition {
	return mock.AuthDefinition{Scheme: "bearer", Credentials: creds}
}

// defaultRejection decodes a default 401 rejection and returns its detail,
// after checking its status and engine headers.
func defaultRejection(t *testing.T, rec *httptest.ResponseRecorder, challenge string) errorDetail {
	t.Helper()
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d %s, want 401", rec.Code, rec.Body)
	}
	for name, want := range map[string]string{
		"WWW-Authenticate": challenge,
		"Content-Type":     "application/json",
		"Cache-Control":    "no-store",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	var body engineError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s: %v", rec.Body, err)
	}
	return body.Error
}

// covers: AC-004
func TestHandler_Auth_UnprotectedMock_AnswersWithoutCredential(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/open", "open"))
	answeredBy(t, h.serve("GET", "/open"), "open")
}

// covers: AC-014, AC-016
func TestHandler_Auth_BearerDefaultRejection_401WithChallenge(t *testing.T) {
	h := newHarness(t, Options{})
	m := h.add(protected(labelled("", "GET", "/orders", "orders"), bearerAuth("t1", "t2")))

	answeredBy(t, h.serve("GET", "/orders", [2]string{"Authorization", "Bearer t2"}), "orders")

	for name, hdrs := range map[string][][2]string{
		"no credential": nil,
		"wrong token":   {{"Authorization", "Bearer wrong-token"}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := h.serve("GET", "/orders", hdrs...)
			got := defaultRejection(t, rec, `Bearer realm="mockserver"`)
			if got.Code != "unauthorized" || got.MockID != string(m.ID()) || got.Message == "" {
				t.Fatalf("error = %+v, want code unauthorized and the mock ID", got)
			}
			if strings.Contains(rec.Body.String(), "wrong-token") {
				t.Fatalf("body %s quotes the presented token", rec.Body)
			}
		})
	}
}

// covers: AC-015
func TestHandler_Auth_APIKeyDefaultRejection_401WithHeaderChallenge(t *testing.T) {
	h := newHarness(t, Options{})
	header := "X-API-Key"
	h.add(protected(labelled("", "GET", "/orders", "orders"), mock.AuthDefinition{Scheme: "api_key", Header: &header, Credentials: []string{"k1", "k2"}}))

	answeredBy(t, h.serve("GET", "/orders", [2]string{"x-api-key", "k2"}), "orders")
	defaultRejection(t, h.serve("GET", "/orders", [2]string{"X-API-Key", "k3"}), `ApiKey header="X-API-Key"`)
}

// covers: AC-017
func TestHandler_Auth_CustomRejection_RenderedWithDeclaredStatusAndHeader(t *testing.T) {
	h := newHarness(t, Options{})
	a := bearerAuth("t1")
	a.Unauthorized = &mock.ResponseDefinition{
		StatusCode: 403,
		Headers:    []mock.Header{{Name: "WWW-Authenticate", Value: `Bearer error="invalid_token"`}},
		BodyKind:   mock.BodyJSON,
		Body:       []byte(`{"message": "token {{header.X-Request-Id | default:'none'}} rejected"}`),
	}
	h.add(protected(labelled("", "GET", "/orders", "orders"), a))

	rec := h.serve("GET", "/orders", [2]string{"Authorization", "Bearer wrong"}, [2]string{"X-Request-Id", "r1"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d %s, want 403", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer error="invalid_token"` {
		t.Errorf("WWW-Authenticate = %q", got)
	}
	if want := `{"message": "token r1 rejected"}`; rec.Body.String() != want {
		t.Errorf("body = %s, want %s", rec.Body, want)
	}
}

// covers: AC-019
func TestHandler_Auth_CustomRejection_OnlyDeclaredHeaders(t *testing.T) {
	h := newHarness(t, Options{})
	a := bearerAuth("t1")
	a.Unauthorized = &mock.ResponseDefinition{
		StatusCode: 401,
		Headers:    []mock.Header{{Name: "Content-Type", Value: "text/plain"}},
		BodyKind:   mock.BodyText,
		Body:       []byte("denied"),
	}
	h.add(protected(labelled("", "GET", "/orders", "orders"), a))

	rec := h.serve("GET", "/orders")
	if rec.Code != http.StatusUnauthorized || rec.Body.String() != "denied" {
		t.Fatalf("response = %d %s, want 401 denied", rec.Code, rec.Body)
	}
	for name := range rec.Header() {
		if name != "Content-Type" {
			t.Errorf("header %s added by the server", name)
		}
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain" {
		t.Errorf("Content-Type = %q", got)
	}
}

// covers: AC-021
func TestHandler_Auth_RejectionSkipsDelayAcceptedWaits(t *testing.T) {
	h := newHarness(t, Options{})
	d := protected(labelled("", "GET", "/slow", "slow"), bearerAuth("t1"))
	d.DelayMs = i64p(2000)
	h.add(d)

	defaultRejection(t, h.serve("GET", "/slow"), `Bearer realm="mockserver"`)
	if calls := h.sleeper.Calls(); len(calls) != 0 {
		t.Fatalf("sleeper calls after a rejection = %v, want none", calls)
	}

	answeredBy(t, h.serve("GET", "/slow", [2]string{"Authorization", "Bearer t1"}), "slow")
	if calls := h.sleeper.Calls(); !slices.Equal(calls, []time.Duration{2 * time.Second}) {
		t.Fatalf("sleeper calls = %v, want [2s]", calls)
	}
}

// covers: AC-023
func TestHandler_Auth_RejectionRenderFailure_500WithoutDelay(t *testing.T) {
	h := newHarness(t, Options{})
	a := bearerAuth("t1")
	a.Unauthorized = &mock.ResponseDefinition{StatusCode: 401, BodyKind: mock.BodyJSON, Body: []byte(`{"q": "{{query.q}}"}`)}
	d := protected(labelled("", "GET", "/orders", "orders"), a)
	d.DelayMs = i64p(2000)
	m := h.add(d)

	got := renderFailure(t, h.serve("GET", "/orders"))
	if got.Code != "render_failed" || got.MockID != string(m.ID()) {
		t.Fatalf("error = %+v, want render_failed for the mock", got)
	}
	if calls := h.sleeper.Calls(); len(calls) != 0 {
		t.Fatalf("sleeper calls = %v, want none", calls)
	}
}

// covers: FR-016, AC-057
func TestHandler_NamespacePrefix_SelectsNamespaceWithoutHeader(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("suite-a", "GET", "/items", "a"))
	h.add(labelled("", "GET", "/items", "default"))

	answeredBy(t, h.serve("GET", "/_mockserver/ns/suite-a/items"), "a")
	answeredBy(t, h.serve("GET", "/%5Fmockserver/ns/suite-a/items"), "a")
	isNoMatch(t, h.serve("GET", "/_mockserver/ns/suite-b/items"))
	answeredBy(t, h.serve("GET", "/items"), "default")
}

// covers: AC-058
func TestHandler_NamespacePrefix_TemplatesSeeRestOfPathAndQuery(t *testing.T) {
	h := newHarness(t, Options{})
	d := labelled("suite-a", "GET", "/users/{id}", "")
	d.Body = []byte(`{"id": "{{path.id}}", "q": "{{query.q}}"}`)
	h.add(d)

	rec := h.serve("GET", "/_mockserver/ns/suite-a/users/42?q=x")

	if rec.Code != http.StatusOK || rec.Body.String() != `{"id": "42", "q": "x"}` {
		t.Fatalf("response = %d %s, want 200 {\"id\": \"42\", \"q\": \"x\"}", rec.Code, rec.Body)
	}
}

// covers: AC-059
func TestHandler_NamespacePrefixWithoutRest_RootMockAnswers(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("suite-a", "GET", "/", "root"))

	for _, target := range []string{"/_mockserver/ns/suite-a", "/_mockserver/ns/suite-a/"} {
		answeredBy(t, h.serve("GET", target), "root")
	}
}

// covers: AC-060
func TestHandler_NamespacePrefixInvalidOrMissingName_400InvalidNamespace(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("", "GET", "/items", "default"))
	h.add(labelled("", "GET", "/", "root"))

	for _, target := range []string{"/_mockserver/ns/Suite_42/items", "/_mockserver/ns/", "/_mockserver/ns"} {
		rec := h.serve("GET", target)

		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != codeInvalidNamespace {
			t.Fatalf("GET %s = %d %s, want 400 invalid_namespace", target, rec.Code, rec.Body)
		}
		assertEngineHeaders(t, rec.Header())
	}
}

// covers: AC-061
func TestHandler_NamespacePrefixAndHeader_SameAcceptedDifferentConflict(t *testing.T) {
	h := newHarness(t, Options{})
	h.add(labelled("suite-a", "GET", "/items", "a"))
	h.add(labelled("suite-b", "GET", "/items", "b"))

	answeredBy(t, h.serve("GET", "/_mockserver/ns/suite-a/items", nsHeader("suite-a")), "a")
	answeredBy(t, h.serve("GET", "/_mockserver/ns/suite-a/items", nsHeader("suite-a"), nsHeader("suite-b")), "a")

	tests := []struct {
		name   string
		header string
		code   string
	}{
		{"different valid header", "suite-b", codeNamespaceConflict},
		{"invalid header", "Suite_42", codeInvalidNamespace},
		{"empty header", "", codeInvalidNamespace},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := h.serve("GET", "/_mockserver/ns/suite-a/items", nsHeader(tt.header))

			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != tt.code {
				t.Fatalf("X-Mock-Namespace %q = %d %s, want 400 %s", tt.header, rec.Code, rec.Body, tt.code)
			}
		})
	}
}

// covers: AC-062
func TestHandler_NamespacePrefixNoMatchAndConflict_BodyAndEngineHeaders(t *testing.T) {
	h := newHarness(t, Options{})

	rec := h.serve("POST", "/_mockserver/ns/suite-a/orders?x=1")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	assertEngineHeaders(t, rec.Header())
	if got := noMatchBody(t, rec); got.Method != "POST" || got.Path != "/orders" || got.Namespace != "suite-a" {
		t.Fatalf("no-match body = %+v, want method POST, path /orders, namespace suite-a", got)
	}

	conflict := h.serve("GET", "/_mockserver/ns/suite-a/orders", nsHeader("suite-b"))
	if conflict.Code != http.StatusBadRequest || errorCode(t, conflict) != codeNamespaceConflict {
		t.Fatalf("conflict = %d %s, want 400 namespace_conflict", conflict.Code, conflict.Body)
	}
	if strings.Contains(conflict.Body.String(), `"namespace"`) {
		t.Fatalf("conflict body = %s, want no namespace field (technical spec, Error Handling)", conflict.Body)
	}
	assertEngineHeaders(t, conflict.Header())
}

// covers: AC-063
func TestHandler_NamespacePrefixThenReservedPath_NoMatchNotServerEndpoint(t *testing.T) {
	h := newHarness(t, Options{})

	for _, rest := range []string{"/_mockserver/healthz", "/_mockserver/readyz", "/_mockserver/ns/suite-b/items"} {
		rec := h.serve("GET", "/_mockserver/ns/suite-a"+rest)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET /_mockserver/ns/suite-a%s = %d %s, want the 404 no-match response", rest, rec.Code, rec.Body)
		}
		if got := noMatchBody(t, rec); got.Path != rest || got.Namespace != "suite-a" {
			t.Fatalf("no-match body = %+v, want path %s in namespace suite-a", got, rest)
		}
	}
}

// covers: FR-016
func TestHandler_NamespacePrefixNotLoaded_503WithoutResolving(t *testing.T) {
	eng := &countingEngine{}
	handler := NewHandler(eng, Options{Loaded: func() bool { return false }})

	for _, target := range []string{"/_mockserver/ns/suite-a/items", "/_mockserver/ns/Suite_42/items"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		notReady(t, rec)
	}
	if n := eng.resolves.Load(); n != 0 {
		t.Fatalf("Resolve called %d times while loading, want 0", n)
	}
}
