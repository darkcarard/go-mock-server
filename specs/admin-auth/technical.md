---
id: admin-auth
title: Admin Authentication and Authorization
status: draft
version: 1
language: go
functional_hash: "sha256:41b88deb27640df14c04735b33b86d551ebf1f52f1b3cd21e2d818575812ad76"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Admin Authentication and Authorization: Technical Specification

## Overview

This feature adds three pieces:

1. **`internal/domain/auth`** (pure Go, standard library only): identities, roles, the keyring that validates the configured API keys and authenticates bearer tokens in constant time, and the authorization policy for mocks (read, update, delete, lock, unlock, bulk deletion).
2. **`internal/config`**: loads the API key entries from the environment, either inline (`MOCKSERVER_ADMIN_KEYS`) or from a file (`MOCKSERVER_ADMIN_KEYS_FILE`).
3. **`internal/adapters/inbound/httpadmin`**: the HTTP middleware that authenticates every Admin API request, and the JSON error writer for `401`, `403` and `423`.

It also adds `Mock.WithLocked` to `internal/domain/mock`, so a lock change produces a new immutable mock without touching its definition, update time or expiry.

Out of scope: the Admin API endpoints and use cases, the `cmd/mockserver` entrypoint and listeners (all `admin-api`). `admin-api` calls the keyring, the middleware and the policy defined here, and exits with a non-zero code when key loading fails (ADR-006).

## Architecture

Layers, each depending only on the ones before it:

`domain → config → adapter`

- **domain:** `internal/domain/auth` (new) and the `WithLocked` addition to `internal/domain/mock`. Standard library only (`crypto/sha256`, `crypto/subtle`, `errors`, `fmt`, `strconv`, `strings`). `domain/auth` imports `domain/mock`; `domain/mock` never imports `domain/auth`.
- **config:** `internal/config` reads environment variables and files through injected functions, decodes JSON with `encoding/json` and returns `[]auth.KeyEntry`. It does not validate entries; `auth.NewKeyring` does.
- **adapter:** `internal/adapters/inbound/httpadmin` uses `net/http` and `log/slog`. It is the only place that knows about headers, status codes and JSON error bodies.

Request flow, once `admin-api` wires it: `Authorization` header → `httpadmin.RequireAuth` → `Keyring.Authenticate` → identity stored in the request context → `admin-api` handler → use case receives `auth.Identity` explicitly → `auth.Authorize` / `auth.PartitionDeletion` → errors mapped by `httpadmin.WriteError`.

## Components

| Component | Package / file | Responsibility |
|---|---|---|
| Auth errors | `internal/domain/auth/errors.go` | Sentinels `ErrUnauthenticated`, `ErrForbidden`, `ErrMockLocked`; `DeniedError{Kind, MockID}`; `ConfigError` with its `EntryProblem` list. |
| Identity & role | `internal/domain/auth/identity.go` | `Role` (`RoleAdmin`, `RoleEditor`), `ParseRole`, `IdentityID` and its validation, `Identity{ID, Role}`, `Identity.OwnerID()`. |
| Keyring | `internal/domain/auth/keyring.go` | `KeyEntry`; `NewKeyring` validates every entry (FR-002) and keeps only SHA-256 digests; `Authenticate(token)` scans every digest in constant time. |
| Policy | `internal/domain/auth/policy.go` | `Action` (`ActionRead`, `ActionUpdate`, `ActionDelete`, `ActionLock`, `ActionUnlock`) and `Authorize(who, action, m) error`. |
| Bulk deletion | `internal/domain/auth/bulk.go` | `PartitionDeletion(who, selected) (deletable, skipped)` and `Skipped{MockID, Reason}`. |
| Lock transition | `internal/domain/mock/mock.go` (addition) | `(*Mock).WithLocked(bool) *Mock`: copy with the new flag; definition, `updatedAt` and expiry unchanged. |
| Key loader | `internal/config/adminkeys.go` | `LoadAdminKeys(lookupEnv, readFile)`: inline JSON or file path, mutually exclusive, size-capped, strict decoding, errors without key material. |
| Auth middleware | `internal/adapters/inbound/httpadmin/auth.go` | `RequireAuth(authn, logger)`: parses `Authorization`, authenticates, stores the identity in the context, logs without secrets; `IdentityFrom(ctx)`. |
| Error writer | `internal/adapters/inbound/httpadmin/errors.go` | `WriteError(w, err)`: maps `ErrUnauthenticated` → `401` + `WWW-Authenticate: Bearer`, `ErrForbidden` → `403`, `ErrMockLocked` → `423`, with the JSON body of ADR-005. `admin-api` extends the mapping for its own errors. |

