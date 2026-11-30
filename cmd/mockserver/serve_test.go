package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
)

// blockingHandler answers 200 "done" once release is closed, and signals on
// started when a request arrives.
func blockingHandler(started chan<- struct{}, release <-chan struct{}) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		<-release
		_, _ = io.WriteString(w, "done")
	})
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// covers: admin-api/FR-003, admin-api/AC-010, FR-002, AC-005
func TestServe_InFlightRequestDuringShutdown_CompletesAndNewConnectionsRefused(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	started, release := make(chan struct{}), make(chan struct{})
	listenerClosed := make(chan struct{})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	served := make(chan error, 1)
	go func() {
		served <- serveWith(ctx, "test", ln, blockingHandler(started, release), shutdownTimeout, func() { close(listenerClosed) })
	}()

	type result struct {
		status int
		body   string
		err    error
	}
	inFlight := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/")
		if err != nil {
			inFlight <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		inFlight <- result{resp.StatusCode, string(b), err}
	}()
	<-started

	stop() // the termination signal
	<-listenerClosed

	if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		conn.Close()
		t.Fatal("a new connection was accepted after the shutdown began")
	}
	close(release)

	r := <-inFlight
	if r.err != nil || r.status != http.StatusOK || r.body != "done" {
		t.Fatalf("in-flight request = %d %q %v, want 200 \"done\"", r.status, r.body, r.err)
	}
	if err := <-served; err != nil {
		t.Fatalf("serve() error = %v, want nil after a graceful shutdown", err)
	}
}

// covers: admin-api/FR-003
func TestServe_NoRequestInFlight_ReturnsNilOnCancel(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, "test", listen(t), http.NotFoundHandler()) }()

	stop()

	if err := <-served; err != nil {
		t.Fatalf("serve() error = %v, want nil", err)
	}
}

// covers: admin-api/FR-003
func TestServe_RequestOutlivesBudget_ClosedAndErrorReturned(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- serveWith(ctx, "test", ln, blockingHandler(started, release), 50*time.Millisecond, nil)
	}()
	clientDone := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/")
		if err == nil {
			resp.Body.Close()
		}
		clientDone <- err
	}()
	<-started

	stop()

	if err := <-served; !errors.Is(err, errShutdownTimedOut) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("serve() error = %v, want errShutdownTimedOut wrapping the deadline", err)
	}
	if err := <-clientDone; err == nil {
		t.Error("the stuck request got a response; want its connection closed")
	}
}

// covers: admin-api/FR-003
func TestServe_ListenerFails_ReturnsError(t *testing.T) {
	ln := listen(t)
	ln.Close()

	err := serve(context.Background(), "data plane", ln, http.NotFoundHandler())

	if err == nil || !strings.Contains(err.Error(), "serving data plane") {
		t.Fatalf("serve() on a closed listener = %v, want an error naming the data plane", err)
	}
}

// covers: AC-006, FR-002
func TestServe_HandlerWaitingOnContext_CancelledAtEndOfBudget(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	started := make(chan struct{})
	handlerDone := make(chan error, 1)
	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done() // a pending delay
		handlerDone <- context.Cause(r.Context())
	})
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- serveWith(ctx, "data plane", ln, handler, 50*time.Millisecond, nil) }()
	clientDone := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/")
		if err == nil {
			resp.Body.Close()
		}
		clientDone <- err
	}()
	<-started

	stop()

	select {
	case err := <-handlerDone:
		// The cause shows the base context was cancelled before Close,
		// which would cancel the request with a plain context.Canceled.
		if !errors.Is(err, httpmock.ErrServerShutdown) {
			t.Fatalf("handler context cause = %v, want httpmock.ErrServerShutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the handler kept waiting after the shutdown budget ran out")
	}
	select {
	case err := <-served:
		if !errors.Is(err, errShutdownTimedOut) || !strings.Contains(err.Error(), "data plane") {
			t.Fatalf("serve() error = %v, want errShutdownTimedOut naming the data plane", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after the shutdown budget ran out")
	}
	<-clientDone
}

// covers: FR-002
func TestServe_HandlerContext_NotCancelledWithinBudget(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	started, release := make(chan struct{}), make(chan struct{})
	ctxErr := make(chan error, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		ctxErr <- r.Context().Err()
		_, _ = io.WriteString(w, "done")
	})
	listenerClosed := make(chan struct{})
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- serveWith(ctx, "data plane", ln, handler, shutdownTimeout, func() { close(listenerClosed) })
	}()
	clientDone := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + addr + "/")
		if err == nil {
			resp.Body.Close()
		}
		clientDone <- err
	}()
	<-started

	stop()
	<-listenerClosed
	close(release)

	if err := <-ctxErr; err != nil {
		t.Fatalf("in-flight request context = %v during the budget, want still live", err)
	}
	if err := <-clientDone; err != nil {
		t.Fatalf("in-flight request failed: %v", err)
	}
	if err := <-served; err != nil {
		t.Fatalf("serve() error = %v, want nil", err)
	}
}
