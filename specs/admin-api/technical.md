---
id: admin-api
title: Admin API
status: draft
version: 1
language: go
functional_hash: "sha256:31df8dd0b66a19cc4436136f877e6af1ac2bab003680cf560c2077b3eb261237"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Admin API: Technical Specification

## Overview

This feature turns the domain rules of `mock-domain` and `admin-auth` into a running server:

1. **Domain additions:** logical deletion inside `mock.Mock` (`MarkDeleted`, `Restored`, `IsRestorable`; `IsActive` now excludes deleted mocks), the `ErrMockNotFound` error, and `auth.ActionRestore`.
2. **Ports** (`internal/ports`): `MockRepository` and `Clock`.
3. **Application** (`internal/application/admin`): one `Service` with the use cases create, get, update, delete, lock/unlock, restore, list and bulk delete. It serializes writes with a mutex and signs listing cursors with HMAC.
4. **Outbound adapters:** an in-memory repository (`internal/adapters/outbound/storage/memory`) and the system clock (`internal/adapters/outbound/clock`).
5. **Inbound adapter** (`internal/adapters/inbound/httpadmin`): routing on `net/http.ServeMux`, strict JSON decoding with `encoding/json/v2`, the mock representation, security headers, access logging and the extended error mapping.
6. **Configuration** (`internal/config/server.go`): listener address, limits and retention from `MOCKSERVER_*` variables.
7. **Entrypoint** (`cmd/mockserver`): wiring, the Admin listener and graceful shutdown.

Everything stays in the standard library. There is no routing index yet: `mock-engine` adds it (ADR-010).

## Architecture

Layers, each depending only on the ones before it:

`domain → ports → application → outbound adapter → inbound adapter → config → entrypoint`

- **domain:** `internal/domain/mock` and `internal/domain/auth`, additions only. Standard library only.
- **ports:** `internal/ports` declares the driven ports. It imports `internal/domain/mock` only.
- **application:** `internal/application/admin` orchestrates the use cases with `context`, `sync`, `crypto/hmac`, `crypto/sha256`, `encoding/base64` and `encoding/binary`. It imports domain and ports, never an adapter or `net/http`.
- **outbound adapter:** `internal/adapters/outbound/storage/memory` implements `ports.MockRepository`; `internal/adapters/outbound/clock` implements `ports.Clock`.
- **inbound adapter:** `internal/adapters/inbound/httpadmin` translates HTTP to use case calls and errors to responses. It depends on the application through a consumer-side `MockService` interface.
- **config:** `internal/config` reads environment variables through an injected lookup function.
- **entrypoint:** `cmd/mockserver` wires everything, binds the Admin listener and handles signals.

Request flow:

`TCP → http.Server → securityHeaders → accessLog → httpadmin.RequireAuth → recordIdentity → ServeMux → handler (decode, DTO → mock.Definition) → admin.Service (auth.Authorize, domain rules, write mutex) → ports.MockRepository → handler (mock → DTO, encode) | WriteError`

## Components

| Component | Package / file | Responsibility |
|---|---|---|
| Mock lifecycle | `internal/domain/mock/deletion.go`, `mock.go` | `Deletion`, `MarkDeleted`, `Restored`, `Deletion()`, `IsDeleted`, `IsRestorable`; `IsActive` excludes deleted mocks. |
| Not-found error | `internal/domain/mock/errors.go` | `ErrMockNotFound` and `NotFoundError{ID string}`. |
| Restore action | `internal/domain/auth/policy.go` | `ActionRestore`: owner or admin, no lock check. |
| Ports | `internal/ports/repository.go`, `clock.go` | `MockRepository`, `ListQuery`, `Position`, `Clock`. |
| Admin service | `internal/application/admin/service.go` | Use cases; write mutex; visibility rules; registration checks. |
| List requests | `internal/application/admin/list.go` | `ListRequest` validation, defaults, `Page`. |
| Cursor codec | `internal/application/admin/cursor.go` | HMAC-signed keyset cursor bound to the filters. |
| Application errors | `internal/application/admin/errors.go` | `ErrInvalidQuery`, `QueryError{Param, Reason}`. |
| In-memory repository | `internal/adapters/outbound/storage/memory/repository.go` | `map[mock.ID]*mock.Mock` behind a `sync.RWMutex`; filtered, ordered listing; all-or-nothing `Save`. |
| System clock | `internal/adapters/outbound/clock/clock.go` | `System{}` returning `time.Now().UTC()`. |
| Admin router | `internal/adapters/inbound/httpadmin/router.go` | `NewHandler`: middleware chain, route table, JSON `404` and `405`. |
| Mock handlers | `internal/adapters/inbound/httpadmin/mocks.go` | One handler per endpoint; status codes, `Location`. |
| Body decoding | `internal/adapters/inbound/httpadmin/decode.go` | Content type, `http.MaxBytesReader`, strict `encoding/json/v2` decoding, decode error mapping. |
| Representation | `internal/adapters/inbound/httpadmin/dto.go` | Wire types; `mock.Definition` from a request DTO; DTO from a `*mock.Mock`. |
| Security headers & access log | `internal/adapters/inbound/httpadmin/middleware.go` | The five security headers; one `slog` record per request. |
| Error writer | `internal/adapters/inbound/httpadmin/errors.go` (extended) | Adds `400`, `404`, `405`, `409`, `413`, `415` mappings and `error.fields` before the `500` fallback. |
| Server config | `internal/config/server.go` | `LoadServer(lookupEnv) (Server, error)`: address, body limit, `mock.Limits`, retention, defaults and validation. |
| Entrypoint | `cmd/mockserver/main.go`, `serve.go` | `run` wiring and exit codes; `serve` with graceful shutdown. |
| Layout doc | `CLAUDE.md` | Adds `internal/config`, `internal/ports` and `storage/memory` to the architecture layout. |