## Data Model

Package `auth`:

- `type Role string` with `RoleAdmin = "admin"` and `RoleEditor = "editor"`. `ParseRole` is exact and case-sensitive.
- `type IdentityID string`: 1–64 characters from `[A-Za-z0-9._-]` (AC-007).
- `type Identity struct { ID IdentityID; Role Role }`. `OwnerID()` returns `mock.OwnerID(ID)`. `IsAdmin()` reports `Role == RoleAdmin`.
- `type KeyEntry struct { Identity, Role, Key string }`: raw configuration input. Callers drop it after `NewKeyring`.
- `type Keyring struct { entries []keyringEntry }` with `keyringEntry{ digest [32]byte; who Identity }`. The raw key is never stored. A `Keyring` is immutable after construction and safe for concurrent use.
- `type SkipReason string` with `SkipForbidden = "forbidden"` and `SkipLocked = "locked"`; `type Skipped struct { MockID mock.ID; Reason SkipReason }`.

Key validity (AC-004): 32–256 bytes, each byte in `0x21`–`0x7E` (printable ASCII without space).

Lock state lives in the existing `locked` field of `mock.Mock` (`mock-domain` FR-001). `WithLocked` copies the struct by value and changes only `locked`, so `updatedAt`, `expiresAt` and `ttlSeconds` are preserved (AC-031). Persistence of the flag is `embedded-storage`'s concern.

Configuration format (both sources), a JSON array:

```json
[
  {"identity": "alice",     "role": "admin",  "key": "<32-256 printable ASCII>"},
  {"identity": "ci-orders", "role": "editor", "key": "<32-256 printable ASCII>"}
]
```

Unknown fields and trailing data are rejected. The inline value and the file are capped at 1 MiB.

## Interfaces / APIs

```go
// package auth
func ParseRole(s string) (Role, error)
func ParseIdentityID(s string) (IdentityID, error)
func NewKeyring(entries []KeyEntry) (*Keyring, error)        // *ConfigError on any invalid entry
func (k *Keyring) Authenticate(token string) (Identity, bool) // constant time over all entries
func Authorize(who Identity, action Action, m *mock.Mock) error // nil, or *DeniedError
func PartitionDeletion(who Identity, selected []*mock.Mock) (deletable []*mock.Mock, skipped []Skipped)

// package mock (addition)
func (m *Mock) WithLocked(locked bool) *Mock

// package config
const (
    EnvAdminKeys     = "MOCKSERVER_ADMIN_KEYS"
    EnvAdminKeysFile = "MOCKSERVER_ADMIN_KEYS_FILE"
)
func LoadAdminKeys(lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error)) ([]auth.KeyEntry, error)

// package httpadmin
type Authenticator interface { Authenticate(token string) (auth.Identity, bool) }
func RequireAuth(authn Authenticator, logger *slog.Logger) func(http.Handler) http.Handler
func IdentityFrom(ctx context.Context) (auth.Identity, bool)
func WriteError(w http.ResponseWriter, err error)
```

`Authenticate` algorithm (ADR-002): reject tokens longer than 256 bytes without hashing (that bound is public); otherwise compute `sha256.Sum256(token)` and compare it with every stored digest using `subtle.ConstantTimeCompare`, accumulating the match flag and selecting the matching index with `subtle.ConstantTimeSelect`, with no early exit.

`Authorize` rules, in order:

1. `ActionRead`: always allowed (FR-006).
2. Caller is neither the owner (`who.OwnerID() == m.Owner()`) nor an admin: `&DeniedError{Kind: ErrForbidden, MockID: m.ID()}`.
3. `ActionUpdate` or `ActionDelete` on a locked mock: `&DeniedError{Kind: ErrMockLocked, MockID: m.ID()}`.
4. Otherwise nil. `ActionLock` and `ActionUnlock` ignore the current lock state, so they are idempotent (AC-030).

