package httpadmin

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/darkcarard/go-mock-server/internal/application/admin"
	"github.com/darkcarard/go-mock-server/internal/domain/auth"
	"github.com/darkcarard/go-mock-server/internal/domain/mock"
)

// MockService is what the Admin handlers need from the application.
// *admin.Service implements it.
type MockService interface {
	CreateMock(ctx context.Context, who auth.Identity, def mock.Definition) (*mock.Mock, error)
	GetMock(ctx context.Context, who auth.Identity, id string) (*mock.Mock, error)
	UpdateMock(ctx context.Context, who auth.Identity, id string, def mock.Definition) (*mock.Mock, error)
	DeleteMock(ctx context.Context, who auth.Identity, id string) error
	SetLocked(ctx context.Context, who auth.Identity, id string, locked bool) (*mock.Mock, error)
	RestoreMock(ctx context.Context, who auth.Identity, id string) (*mock.Mock, error)
	ListMocks(ctx context.Context, who auth.Identity, req admin.ListRequest) (admin.Page, error)
	BulkDelete(ctx context.Context, who auth.Identity, namespace string, owner *string) (admin.BulkResult, error)
}

var _ MockService = (*admin.Service)(nil)

// Options configures the Admin handler.
type Options struct {
	// MaxBodyBytes caps every request body (http.MaxBytesReader). It must be
	// positive.
	MaxBodyBytes int64
	// Logger receives the access log, authentication failures and the cause
	// of every 500. Nil discards logs.
	Logger *slog.Logger
	// Loaded reports whether the stored mocks are loaded. While it reports
	// false, every request answers 503 not_ready before authentication, so
	// no key is read and no service method runs (embedded-storage FR-007,
	// ADR-007). nil means always loaded.
	Loaded func() bool
}

// Admin API paths.
const (
	pathMocks   = "/admin/v1/mocks"
	pathMock    = "/admin/v1/mocks/{id}"
	pathLock    = "/admin/v1/mocks/{id}/lock"
	pathUnlock  = "/admin/v1/mocks/{id}/unlock"
	pathRestore = "/admin/v1/mocks/{id}/restore"
)

// NewHandler returns the Admin API handler. The chain is securityHeaders →
// accessLog → requireLoaded → RequireAuth → recordIdentity → mux (ADR-006,
// embedded-storage ADR-007), so every route,
// unknown routes and unsupported methods included, is authenticated before
// it is routed, and every response carries the security headers. Each path
// has method patterns plus a method-less fallback that answers 405 with
// Allow; any other path answers 404 not_found.
//
// A nil svc or a non-positive MaxBodyBytes is a wiring error: NewHandler
// panics when it is built, never while serving a request.
func NewHandler(svc MockService, authn Authenticator, opts Options) http.Handler {
	if svc == nil {
		panic("httpadmin: NewHandler needs a non-nil MockService")
	}
	if opts.MaxBodyBytes <= 0 {
		panic("httpadmin: NewHandler needs a positive MaxBodyBytes")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	h := &handlers{svc: svc, maxBody: opts.MaxBodyBytes, logger: logger}

	mux := http.NewServeMux()
	routes := []struct {
		path   string
		allow  string
		byVerb map[string]http.HandlerFunc
	}{
		{pathMocks, "GET, HEAD, POST, DELETE", map[string]http.HandlerFunc{
			http.MethodGet:    h.list,
			http.MethodPost:   h.create,
			http.MethodDelete: h.bulkDelete,
		}},
		{pathMock, "GET, HEAD, PUT, DELETE", map[string]http.HandlerFunc{
			http.MethodGet:    h.get,
			http.MethodPut:    h.update,
			http.MethodDelete: h.delete,
		}},
		{pathLock, "POST", map[string]http.HandlerFunc{http.MethodPost: h.setLocked(true)}},
		{pathUnlock, "POST", map[string]http.HandlerFunc{http.MethodPost: h.setLocked(false)}},
		{pathRestore, "POST", map[string]http.HandlerFunc{http.MethodPost: h.restore}},
	}
	for _, rt := range routes {
		for verb, fn := range rt.byVerb {
			mux.HandleFunc(verb+" "+rt.path, fn)
		}
		mux.Handle(rt.path, methodNotAllowed(rt.allow))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { WriteError(w, errRouteNotFound) })

	authed := RequireAuth(authn, logger)(recordIdentity(mux))
	return securityHeaders(accessLog(logger)(requireLoaded(opts.Loaded, authed)))
}

// requireLoaded answers 503 not_ready while loaded reports false, without
// calling next; a nil loaded always calls next.
func requireLoaded(loaded func() bool, next http.Handler) http.Handler {
	if loaded == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loaded() {
			WriteError(w, errNotReady)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func methodNotAllowed(allow string) http.Handler {
	err := &MethodNotAllowedError{Allow: allow}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { WriteError(w, err) })
}
