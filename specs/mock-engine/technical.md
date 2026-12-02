---
id: mock-engine
title: Mock Engine
status: draft
version: 1
language: go
functional_hash: "sha256:0b30bbdd2b1bf0023c7acad530c0598e2824a7a51bebdf97e63f33395a900c7a"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Mock Engine: Technical Specification

## Overview

This feature adds the Data Plane to the running server built by `admin-api`:

- An in-memory **routing index** (`internal/adapters/outbound/index`): one immutable segment trie per namespace and method, swapped atomically, so reads take no lock. It returns candidate mocks; the domain's `mock.Select` still picks the winner.
- An **engine** application package (`internal/application/engine`) that resolves a request, renders the winning response and waits its delay. It knows nothing about HTTP, so the Phase 3 adapters can reuse it.
- A **Data Plane HTTP adapter** (`internal/adapters/inbound/httpmock`) that turns requests into engine calls, serves the reserved `/_mockserver` endpoints and writes engine responses.
- `admin.Service` updates the index inside its write mutex after every successful save (admin-api/ADR-010), and `cmd/mockserver` loads the index, starts the second listener and shuts both down together.
- `mock.ParsePath` rejects the reserved prefix (FR-012).

Everything uses the standard library only.

## Architecture

Layers, each depending only on the ones before it:

`domain → ports → application → outbound adapter → inbound adapter → config → entrypoint`

- **domain:** `internal/domain/mock`, one addition: the reserved-prefix rule in `ParsePath`. Standard library only.
- **ports:** `internal/ports` gains `MockIndex`, `Sleeper` and `Random`. It imports `internal/domain/mock` only.
- **application:** `internal/application/engine` (new) resolves, renders and waits; `internal/application/admin` calls `MockIndex.Apply` after each save. Neither imports `net/http` or an adapter.
- **outbound adapter:** `internal/adapters/outbound/index` (new) implements `ports.MockIndex`; `internal/adapters/outbound/clock` gains the `Sleeper` and `Random` implementations.
- **inbound adapter:** `internal/adapters/inbound/httpmock` (new) serves the Data Plane. It depends on the engine through a consumer-side interface and never imports `httpadmin`.
- **config:** `internal/config` gains the Data Plane address and the no-match status.
- **entrypoint:** `cmd/mockserver` wires the index, the engine and the second listener, and coordinates readiness and shutdown.

Request flow on the Data Plane:

`TCP → http.Server → httpmock.accessLog → httpmock.Handler: reserved prefix? → health/readiness | namespace header → path segments → engine.Resolve (MockIndex.Candidates → mock.Select at Clock.Now) → engine.Render → write deadline → engine.Wait (Sleeper) → write response | engine error response`

Write flow on the Control Plane (unchanged up to the save):

`admin.Service (write mutex) → MockRepository.Save → MockIndex.Apply → acknowledge`

## Components

| Component | Package | Responsibility | Depends on |
|---|---|---|---|
| Reserved-prefix rule | `internal/domain/mock` (`path.go`) | `ParsePath` rejects a path whose first normalized segment is `_mockserver`; exposes `ReservedPrefix` and `IsReservedSegment`. | — |
| Index ports | `internal/ports` (`index.go`, `delay.go`) | Declare `MockIndex`, `Sleeper` and `Random`. | `domain/mock` |
| `engine.Service` | `internal/application/engine` | `Resolve`, `Render`, `DelayFor`, `Wait`; combines path parameters and request attributes into `template.Values`. | ports, `domain/mock`, `domain/template` |
| `engine.RebuildIndex` | `internal/application/engine` | Loads every active mock from the repository into the index at startup. | `ports.MockRepository`, `ports.MockIndex` |
| `admin.Service` change | `internal/application/admin` | Takes a `ports.MockIndex`; `save` calls `Apply` with the saved mocks after `Save` succeeds, inside the write mutex. | ports |
| Routing index | `internal/adapters/outbound/index` | Copy-on-write segment tries keyed by namespace and method, read lock-free through `atomic.Pointer`. | `domain/mock` |
| Sleeper, Random | `internal/adapters/outbound/clock` | `Sleeper` waits with `time.NewTimer` and `select` on `ctx.Done()`; `Random` calls `math/rand/v2.Int64N`. | — |
| `httpmock.Handler` | `internal/adapters/inbound/httpmock` | Reserved endpoints, namespace selection, path decoding, request attributes, response writing, engine error responses. | engine (through an interface), `domain/mock` |
| `httpmock.Readiness` | `internal/adapters/inbound/httpmock` | Atomic ready flag read by `/_mockserver/readyz`. | — |
| `httpmock.accessLog` | `internal/adapters/inbound/httpmock` | One structured log record per request. | `log/slog` |
| Config additions | `internal/config` (`server.go`) | `DataAddr`, `NoMatchStatus`, their validation and the address clash check. | — |
| Wiring | `cmd/mockserver` | Build the index, rebuild it, create both services and handlers, bind both listeners, set readiness, serve and shut down both. | everything above |

