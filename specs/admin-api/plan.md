---
id: admin-api
title: Admin API
status: draft
version: 1
functional_hash: "sha256:31df8dd0b66a19cc4436136f877e6af1ac2bab003680cf560c2077b3eb261237"
technical_hash: "sha256:5c34421522506bf919828a12550707ac858a196a5230066ba25e5a7b0d0a9a5b"
---

# Admin API: Implementation Plan

Every test is named `Test<Unit>_<Scenario>_<Expected>` and carries a `// covers:` comment. In test files that other features' plans also list (`internal/domain/mock/mock_test.go`, `internal/domain/auth/policy_test.go`, `internal/adapters/inbound/httpadmin/errors_test.go`), use the qualified form `// covers: admin-api/AC-###` so the coverage counts only for this feature. Each group must pass `gofmt -l .` (no output), `go vet ./...` and `go test -race ./...`; G9 also runs `go test -race -tags=integration ./...`.

Application unit tests (G3, G4) use hand-written fakes from `internal/application/admin/fakes_test.go`; the benchmarks that need the real repository live in the memory adapter package (G5), because the application package must not import an adapter, even from tests.

## G1: Logical deletion and restore in the domain
- layer: domain
- depends_on: []
- goal: A mock can be marked deleted and restored without changing its definition, deleted mocks are no longer active, and the policy authorizes restores.

### T1.1: Not-found error
- covers: [FR-015, FR-008]
- files: [internal/domain/mock/errors.go, internal/domain/mock/errors_test.go]
- done_when: `ErrMockNotFound` exists; `*NotFoundError{ID}` satisfies `errors.Is(err, ErrMockNotFound)` and its message names the ID.
- verify: TestNotFoundError_.*

Add the sentinel and `NotFoundError{ID string}` with `Is`. The ID is a raw string because it may not be a valid `mock.ID` (AC-030).

### T1.2: Deletion state on `Mock`
- covers: [FR-010, FR-018, FR-019, FR-020, AC-038, AC-070, AC-073, AC-076, AC-077]
- files: [internal/domain/mock/deletion.go, internal/domain/mock/deletion_test.go, internal/domain/mock/mock.go, internal/domain/mock/mock_test.go]
- done_when: `MarkDeleted(by, now, retention)` returns a copy with `Deletion{At: now, By: by, PurgeAt: now+retention}` and unchanged `updatedAt`, leaving the receiver untouched; `Restored()` clears it and keeps every other field; `IsActive` is false for a deleted mock; `IsRestorable` is true only before `PurgeAt` and before the mock's own `expiresAt`; `CheckRegistration` ignores a deleted mock with the same signature.
- verify: TestMock_MarkDeleted_.*|TestMock_Restored_.*|TestMock_IsRestorable_.*|TestMock_IsActive_Deleted.*|TestCheckRegistration_DeletedMock_.*

Add `deletedAt`, `deletedBy`, `purgeAt`, the `Deletion` type and the methods of the technical spec (ADR-001). Change `IsActive` to `!IsDeleted() && (no TTL || now < expiresAt)`. Existing tests must still pass unchanged. New tests in `mock_test.go` use `// covers: admin-api/...`.

### T1.3: Restore action in the policy
- covers: [FR-018, AC-071]
- files: [internal/domain/auth/policy.go, internal/domain/auth/policy_test.go]
- done_when: `Authorize(who, ActionRestore, m)` allows the owner and any admin, denies another editor with `ErrForbidden` naming the mock, and never returns `ErrMockLocked`; `ActionRestore.String()` is `restore`.
- verify: TestAuthorize_Restore.*|TestAction_String.*

Add `ActionRestore` after `ActionUnlock` (ADR-002). New tests use `// covers: admin-api/...`.

## G2: Driven ports
- layer: ports
- depends_on: [G1]
- goal: The application can depend on a repository and a clock without knowing any adapter.

### T2.1: Repository and clock ports
- covers: [FR-012, FR-013, FR-017]
- files: [internal/ports/repository.go, internal/ports/clock.go, internal/ports/repository_test.go]
- done_when: `MockRepository`, `ListQuery`, `Position` and `Clock` exist as in the technical spec; `Position.Less` orders by `CreatedAt` and then by `ID`.
- verify: TestPosition_Less_.*

