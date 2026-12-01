package httpmock

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// Outcomes of a Data Plane request, as logged (FR-015).
const (
	outcomeMatched          = "matched"
	outcomeNoMatch          = "no_match"
	outcomeRenderFailed     = "render_failed"
	outcomeInvalidNamespace = "invalid_namespace"
	outcomeReserved         = "reserved"
	outcomeClientGone       = "client_gone"
	outcomeServerShutdown   = "server_shutdown"
	// outcomeUnauthorized: the request matched a protected mock without an
	// accepted credential and got its rejection (data-plane-auth FR-008).
	outcomeUnauthorized = "unauthorized"
)

// logEntry collects what the handler learns about a request.
type logEntry struct {
	path      string // display path, from requestSegments
	namespace mock.Namespace
	mockID    mock.ID
	outcome   string
	aborted   bool // nothing was written: ServeHTTP aborts the response
}

// abort records that the request ended, without a response, because ctx
// ended: server_shutdown when the server cancelled it with
// ErrServerShutdown, client_gone otherwise (FR-015, AC-056).
func (e *logEntry) abort(ctx context.Context) {
	e.aborted = true
	e.outcome = outcomeClientGone
	if errors.Is(context.Cause(ctx), ErrServerShutdown) {
		e.outcome = outcomeServerShutdown
	}
}

// logRequest writes the one access log record of a request: namespace,
// method, normalized path without the query string, mock ID, status,
// outcome and duration. Header values, query strings and bodies are never
// logged (FR-015, CLAUDE.md). A request that sent nothing, because its
// client went away or the server shut down, has no status attribute.
func (h *handler) logRequest(r *http.Request, status int, e *logEntry, elapsed time.Duration) {
	attrs := make([]slog.Attr, 0, 7)
	attrs = append(attrs,
		slog.String("method", r.Method),
		slog.String("path", e.path),
		slog.String("outcome", e.outcome),
	)
	if e.namespace != "" {
		attrs = append(attrs, slog.String("namespace", string(e.namespace)))
	}
	if e.mockID != "" {
		attrs = append(attrs, slog.String("mock_id", string(e.mockID)))
	}
	if status != 0 {
		attrs = append(attrs, slog.Int("status", status))
	}
	attrs = append(attrs, slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000))
	h.logger.LogAttrs(r.Context(), slog.LevelInfo, "data plane request", attrs...)
}

// statusWriter remembers the status written through it: the explicit
// WriteHeader code, or 200 on a first Write. It unwraps to the underlying
// writer, so http.ResponseController still reaches its deadlines.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// WriteString keeps io.WriteString free of copies when the underlying
// writer supports it.
func (w *statusWriter) WriteString(s string) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if sw, ok := w.ResponseWriter.(interface{ WriteString(string) (int, error) }); ok {
		return sw.WriteString(s)
	}
	return w.ResponseWriter.Write([]byte(s))
}

// Unwrap returns the underlying writer, for http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