## Data Model

### Routing index

```go
type key struct {
    ns     mock.Namespace
    method mock.Method
}

type node struct {
    static map[string]*node // child per static segment text
    param  *node            // child for any parameter segment
    mocks  []*mock.Mock     // mocks whose path ends at this node
}

type snapshot struct {
    tries map[key]*node // immutable once published
}

type Index struct {
    current atomic.Pointer[snapshot] // read lock-free by Candidates

    mu    sync.Mutex                         // serializes Apply
    byKey map[key]map[mock.ID]*mock.Mock     // writer-side source of truth
    keyOf map[mock.ID]key                    // where each indexed mock lives
}
```

- Invariant: a published snapshot is never modified. `Apply` builds new tries for the affected keys, copies the outer map, and publishes the new snapshot with one `Store`.
- A mock is indexed when it is not deleted (`!IsDeleted()`). Expired mocks stay indexed until a later write or a purge removes them; `mock.Select` skips them at request time (FR-005).
- When an update moves a mock to another namespace or method, `keyOf` gives its old key, which is rebuilt too.
- Trie nodes hold the `*mock.Mock` values of the repository; mocks are immutable (mock-domain/ADR-003), so sharing them is safe.

### Engine values

```go
type Match struct {
    Mock   *mock.Mock
    Params mock.Params
}
```

`engine` combines `Match.Params` with the adapter's `mock.RequestAttributes` into a value that implements `template.Values` (`PathParam` from the parameters, `FirstQuery` and `FirstHeader` from the attributes).

### Configuration

| Variable | Field | Default | Rule |
|---|---|---|---|
| `MOCKSERVER_DATA_ADDR` | `Server.DataAddr` | `127.0.0.1:8080` | A valid `host:port`, as for `MOCKSERVER_ADMIN_ADDR`. Must differ from the Admin address unless either port is `0`. |
| `MOCKSERVER_NO_MATCH_STATUS` | `Server.NoMatchStatus` | `404` | A base-10 integer from 400 to 599. |

Every problem is reported with the other configuration problems, naming the variable (admin-api/FR-002 behavior).

### Engine response bodies

```json
{"error":{"code":"no_mock_matched","message":"no mock matches POST /orders in namespace suite-a","method":"POST","path":"/orders","namespace":"suite-a"}}
{"error":{"code":"render_failed","message":"render failed: body: query.q is missing","mock_id":"…"}}
{"error":{"code":"invalid_namespace","message":"X-Mock-Namespace must be 1 to 63 characters …"}}
{"status":"ok"}  {"status":"ready"}  {"status":"not_ready"}
```

The error envelope has the same shape as the `admin-auth` error body (admin-auth/ADR-005).

## Interfaces / APIs

### Domain (`internal/domain/mock`)

```go
// ReservedPrefix is the path prefix of server endpoints (mock-engine FR-012).
const ReservedPrefix = "/_mockserver"

// IsReservedSegment reports whether the first normalized path segment,
// percent-decoded, puts a path under ReservedPrefix.
func IsReservedSegment(first string) bool
```

`ParsePath` returns a `path` `FieldError` ("is reserved for server endpoints: /_mockserver") when the first normalized segment is `_mockserver`. Other path errors keep precedence as today (one path error, mock-domain behavior).

A static body is served without a copy, so its headers are rendered on their own:

```go
// RenderHeaders renders only the response headers of a response whose body
// is static (StaticBody reports true). The static body still counts against
// maxRendered, after the headers, exactly as in Render, and failures are the
// ones Render reports. On a templated body it fails with ErrNotStatic.
func (r Response) RenderHeaders(v template.Values, maxRendered int) ([]Header, error)

// ErrNotStatic reports a RenderHeaders call on a templated body: a caller bug.
var ErrNotStatic = errors.New("response body is not static")
```