Declare the interfaces with their contracts in doc comments (any-state `Get` and `FindByShape`, visibility through `IsActive`/`IsRestorable` in `List`, all-or-nothing `Save`). `Position.Less` is the single ordering helper used by adapters and the cursor.

## G3: Single-mock use cases
- layer: application
- depends_on: [G2]
- goal: The service creates, reads, updates, deletes, locks, unlocks and restores one mock, applying the domain rules and the authorization policy, with serialized writes.

### T3.1: Application errors and test fakes
- covers: [FR-015, FR-012]
- files: [internal/application/admin/errors.go, internal/application/admin/errors_test.go, internal/application/admin/fakes_test.go]
- done_when: `*QueryError{Param, Reason}` satisfies `errors.Is(err, ErrInvalidQuery)` and names the parameter; `fakes_test.go` provides a fake clock, a deterministic ID reader and an in-memory fake repository that can be told to fail `Save`.
- verify: TestQueryError_.*

The fake repository filters with the domain methods `IsActive`/`IsRestorable` and orders with `ports.Position.Less`, mirroring the port contract.

### T3.2: Service, create and get
- covers: [FR-002, FR-005, FR-008, FR-017, FR-019, AC-005, AC-006, AC-016, AC-017, AC-029, AC-030, AC-065, AC-066, AC-067, AC-074]
- files: [internal/application/admin/service.go, internal/application/admin/service_test.go]
- done_when: `NewService` and `Config` exist; `CreateMock` owns the mock by the caller, rejects duplicates and ambiguity with the conflicting ID, applies the configured limits, leaves the repository unchanged when `Save` fails, and lets exactly one of 100 concurrent same-signature creates succeed; `GetMock` returns any active mock to any identity and `*NotFoundError` for unknown, deleted, expired or malformed IDs.
- verify: TestCreateMock_.*|TestGetMock_.*

Implement the write mutex (ADR-003) and the create and get steps of the technical spec. The concurrency test runs under `-race`.

### T3.3: Update
- covers: [FR-009, AC-031, AC-032, AC-033, AC-034, AC-035, AC-036, AC-037]
- files: [internal/application/admin/service.go, internal/application/admin/service_test.go]
- done_when: `UpdateMock` replaces the definition keeping `id`, `owner_id` and `created_at`; returns `403` before validating for a non-owner editor, `ErrMockLocked` for a locked mock, `ErrInvalidMock` for an invalid definition, `ErrMockAlreadyExists` naming the other mock, and `*NotFoundError` for an inactive ID, leaving the mock unchanged in every rejection.
- verify: TestUpdateMock_.*

Order: get → active check → `Authorize(ActionUpdate)` → `Replace` → `CheckRegistration` → `Save`.

### T3.4: Delete, lock and unlock
- covers: [FR-010, FR-011, AC-038, AC-039, AC-040, AC-041, AC-042, AC-043, AC-044, AC-045, AC-046]
- files: [internal/application/admin/service.go, internal/application/admin/service_test.go]
- done_when: `DeleteMock` marks the mock deleted by the caller with the configured retention, after the ownership and lock checks; deleting an already deleted mock is not found; `SetLocked` toggles the flag idempotently without changing `updated_at` or `expires_at`, rejects other editors, and an unlocked mock can then be updated.
- verify: TestDeleteMock_.*|TestSetLocked_.*

### T3.5: Restore
- covers: [FR-018, FR-019, FR-020, AC-070, AC-071, AC-072, AC-073, AC-074, AC-075, AC-076]
- files: [internal/application/admin/service.go, internal/application/admin/service_test.go]
- done_when: `RestoreMock` restores a restorable mock for its owner or an admin with every field as before the deletion; returns `403` for another editor, `*NotFoundError` for active, purged-by-time or expired mocks, and `ErrMockAlreadyExists` naming the active mock when the signature is taken, leaving the mock deleted and restorable.
- verify: TestRestoreMock_.*

## G4: Listing and bulk delete
- layer: application
- depends_on: [G3]
- goal: The service lists mocks with filters and stable cursor pagination, and bulk-deletes a namespace under the bulk deletion policy.