## Data Model

### `mock.Mock` additions (ADR-001)

New private fields: `deletedAt time.Time` (zero means not deleted), `deletedBy OwnerID`, `purgeAt time.Time`.

```go
type Deletion struct {
    At      time.Time
    By      OwnerID
    PurgeAt time.Time
}

func (m *Mock) MarkDeleted(by OwnerID, now time.Time, retention time.Duration) *Mock // copy; At=now, PurgeAt=now+retention; updatedAt unchanged
func (m *Mock) Restored() *Mock                                                    // copy with the deletion cleared; every other field unchanged
func (m *Mock) Deletion() (Deletion, bool)
func (m *Mock) IsDeleted() bool
func (m *Mock) IsActive(now time.Time) bool     // !IsDeleted() && (no TTL || now < expiresAt)
func (m *Mock) IsRestorable(now time.Time) bool // IsDeleted() && now < PurgeAt && (no TTL || now < expiresAt)
```

Because `CheckRegistration` and `Select` already skip mocks that are not active, deleted mocks are ignored by registration checks (FR-019) and by Data Plane matching (functional constraint for `mock-engine`) without further changes. `Replace` and `WithLocked` are only called on active mocks, so they never see a deletion.

### Ports

```go
type Clock interface{ Now() time.Time }

type Position struct {
    CreatedAt time.Time
    ID        mock.ID
}

type ListQuery struct {
    Namespace  *mock.Namespace
    Method     *mock.Method
    Path       *string        // normalized template, compared with PathTemplate.String()
    StatusCode *int
    Owner      *mock.OwnerID
    Locked     *bool
    Deleted    bool           // false: m.IsActive(Now); true: m.IsRestorable(Now)
    Now        time.Time
    After      *Position      // strictly after, in (CreatedAt, ID) order
    Limit      int            // 0 means no limit
}

type MockRepository interface {
    Get(ctx context.Context, id mock.ID) (*mock.Mock, error)          // any state; *mock.NotFoundError when no record
    FindByShape(ctx context.Context, ns mock.Namespace, method mock.Method, shape string) ([]*mock.Mock, error) // any state
    List(ctx context.Context, q ListQuery) ([]*mock.Mock, error)      // filtered, visible per Deleted, ordered by (CreatedAt, ID)
    Save(ctx context.Context, ms ...*mock.Mock) error                 // insert or replace by ID, all or nothing
}
```

Adapters decide visibility only through the domain methods `IsActive` and `IsRestorable`, so the rules live in one place.

### In-memory repository (ADR-004)

`map[mock.ID]*mock.Mock` guarded by a `sync.RWMutex`. `Save` replaces the given entries under the write lock, so a reader sees all of them or none. `List` filters under the read lock, sorts the matches by `(CreatedAt, ID)` and applies `After` and `Limit`. `FindByShape` scans for equal namespace, method and `Path().Shape()`. Nothing is ever removed; expired and purged-by-time mocks stay in memory until `embedded-storage` brings the background purge.