`engine.Service.Render` calls `RenderHeaders` for a static body and `Render` otherwise, so both paths share one size budget (FR-007, response-templating/NFR-002).

### Ports (`internal/ports`)

```go
// MockIndex is the in-memory routing index of the Data Plane. Both methods
// are in-memory, never block and cannot fail, so they take no context
// (ADR-003). Implementations are safe for concurrent use.
type MockIndex interface {
    // Apply indexes each mock that is not deleted and removes each deleted
    // one, replacing any earlier version with the same ID. Readers see all of
    // one call's changes or none.
    Apply(ms ...*mock.Mock)
    // Candidates appends to dst every indexed mock of the namespace and
    // method whose path shape can match segments, and returns dst.
    Candidates(ns mock.Namespace, method mock.Method, segments []string, dst []*mock.Mock) []*mock.Mock
}

// Sleeper waits for a duration. It returns ctx.Err() when ctx ends first.
type Sleeper interface {
    Sleep(ctx context.Context, d time.Duration) error
}

// Random draws random numbers. Implementations are safe for concurrent use.
type Random interface {
    // Int64N returns a uniform value in [0, n); n must be positive.
    Int64N(n int64) int64
}
```

### Application (`internal/application/engine`)

```go
type Config struct {
    MaxRenderedBytes int // config.Server.MaxRenderedBytes
}

func NewService(idx ports.MockIndex, clock ports.Clock, sleeper ports.Sleeper, rnd ports.Random, cfg Config) *Service

// Resolve returns the winning mock for req at Clock.Now, or ok=false. It
// returns only ctx.Err().
func (s *Service) Resolve(ctx context.Context, req mock.Request) (Match, bool, error)

// Render renders m's response for the request attributes, reusing buf for
// the body. A failure is a *template.RenderError.
func (s *Service) Render(m Match, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error)

// DelayFor draws m's delay: 0, the fixed delay, or min + Int64N(max-min+1)
// milliseconds for a range.
func (s *Service) DelayFor(m Match) time.Duration

// Wait waits d through the Sleeper; 0 returns at once.
func (s *Service) Wait(ctx context.Context, d time.Duration) error

// RebuildIndex applies every active mock of repo, at now, to idx.
func RebuildIndex(ctx context.Context, repo ports.MockRepository, idx ports.MockIndex, now time.Time) error
```

### Application (`internal/application/admin`)

`admin.NewService(repo, index, clock, ids, cfg)` takes the index as its second argument. `save` calls `index.Apply(ms...)` after `repo.Save` returns nil and before the use case returns; a failed save leaves the index untouched (FR-011, AC-043).

### Inbound adapter (`internal/adapters/inbound/httpmock`)

```go
type Options struct {
    NoMatchStatus int          // config.Server.NoMatchStatus
    Logger        *slog.Logger // nil discards
    Readiness     *Readiness
}

func NewHandler(engine Engine, opts Options) http.Handler

type Readiness struct{ /* atomic.Bool */ }
func (r *Readiness) Set(ready bool)
func (r *Readiness) Ready() bool
```

`Engine` is the consumer-side interface over `*engine.Service` (`Resolve`, `Render`, `DelayFor`, `Wait`).

```go
// ErrServerShutdown is the cancellation cause cmd/mockserver gives the
// request contexts when the shutdown budget runs out (ADR-007).
var ErrServerShutdown = errors.New("httpmock: server shutting down")
```

Request handling, in order:

1. Split `r.URL.EscapedPath()` with `mock.NormalizeRequestPath` and percent-decode each segment with `url.PathUnescape`, so `%2F` stays inside its segment (FR-004, mock-domain/ADR-008). The server already rejects malformed escapes with `400`.
2. Namespace prefix (FR-016, ADR-011): when the first decoded segment is `_mockserver` and the second is `ns`, the third decoded segment, if any, is the prefix name, and the request continues from step 3 with the remaining segments as its path and `"/" + strings.Join(escaped[3:], "/")` as its display path (`/` when nothing follows), so matching, templates, the no-match body and the access log all see the path without the prefix. The prefix is recognized once: a rest that starts with `_mockserver` is matched as a mock path and finds none (AC-063). Otherwise, if the first decoded segment is reserved: `GET /_mockserver/healthz` → `200 {"status":"ok"}`; `GET /_mockserver/readyz` → `200 {"status":"ready"}` or `503 {"status":"not_ready"}`; another method on either → `405 method_not_allowed` with `Allow: GET`; any other path → `404 not_found`. The namespace header is not read (FR-013, AC-047, AC-052).
3. Namespace, after the loading gate: with a prefix, the prefix name through `mock.ParseNamespace` (a missing name parses as empty), failing with `400 invalid_namespace`; then, if `X-Mock-Namespace` is present, its first value through `mock.ParseNamespace`, failing with `400 invalid_namespace`, and, when valid but different from the prefix name, `400 namespace_conflict`. Without a prefix: absent `X-Mock-Namespace` → `default`; otherwise the first value through `mock.ParseNamespace`, failing with `400 invalid_namespace` (FR-003).
4. Method: `mock.Method(r.Method)` without validation; a method no mock may declare simply matches nothing (AC-020).
5. Request attributes: `FirstHeader(lower)` reads `r.Header.Values(textproto.CanonicalMIMEHeaderKey(lower))[0]`; `FirstQuery(name)` reads the first value from `r.URL.Query()`, parsed once per request on first use. Values are used verbatim (FR-006).
6. `Resolve`; no match → the no-match response with the configured status (FR-008).
7. `Render` into a pooled buffer; failure → `500` (`response_too_large` when `errors.As` gives `ReasonTooLarge`, else `render_failed`), with no delay (FR-009).
8. `DelayFor`; when positive, extend the write deadline to now + delay + 30 s with `http.ResponseController` (ADR-006), then `Wait`. A `Wait` error means the client or the server went away: nothing is written, the request is logged, and the handler then aborts the response with `panic(http.ErrAbortHandler)`. A `Resolve` error is handled the same way (FR-010, ADR-007).
9. Write the rendered headers in declared order with `Header().Add`; when they carry no `Content-Type` and the body kind is JSON, set `application/json`. Write the status, then the body: `StaticBody()` through `io.WriteString` without copying, with its headers from `RenderHeaders`, otherwise the rendered bytes (FR-007, response-templating/NFR-002).

The request body is never read.

### Entrypoint (`cmd/mockserver`)

1. Load keys and `config.LoadServer` (now with `DataAddr` and `NoMatchStatus`).
2. Create the repository, `index.New()`, `engine.RebuildIndex` at `Clock.Now`, `admin.NewService(repo, idx, …)`, `engine.NewService(idx, clock.System{}, clock.Sleeper{}, clock.Random{}, …)`.
3. Bind the Admin listener, then the Data Plane listener; a bind failure closes the listener already open and exits `1`, naming `MOCKSERVER_DATA_ADDR` and the address (AC-003).
4. Log `"admin API listening"` and `"data plane listening"`, each with `addr`, then `Readiness.Set(true)`.
5. Serve both with `serveWith`, generalized with a name (for logs and errors) and a `BaseContext` that is cancelled with the cause `httpmock.ErrServerShutdown` when the shutdown budget runs out, just before `Close` (ADR-007).
6. On the signal: `Readiness.Set(false)`, then shut down both servers concurrently with the same 10-second budget; exit `0` (FR-002).

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | Config additions, Wiring | Clash check skips port `0` so tests can bind ephemeral ports. |
| FR-002 | Wiring, `httpmock.Readiness` | Concurrent shutdown; `BaseContext` cancels pending delays at the end of the budget. |
| FR-003 | `httpmock.Handler` | Reuses `mock.ParseNamespace`; the namespace prefix takes precedence (FR-016). |
| FR-004 | `httpmock.Handler`, Routing index | Decoding after splitting (mock-domain/ADR-008). |
| FR-005 | `engine.Service`, Routing index | `mock.Select` filters expired mocks; deleted mocks are not indexed. |
| FR-006 | `httpmock.Handler` | Lower-cased header names and verbatim values (the `RequestAttributes` contract); the first value of a repeated header or query parameter is tested against the real adapter (response-templating/AC-004, mock-domain/AC-016). |
| FR-007 | `httpmock.Handler`, `engine.Service` | `Content-Type` from `Rendered.Headers`; static bodies without copying. |
| FR-008 | `httpmock.Handler`, Config additions | |
| FR-009 | `httpmock.Handler`, `engine.Service` | Render before delay. |
| FR-010 | `engine.Service`, Sleeper, Random, `httpmock.Handler` | Per-request write deadline. |
| FR-011 | `admin.Service` change, Routing index, `engine.RebuildIndex` | Apply inside the write mutex after `Save`. |
| FR-012 | Reserved-prefix rule, `httpmock.Handler` | Domain validation plus reserved routing; `/_mockserver/ns/` is routed as a namespace prefix (FR-016). |
| FR-013 | `httpmock.Handler`, `httpmock.Readiness`, Wiring | |
| FR-014 | `httpmock.Handler` | Shared `writeEngineJSON` helper. |
| FR-015 | `httpmock.accessLog` | |
| FR-016 | `httpmock.Handler` | Prefix parsed in the adapter (ADR-011); the engine receives the namespace and the rest of the path. |
| NFR-001 | Routing index, `engine.Service`, `httpmock.Handler` | Lock-free reads, pooled buffers, no copy of static bodies. |
| NFR-002 | Routing index | Writers rebuild only the affected trie; readers never wait. |
| NFR-003 | `httpmock.Handler`, Routing index | |
| NFR-004 | Sleeper, `httpmock.Handler` | One timer per delayed request, no polling. |
| NFR-005 | Sleeper | `select` on `ctx.Done()` stops the timer at once. |

