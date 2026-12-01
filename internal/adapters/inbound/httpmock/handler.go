package httpmock

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
	"github.com/darkcarard/go-mock-server/internal/domain/template"
)

// Engine is what the handler needs from the Data Plane use cases; it is
// implemented by *engine.Service (mock-engine ADR-001).
type Engine interface {
	Resolve(ctx context.Context, req mock.Request) (engine.Match, bool, error)
	Render(m engine.Match, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error)
	Authorize(m engine.Match, attrs mock.RequestAttributes) bool
	RenderRejection(m engine.Match, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error)
	DelayFor(m engine.Match) time.Duration
	Wait(ctx context.Context, d time.Duration) error
}

// ErrServerShutdown is the cancellation cause the entrypoint gives the
// request contexts when the shutdown budget runs out (mock-engine ADR-007):
// the server context is cancelled with
// context.WithCancelCause(..., ErrServerShutdown). It tells a request
// cancelled by the server apart from one whose client went away, in the
// access log.
var ErrServerShutdown = errors.New("httpmock: server shutting down")

// DefaultNoMatchStatus is the status of the no-match response when Options
// sets none (FR-008).
const DefaultNoMatchStatus = http.StatusNotFound

// Options configures the Data Plane handler.
type Options struct {
	// NoMatchStatus is the status of the no-match response; 0 means
	// DefaultNoMatchStatus. config.Server validates it (400–599).
	NoMatchStatus int
	// Logger receives one record per request; nil discards them.
	Logger *slog.Logger
	// Readiness answers /_mockserver/readyz; nil is never ready.
	Readiness *Readiness
	// Loaded reports whether the stored mocks are loaded. While it reports
	// false, every request other than the reserved endpoints answers 503
	// not_ready without resolving a mock (embedded-storage FR-007,
	// ADR-007). nil means always loaded.
	Loaded func() bool
}

// outcomeNotReady is the access-log outcome of a request refused because
// the stored mocks are still loading.
const outcomeNotReady = "not_ready"

// handler serves the Data Plane.
type handler struct {
	engine    Engine
	noMatch   int
	readiness *Readiness
	loaded    func() bool
	logger    *slog.Logger
}

// NewHandler returns the Data Plane handler over eng.
func NewHandler(eng Engine, opts Options) http.Handler {
	noMatch := opts.NoMatchStatus
	if noMatch == 0 {
		noMatch = DefaultNoMatchStatus
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &handler{engine: eng, noMatch: noMatch, readiness: opts.Readiness, loaded: opts.Loaded, logger: logger}
}

// ServeHTTP answers one Data Plane request and logs it (FR-015). A request
// whose context ended before its response was written is logged and then
// aborted with http.ErrAbortHandler: net/http closes the connection without
// writing anything, so a client that is still connected, as when the server
// cancels pending delays at shutdown, never receives an implicit empty 200
// (FR-002, FR-010, ADR-007).
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w}
	var entry logEntry
	h.serve(sw, r, &entry)
	h.logRequest(r, sw.status, &entry, time.Since(start))
	if entry.aborted {
		panic(http.ErrAbortHandler)
	}
}

// serve answers one Data Plane request: reserved endpoints first, then the
// loading gate, then namespace selection, resolution, and the matched mock or the no-match
// response, recording the outcome in entry. The request body is never
// read.
func (h *handler) serve(w http.ResponseWriter, r *http.Request, entry *logEntry) {
	segments, path := requestSegments(r)
	entry.path = path
	if len(segments) > 0 && mock.IsReservedSegment(segments[0]) {
		entry.outcome = outcomeReserved
		serveReserved(w, r, segments, h.readiness)
		return
	}
	if h.loaded != nil && !h.loaded() {
		entry.outcome = outcomeNotReady
		writeEngineError(w, http.StatusServiceUnavailable, errorDetail{
			Code:    codeNotReady,
			Message: messageNotReady,
		})
		return
	}

	ns, ferr := requestNamespace(r)
	if ferr != nil {
		entry.outcome = outcomeInvalidNamespace
		writeEngineError(w, http.StatusBadRequest, errorDetail{
			Code:    codeInvalidNamespace,
			Message: HeaderNamespace + " " + ferr.Reason,
		})
		return
	}

	attrs := newRequestAttrs(r)
	req := mock.Request{Namespace: ns, Method: mock.Method(r.Method), Segments: segments, Attrs: attrs}
	entry.namespace = ns
	match, ok, err := h.engine.Resolve(r.Context(), req)
	if err != nil {
		entry.abort(r.Context()) // nothing to answer
		return
	}
	if !ok {
		entry.outcome = outcomeNoMatch
		h.writeNoMatch(w, r.Method, path, ns)
		return
	}
	entry.mockID = match.Mock.ID()
	h.serveMock(r.Context(), w, match, attrs, entry)
}

// writeNoMatch answers a request that no active mock matches (FR-008). The
// path is the display path from requestSegments: normalized, still escaped,
// without the query string.
func (h *handler) writeNoMatch(w http.ResponseWriter, method, path string, ns mock.Namespace) {
	writeEngineError(w, h.noMatch, errorDetail{
		Code:      codeNoMockMatched,
		Message:   "no mock matches " + method + " " + path + " in namespace " + string(ns),
		Method:    method,
		Path:      path,
		Namespace: string(ns),
	})
}

