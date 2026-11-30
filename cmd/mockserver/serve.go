package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
)

// HTTP server timeouts and the graceful shutdown budget (ADR-008, FR-003).
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 10 * time.Second
)

// errShutdownTimedOut reports that in-flight requests outlived the shutdown
// budget and their connections were closed. The shutdown itself completed:
// callers treat it as a warning, not a failure (FR-003).
var errShutdownTimedOut = errors.New("shutdown budget exhausted; remaining connections were closed")

// serve serves handler on ln until ctx ends. It then stops accepting new
// connections at once, lets in-flight requests finish for up to 10 seconds
// and returns nil; when that budget runs out it cancels the requests'
// contexts, closes the remaining connections and returns an error matching
// errShutdownTimedOut. An unexpected Serve failure is returned wrapped. name
// identifies the server in errors, for example "admin API".
func serve(ctx context.Context, name string, ln net.Listener, handler http.Handler) error {
	return serveWith(ctx, name, ln, handler, shutdownTimeout, nil)
}

// serveWith is serve with an explicit shutdown budget and an optional hook
// that runs once the listener is closed, for tests.
//
// Every request context derives from a base context that is cancelled, with
// the cause httpmock.ErrServerShutdown, when the shutdown budget runs out,
// just before Close, so a handler waiting on its context, such as a pending
// Data Plane delay, returns at once instead of outliving the shutdown, and
// the Data Plane logs it as server_shutdown (mock-engine FR-002, ADR-007).
func serveWith(ctx context.Context, name string, ln net.Listener, handler http.Handler, timeout time.Duration, onShutdown func()) error {
	base, cancelBase := context.WithCancelCause(context.Background())
	defer cancelBase(nil)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		BaseContext:       func(net.Listener) context.Context { return base },
	}
	if onShutdown != nil {
		// Shutdown closes the listeners before it runs these hooks.
		srv.RegisterOnShutdown(onShutdown)
	}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		return fmt.Errorf("serving %s: %w", name, err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		cancelBase(httpmock.ErrServerShutdown)
		_ = srv.Close()
		<-served
		return fmt.Errorf("%s: %w: %w", name, errShutdownTimedOut, err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving %s: %w", name, err)
	}
	return nil
}
