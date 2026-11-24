package httpadmin

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/darkcarard/go-mock-server/internal/domain/auth"
)

// Authenticator resolves a bearer token to an identity. *auth.Keyring
// implements it.
type Authenticator interface {
	Authenticate(token string) (auth.Identity, bool)
}

// identityKey is the unexported context key of the authenticated identity.
type identityKey struct{}

// IdentityFrom returns the identity that RequireAuth stored in ctx. A false
// result means the middleware was not installed, which handlers treat as an
// internal error (ADR-007).
func IdentityFrom(ctx context.Context) (auth.Identity, bool) {
	who, ok := ctx.Value(identityKey{}).(auth.Identity)
	return who, ok
}

// RequireAuth returns a middleware that authenticates every request with an
// `Authorization: Bearer <key>` header before calling next (FR-003). It must
// wrap the whole Admin mux, including its not-found handler, so that unknown
// routes are rejected as unauthenticated rather than as not found (AC-014).
//
// The request is rejected with WriteError(w, auth.ErrUnauthenticated) when it
// carries no Authorization header or more than one, a scheme other than
// Bearer (compared case-insensitively), an empty token, a token with spaces
// or tabs, or a token that authn does not accept. Failures are logged at Info
// with the method, path, remote address and outcome; successes at Debug with
// the identity ID. Neither the header nor the token is ever logged (FR-005).
// A nil logger discards logs. A nil authn is a wiring error: RequireAuth
// panics when it is built, never while serving a request.
func RequireAuth(authn Authenticator, logger *slog.Logger) func(http.Handler) http.Handler {
	if authn == nil || isNilPointer(authn) {
		panic("httpadmin: RequireAuth needs a non-nil Authenticator")
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who, ok := authenticate(authn, r)
			if !ok {
				logger.LogAttrs(r.Context(), slog.LevelInfo, "admin request rejected",
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.String("remote_addr", r.RemoteAddr),
					slog.String("outcome", "unauthenticated"),
				)
				WriteError(w, auth.ErrUnauthenticated)
				return
			}
			logger.LogAttrs(r.Context(), slog.LevelDebug, "admin request authenticated",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.String("identity", string(who.ID)),
			)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, who)))
		})
	}
}

// isNilPointer reports whether authn is a typed nil *auth.Keyring, the
// Authenticator that production wiring uses.
func isNilPointer(authn Authenticator) bool {
	kr, ok := authn.(*auth.Keyring)
	return ok && kr == nil
}

// authenticate parses the single Authorization header of r and asks authn
// for the identity bound to its bearer token.
func authenticate(authn Authenticator, r *http.Request) (auth.Identity, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return auth.Identity{}, false
	}
	scheme, token, found := strings.Cut(values[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return auth.Identity{}, false
	}
	return authn.Authenticate(token)
}
