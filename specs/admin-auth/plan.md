---
id: admin-auth
title: Admin Authentication and Authorization
status: draft
version: 1
functional_hash: "sha256:41b88deb27640df14c04735b33b86d551ebf1f52f1b3cd21e2d818575812ad76"
technical_hash: "sha256:98bf651d848d1b0321b3d070cb93b4d15b27930b69add6151c0891d8ea4d1fb3"
---

# Admin Authentication and Authorization: Implementation Plan

Domain code lives in `internal/domain/auth` (package `auth`) plus one addition to `internal/domain/mock`, and uses only the standard library. Configuration loading lives in `internal/config`, and the HTTP pieces in `internal/adapters/inbound/httpadmin`. Every test carries a `// covers: AC-###` comment and is named `Test<Unit>_<Scenario>_<Expected>`. Each group must pass `gofmt -l .` (no output), `go vet ./...` and `go test -race ./...`.

## G1: Auth errors, identities and lock transition
- layer: domain
- depends_on: []
- goal: The `auth` package exposes its errors, roles and identities, and a mock can be locked or unlocked without changing its definition, update time or expiry.

### T1.1: Auth errors
- covers: [FR-002, FR-012]
- files: [internal/domain/auth/errors.go, internal/domain/auth/errors_test.go]
- done_when: `ErrUnauthenticated`, `ErrForbidden` and `ErrMockLocked` exist; `*DeniedError` unwraps to its `Kind` and names the mock ID in `Error()`; `*ConfigError` lists every `EntryProblem` as `admin_keys[i] (identity "x"): reason` in input order.
- verify: TestDeniedError_.*|TestConfigError_.*

Add the sentinels, `DeniedError{Kind error; MockID mock.ID}` with `Unwrap`, and `ConfigError{Problems []EntryProblem}` with `EntryProblem{Index int; Identity string; Reason string}`. A nil `Kind` is reported as a generic denial instead of panicking.

### T1.2: Roles and identities
- covers: [FR-001, FR-007, AC-007, AC-020]
- files: [internal/domain/auth/identity.go, internal/domain/auth/identity_test.go]
- done_when: `ParseRole` accepts exactly `admin` and `editor`; `ParseIdentityID` accepts 1–64 characters from `[A-Za-z0-9._-]` and rejects empty, 65-character and `bad id`/`bob@x` inputs; `Identity{ID: "bob"}.OwnerID()` is `mock.OwnerID("bob")`, and a mock created with it has owner `bob`.
- verify: TestParseRole_.*|TestParseIdentityID_.*|TestIdentity_.*

Implement `Role`, `RoleAdmin`, `RoleEditor`, `ParseRole`, `IdentityID`, `ParseIdentityID`, `Identity`, `OwnerID()` and `IsAdmin()`.

### T1.3: Mock lock transition
- covers: [FR-010, AC-027, AC-030, AC-031]
- files: [internal/domain/mock/mock.go, internal/domain/mock/mock_test.go]
- done_when: `WithLocked(true)` on an unlocked mock returns a locked copy and leaves the receiver unlocked; calling it with the current state returns an equal mock; the copy keeps signature, response, `updatedAt`, `ExpiresAt` and `TTLSeconds`.
- verify: TestMock_WithLocked_.*

Add `(*Mock).WithLocked(locked bool) *Mock` (ADR-004). It copies the struct by value and sets only `locked`; existing methods are unchanged.

## G2: Authorization policy and bulk deletion
- layer: domain
- depends_on: [G1]
- goal: Use cases can ask whether an identity may read, update, delete, lock or unlock a mock, and can split a bulk deletion into deletable and skipped mocks.

### T2.1: Authorize
- covers: [FR-006, AC-019, FR-008, AC-021, AC-022, AC-023, AC-024, FR-009, AC-025, AC-026, FR-010, AC-027, AC-028, AC-029, AC-030]
- files: [internal/domain/auth/policy.go, internal/domain/auth/policy_test.go]
- done_when: A table-driven test over owner/admin/other-editor × locked/unlocked × every action returns nil, `ErrForbidden` or `ErrMockLocked` as the technical spec's rules state; a non-owner editor on a locked mock gets `ErrForbidden`; an admin acts on a mock whose owner is not configured; lock and unlock ignore the current lock state; after `WithLocked(false)` the admin may update and delete.
- verify: TestAuthorize_.*

Implement `Action` and `Authorize(who Identity, action Action, m *mock.Mock) error` with the rules in order: read allowed; neither owner nor admin → forbidden; update/delete on a locked mock → locked; otherwise nil.

### T2.2: PartitionDeletion
- covers: [FR-011, AC-032, AC-033, AC-034]
- files: [internal/domain/auth/bulk.go, internal/domain/auth/bulk_test.go]
- done_when: The AC-032 and AC-033 scenarios return the expected deletable mocks and `Skipped` entries with reasons `locked` and `forbidden`, in input order; when every mock is skipped, `deletable` is empty and no error is returned.
- verify: TestPartitionDeletion_.*

Implement `SkipReason`, `Skipped` and `PartitionDeletion` on top of `Authorize(who, ActionDelete, m)`.