// maxPooledBody caps the buffers kept for reuse, so one large response does
// not pin its memory.
const maxPooledBody = 64 << 10

var bodyPool = sync.Pool{New: func() any { b := make([]byte, 0, 4<<10); return &b }}

// writeGrace is how long a delayed response may take to write once its
// delay has passed, like the server's default write timeout
// (mock-engine ADR-006).
const writeGrace = 30 * time.Second

// serveMock renders the matched mock, waits its delay and writes its
// response. Rendering comes first, so a render failure is answered at once
// (FR-009). The response is the one resolved before the wait, even if the
// mock changes meanwhile (AC-044). When the wait ends early because the
// client or the server went away, nothing is written and the request is
// marked for abort (FR-010). It records the outcome in entry.
func (h *handler) serveMock(ctx context.Context, w http.ResponseWriter, match engine.Match, attrs *requestAttrs, entry *logEntry) {
	buf := bodyPool.Get().(*[]byte)
	defer func() {
		if cap(*buf) <= maxPooledBody {
			bodyPool.Put(buf)
		}
	}()

	if !h.engine.Authorize(match, attrs) {
		h.serveRejection(ctx, w, match, attrs, *buf, entry)
		return
	}
	rendered, err := h.engine.Render(match, attrs, *buf)
	if err != nil {
		h.writeRenderFailure(ctx, w, match.Mock.ID(), err)
		entry.outcome = outcomeRenderFailed
		return
	}
	if cap(rendered.Body) > cap(*buf) {
		*buf = rendered.Body[:0]
	}
	if d := h.engine.DelayFor(match); d > 0 {
		// The server's write timeout would cut a long delay: give this
		// response its own deadline. Writers without deadlines report
		// http.ErrNotSupported, which changes nothing.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d + writeGrace))
		if err := h.engine.Wait(ctx, d); err != nil {
			entry.abort(ctx)
			return
		}
	}
	writeMock(w, match.Mock.Response(), rendered)
	entry.outcome = outcomeMatched
}

// serveRejection answers a request that matched a protected mock without an
// accepted credential (data-plane-auth FR-005, FR-006, FR-007). It is sent
// at once, without the mock's delay: the mock's unauthorized_response,
// rendered like a response and written with only its declared headers, or
// the default 401 with the scheme's challenge. A rejection that fails to
// render is answered like any render failure. The presented credential
// never reaches the response or the log.
func (h *handler) serveRejection(ctx context.Context, w http.ResponseWriter, match engine.Match, attrs *requestAttrs, buf []byte, entry *logEntry) {
	auth, _ := match.Mock.Auth()
	resp, custom := auth.Unauthorized()
	if !custom {
		writeDefaultRejection(w, auth.Challenge(), match.Mock.ID())
		entry.outcome = outcomeUnauthorized
		return
	}
	rendered, err := h.engine.RenderRejection(match, attrs, buf)
	if err != nil {
		h.writeRenderFailure(ctx, w, match.Mock.ID(), err)
		entry.outcome = outcomeRenderFailed
		return
	}
	writeMock(w, resp, rendered)
	entry.outcome = outcomeUnauthorized
}

// writeRenderFailure answers 500 for a mock whose response cannot be
// rendered for this request: response_too_large when the rendered size
// limit is exceeded, render_failed otherwise (FR-009). The message names
// the failing placeholder and never contains the request value
// (template.RenderError). It is sent at once: the mock's delay is not
// applied. Any other error is unexpected: it gets the fixed internal body
// and is logged at error level with the mock ID only, since its message may
// quote request values.
func (h *handler) writeRenderFailure(ctx context.Context, w http.ResponseWriter, id mock.ID, err error) {
	var re *template.RenderError
	if !errors.As(err, &re) {
		h.logger.LogAttrs(ctx, slog.LevelError, "data plane render failed unexpectedly",
			slog.String("mock_id", string(id)))
		writeEngineJSON(w, http.StatusInternalServerError, []byte(internalBody))
		return
	}
	code := codeRenderFailed
	if re.Reason == template.ReasonTooLarge {
		code = codeResponseTooLarge
	}
	writeEngineError(w, http.StatusInternalServerError, errorDetail{
		Code:    code,
		Message: re.Error(),
		MockID:  string(id),
	})
}

// writeMock writes a rendered mock response: its headers in declared order,
// application/json for a JSON body without a Content-Type, its status, and
// its body: the stored static body without a copy, or the rendered one
// (FR-007). Nothing else is added beyond what net/http needs to deliver it
// (FR-014).
func writeMock(w http.ResponseWriter, resp mock.Response, rendered mock.Rendered) {
	header := w.Header()
	hasContentType := false
	for _, hd := range rendered.Headers {
		header.Add(hd.Name, hd.Value)
		if strings.EqualFold(hd.Name, "Content-Type") {
			hasContentType = true
		}
	}
	if !hasContentType && resp.BodyKind() == mock.BodyJSON {
		header.Set("Content-Type", mock.ContentTypeJSON)
	}
	w.WriteHeader(resp.StatusCode())
	if static, ok := resp.StaticBody(); ok {
		if static != "" {
			_, _ = io.WriteString(w, static)
		}
		return
	}
	_, _ = w.Write(rendered.Body)
}