### T4.1: Cursor codec
- covers: [FR-013, AC-056, AC-057]
- files: [internal/application/admin/cursor.go, internal/application/admin/cursor_test.go]
- done_when: a cursor encodes and decodes its position for the same filters; a tampered, truncated, foreign-key or random token, or one used with different filters, fails with `QueryError{Param: "cursor"}`.
- verify: TestCursor_.*

Implement the payload, filter digest and truncated HMAC-SHA256 of ADR-007, comparing with `hmac.Equal`.

### T4.2: List requests and pagination
- covers: [FR-012, FR-013, AC-047, AC-048, AC-049, AC-050, AC-052, AC-053, AC-054, AC-055, AC-068]
- files: [internal/application/admin/list.go, internal/application/admin/list_test.go]
- done_when: `ListMocks` validates every filter with the domain parsers (normalizing `path` and upper-casing `method`), rejects invalid values and `limit` outside 1–500 naming the parameter, defaults to 50, returns a non-nil empty page, pages 120 mocks as 50/50/20 in creation order, and returns every mock that existed for the whole iteration exactly once when mocks are created or deleted between pages; `deleted=true` returns only restorable mocks.
- verify: TestListMocks_.*

Unknown and repeated parameters are rejected by the HTTP adapter (G7), which only passes known, single values; this task validates their values.

### T4.3: Bulk delete
- covers: [FR-014, AC-058, AC-059, AC-060, AC-061, AC-069]
- files: [internal/application/admin/service.go, internal/application/admin/service_test.go]
- done_when: `BulkDelete` requires a valid namespace, optionally filters by a valid owner, marks every deletable active mock deleted in one `Save`, reports skipped mocks with `locked`/`forbidden`, ignores mocks that are already deleted, and returns non-nil empty slices.
- verify: TestBulkDelete_.*

## G5: In-memory repository and system clock
- layer: outbound adapter
- depends_on: [G4]
- goal: A concrete repository and clock make the service usable end to end, within the performance targets.

### T5.1: In-memory repository
- covers: [FR-012, FR-017, FR-020, AC-047, AC-048, AC-049, AC-051, AC-068, AC-076]
- files: [internal/adapters/outbound/storage/memory/repository.go, internal/adapters/outbound/storage/memory/repository_test.go]
- done_when: `Get` returns any state or `*mock.NotFoundError`; `FindByShape` matches namespace, method and shape; `List` applies every filter, hides expired mocks, returns active or restorable mocks per `Deleted`, orders by `(CreatedAt, ID)` and honors `After` and `Limit`; `Save` of several mocks is visible all at once; concurrent reads and writes pass `-race`.
- verify: TestRepository_.*

`map` plus `sync.RWMutex` (ADR-004). Nothing is ever removed.

### T5.2: System clock
- covers: [FR-020]
- files: [internal/adapters/outbound/clock/clock.go, internal/adapters/outbound/clock/clock_test.go]
- done_when: `clock.System{}.Now()` returns the current time in UTC and satisfies `ports.Clock`.
- verify: TestSystem_Now_.*

### T5.3: Service performance with the real repository
- covers: [NFR-001, NFR-002]
- files: [internal/adapters/outbound/storage/memory/service_bench_test.go]
- done_when: a test preloads 10,000 active mocks through the service and pages through all of them; `BenchmarkCreateMock_10kMocks` and `BenchmarkListMocks_Page500_10kMocks` report their timings and stay within NFR-001 (p99 < 5 ms) and NFR-002 (p99 < 20 ms) on the CI reference machine.
- verify: TestServiceWithMemoryRepository_10kMocks_.*

External test package `memory_test`, so it may import the application service.

## G6: HTTP building blocks
- layer: inbound adapter
- depends_on: [G5]
- goal: The Admin adapter can map every error, set security headers, log requests, decode bodies strictly and convert between the wire representation and the domain.

### T6.1: Error mapping
- covers: [FR-015, AC-062, AC-063]
- files: [internal/adapters/inbound/httpadmin/errors.go, internal/adapters/inbound/httpadmin/errors_test.go]
- done_when: `WriteError` maps every row of the technical spec's error table, including `error.fields` for invalid mocks, `mock_id` for not-found and conflicts (truncated to 64 bytes), `Allow` for `405`; unknown errors still give the fixed `500` body with no detail; the `401`, `403` and `423` responses are byte-identical to before.
- verify: TestWriteError_.*

