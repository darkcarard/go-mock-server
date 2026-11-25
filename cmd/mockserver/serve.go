package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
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
// and returns nil; when that budget runs out it closes the remaining
// connections and returns an error matching errShutdownTimedOut. An
// unexpected Serve failure is returned wrapped.
func serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	return serveWith(ctx, ln, handler, shutdownTimeout, nil)
}

// serveWith is serve with an explicit shutdown budget and an optional hook
// that runs once the listener is closed, for tests.
func serveWith(ctx context.Context, ln net.Listener, handler http.Handler, timeout time.Duration, onShutdown func()) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
	if onShutdown != nil {
		// Shutdown closes the listeners before it runs these hooks.
		srv.RegisterOnShutdown(onShutdown)
	}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		return fmt.Errorf("serving admin API: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		<-served
		return fmt.Errorf("%w: %w", errShutdownTimedOut, err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving admin API: %w", err)
	}
	return nil
}