### Cursor (ADR-007)

Payload (60 bytes): `CreatedAt` as Unix nanoseconds (8 bytes, big-endian), `ID` (36 bytes), and the first 16 bytes of `SHA-256` over the canonical filter string (`namespace\x1fmethod\x1fpath\x1fstatus_code\x1fowner\x1flocked\x1fdeleted`, absent filters empty). Token: `base64.RawURLEncoding(payload ‖ HMAC-SHA256(key, payload)[:16])`. The 32-byte key comes from `crypto/rand` at startup. Decoding fails with `QueryError{Param: "cursor"}` when the length, the MAC (`hmac.Equal`) or the filter digest do not match.

### Configuration

| Variable | Default | Field |
|---|---|---|
| `MOCKSERVER_ADMIN_ADDR` | `127.0.0.1:8081` | `Server.AdminAddr` |
| `MOCKSERVER_ADMIN_MAX_BODY_BYTES` | `262144` | `Server.MaxBodyBytes` |
| `MOCKSERVER_MAX_DELAY_MS` | `30000` | `Limits.MaxDelayMs` |
| `MOCKSERVER_MAX_TTL_SECONDS` | `86400` | `Limits.MaxTTLSeconds` |
| `MOCKSERVER_MAX_TEMPLATE_BYTES` | `65536` | `Limits.MaxTemplateBytes` |
| `MOCKSERVER_MAX_CRITERIA` | `16` | `Limits.MaxCriteria` |
| `MOCKSERVER_MAX_RESPONSE_HEADERS` | `32` | `Limits.MaxResponseHeaders` |
| `MOCKSERVER_DELETED_RETENTION_SECONDS` | `86400` | `Server.Retention` |

An empty value counts as unset. Numeric values are parsed with `strconv.ParseInt(v, 10, 64)` and must be > 0. `MaxBodyBytes < MaxTemplateBytes` is an error naming both variables. Errors name the variable but quote its value only for numeric settings; the API key variables keep their own loader (`admin-auth` ADR-001).

## Interfaces / APIs

### HTTP routes

| Method and pattern | Handler | Success |
|---|---|---|
| `POST /admin/v1/mocks` | create | `201`, `Location: /admin/v1/mocks/<id>`, mock |
| `GET /admin/v1/mocks` | list | `200`, `{"mocks":[...],"next_cursor":"..."}` (`next_cursor` omitted on the last page) |
| `DELETE /admin/v1/mocks?namespace=<ns>[&owner=<id>]` | bulk delete | `200`, `{"deleted":[ids],"skipped":[{"mock_id","reason"}]}` |
| `GET /admin/v1/mocks/{id}` | get | `200`, mock |
| `PUT /admin/v1/mocks/{id}` | update | `200`, mock |
| `DELETE /admin/v1/mocks/{id}` | delete | `204`, no body |
| `POST /admin/v1/mocks/{id}/lock` | lock | `200`, mock |
| `POST /admin/v1/mocks/{id}/unlock` | unlock | `200`, mock |
| `POST /admin/v1/mocks/{id}/restore` | restore | `200`, mock |

`GET` patterns also serve `HEAD` (ServeMux behaviour). Each path also has a method-less pattern that answers `405` with `Allow` (ADR-006), and `/` answers `404 not_found`.

List query parameters: `namespace`, `method`, `path`, `status_code`, `owner`, `locked` (`true`/`false`), `deleted` (`true`/`false`, default `false`), `limit` (1–500, default 50), `cursor`. Any other parameter, or any parameter given twice, is `invalid_query`.

### Wire representation (ADR-009)

The request DTO decodes the functional spec's FR-007 table with `json.Unmarshal(body, &dto, json.RejectUnknownMembers(true))`. Read-only fields are declared as `jsontext.Value` and discarded, so any value is accepted. `response.body` is a `jsontext.Value`: absent or `null` means no body; otherwise it is compacted and becomes `BodyJSON`. `response.body_text` (`*string`) becomes `BodyText`. Both present → `invalid_mock` naming `body`. `match.headers` and `match.query` are `map[string]string` (the domain sorts them; duplicate names are rejected by `jsontext`). Response headers are `[]{name,value}`.

The response DTO writes timestamps with `time.RFC3339Nano` in UTC, `expires_at`, `deleted_at`, `deleted_by` and `purge_at` as `null` when unset, `response.body` as the stored bytes (`jsontext.Value`), and `response.body_text` only for text bodies. Empty `mocks`, `deleted` and `skipped` lists are encoded as `[]`: `encoding/json/v2` marshals nil slices as `[]` by default, and the service also returns non-nil slices. Unknown members are detected with `errors.Is(err, json.ErrUnknownName)`.