New tests use `// covers: admin-api/...`.

### T6.2: Security headers and access log
- covers: [FR-016, AC-064]
- files: [internal/adapters/inbound/httpadmin/middleware.go, internal/adapters/inbound/httpadmin/middleware_test.go]
- done_when: `securityHeaders` sets the five headers on every response, including ones written by inner handlers that fail; `accessLog` writes one record with method, path without query, status, identity and duration, and never the body, query string or `Authorization` header.
- verify: TestSecurityHeaders_.*|TestAccessLog_.*

### T6.3: Strict body decoding
- covers: [FR-006, AC-019, AC-020, AC-021, AC-022, AC-023]
- files: [internal/adapters/inbound/httpadmin/decode.go, internal/adapters/inbound/httpadmin/decode_test.go]
- done_when: non-JSON content types give `415`; `application/json; charset=utf-8` is accepted; invalid JSON, non-object bodies, trailing data, duplicate names and type mismatches give `malformed_request`; unknown members give `unknown_field` with a dotted path (`response.bdy`); a body one byte over the limit gives `413`.
- verify: TestDecode.*

`encoding/json/v2` with `RejectUnknownMembers(true)` (ADR-005).

### T6.4: Wire representation
- covers: [FR-007, AC-015, AC-024, AC-025, AC-026, AC-027]
- files: [internal/adapters/inbound/httpadmin/dto.go, internal/adapters/inbound/httpadmin/dto_test.go]
- done_when: a request DTO becomes a `mock.Definition` (JSON body compacted, text body, criteria maps, response header list, optional numbers), read-only fields are ignored, `body` with `body_text` is `invalid_mock` naming `body`; a `*mock.Mock` becomes a response DTO with RFC 3339 UTC timestamps, `null` for unset `expires_at`/`deleted_at`/`deleted_by`/`purge_at`, and the stored JSON body as a JSON value.
- verify: TestDefinitionFromDTO_.*|TestMockDTO_.*

## G7: Admin routes and handlers
- layer: inbound adapter
- depends_on: [G6]
- goal: Every Admin endpoint is served behind authentication with the agreed status codes and bodies.

### T7.1: Router, create and get
- covers: [FR-004, FR-005, FR-008, FR-016, AC-011, AC-012, AC-013, AC-014, AC-015, AC-016, AC-017, AC-018, AC-020, AC-029, AC-030, AC-064]
- files: [internal/adapters/inbound/httpadmin/router.go, internal/adapters/inbound/httpadmin/router_test.go, internal/adapters/inbound/httpadmin/mocks.go, internal/adapters/inbound/httpadmin/mocks_test.go]
- done_when: `NewHandler` chains security headers, access log and `RequireAuth` around the mux; unknown routes give `401` without a key and `404 not_found` with one; `PATCH /admin/v1/mocks/{id}` gives `405` with `Allow`; `POST /admin/v1/mocks` answers `201` with `Location` and the representation; `GET /admin/v1/mocks/{id}` answers `200` or `404 mock_not_found`; a get, a `404`, a `413` and a `401` all carry the security headers.
- verify: TestNewHandler_.*|TestCreateHandler_.*|TestGetHandler_.*

Declare the consumer-side `MockService` interface in `router.go` and register every route of the technical spec with its method-less `405` fallback (ADR-006); handlers for later tasks answer `405` until they are added. Tests run the real service and memory repository behind `httptest`.

### T7.2: Update, delete, lock, unlock and restore handlers
- covers: [FR-009, FR-010, FR-011, FR-018, AC-028, AC-032, AC-033, AC-038, AC-070]
- files: [internal/adapters/inbound/httpadmin/router.go, internal/adapters/inbound/httpadmin/mocks.go, internal/adapters/inbound/httpadmin/mocks_test.go]
- done_when: `PUT` answers `200` with the updated representation, `403`, `423`, `400` or `404`; sending a read representation back unchanged is accepted; `DELETE` answers `204` with no body and the mock then appears only with `deleted=true`; `/lock`, `/unlock` and `/restore` answer `200` with the representation.
- verify: TestUpdateHandler_.*|TestDeleteHandler_.*|TestLockHandler_.*|TestRestoreHandler_.*