## Error Handling

Engine responses, all with `Content-Type: application/json` and `Cache-Control: no-store` (FR-014):

| Situation | Status | Code | Source |
|---|---|---|---|
| Invalid `X-Mock-Namespace` | 400 | `invalid_namespace` | `mock.ParseNamespace` failure; message is the field reason. |
| Invalid or missing namespace prefix name | 400 | `invalid_namespace` | `mock.ParseNamespace` failure on the prefix name; message names the namespace prefix and the field reason. |
| Prefix and `X-Mock-Namespace` name different namespaces | 400 | `namespace_conflict` | Both valid and unequal; message names both namespaces. |
| No active mock matches | configured (404) | `no_mock_matched` | `Resolve` returns ok=false. |
| Render failed, size limit | 500 | `response_too_large` | `*template.RenderError` with `ReasonTooLarge`. |
| Render failed, other | 500 | `render_failed` | Any other `*template.RenderError`; message is its `Error()`, `mock_id` is set. |
| Unknown reserved path | 404 | `not_found` | Reserved routing. |
| Wrong method on health or readiness | 405 | `method_not_allowed` | Reserved routing, `Allow: GET`. |
| Not ready | 503 | — | Body `{"status":"not_ready"}`. |
| Unexpected failure | 500 | `internal` | No detail in the body; logged at error level. |

- `Resolve` and `Wait` return only `ctx.Err()`. On either error the handler writes nothing, logs the request without a status, and aborts the response with `http.ErrAbortHandler`, so `net/http` closes the connection instead of sending an implicit empty `200`. The outcome is `server_shutdown` when `context.Cause` of the request context is `httpmock.ErrServerShutdown`, and `client_gone` otherwise (AC-006, AC-038, AC-056).
- `admin.Service`: a `Save` error returns before `Apply`, so the index never shows an unacknowledged write (AC-043). `Apply` cannot fail.
- `engine.RebuildIndex` returns a wrapped repository error; `cmd/mockserver` exits `1` before listening.
- Startup: an invalid `MOCKSERVER_DATA_ADDR` or `MOCKSERVER_NO_MATCH_STATUS`, an address clash, or a bind failure exit `1` with a JSON error record naming the setting.
- Logs never contain header values, query strings or bodies (FR-015). The render error message, which may quote a request value, goes to the client only, never to the log.

## Testing Strategy