### Application API

```go
type Config struct {
    Limits    mock.Limits
    Retention time.Duration
    CursorKey []byte // 32 bytes
}

func NewService(repo ports.MockRepository, clock ports.Clock, ids io.Reader, cfg Config) *Service

func (s *Service) CreateMock(ctx context.Context, who auth.Identity, def mock.Definition) (*mock.Mock, error)
func (s *Service) GetMock(ctx context.Context, who auth.Identity, id string) (*mock.Mock, error)
func (s *Service) UpdateMock(ctx context.Context, who auth.Identity, id string, def mock.Definition) (*mock.Mock, error)
func (s *Service) DeleteMock(ctx context.Context, who auth.Identity, id string) error
func (s *Service) SetLocked(ctx context.Context, who auth.Identity, id string, locked bool) (*mock.Mock, error)
func (s *Service) RestoreMock(ctx context.Context, who auth.Identity, id string) (*mock.Mock, error)
func (s *Service) ListMocks(ctx context.Context, who auth.Identity, req ListRequest) (Page, error)
func (s *Service) BulkDelete(ctx context.Context, who auth.Identity, namespace string, owner *string) (BulkResult, error)

type ListRequest struct {
    Namespace, Method, Path, StatusCode, Owner, Locked, Deleted, Limit, Cursor *string // raw values; nil when absent
}
type Page struct {
    Mocks      []*mock.Mock // non-nil
    NextCursor string       // empty on the last page
}
type BulkResult struct {
    Deleted []mock.ID      // non-nil
    Skipped []auth.Skipped // non-nil
}
```

IDs arrive as raw strings; a value that `mock.ParseID` rejects is reported as `NotFoundError` with that value (AC-030).

Use case steps (writes hold `s.mu` from the first read to the save, ADR-003; every step checks `ctx.Err()` before saving):

- **Create:** `now`; `NewID(ids)`; `mock.New(id, who.OwnerID(), def, now, limits)`; `CheckRegistration` against `FindByShape`; `Save`.
- **Update:** `Get`; not `IsActive` → not found; `Authorize(ActionUpdate)`; `Replace`; `CheckRegistration` against `FindByShape` of the new shape; `Save`. Authorization precedes validation (AC-034).
- **Delete:** `Get`; not `IsActive` → not found; `Authorize(ActionDelete)`; `Save(m.MarkDeleted(who.OwnerID(), now, retention))`.
- **Lock / unlock:** `Get`; not `IsActive` → not found; `Authorize(ActionLock|ActionUnlock)`; `Save(m.WithLocked(v))`.
- **Restore:** `Get`; not `IsRestorable` → not found; `Authorize(ActionRestore)`; `r := m.Restored()`; `CheckRegistration(r, FindByShape(...))`; `Save(r)`.
- **List:** validate `ListRequest` with the domain parsers (`ParseNamespace`, `ParseMethod`, `ParsePath`, `auth.ParseIdentityID`) and `strconv`; decode the cursor; `repo.List` with `Limit+1`; the extra item, if any, yields `NextCursor` from the last returned mock.
- **Bulk delete:** validate `namespace` (required) and `owner`; `List` active mocks of the namespace and owner; `auth.PartitionDeletion`; `Save` every deletable mock marked deleted in one call.

### Contracts with other features

