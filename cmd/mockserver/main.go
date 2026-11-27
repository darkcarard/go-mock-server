// Command mockserver runs the mock server. It reads its configuration from
// the environment (see internal/config), serves the Admin API and shuts down
// gracefully on SIGINT or SIGTERM.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/darkcarard/go-mock-server/internal/adapters/inbound/httpadmin"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/clock"
	"github.com/darkcarard/go-mock-server/internal/adapters/outbound/storage/memory"
	"github.com/darkcarard/go-mock-server/internal/application/admin"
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

// run wires and serves the Admin API until ctx ends. It returns 1 when the
// configuration is invalid or the address cannot be bound, without ever
// writing a key value, and 0 after shutdown, including when in-flight
// requests outlived the shutdown budget (logged as a warning). Every line
// on stderr is a JSON log record.
func run(ctx context.Context, lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error), stderr io.Writer) int {
	return runWith(ctx, lookupEnv, readFile, stderr, shutdownTimeout)
}

// runWith is run with an explicit shutdown budget, for tests.
func runWith(ctx context.Context, lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error), stderr io.Writer, budget time.Duration) int {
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

	// No routing index yet: the Data Plane listener is not wired.
	svc := admin.NewService(memory.New(), nil, clock.System{}, rand.Reader, admin.Config{
		Limits:    cfg.Limits,
		Retention: cfg.Retention,
		CursorKey: cursorKey,
	})
	handler := httpadmin.NewHandler(svc, keyring, httpadmin.Options{MaxBodyBytes: cfg.MaxBodyBytes, Logger: logger})

	ln, err := net.Listen("tcp", cfg.AdminAddr)
	if err != nil {
		return fail(fmt.Errorf("listening on %s: %w", cfg.AdminAddr, err))
	}
	logger.Info("admin API listening", slog.String("addr", ln.Addr().String()))

	switch err := serveWith(ctx, ln, handler, budget, nil); {
	case errors.Is(err, errShutdownTimedOut):
		logger.Warn("admin API shutdown budget exhausted; in-flight requests were cut off",
			slog.Duration("budget", budget))
	case err != nil:
		return fail(err)
	}
	logger.Info("admin API stopped")
	return 0
}
