// Command mockserver runs the mock server. It reads its configuration from
// the environment (see internal/config), serves the Admin API and the Data
// Plane on separate listeners and shuts both down gracefully on SIGINT or
// SIGTERM.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpadmin"
	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/clock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/index"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/config"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		// After the first signal, restore the default behaviour so that a
		// second one ends the process without waiting for the shutdown.
		<-ctx.Done()
		stop()
	}()
	os.Exit(run(ctx, os.LookupEnv, os.ReadFile, os.Stderr))
}

// run wires and serves the Admin API and the Data Plane until ctx ends. It
// returns 1 when the configuration is invalid or an address cannot be
// bound, without ever writing a key value, and 0 after shutdown, including
// when in-flight requests outlived the shutdown budget (logged as a
// warning). Every line on stderr is a JSON log record.
func run(ctx context.Context, lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error), stderr io.Writer) int {
	return runWith(ctx, lookupEnv, readFile, stderr, runOptions{budget: shutdownTimeout})
}

// runOptions are the knobs tests turn.
type runOptions struct {
	// budget is the shutdown budget of each server.
	budget time.Duration
	// onShutdown, when set, runs once the Data Plane listener is closed
	// during shutdown, with the readiness reported at that moment.
	onShutdown func(ready bool)
}

// server is one listener with its handler.
type server struct {
	name    string
	ln      net.Listener
	handler http.Handler
	hook    func()
}

// runWith is run with explicit options, for tests.
func runWith(ctx context.Context, lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error), stderr io.Writer, opts runOptions) int {
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	fail := func(err error) int {
		logger.Error("mockserver failed", slog.String("error", err.Error()))
		return 1
	}

	entries, err := config.LoadAdminKeys(lookupEnv, readFile)
	if err != nil {
		return fail(err)
	}
	keyring, err := auth.NewKeyring(entries)
	clear(entries) // drop this copy of the raw keys; the environment or file buffer may still hold them
	if err != nil {
		return fail(err)
	}
	cfg, err := config.LoadServer(lookupEnv)
	if err != nil {
		return fail(err)
	}
	cursorKey := make([]byte, 32)
	if _, err := rand.Read(cursorKey); err != nil {
		return fail(fmt.Errorf("generating the cursor key: %w", err))
	}

	// The index is loaded before either listener is bound, so readiness can
	// be reported as soon as both are (mock-engine ADR-004).
	repo := memory.New()
	idx := index.New()
	if err := engine.RebuildIndex(ctx, repo, idx, clock.System{}.Now()); err != nil {
		return fail(err)
	}
	svc := admin.NewService(repo, idx, clock.System{}, rand.Reader, admin.Config{
		Limits:    cfg.Limits,
		Retention: cfg.Retention,
		CursorKey: cursorKey,
	})
	adminHandler := httpadmin.NewHandler(svc, keyring, httpadmin.Options{MaxBodyBytes: cfg.MaxBodyBytes, Logger: logger})
	eng := engine.NewService(idx, clock.System{}, clock.Sleeper{}, clock.Random{}, engine.Config{MaxRenderedBytes: cfg.MaxRenderedBytes})
	var readiness httpmock.Readiness
	dataHandler := httpmock.NewHandler(eng, httpmock.Options{NoMatchStatus: cfg.NoMatchStatus, Logger: logger, Readiness: &readiness})

	adminLn, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		return fail(fmt.Errorf("listening on %s: %w", cfg.AdminAddr, err))
	}
	dataLn, err := net.Listen("tcp", cfg.DataAddr)
	if err != nil {
		_ = adminLn.Close()
		return fail(fmt.Errorf("listening on %s (%s): %w", cfg.DataAddr, config.EnvDataAddr, err))
	}
	logger.Info("admin API listening", slog.String("addr", adminLn.Addr().String()))
	logger.Info("data plane listening", slog.String("addr", dataLn.Addr().String()))
	readiness.Set(true)

	var dataHook func()
	if opts.onShutdown != nil {
		dataHook = func() { opts.onShutdown(readiness.Ready()) }
	}
	servers := []server{
		{name: "admin API", ln: adminLn, handler: adminHandler},
		{name: "data plane", ln: dataLn, handler: dataHandler, hook: dataHook},
	}
	return serveAll(ctx, logger, &readiness, servers, opts.budget)
}

// serveAll serves every server until ctx ends or one of them fails. Then it
// clears readiness, so /_mockserver/readyz answers 503 while the servers
// drain, and shuts them all down concurrently, each within budget
// (mock-engine FR-002, ADR-007). It returns the exit code: 1 when a server
// failed, 0 otherwise, also when the budget ran out (logged as a warning).
func serveAll(ctx context.Context, logger *slog.Logger, readiness *httpmock.Readiness, servers []server, budget time.Duration) int {
	serveCtx, stopServing := context.WithCancel(context.Background())
	defer stopServing()
	go func() {
		select {
		case <-ctx.Done():
		case <-serveCtx.Done():
		}
		readiness.Set(false)
		stopServing()
	}()

	errs := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Go(func() {
			errs[i] = serveWith(serveCtx, s.name, s.ln, s.handler, budget, s.hook)
			stopServing() // a failed server stops the others
		})
	}
	wg.Wait()

	code := 0
	for i, s := range servers {
		switch err := errs[i]; {
		case errors.Is(err, errShutdownTimedOut):
			logger.Warn(s.name+" shutdown budget exhausted; in-flight requests were cut off",
				slog.Duration("budget", budget))
		case err != nil:
			logger.Error("mockserver failed", slog.String("error", err.Error()))
			code = 1
		}
		logger.Info(s.name + " stopped")
	}
	return code
}