- `mock-engine` reads active mocks only through `IsActive`, which already excludes deleted mocks, and adds a `MockIndex` port that `Service` updates after each successful `Save` (ADR-010).
- `embedded-storage` implements `ports.MockRepository`, persists the deletion fields through its snapshot type, and purges mocks that are expired or past `PurgeAt`.

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | Entrypoint, Server config | Exit code 1 on configuration or bind errors. |
| FR-002 | Server config, Admin service | Limits flow into `mock.Limits` and `http.MaxBytesReader`. |
| FR-003 | Entrypoint | `signal.NotifyContext` and `http.Server.Shutdown` with a 10 s timeout. |
| FR-004 | Admin router | `RequireAuth` wraps the whole mux, including `404` and `405`. |
| FR-005 | Mock handlers, Admin service, Representation | |
| FR-006 | Body decoding | |
| FR-007 | Representation | |
| FR-008 | Mock handlers, Admin service | |
| FR-009 | Mock handlers, Admin service | |
| FR-010 | Mock handlers, Admin service, Mock lifecycle | |
| FR-011 | Mock handlers, Admin service | |
| FR-012 | Mock handlers, List requests, In-memory repository | |
| FR-013 | List requests, Cursor codec, In-memory repository | |
| FR-014 | Mock handlers, Admin service, Representation | |
| FR-015 | Error writer, Application errors, Not-found error | |
| FR-016 | Security headers & access log | |
| FR-017 | Admin service, In-memory repository | Write mutex and all-or-nothing `Save`. |
| FR-018 | Mock handlers, Admin service, Mock lifecycle, Restore action | |
| FR-019 | Mock lifecycle, Admin service | Via `IsActive` in `CheckRegistration`. |
| FR-020 | Mock lifecycle, In-memory repository | Via `IsRestorable`. |
| NFR-001 | Admin service, In-memory repository | Benchmark. |
| NFR-002 | Admin service, In-memory repository | Benchmark. |
| NFR-003 | Admin router, Mock handlers, In-memory repository | Parallel benchmark. |

## Error Handling

| Error (`errors.Is` / `errors.As`) | Raised by | Status | Code | `mock_id` / extras |
|---|---|---|---|---|
| `auth.ErrUnauthenticated` | `RequireAuth` | 401 | `unauthenticated` | fixed body (`admin-auth`) |
| `auth.ErrForbidden` | `Service` via `Authorize` | 403 | `forbidden` | mock ID |
| `auth.ErrMockLocked` | `Service` via `Authorize` | 423 | `mock_locked` | mock ID |
| `mock.ErrMockNotFound` (`*NotFoundError`) | `Service` | 404 | `mock_not_found` | requested ID, truncated to 64 bytes |
| `mock.ErrMockAlreadyExists` (`*ConflictError`) | `Service` | 409 | `mock_duplicate` | conflicting ID |
| `mock.ErrMockAmbiguous` (`*ConflictError`) | `Service` | 409 | `mock_ambiguous` | conflicting ID |
| `mock.ErrInvalidMock` (`*ValidationError`) | `Service`, DTO mapping | 400 | `invalid_mock` | `fields: [{field, message}]` |
| `admin.ErrInvalidQuery` (`*QueryError`) | `Service` | 400 | `invalid_query` | parameter named in `message` |
| `errMalformedRequest` | Body decoding | 400 | `malformed_request` | JSON path of a type mismatch, if any |
| `errUnknownField` | Body decoding | 400 | `unknown_field` | field path, `/response/bdy` → `response.bdy` |
| `*http.MaxBytesError` | Body decoding | 413 | `request_too_large` | |
| `errUnsupportedMediaType` | Body decoding | 415 | `unsupported_media_type` | |
| `errRouteNotFound` | Router | 404 | `not_found` | |
| `errMethodNotAllowed` | Router | 405 | `method_not_allowed` | `Allow` header |
| anything else | any | 500 | `internal` | fixed body; the cause is logged at `ERROR` (`WARN` when the client went away) without request data |

Decoding order in a handler: content type → body limit → JSON syntax and duplicate names → unknown members → type mismatches → DTO-to-definition mapping. Only then does the service run, so request-shape errors (`400`, `413`, `415`) come before authorization, and domain validation comes after it.

Repository errors are wrapped with `%w` and become `500`. Context cancellation is returned as is; the client is gone, so the response is best-effort.

Logging: the access log records `method`, `path` (without query), `status`, `identity`, `duration_ms`. Request bodies, query strings and headers are never logged.

## Testing Strategy