### T7.3: List and bulk delete handlers
- covers: [FR-012, FR-013, FR-014, AC-052, AC-053, AC-058, AC-060]
- files: [internal/adapters/inbound/httpadmin/router.go, internal/adapters/inbound/httpadmin/mocks.go, internal/adapters/inbound/httpadmin/mocks_test.go]
- done_when: `GET /admin/v1/mocks` rejects unknown or repeated parameters with `invalid_query`, returns `{"mocks":[...]}` with `next_cursor` only when more may follow and `[]` when empty; `DELETE /admin/v1/mocks` returns `deleted` and `skipped` as arrays, never `null`.
- verify: TestListHandler_.*|TestBulkDeleteHandler_.*

### T7.4: Get throughput benchmark
- covers: [NFR-003]
- files: [internal/adapters/inbound/httpadmin/mocks_bench_test.go]
- done_when: `BenchmarkGetHandler_Parallel50` runs single-mock gets with 50 parallel clients through the full handler chain and reports at least 5,000 requests per second on the CI reference machine; a companion test checks the benchmark fixture serves `200`.
- verify: TestGetHandlerBenchFixture_.*

## G8: Server configuration
- layer: config
- depends_on: [G7]
- goal: The server's address, body limit, domain limits and retention come from the environment with safe defaults and strict validation.

### T8.1: `LoadServer`
- covers: [FR-001, FR-002, AC-001, AC-005, AC-007, AC-008]
- files: [internal/config/server.go, internal/config/server_test.go]
- done_when: with no variables set, `LoadServer` returns `127.0.0.1:8081`, a 262,144-byte body limit, the default `mock.Limits` and 24 h retention; each numeric variable set to `0`, `-1` or `abc` fails naming that variable; a body limit below the template limit fails naming both; empty values count as unset.
- verify: TestLoadServer_.*

## G9: Entrypoint and end-to-end checks
- layer: entrypoint
- depends_on: [G8]
- goal: `cmd/mockserver` runs the Admin API as a process that fails fast on bad configuration and shuts down gracefully, verified against the built binary.

### T9.1: Graceful `serve`
- covers: [FR-003, AC-010]
- files: [cmd/mockserver/serve.go, cmd/mockserver/serve_test.go]
- done_when: `serve(ctx, ln, handler)` serves until `ctx` ends, then lets an in-flight request finish with its normal response, refuses new connections, and returns within the 10 s shutdown timeout.
- verify: TestServe_.*

`http.Server` with the timeouts of ADR-008; the test uses a handler that blocks until released.

### T9.2: `run` wiring and layout doc
- covers: [FR-001, FR-002, FR-003, AC-003, AC-004, AC-007, AC-008]
- files: [cmd/mockserver/main.go, cmd/mockserver/main_test.go, CLAUDE.md]
- done_when: `run` loads keys and server config, builds the keyring, cursor key, repository, service and handler, binds the listener and logs its address; it returns `1` with an error naming the cause (never a key value) on key, limit or bind errors, and `0` after shutdown; `main` only calls `os.Exit(run(...))` with `signal.NotifyContext`; the `CLAUDE.md` layout lists `internal/config`, `internal/ports`, `internal/application/admin` and `storage/memory`.
- verify: TestRun_.*

### T9.3: Binary integration tests
- covers: [FR-001, FR-002, FR-003, FR-017, AC-001, AC-002, AC-003, AC-004, AC-007, AC-008, AC-009, AC-065]
- files: [cmd/mockserver/main_integration_test.go]
- done_when: with the `integration` tag, the binary listens on `127.0.0.1:8081` by default (skipped with a message if the port is busy) and on `MOCKSERVER_ADMIN_ADDR`; exits non-zero for bad keys, bad limits and a busy address with the expected error text and no key value; exits `0` on `SIGTERM`; and passes the full flow create → get → lock → delete (`423`) → unlock → delete → list `deleted=true` → restore → bulk delete.
- verify: TestMockserver_.*

`TestMain` builds the binary once into a temporary directory.