## G3: Keyring
- layer: domain
- depends_on: [G1]
- goal: Configured key entries are validated all at once, and bearer tokens are authenticated against SHA-256 digests in constant time.

### T3.1: Keyring validation
- covers: [FR-002, AC-003, AC-004, AC-005, AC-006, AC-007, AC-008, AC-009, FR-005]
- files: [internal/domain/auth/keyring.go, internal/domain/auth/keyring_test.go]
- done_when: `NewKeyring` returns `*ConfigError` for no entries, keys of 31 or 257 bytes or containing a space or non-ASCII byte, duplicate keys (naming both indexes), unknown roles (listing `admin` and `editor`), invalid identity IDs and one identity with two roles; every problem in one input is reported; no error string contains any configured key.
- verify: TestNewKeyring_.*

Implement `KeyEntry`, `Keyring` and `NewKeyring`. Entries are validated in order and only `sha256.Sum256(key)` is kept per entry (ADR-002). Duplicate keys are detected by equal digests.

### T3.2: Constant-time authentication
- covers: [FR-001, AC-001, AC-002, FR-005, NFR-001, NFR-002]
- files: [internal/domain/auth/keyring.go, internal/domain/auth/keyring_test.go, internal/domain/auth/keyring_bench_test.go]
- done_when: `key-A` authenticates as `alice`/admin and `key-B` as `ci-orders`/editor; two keys of one identity both authenticate; an unknown key, a key differing only in case and a 257-byte token fail; benchmarks `BenchmarkAuthenticate_100Keys`, `BenchmarkAuthenticate_SharedPrefix` and `BenchmarkAuthenticate_NoSharedPrefix` run.
- verify: TestKeyring_Authenticate_.*

Implement `Authenticate(token string) (Identity, bool)`: reject tokens over 256 bytes, hash the token, compare with every digest using `subtle.ConstantTimeCompare` and select the match with `subtle.ConstantTimeSelect`, never exiting early.

## G4: Key loader
- layer: config
- depends_on: [G1, G3]
- goal: API key entries are loaded from `MOCKSERVER_ADMIN_KEYS` or `MOCKSERVER_ADMIN_KEYS_FILE`, with errors that never echo key material.

### T4.1: LoadAdminKeys
- covers: [FR-001, AC-001, FR-002, AC-003, AC-009, FR-005]
- files: [internal/config/adminkeys.go, internal/config/adminkeys_test.go]
- done_when: Inline JSON and a file (through a fake `readFile`) yield the same entries, and passing them to `auth.NewKeyring` authenticates `key-A` as `alice`; both variables set fails as ambiguous; neither set returns no entries and `NewKeyring` then reports the missing key; unknown fields, trailing data, input over 1 MiB and malformed JSON fail; a malformed input that contains a key never shows it in the error; a `readFile` error wraps its cause without echoing the path, even when the variable holds the keys JSON.
- verify: TestLoadAdminKeys_.*

Implement `EnvAdminKeys`, `EnvAdminKeysFile` and `LoadAdminKeys(lookupEnv, readFile)` with strict decoding (`DisallowUnknownFields`, single value) and offset-only error messages (ADR-001).

## G5: HTTP authentication and errors
- layer: adapter
- depends_on: [G1, G3]
- goal: Every Admin request is authenticated by a middleware, and authentication and authorization errors are written as `401`, `403` and `423` with the nested JSON body.

### T5.1: Error writer
- covers: [FR-004, FR-012, AC-035, AC-036]
- files: [internal/adapters/inbound/httpadmin/errors.go, internal/adapters/inbound/httpadmin/errors_test.go]
- done_when: `WriteError` writes `401` with `WWW-Authenticate: Bearer` and the fixed `unauthenticated` body for `ErrUnauthenticated`; `403` with code `forbidden` and `mock_id` for a forbidden `*DeniedError`; `423` with code `mock_locked`, `mock_id` and the unlock-first message for a locked one; `500` with code `internal` and no detail for any other error; all with `Content-Type: application/json`.
- verify: TestWriteError_.*

Implement the error body type (ADR-005) and `WriteError(w, err)` using `errors.Is`/`errors.As`.

### T5.2: Authentication middleware
- covers: [FR-003, AC-010, AC-011, AC-012, AC-013, AC-014, AC-015, FR-004, AC-016, FR-005, AC-017, AC-018]
- files: [internal/adapters/inbound/httpadmin/auth.go, internal/adapters/inbound/httpadmin/auth_test.go]
- done_when: With a real `auth.Keyring`, a valid bearer key (any scheme case) reaches the handler and `IdentityFrom` returns its identity and role; a missing header, another scheme, an empty token, extra parts, double spaces, an unknown key, several `Authorization` headers and a request to an unregistered route on an empty mux all get `401` with byte-identical bodies; a captured `slog` buffer never contains the submitted token and, on success, contains the identity ID.
- verify: TestRequireAuth_.*|TestIdentityFrom_.*

Implement `Authenticator`, `RequireAuth(authn, logger)` and `IdentityFrom(ctx)` with an unexported context key (ADR-007). Failures log at `Info` (method, path, remote address, outcome); successes at `Debug` with `identity`.