Unit tests use hand-written fakes: a fake `Clock`, a deterministic ID reader, and a failing `MockRepository` where needed. Handler tests run the real `Service` and in-memory repository behind `httptest`. Integration tests (`//go:build integration`) build `cmd/mockserver` once in `TestMain` and run the binary with controlled environments.

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit, integration | `internal/config/server_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-002 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-003 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-004 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-005 | unit | `internal/config/server_test.go`, `internal/application/admin/service_test.go` |
| AC-006 | unit | `internal/application/admin/service_test.go` |
| AC-007 | unit, integration | `internal/config/server_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-008 | unit, integration | `internal/config/server_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-009 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-010 | unit | `cmd/mockserver/serve_test.go` |
| AC-011 | unit | `internal/adapters/inbound/httpadmin/router_test.go` |
| AC-012 | unit | `internal/adapters/inbound/httpadmin/router_test.go` |
| AC-013 | unit | `internal/adapters/inbound/httpadmin/router_test.go` |
| AC-014 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-015 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-016 | unit | `internal/application/admin/service_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-017 | unit | `internal/application/admin/service_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-018 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-019 | unit | `internal/adapters/inbound/httpadmin/decode_test.go` |
| AC-020 | unit | `internal/adapters/inbound/httpadmin/decode_test.go` |
| AC-021 | unit | `internal/adapters/inbound/httpadmin/decode_test.go` |
| AC-022 | unit | `internal/adapters/inbound/httpadmin/decode_test.go` |
| AC-023 | unit | `internal/adapters/inbound/httpadmin/decode_test.go` |
| AC-024 | unit | `internal/adapters/inbound/httpadmin/dto_test.go` |
| AC-025 | unit | `internal/adapters/inbound/httpadmin/dto_test.go` |
| AC-026 | unit | `internal/adapters/inbound/httpadmin/dto_test.go` |
| AC-027 | unit | `internal/adapters/inbound/httpadmin/dto_test.go` |
| AC-028 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-029 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-030 | unit | `internal/application/admin/service_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-031 | unit | `internal/application/admin/service_test.go` |
| AC-032 | unit | `internal/application/admin/service_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-033 | unit | `internal/application/admin/service_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-034 | unit | `internal/application/admin/service_test.go` |
| AC-035 | unit | `internal/application/admin/service_test.go` |
| AC-036 | unit | `internal/application/admin/service_test.go` |
| AC-037 | unit | `internal/application/admin/service_test.go` |
| AC-038 | unit | `internal/domain/mock/deletion_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-039 | unit | `internal/application/admin/service_test.go` |
| AC-040 | unit | `internal/application/admin/service_test.go` |
| AC-041 | unit | `internal/application/admin/service_test.go` |
| AC-042 | unit | `internal/application/admin/service_test.go` |
| AC-043 | unit | `internal/application/admin/service_test.go` |
| AC-044 | unit | `internal/application/admin/service_test.go` |
| AC-045 | unit | `internal/application/admin/service_test.go` |
| AC-046 | unit | `internal/application/admin/service_test.go` |
| AC-047 | unit | `internal/application/admin/list_test.go` |
| AC-048 | unit | `internal/application/admin/list_test.go` |
| AC-049 | unit | `internal/application/admin/list_test.go` |
| AC-050 | unit | `internal/application/admin/list_test.go` |
| AC-051 | unit | `internal/adapters/outbound/storage/memory/repository_test.go` |
| AC-052 | unit | `internal/application/admin/list_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-053 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-054 | unit | `internal/application/admin/list_test.go` |
| AC-055 | unit | `internal/application/admin/list_test.go` |
| AC-056 | unit | `internal/application/admin/cursor_test.go` |
| AC-057 | unit | `internal/application/admin/cursor_test.go` |
| AC-058 | unit | `internal/application/admin/service_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-059 | unit | `internal/application/admin/service_test.go` |
| AC-060 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-061 | unit | `internal/application/admin/service_test.go` |
| AC-062 | unit | `internal/adapters/inbound/httpadmin/errors_test.go` |
| AC-063 | unit | `internal/adapters/inbound/httpadmin/errors_test.go` |
| AC-064 | unit | `internal/adapters/inbound/httpadmin/middleware_test.go` |
| AC-065 | unit, integration | `internal/application/admin/service_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-066 | unit | `internal/application/admin/service_test.go` |
| AC-067 | unit | `internal/application/admin/service_test.go` |
| AC-068 | unit | `internal/application/admin/list_test.go` |
| AC-069 | unit | `internal/application/admin/service_test.go` |
| AC-070 | unit | `internal/domain/mock/deletion_test.go`, `internal/application/admin/service_test.go` |
| AC-071 | unit | `internal/domain/auth/policy_test.go`, `internal/application/admin/service_test.go` |
| AC-072 | unit | `internal/application/admin/service_test.go` |
| AC-073 | unit | `internal/domain/mock/deletion_test.go`, `internal/application/admin/service_test.go` |
| AC-074 | unit | `internal/application/admin/service_test.go` |
| AC-075 | unit | `internal/application/admin/service_test.go` |
| AC-076 | unit | `internal/domain/mock/deletion_test.go`, `internal/application/admin/service_test.go` |
| AC-077 | unit | `internal/domain/mock/deletion_test.go` |