`PartitionDeletion` applies `Authorize(who, ActionDelete, m)` to each selected mock in input order and maps `ErrForbidden` → `SkipForbidden`, `ErrMockLocked` → `SkipLocked`.

`RequireAuth` header parsing: `r.Header.Values("Authorization")` must have exactly one value; `strings.Cut(v, " ")` gives the scheme and token; the scheme must equal `Bearer` case-insensitively; the token must be non-empty and contain no space or tab. Any failure, or `Authenticate` returning false, calls `WriteError(w, auth.ErrUnauthenticated)` and stops the chain.

`LoadAdminKeys`: if both variables are set (and non-empty), it fails as ambiguous; if neither is, it returns an empty slice (so `NewKeyring` reports AC-003); a file is read through `readFile` and capped at 1 MiB.

Contracts with other features:

- `admin-api` creates `cmd/mockserver`, calls `config.LoadAdminKeys(os.LookupEnv, os.ReadFile)` and `auth.NewKeyring`, logs the error and exits non-zero on failure, and wraps its entire Admin mux (including the not-found handler) with `RequireAuth`.
- `admin-api` use cases receive `auth.Identity` as an explicit argument (ADR-007), create mocks with `mock.New(id, who.OwnerID(), ...)`, call `Authorize` before every update, delete, lock and unlock, persist `m.WithLocked(...)` for lock changes, and use `PartitionDeletion` for bulk deletes, reporting `skipped` in the response.
- `admin-api` reuses `WriteError` and the error body format for its own errors.

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | Key loader, Keyring, Identity & role | Inline or file source; several entries per identity allowed with one role. |
| FR-002 | Keyring, Key loader, Auth errors | `ConfigError` lists every problem as `admin_keys[i] (identity "x"): reason`. |
| FR-003 | Auth middleware, Keyring | Wraps the whole Admin mux, unknown routes included. |
| FR-004 | Auth middleware, Error writer | One constant `401` body. |
| FR-005 | Auth middleware, Keyring, Key loader | Only digests kept; logs carry identity ID only. |
| FR-006 | Policy | `ActionRead` always allowed. |
| FR-007 | Identity & role | `Identity.OwnerID()` feeds `mock.New`. |
| FR-008 | Policy | Owner or admin. |
| FR-009 | Policy | Ownership checked before lock. |
| FR-010 | Policy, Lock transition | `WithLocked` keeps `updatedAt` and expiry. |
| FR-011 | Bulk deletion | |
| FR-012 | Error writer, Auth errors | `DeniedError` carries the mock ID. |
| NFR-001 | Keyring | Benchmark `BenchmarkAuthenticate_100Keys`. |
| NFR-002 | Keyring | Digest comparison makes timing independent of key prefixes; benchmarks `BenchmarkAuthenticate_SharedPrefix` and `BenchmarkAuthenticate_NoSharedPrefix`. |

## Error Handling