Unit tests use `httptest`, the real index and engine, and hand-written fakes for `Clock`, `Sleeper` and `Random`, so no test sleeps. Integration tests (`//go:build integration`) run the built binary, as in `admin-api`. NFR-001 and NFR-003 are benchmarks in `httpmock` and `index`; NFR-002, NFR-004 and NFR-005 are integration load tests with real timers. The load tests wire the real stack in process, as `run` does, rather than the binary, so they can time the handler itself; they assert their thresholds only with `MOCKSERVER_CI_REFERENCE=1` and without `-race`.

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-002 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-003 | unit, integration | `internal/config/server_test.go`, `cmd/mockserver/main_test.go` |
| AC-004 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-005 | unit, integration | `cmd/mockserver/serve_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-006 | unit | `cmd/mockserver/serve_test.go` |
| AC-007 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-008 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-009 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-010 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-011 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-012 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-013 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-014 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-015 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-016 | unit | `internal/application/engine/service_test.go`, `internal/adapters/outbound/index/index_test.go` |
| AC-017 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-018 | unit, integration | `internal/adapters/outbound/index/index_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-019 | unit | `internal/application/engine/service_test.go` |
| AC-020 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-021 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-022 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-023 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-024 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-025 | unit, integration | `internal/adapters/inbound/httpmock/handler_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-026 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-027 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-028 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-029 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-030 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-031 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-032 | unit | `internal/config/server_test.go`, `cmd/mockserver/main_test.go` |
| AC-033 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-034 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-035 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-036 | unit, integration | `internal/application/engine/service_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-037 | unit | `internal/application/engine/service_test.go` |
| AC-038 | unit | `internal/adapters/inbound/httpmock/handler_test.go`, `internal/adapters/outbound/clock/sleeper_test.go` |
| AC-039 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-040 | unit, integration | `internal/application/admin/service_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-041 | unit | `internal/application/admin/service_test.go` |
| AC-042 | unit | `internal/application/admin/service_test.go` |
| AC-043 | unit | `internal/application/admin/service_test.go` |
| AC-044 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-045 | unit | `internal/domain/mock/path_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-046 | unit | `internal/domain/mock/path_test.go` |
| AC-047 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-048 | unit, integration | `internal/adapters/inbound/httpmock/health_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-049 | unit | `internal/adapters/inbound/httpmock/health_test.go` |
| AC-050 | unit | `internal/adapters/inbound/httpmock/health_test.go`, `cmd/mockserver/main_test.go` |
| AC-051 | unit | `internal/adapters/inbound/httpmock/health_test.go` |
| AC-052 | unit | `internal/adapters/inbound/httpmock/health_test.go` |
| AC-053 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-054 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-055 | unit | `internal/adapters/inbound/httpmock/log_test.go` |
| AC-056 | unit | `internal/adapters/inbound/httpmock/log_test.go` |
| AC-057 | unit, integration | `internal/adapters/inbound/httpmock/handler_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-058 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-059 | unit | `internal/adapters/inbound/httpmock/request_test.go`, `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-060 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-061 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-062 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-063 | unit | `internal/adapters/inbound/httpmock/request_test.go`, `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-064 | unit | `internal/adapters/inbound/httpmock/log_test.go` |

## Decisions

### ADR-001: Engine as an HTTP-free application package
- **Context:** The brief requires GraphQL and gRPC adapters later without changing application logic, and CLAUDE.md lists `application/engine` for `ResolveMock`, `RenderResponse` and `ApplyDelay`.
- **Decision:** `engine.Service` exposes `Resolve`, `Render`, `DelayFor` and `Wait` as separate steps over `mock.Request` and `mock.RequestAttributes`. The HTTP adapter orders them (resolve, render, deadline, wait, write).
- **Consequences:** Each protocol adapter controls when it writes and can insert protocol-specific steps such as the write deadline. The ordering rule (render before delay, FR-009) lives in the adapter and is tested there.

### ADR-002: Copy-on-write segment tries per namespace and method
- **Context:** CLAUDE.md asks for a radix-style index read lock-free through `atomic.Pointer`. NFR-001 needs p99 < 1 ms at 10,000 mocks and NFR-002 needs reads unaffected by writes. Precedence is already implemented and tested in `mock.Select` (mock-domain/ADR-007).
- **Decision:** One trie of path segments per (namespace, method), with a map of static children and one parameter child per node. `Apply` rebuilds only the tries of the affected keys from the writer-side maps and publishes a new snapshot with `atomic.Pointer.Store`. `Candidates` walks both the static and the parameter branch at every depth, collects the mocks of every node that ends the path, and the engine passes them to `mock.Select`.
- **Consequences:** Reads take no lock and allocate nothing beyond the caller's buffer. A write costs O(mocks in its namespace and method), which is fine for Admin write rates. Precedence has a single implementation. Compressing static runs (a true radix tree) is not needed at this scale and can come later without changing the port.