NFR-001 and NFR-002 are benchmarks in `internal/adapters/outbound/storage/memory/service_bench_test.go` (external test package, so they measure the service over the real repository) with 10,000 preloaded mocks, reporting p99; NFR-003 is a benchmark in `internal/adapters/inbound/httpadmin/mocks_bench_test.go` that runs 50 concurrent clients through the full handler chain and reports requests per second. The integration suite also runs one full flow against the binary: create → get → lock → delete (`423`) → unlock → delete → list `deleted=true` → restore → bulk delete.

## Decisions

### ADR-001: Logical deletion lives in `mock.Mock`
- **Context:** FR-010 and FR-018–FR-020 add a deleted state. Registration checks (FR-019) and Data Plane matching must ignore deleted mocks, and both already rely on `IsActive`.
- **Decision:** Add `deletedAt`, `deletedBy` and `purgeAt` to the immutable `Mock`, with `MarkDeleted`, `Restored`, `Deletion`, `IsDeleted` and `IsRestorable`, and make `IsActive` return false for a deleted mock. This is an addition to the `mock-domain` package, in the same way `admin-auth` added `WithLocked`.
- **Consequences:** `CheckRegistration` and `Select` ignore deleted mocks with no further change, and `mock-engine` cannot forget to. `IsActive` now means "not expired and not deleted"; existing `mock-domain` tests still hold because they never delete. `embedded-storage` must persist the three fields.

### ADR-002: Restore authorized by a new `auth.ActionRestore`
- **Context:** FR-018 lets only the owner or an admin restore. `auth.Authorize` has no matching action, and reusing `ActionUnlock` would hide intent.
- **Decision:** Add `ActionRestore` to `internal/domain/auth/policy.go`: the ownership check applies, the lock check does not (a deleted mock is always unlocked, because a locked mock cannot be deleted).
- **Consequences:** One more case in `Authorize` and its tests; the policy stays the single place for authorization.

### ADR-003: Serialize Admin writes with a mutex in the service
- **Context:** Create, update and restore read the existing mocks, check duplicates and ambiguity, and then save. Two concurrent creates with the same signature must not both pass (AC-067). The MVP runs one instance per storage backend (brief §3.3).
- **Decision:** `Service` holds a `sync.Mutex` across the read-check-save sequence of every write use case. Reads take no service lock and rely on the repository's own concurrency safety.
- **Consequences:** Writes are linearizable and the rule stays in one place. Write throughput is limited to one at a time, which NFR-001 (p99 < 5 ms) allows. Phase 2 (several instances on one MongoDB) needs uniqueness enforced in storage; this is recorded as a risk.

### ADR-004: In-memory repository until `embedded-storage`
- **Context:** The brief orders `embedded-storage` after `admin-api`, and the user chose volatile storage for this feature.
- **Decision:** `internal/adapters/outbound/storage/memory` implements `ports.MockRepository` with a map and a `sync.RWMutex`. Listing sorts the filtered matches on each call. Nothing is purged.
- **Consequences:** The server is usable end to end now; mocks are lost on restart. Memory grows with expired and deleted mocks until the process restarts or `embedded-storage` adds the purge. Sorting per call is O(n log n), well within NFR-002 at 10,000 mocks.

### ADR-005: Strict request decoding with `encoding/json/v2`
- **Context:** AC-022 requires the full path of an unknown field, and duplicate JSON member names would let a body say two things at once. `encoding/json` (v1) reports neither the path nor duplicates.
- **Decision:** Decode request bodies with `encoding/json/v2` and `json.RejectUnknownMembers(true)`. `SemanticError.JSONPointer` gives the path; `jsontext` rejects duplicate names and trailing data by default. It is part of the Go 1.27 standard library, so no dependency ADR is needed. The existing error writer keeps `encoding/json` (v1), which is enough for its fixed shapes.
- **Consequences:** Precise, strict decoding with no hand-written parser. Two JSON packages coexist in `httpadmin`; the response DTOs use v2 so that `jsontext.Value` round-trips the stored body verbatim.