- **Configuration:** `NewKeyring` returns `*ConfigError{Problems []EntryProblem}`; each `EntryProblem` has `Index`, `Identity` and `Reason`, and none ever holds a key. Duplicate keys are detected by equal digests and reported with both indexes (AC-005). `LoadAdminKeys` wraps JSON errors as `admin keys: malformed JSON at byte offset N` (from `*json.SyntaxError` / `*json.UnmarshalTypeError` offsets) without echoing input, and file errors as `admin keys: reading the file named by MOCKSERVER_ADMIN_KEYS_FILE: %w`, wrapping only the cause (the `*fs.PathError`'s `Err`, so `errors.Is(err, fs.ErrNotExist)` still works) and never the path, because a misplaced variable value may be key material (AC-009).
- **Authentication:** every failure is `ErrUnauthenticated`, written as `401`, `WWW-Authenticate: Bearer`, `Content-Type: application/json` and the fixed body `{"error":{"code":"unauthenticated","message":"a valid API key is required"}}`.
- **Authorization:** `*DeniedError{Kind, MockID}` with `Unwrap() == Kind`. `WriteError` uses `errors.As`: `ErrForbidden` → `403`, code `forbidden`; `ErrMockLocked` → `423`, code `mock_locked`, message `the mock is locked; unlock it first`. Both bodies include `mock_id`.
- Unknown errors passed to `WriteError` become `500` with code `internal` and no detail; `admin-api` adds its own mappings before that fallback.
- **Logging:** on failure the middleware logs at `Info` the method, path, remote address and the outcome `unauthenticated`; on success it logs at `Debug` with `identity`. It never logs the `Authorization` header, the token or a body.

## Testing Strategy

Unit tests are table-driven, live next to the code and carry `// covers: AC-###` comments. HTTP tests use `httptest`; log assertions use a `slog.Handler` writing to a buffer. There are no integration tests in this feature: storage and endpoints do not exist yet, and `admin-api` covers the end-to-end flow. NFR-001 and NFR-002 are benchmarks run manually with `go test -bench`.

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit | `internal/domain/auth/keyring_test.go`, `internal/config/adminkeys_test.go` |
| AC-002 | unit | `internal/domain/auth/keyring_test.go` |
| AC-003 | unit | `internal/domain/auth/keyring_test.go`, `internal/config/adminkeys_test.go` |
| AC-004 | unit | `internal/domain/auth/keyring_test.go` |
| AC-005 | unit | `internal/domain/auth/keyring_test.go` |
| AC-006 | unit | `internal/domain/auth/keyring_test.go` |
| AC-007 | unit | `internal/domain/auth/identity_test.go`, `internal/domain/auth/keyring_test.go` |
| AC-008 | unit | `internal/domain/auth/keyring_test.go` |
| AC-009 | unit | `internal/domain/auth/keyring_test.go`, `internal/config/adminkeys_test.go` |
| AC-010 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-011 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-012 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-013 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-014 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-015 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-016 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-017 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-018 | unit | `internal/adapters/inbound/httpadmin/auth_test.go` |
| AC-019 | unit | `internal/domain/auth/policy_test.go` |
| AC-020 | unit | `internal/domain/auth/identity_test.go` |
| AC-021 | unit | `internal/domain/auth/policy_test.go` |
| AC-022 | unit | `internal/domain/auth/policy_test.go` |
| AC-023 | unit | `internal/domain/auth/policy_test.go` |
| AC-024 | unit | `internal/domain/auth/policy_test.go` |
| AC-025 | unit | `internal/domain/auth/policy_test.go` |
| AC-026 | unit | `internal/domain/auth/policy_test.go` |
| AC-027 | unit | `internal/domain/auth/policy_test.go`, `internal/domain/mock/mock_test.go` |
| AC-028 | unit | `internal/domain/auth/policy_test.go` |
| AC-029 | unit | `internal/domain/auth/policy_test.go` |
| AC-030 | unit | `internal/domain/auth/policy_test.go`, `internal/domain/mock/mock_test.go` |
| AC-031 | unit | `internal/domain/mock/mock_test.go` |
| AC-032 | unit | `internal/domain/auth/bulk_test.go` |
| AC-033 | unit | `internal/domain/auth/bulk_test.go` |
| AC-034 | unit | `internal/domain/auth/bulk_test.go` |
| AC-035 | unit | `internal/adapters/inbound/httpadmin/errors_test.go` |
| AC-036 | unit | `internal/adapters/inbound/httpadmin/errors_test.go` |

## Decisions

### ADR-001: API keys from inline JSON or a JSON file, mutually exclusive
- **Context:** FR-001 loads keys from configuration. CI platforms inject secrets as environment variables; Docker and Kubernetes mount secrets as files, which do not appear in the process environment or in `docker inspect`.
- **Decision:** Support `MOCKSERVER_ADMIN_KEYS` (inline JSON) and `MOCKSERVER_ADMIN_KEYS_FILE` (path to the same JSON). The file is the documented, preferred option. Setting both fails startup as ambiguous. Both are capped at 1 MiB and decoded strictly. Environment and file access are injected functions, so tests need no real environment or files.
- **Consequences:** Two code paths to test, sharing one decoder. Keys stay in the process environment when the inline variable is used; the documentation recommends the file for shared machines.

### ADR-002: Store SHA-256 digests and scan all of them in constant time
- **Context:** CLAUDE.md requires `crypto/subtle.ConstantTimeCompare`; NFR-002 requires rejection time not to depend on how much a guess shares with a real key. `ConstantTimeCompare` returns early on different lengths, and a map lookup or an early-exit loop leaks which entry matched.
- **Decision:** `NewKeyring` keeps only `sha256.Sum256(key)` per entry. `Authenticate` hashes the token and compares it with every digest, selecting the match with `subtle.ConstantTimeSelect` and never exiting early. Tokens longer than the public 256-byte maximum are rejected before hashing.
- **Consequences:** Digest comparisons are fixed-length, so key length and prefixes do not leak. Cost is O(number of keys), about 100 fixed-size comparisons at most, well within NFR-001. Raw keys still pass through Go strings during loading and cannot be zeroed (see Risks).

### ADR-003: Authorization as a pure domain policy
- **Context:** The rules must be reusable by the future GraphQL and gRPC Admin adapters (functional Constraints) and testable without HTTP.
- **Decision:** `internal/domain/auth` exposes `Authorize` and `PartitionDeletion` as pure functions over `Identity` and `*mock.Mock`. Ownership is checked before the lock (AC-026). `domain/auth` depends on `domain/mock`, never the reverse.
- **Consequences:** Use cases call the policy explicitly; forgetting a call would be a bug in `admin-api`, which its tests must cover. No port or context is needed in this feature.

### ADR-004: Lock changes through `Mock.WithLocked`
- **Context:** Mocks are immutable (`mock-domain` ADR-003). Locking must not change the definition, update time or expiry (AC-031), so `Replace` cannot be reused.
- **Decision:** Add `WithLocked(locked bool) *Mock`, which copies the mock by value and sets only `locked`.
- **Consequences:** This feature edits `internal/domain/mock/mock.go`, owned by the approved `mock-domain` feature, by adding one method without changing existing behavior.

### ADR-005: Nested JSON error body
- **Context:** FR-004 and FR-012 need machine-readable, distinguishable rejections, and `admin-api` will reuse the format for every Admin error.
- **Decision:** `{"error":{"code":"<stable code>","message":"<human text>","mock_id":"<id, when relevant>"}}` with `Content-Type: application/json`. Codes in this feature: `unauthenticated`, `forbidden`, `mock_locked`, `internal`.
- **Consequences:** Not RFC 9457; clients key on `error.code`. Codes are part of the public contract and must not change once released.

### ADR-006: Process wiring belongs to `admin-api`
- **Context:** FR-002 requires the server not to start with invalid keys, but `cmd/mockserver` and the listeners do not exist yet and belong to `admin-api`.
- **Decision:** This feature delivers `LoadAdminKeys` and `NewKeyring`, which return errors; FR-002 is tested at that level. Configuration loading lives in a new package `internal/config`, an outer-layer package that may read the environment. `admin-api` creates the entrypoint and exits non-zero on these errors.
- **Consequences:** "Refuse to start" is fully observable only once `admin-api` lands; its integration tests must cover it. `internal/config` is a new top-level package not yet listed in CLAUDE.md's layout.

### ADR-007: Identity passed explicitly to use cases
- **Context:** The HTTP adapter learns the identity; use cases must not depend on `net/http` or hidden context values.
- **Decision:** `RequireAuth` stores the identity in the request context under an unexported key, and `IdentityFrom` reads it in the adapter. Use cases take `auth.Identity` as a parameter.
- **Consequences:** Use-case signatures show that they need an identity, and tests pass one directly. Handlers must call `IdentityFrom`; a missing identity means the middleware was not installed, which handlers treat as `500`.

## Risks

- **Raw keys linger in memory** (Go strings are immutable and cannot be wiped). Mitigation: the keyring keeps only digests, callers drop `[]KeyEntry` after `NewKeyring`, and the file option keeps keys out of the process environment.
- **Benchmarks for NFR-001 and NFR-002 do not fail the build.** Mitigation: the plan's last task records the results in the group review, as in `mock-domain`.
- **A use case could forget to call `Authorize`.** Mitigation: the `admin-api` spec requires a test per endpoint for `403` and `423`; this feature documents the contract above.
- **`json` errors could echo key material.** Mitigation: `LoadAdminKeys` replaces decoder messages with offset-only messages; AC-009 tests feed malformed input containing a key and assert it is absent from the error.
- **The single `Authorization` value check could be bypassed by a proxy that merges headers.** Mitigation: a merged value such as `Bearer a, Bearer b` contains spaces in the token and is rejected by the token rule.
