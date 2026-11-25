package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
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

// covers: FR-003, AC-010
func TestServe_InFlightRequestDuringShutdown_CompletesAndNewConnectionsRefused(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	started, release := make(chan struct{}), make(chan struct{})
	listenerClosed := make(chan struct{})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	served := make(chan error, 1)
	go func() {
		served <- serveWith(ctx, ln, blockingHandler(started, release), shutdownTimeout, func() { close(listenerClosed) })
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

// covers: FR-003
func TestServe_NoRequestInFlight_ReturnsNilOnCancel(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, listen(t), http.NotFoundHandler()) }()

	stop()

	if err := <-served; err != nil {
		t.Fatalf("serve() error = %v, want nil", err)
	}
}

// covers: FR-003
func TestServe_RequestOutlivesBudget_ClosedAndErrorReturned(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- serveWith(ctx, ln, blockingHandler(started, release), 50*time.Millisecond, nil)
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

// covers: FR-003
func TestServe_ListenerFails_ReturnsError(t *testing.T) {
	ln := listen(t)
	ln.Close()

	err := serve(context.Background(), ln, http.NotFoundHandler())

	if err == nil {
		t.Fatal("serve() on a closed listener returned nil")
	}
}
