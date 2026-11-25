package httpadmin

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// securityHeaderValues are sent on every Admin response, errors and 401
// included (FR-016).
var securityHeaderValues = [...][2]string{
	{"X-Content-Type-Options", "nosniff"},
	{"Cache-Control", "no-store"},
	{"X-Frame-Options", "DENY"},
	{"Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'"},
	{"Referrer-Policy", "no-referrer"},
}

// securityHeaders sets the five security headers before calling next, so
// that every response written further down the chain carries them.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		for _, kv := range securityHeaderValues {
			h.Set(kv[0], kv[1])
		}
		next.ServeHTTP(w, r)
	})
}

// logEntryKey is the context key of the access log entry of a request.
type logEntryKey struct{}

// logEntry collects what the access log needs from inner handlers. Only
// recordIdentity writes it, on the request's own goroutine.
type logEntry struct {
	identity string
}

// accessLog writes one Info record per request when it completes, with the
// method, the path without its query string, the status, the identity (empty
// when the request was not authenticated) and the duration. It never logs
// the body, the query string or any header. A nil logger discards logs.
//
// The identity is set inside the chain by recordIdentity, which must run
// after RequireAuth.
func accessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			entry := &logEntry{}
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), logEntryKey{}, entry)))
			logger.LogAttrs(r.Context(), slog.LevelInfo, "admin request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", sw.status()),
				slog.String("identity", entry.identity),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			)
		})
	}
}

// recordIdentity copies the identity that RequireAuth stored in the context
// into the access log entry, then calls next.
func recordIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if entry, ok := r.Context().Value(logEntryKey{}).(*logEntry); ok {
			if who, ok := IdentityFrom(r.Context()); ok {
				entry.identity = string(who.ID)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// statusWriter remembers the status code written through it.
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 && code >= 200 { // 1xx responses are not final
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// status returns the written status, or 200 when the handler wrote nothing.
func (w *statusWriter) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}