### ADR-006: `ServeMux` method patterns with method-less fallbacks
- **Context:** FR-004 requires JSON `404` and `405` bodies, `405` with `Allow`, and authentication before routing. `ServeMux` produces plain-text `404`/`405` on its own.
- **Decision:** Register each route with its methods (`GET /admin/v1/mocks/{id}`) plus a method-less pattern for the same path that writes `405 method_not_allowed` with a fixed `Allow` value, and a `/` pattern that writes `404 not_found`. Method patterns are more specific and win. The chain is `securityHeaders → accessLog → RequireAuth → recordIdentity → mux`; `recordIdentity` copies the authenticated identity into the access log record, which sits outside `RequireAuth`.
- **Consequences:** Standard library routing with full control over error bodies; security headers reach every response, `401` included (AC-064). `ServeMux` path cleaning (`301` for `//x`) only happens after authentication.

### ADR-007: HMAC-signed keyset cursor
- **Context:** Pagination must be stable under concurrent writes (AC-055) and reject cursors the server did not issue or that were issued for other filters (AC-056, AC-057).
- **Decision:** Keyset pagination on `(CreatedAt, ID)`. The cursor carries that position and a digest of the filters, authenticated with HMAC-SHA256 under a random 32-byte key generated at startup.
- **Consequences:** Forged or reused cursors are rejected exactly. Cursors do not survive a restart, which is harmless while storage is volatile and acceptable later (clients restart the listing). A restored mock keeps its `CreatedAt` and may land behind an in-progress cursor, which FR-013 allows because it did not exist for the whole iteration.

### ADR-008: Environment configuration and a testable `run`
- **Context:** FR-001–FR-003 need observable startup failures, a default bind address and graceful shutdown, and the existing key loader already takes injected `lookupEnv`/`readFile`.
- **Decision:** `config.LoadServer(lookupEnv)` reads the `MOCKSERVER_*` variables of the Data Model. `main` only calls `os.Exit(run(ctx, lookupEnv, readFile, stderr))`. `run` returns `1` on configuration or bind errors and `0` after shutdown; `serve(ctx, ln, handler)` owns `http.Server` (`ReadHeaderTimeout` 5 s, `ReadTimeout` 30 s, `WriteTimeout` 30 s, `IdleTimeout` 60 s) and calls `Shutdown` with a 10 s timeout when `ctx` ends. The bound address is logged at startup so tests can use port `0`.
- **Consequences:** Startup and shutdown are testable in-process and through the binary. No flags or config file, as the functional spec states.

### ADR-009: Wire mapping keeps authorization before domain validation
- **Context:** AC-034 requires `403` for a forbidden update even when the definition is invalid, while malformed bodies must be rejected before applying them (FR-006).
- **Decision:** The adapter rejects only request-shape problems (content type, size, JSON syntax, duplicate or unknown members, JSON type mismatches → `malformed_request`) and the `body`/`body_text` conflict. Every other check is domain validation, run by the service after `Authorize`. Read-only fields are decoded as `jsontext.Value` and dropped, and `null` means absent for optional fields.
- **Consequences:** A forbidden caller learns nothing from domain validation. A JSON type mismatch is a `400 malformed_request` for every caller, which does not leak mock data.

### ADR-010: No routing index in this feature
- **Context:** CLAUDE.md requires a write to be acknowledged only after it is persisted and the index reflects it, but the routing index belongs to `mock-engine`.
- **Decision:** This feature acknowledges after `Save` returns; the in-memory repository gives read-your-writes. `mock-engine` will add a `MockIndex` port that `Service` updates inside the write mutex after a successful `Save`, and only then acknowledges.
- **Consequences:** FR-017 holds now; the index hook is a known extension point of `Service` rather than a rewrite.

## Risks

- **Unbounded memory without purge:** a long-running server with CI suites that create and delete mocks keeps every expired and deleted mock in memory. Mitigation: retention and TTL caps bound the useful set; `embedded-storage` adds the purge (BACKLOG); the README notes restarting long-lived local servers.
- **Single-instance write serialization:** the service mutex does not protect several instances sharing storage. Mitigation: Phase 2 must add storage-level uniqueness before enabling multi-instance; recorded for the MongoDB adapter.
- **`encoding/json/v2` maturity:** new in the standard library. Mitigation: the decoding tests (AC-019–AC-027) pin the exact error mapping, so a behaviour change in a Go update shows up as a failing test.
- **Default port in tests:** AC-001 binds `127.0.0.1:8081`, which may be busy on a developer machine. Mitigation: the integration test skips with a clear message when the port is in use; the default itself is also covered by a unit test.
- **Echoing invalid IDs:** `404` bodies name the requested ID (AC-030). Mitigation: the value is JSON-escaped and truncated to 64 bytes.
