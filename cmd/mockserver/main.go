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
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpadmin"
	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpmock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/clock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/index"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/embedded"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/application/engine"
	"github.com/darkcarard/go-mock-server/internal/config"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/ports"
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
// opens the store before binding, loads it once both listeners are bound,
// and serves behind a loading gate until then (embedded-storage ADR-007).
// It returns 1 when the configuration is invalid, the store cannot be
// opened or loaded, or an address cannot be bound, without ever writing a
// key value, and 0 after shutdown, including when in-flight requests
// outlived the shutdown budget (logged as a warning). Every line on stderr
// is a JSON log record.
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
	// beforeLoad, when set, runs once both listeners are bound and before
	// the store is loaded, so tests can observe the loading gate.
	beforeLoad func()
	// afterLoad, when set, runs once the store loaded and before the server
	// is marked loaded, so tests can start a shutdown in between.
	afterLoad func()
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

	repo, store, err := openStore(cfg)
	if err != nil {
		return fail(err)
	}
	if store != nil {
		defer func() {
			if err := store.Close(); err != nil {
				logger.Error("closing the store failed", slog.String("error", err.Error()))
			}
		}()
	}

	idx := index.New()
	svc := admin.NewService(repo, idx, clock.System{}, rand.Reader, admin.Config{
		Limits:    cfg.Limits,
		Retention: cfg.Retention,
		CursorKey: cursorKey,
	})
	// Both handlers answer 503 not_ready until the store is loaded
	// (embedded-storage FR-007); readiness is set only then.
	var loaded atomic.Bool
	adminHandler := httpadmin.NewHandler(svc, keyring, httpadmin.Options{MaxBodyBytes: cfg.MaxBodyBytes, Logger: logger, Loaded: loaded.Load})
	eng := engine.NewService(idx, clock.System{}, clock.Sleeper{}, clock.Random{}, engine.Config{MaxRenderedBytes: cfg.MaxRenderedBytes})
	var readiness httpmock.Readiness
	dataHandler := httpmock.NewHandler(eng, httpmock.Options{NoMatchStatus: cfg.NoMatchStatus, Logger: logger, Readiness: &readiness, Loaded: loaded.Load})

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

	// Loading runs while the listeners serve, then the same goroutine runs
	// the purge loop. A failed load stops the servers; a shutdown cancels
	// both and waits for them before readiness is cleared, so a late load
	// never reports ready during the drain and no purge pass runs while the
	// servers shut down.
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	background := make(chan struct{})
	var loadFailed atomic.Bool
	go func() {
		defer close(background)
		if opts.beforeLoad != nil {
			opts.beforeLoad()
		}
		n, err := loadStore(runCtx, store, repo, idx)
		if err != nil {
			// Only a load cut short by the shutdown is not a failure.
			if !errors.Is(err, context.Canceled) || runCtx.Err() == nil {
				logger.Error("mockserver failed", slog.String("error", err.Error()))
				loadFailed.Store(true)
			}
			cancelRun()
			return
		}
		if opts.afterLoad != nil {
			opts.afterLoad()
		}
		if runCtx.Err() != nil {
			return // the shutdown began: never report a late load as ready
		}
		loaded.Store(true)
		readiness.Set(true)
		logStorageLoaded(logger, cfg, n)
		runPurgeLoop(runCtx, svc, cfg.PurgeInterval, logger)
	}()
	stopBackground := func() {
		cancelRun()
		<-background
	}

	var dataHook func()
	if opts.onShutdown != nil {
		dataHook = func() { opts.onShutdown(readiness.Ready()) }
	}
	servers := []server{
		{name: "admin API", ln: adminLn, handler: adminHandler},
		{name: "data plane", ln: dataLn, handler: dataHandler, hook: dataHook},
	}
	code := serveAll(runCtx, logger, &readiness, servers, opts.budget, stopBackground)
	if loadFailed.Load() {
		return 1
	}
	return code
}

// openStore opens the store cfg selects: the embedded store in the data
// directory, or a memory repository. It returns the embedded store too, nil
// in memory mode, so the caller can load and close it. Open errors name
// MOCKSERVER_DATA_DIR and the directory (embedded-storage FR-003, FR-005,
// FR-006).
func openStore(cfg config.Server) (ports.MockRepository, *embedded.Repository, error) {
	if cfg.Storage == config.StorageMemory {
		return memory.New(), nil, nil
	}
	store, err := embedded.Open(cfg.DataDir)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", config.EnvDataDir, err)
	}
	return store, store, nil
}

// loadStore loads the embedded store, when there is one, and rebuilds the
// index from the repository. It returns how many mocks the store held, in
// any state.
func loadStore(ctx context.Context, store *embedded.Repository, repo ports.MockRepository, idx *index.Index) (int, error) {
	n := 0
	if store != nil {
		var err error
		if n, err = store.Load(ctx); err != nil {
			return 0, err
		}
	}
	if err := engine.RebuildIndex(ctx, repo, idx, clock.System{}.Now()); err != nil {
		return 0, err
	}
	return n, nil
}

// logStorageLoaded writes the startup report (embedded-storage FR-009): the
// mode, the absolute data directory in embedded mode, and the number of
// mocks loaded.
func logStorageLoaded(logger *slog.Logger, cfg config.Server, n int) {
	attrs := []slog.Attr{slog.String("mode", string(cfg.Storage))}
	if cfg.Storage == config.StorageEmbedded {
		dir, err := filepath.Abs(cfg.DataDir)
		if err != nil {
			dir = cfg.DataDir
		}
		attrs = append(attrs, slog.String("data_dir", dir))
	}
	attrs = append(attrs, slog.Int("mocks", n))
	logger.LogAttrs(context.Background(), slog.LevelInfo, "storage loaded", attrs...)
}

// serveAll serves every server until ctx ends or one of them fails. Then it
// calls beforeShutdown (when set) and clears readiness, so
// /_mockserver/readyz answers 503 while the servers drain, and shuts them
// all down concurrently, each within budget (mock-engine FR-002, ADR-007). It returns the exit code: 1 when a server
// failed, 0 otherwise, also when the budget ran out (logged as a warning).
func serveAll(ctx context.Context, logger *slog.Logger, readiness *httpmock.Readiness, servers []server, budget time.Duration, beforeShutdown func()) int {
	serveCtx, stopServing := context.WithCancel(context.Background())
	defer stopServing()
	go func() {
		select {
		case <-ctx.Done():
		case <-serveCtx.Done():
		}
		if beforeShutdown != nil {
			beforeShutdown()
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