### ADR-003: Index port methods take no context
- **Context:** CLAUDE.md asks every port method to take `context.Context`. `Apply` runs after `Save` has committed: honoring a cancellation there would leave the index behind the repository, breaking FR-011. `Candidates` is a lock-free memory read.
- **Decision:** `MockIndex.Apply` and `MockIndex.Candidates` take no context and return no error, like `ports.Clock.Now` and `ports.Random.Int64N`. This is an explicit exception for in-memory, non-blocking, infallible ports. `Sleeper.Sleep`, which blocks, takes a context.
- **Consequences:** A committed write always reaches the index. A future index that does I/O would need a new port and ADR.

### ADR-004: Index updated by `admin.Service`, rebuilt at startup
- **Context:** CLAUDE.md requires a write to be acknowledged only after it is persisted and indexed, and the index to change only when persisting succeeds. admin-api/ADR-010 reserved this hook.
- **Decision:** `admin.Service.save` calls `MockIndex.Apply` with the saved mocks right after `Save` succeeds, still inside the write mutex. Every write use case, bulk delete and lock changes included, goes through `save`. `engine.RebuildIndex` loads every active mock (`ListQuery{Now: now}`) before the listeners are ready.
- **Consequences:** The index applies writes in the same order as the repository. Lock changes re-index an equivalent mock, which is harmless. `embedded-storage` reuses `RebuildIndex` and must call it before readiness.

### ADR-005: `Sleeper` and `Random` ports
- **Context:** CLAUDE.md requires injected time and randomness, and delays implemented with `select` on `ctx.Done()` and a timer. Tests must not sleep.
- **Decision:** `ports.Sleeper` and `ports.Random`, implemented in `internal/adapters/outbound/clock`: `Sleeper` uses `time.NewTimer` and stops it when `ctx` ends first; `Random` uses the goroutine-safe `math/rand/v2.Int64N`. A range delay is `min + Int64N(max-min+1)` milliseconds, both bounds included (AC-037).
- **Consequences:** Unit tests record requested durations and control randomness. Delay accuracy with real timers is checked only by the integration tests of NFR-004.

### ADR-006: Per-request write deadline for delayed responses
- **Context:** The servers use a 30-second `WriteTimeout` (admin-api/ADR-008), but a delay can be as long as `MOCKSERVER_MAX_DELAY_MS` (30 s by default), so a delayed response would be cut.
- **Decision:** The Data Plane keeps the 30-second default and, for a positive delay, sets the write deadline to now + delay + 30 s with `http.ResponseController.SetWriteDeadline` before waiting.
- **Consequences:** Each request gets only the time it needs. Writers that do not support deadlines (`httptest.ResponseRecorder`) return `http.ErrNotSupported`, which the handler ignores.

### ADR-007: Readiness flag and shutdown that cancels pending delays
- **Context:** FR-002 lets in-flight requests finish within 10 seconds and then cancels delays still pending. FR-013 requires readiness to report the state of both listeners and the index.
- **Decision:** `httpmock.Readiness` is an `atomic.Bool`. `cmd/mockserver` sets it after both listeners are bound and the index is rebuilt, and clears it as soon as the shutdown signal arrives. Both servers shut down concurrently. Each server's `BaseContext` derives from a context that is cancelled, with the cause `httpmock.ErrServerShutdown`, when the shutdown budget runs out, just before `Close`, so pending `Sleep` calls return at once. A handler whose wait ends this way aborts its response with `http.ErrAbortHandler`: a handler that returns without writing would make `net/http` send an empty `200` to a client that is still connected.
- **Consequences:** A delayed request never extends shutdown past the budget, and its client sees the connection close, never a made-up response. The access log tells a shutdown (`server_shutdown`) from a disconnect (`client_gone`) through the cancellation cause. Draining connections see `503` from `readyz`, though `Shutdown` closes idle keep-alive connections, so AC-050 is tested at unit level through the readiness flag and the signal hook.

### ADR-008: Engine responses written by `httpmock`, not shared with `httpadmin`
- **Context:** Engine errors use the same envelope as Admin errors (FR-014), but adapters must not depend on each other, and Admin responses carry security headers that mocked responses must not (AC-054).
- **Decision:** `httpmock` has its own small `writeEngineJSON(w, status, body)` that sets `Content-Type: application/json` and `Cache-Control: no-store`. Mock responses get only their declared headers plus what `net/http` adds to deliver them (`Date`, `Content-Length` or `Transfer-Encoding`).
- **Consequences:** The envelope shape is duplicated in about twenty lines; a test pins the shape.

### ADR-009: Reserved prefix enforced in `ParsePath` and in Data Plane routing
- **Context:** FR-012 reserves `/_mockserver` without reopening `mock-domain` or `admin-api`, and every way of registering a mock (Admin API now, seed file in Phase 2) must apply it.
- **Decision:** `ParsePath` rejects a first normalized segment equal to `_mockserver` with a `path` field error, which `admin-api` already maps to `400 invalid_mock`. The Data Plane compares the first *percent-decoded* request segment, so `/%5Fmockserver/...` is reserved too. A mock path is stored literally, so a mock cannot reach the prefix through an escaped segment.
- **Consequences:** The rule is enforced in one domain function. `/_mockserverx` and `/api/_mockserver` stay valid (AC-046). The Admin listing `path` filter also goes through `ParsePath`, so `GET /admin/v1/mocks?path=/_mockserver/...` answers `400 invalid_query` ("is reserved for server endpoints") rather than an empty list; no mock can have such a path, and the error says why.

### ADR-010: Data Plane configuration and address clash
- **Context:** FR-001 and FR-008 add two settings. Tests bind both listeners to `127.0.0.1:0`.
- **Decision:** `MOCKSERVER_DATA_ADDR` (default `127.0.0.1:8080`) and `MOCKSERVER_NO_MATCH_STATUS` (default `404`, 400–599) are read by `config.LoadServer`. The clash check compares host and port after `net.SplitHostPort` and skips port `0`. A clash names both address variables.
- **Consequences:** Ephemeral ports in tests never clash. Two addresses that differ only in host spelling (`localhost` versus `127.0.0.1`) are not detected as a clash; the bind then fails and names the Data Plane address (AC-003).

### ADR-011: Namespace prefix parsed in the Data Plane adapter, under the reserved prefix
- **Context:** FR-016 lets a client that can only change its base URL select a namespace. A short prefix such as `/ns/` would newly reserve paths that mocks may already use; a listener per namespace would fix namespaces at startup, which does not fit CI suites that create them on the fly.
- **Decision:** The prefix lives under the already reserved `/_mockserver`, as `/_mockserver/ns/<namespace>`, so no registrable mock path changes and mock-domain path validation is untouched. `httpmock` recognizes it on the percent-decoded segments, like the reserved routing of ADR-009, and passes only the namespace and the remaining segments to the engine, which stays HTTP-free (ADR-001). A prefix and a header that disagree fail with `400 namespace_conflict` rather than one silently winning.
- **Consequences:** No change in `mock`, `engine` or the index. The base URL grows by `/_mockserver/ns/<namespace>`. Health and readiness are never reachable through the prefix, and a future server endpoint named `ns` under `/_mockserver` is ruled out.

## Risks

- **Pathological trie fan-out.** A request walks both branches at every depth, so many mocks mixing static and parameter segments at the same depths could collect many candidates. Mitigation: the benchmark of NFR-001 uses realistic mixes; candidates are bounded by mocks of one namespace and method, and `mock.Select` is linear.
- **Write cost with one huge namespace.** Rebuilding a trie of 10,000 mocks on every write can approach the admin-api/NFR-001 budget (p99 < 5 ms per create). Mitigation: a benchmark in `index`; if needed, switch to path copying of one branch, behind the same port.
- **Expired mocks stay indexed.** With the in-memory repository nothing is purged, so expired mocks accumulate in the index as they do in the repository. Mitigation: `Select` ignores them; `embedded-storage` adds the purge, which must also `Apply` removals.
- **Header names that `net/http` does not canonicalize.** `FirstHeader` canonicalizes the lower-cased name; a request header with characters outside the token set keeps its raw key and is not found. Such names are not valid criteria in practice; a test documents the behavior.
- **Timer accuracy under load.** NFR-004 allows 50 ms of lateness at p99; Go timers are typically accurate to about 1 ms, but CI machines vary. Mitigation: the load test reports the distribution, and the threshold is checked on the CI reference machine only.
