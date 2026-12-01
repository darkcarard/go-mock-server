---
id: data-plane-auth
title: Data Plane Authentication
status: draft
version: 1
language: go
functional_hash: "sha256:494c49716ca80fa5855f9ad7ec8f53628538385a92e54be25eed6385cfc7056e"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Data Plane Authentication: Technical Specification

## Overview

Authentication is a new optional part of the mock rules, built like the rest of them:

- **Domain:** `internal/domain/mock` gains an `Auth` value object. It validates the `auth` block when the mock is built, holds the credentials and an optional rejection `Response` compiled with the existing `ParseResponse`, and decides whether a request's attributes carry an accepted credential, comparing in constant time.
- **Engine:** `engine.Service` gains two thin use cases, `Authorize` and `RenderRejection`.
- **Data Plane handler:** `httpmock` checks authentication between resolution and rendering. A protected mock without an accepted credential gets its rejection at once, without the delay, through the same writers as a matched response or an engine error.
- **Admin API:** gains an `auth` member in the mock representation.
- **Embedded store:** gains an `auth` member in its records and moves to storage format version 2, reading version 1 files unchanged.
- **Configuration:** gains `MOCKSERVER_MAX_AUTH_CREDENTIALS`.

Matching, signatures, precedence, the index and the memory store do not change.

## Architecture

Layers, each depending only on the ones before it:

`domain/mock → application/engine → adapters (httpadmin, httpmock, storage/embedded) → config and entrypoint → docs`

- **domain/mock:** `Auth`, its validation, `Definition.Auth`, `Mock.Auth()`, the snapshot round trip and `Limits.MaxAuthCredentials`. Standard library only: `crypto/subtle` for the comparison.
- **application/engine:** `Authorize` and `RenderRejection`, protocol-agnostic like `Render` (mock-engine/ADR-001).
- **adapters:**
  - `httpadmin` maps the `auth` member in both directions.
  - `httpmock` orders the steps and writes the rejection.
  - `storage/embedded` persists the member and handles the format version.
- **config and entrypoint:** the new limit, passed into `mock.Limits`.
- **docs:** the README documents `auth` and warns that its credentials are test fixtures.

Data Plane flow for a protected mock:

`httpmock.serve → engine.Resolve → (protected?) engine.Authorize(match, attrs) → accepted: Render → DelayFor/Wait → writeMock | rejected: RenderRejection → writeMock(rejection) or writeDefaultRejection, no delay`

Registration flow: `httpadmin (authDTO → mock.AuthDefinition) → admin.Service → mock.New/Replace → build → ParseAuth → ParseResponse (rejection)`.

## Components

| Component | Package | Responsibility |
|---|---|---|
| `mock.AuthDefinition` | `internal/domain/mock` | Unvalidated `auth` block: scheme, header, credentials, optional rejection response fields. |
| `mock.ParseAuth` | `internal/domain/mock` | Validates the block and compiles the rejection response with `ParseResponse` (FR-004, FR-006). Every failure is a `FieldError` on `auth`. |
| `mock.Auth` | `internal/domain/mock` | Immutable: scheme, header as registered, lookup name, credentials, optional rejection `Response`. |
| `mock.Auth.Accepts` | `internal/domain/mock` | Reads the credential from `RequestAttributes` and compares it with every credential in constant time (FR-002, FR-003, NFR-001, NFR-002). |
| `mock.Auth.Challenge` | `internal/domain/mock` | The default `WWW-Authenticate` value (FR-005). |
| `mock.Mock.Auth`, `build`, `Snapshot` | `internal/domain/mock` | Carry the auth block through construction, replacement and storage. It stays out of `computeSignature` (FR-007). |
| `mock.Limits.MaxAuthCredentials` | `internal/domain/mock` | The server-wide maximum (FR-004). `unlimitedLimits` sets it to `math.MaxInt` for stored mocks. |
| `engine.Service.Authorize` | `internal/application/engine` | True for an unprotected mock, or when `Auth.Accepts` holds (FR-007). |
| `engine.Service.RenderRejection` | `internal/application/engine` | Renders the rejection response like `Render`, with the same values and maximum rendered size (FR-006). |
| `httpmock.handler.serveMock` | `internal/adapters/inbound/httpmock` | Calls `Authorize` before `Render`, and serves the rejection without the delay (FR-007). |
| `httpmock.writeDefaultRejection` | `internal/adapters/inbound/httpmock` | `401`, `WWW-Authenticate`, and the engine error body with code `unauthorized` (FR-005). |
| `httpmock` access log | `internal/adapters/inbound/httpmock` | New outcome `unauthorized`. Header values are still never logged (FR-008). |
| `httpadmin.authDTO` | `internal/adapters/inbound/httpadmin` | The `auth` member of the request and response representations (FR-001). |
| `embedded.recordAuth`, format version 2 | `internal/adapters/outbound/storage/embedded` | Persists the block. Reads format versions 1 and 2, and upgrades a version 1 file to 2 on open (ADR-004). |
| `config` | `internal/config` | `MOCKSERVER_MAX_AUTH_CREDENTIALS`, default 16 (FR-004). |
| README | `README.md` | Documents `auth`, the rejection and the test-credential warning. |

## Data Model

```go
package mock

type AuthScheme uint8 // AuthBearer, AuthAPIKey

// AuthDefinition is the unvalidated auth block of a Definition.
type AuthDefinition struct {
	Scheme      string
	Header      *string // nil when absent
	Credentials []string
	// Unauthorized is nil when the block has no unauthorized_response.
	Unauthorized *ResponseDefinition
}

// ResponseDefinition is an unvalidated response: the fields ParseResponse
// already takes, grouped.
type ResponseDefinition struct {
	StatusCode int
	Headers    []Header
	BodyKind   BodyKind
	Body       []byte
}

type Definition struct {
	// ... existing fields ...
	Auth *AuthDefinition // nil: unprotected
}

// Auth is a validated, immutable auth block.
type Auth struct {
	scheme       AuthScheme
	header       string // as registered, for the representation and the challenge
	lookup       string // lower-cased header name; "authorization" for bearer
	credentials  []string
	unauthorized *Response // nil: default rejection
}
```

Invariants:

- **Credentials:** 1 to `MaxAuthCredentials` of them, each 1 to 256 bytes in `0x21`–`0x7E`.
- **Bearer:** no `header`.
- **API key:** a `header` that is an RFC 9110 token and is not `authorization` or `x-mock-namespace`, compared case-insensitively.
- **Rejection response:** status from 400 to 599. Its templates may reference only the mock path's parameters, as for `response`.
- **`Mock.Auth()`:** returns `(Auth, bool)`. The credentials slice is shared and never mutated, like the other mock internals.

Admin representation (request and response), present only for a protected mock:

```json
"auth": {
  "scheme": "api_key",
  "header": "X-API-Key",
  "credentials": ["k1", "k2"],
  "unauthorized_response": {"status_code": 401, "headers": [...], "body": {...}}
}
```

- `header` and `unauthorized_response` are omitted when absent.
- `unauthorized_response` uses the decoding of `response`, including the `body` and `body_text` rule.

Embedded record: `recordDefinition` gains `Auth *recordAuth` with `json:"auth,omitzero"`. It holds `scheme`, `header`, `credentials` and `unauthorized` (`status_code`, `response_headers`, `body_kind`, `body`), with the same member rules as the rest of the record.

## Interfaces / APIs

```go
package mock

func ParseAuth(def *AuthDefinition, pathParams []string, checkPathParams bool, lim Limits) (Auth, bool, []FieldError)

// Accepts reports whether attrs carries one of the credentials. It compares
// the presented value with every credential, without stopping at a match.
func (a Auth) Accepts(attrs RequestAttributes) bool

// Challenge returns the default WWW-Authenticate value:
// `Bearer realm="mockserver"` or `ApiKey header="<header>"`.
func (a Auth) Challenge() string

// Unauthorized returns the rejection response and true, or false for the
// default rejection.
func (a Auth) Unauthorized() (Response, bool)

func (m *Mock) Auth() (Auth, bool)
```

```go
package engine

func (s *Service) Authorize(m Match, attrs mock.RequestAttributes) bool
func (s *Service) RenderRejection(m Match, attrs mock.RequestAttributes, buf []byte) (mock.Rendered, error)
```

`httpmock.Engine` gains these two methods.

**Bearer parsing** in `Accepts`: the first `authorization` value must be at least 8 bytes long, its first 7 bytes must equal `bearer ` case-insensitively, and the rest is the token. An empty token never matches, because credentials have at least one byte.

**Default rejection body:**

```json
{"error":{"code":"unauthorized","message":"a valid credential is required","mock_id":"<id>"}}
```

It is written with `Content-Type: application/json`, `Cache-Control: no-store` and `WWW-Authenticate: <Challenge>`.

**Configuration:**

| Variable | Default | Rule |
|---|---|---|
| `MOCKSERVER_MAX_AUTH_CREDENTIALS` | `16` | positive integer |

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | mock.Mock.Auth, httpadmin.authDTO, embedded.recordAuth | round trip through the representation and the store |
| FR-002 | mock.Auth.Accepts | |
| FR-003 | mock.Auth.Accepts | |
| FR-004 | mock.ParseAuth, mock.Limits.MaxAuthCredentials, config | |
| FR-005 | httpmock.writeDefaultRejection, mock.Auth.Challenge | |
| FR-006 | mock.ParseAuth, engine.Service.RenderRejection, httpmock.handler.serveMock | |
| FR-007 | httpmock.handler.serveMock, engine.Service.Authorize, mock.Mock.Auth | auth is not part of computeSignature |
| FR-008 | httpmock access log, mock.ParseAuth | reasons name indexes, never values |
| NFR-001 | mock.Auth.Accepts | benchmark |
| NFR-002 | mock.Auth.Accepts | timing test, asserted under `MOCKSERVER_CI_REFERENCE=1` |

## Error Handling

- **Registration:**
  - Every `auth` problem is a `FieldError` with `Field: "auth"`, collected with the definition's other errors, so `admin-api` answers one `400 invalid_mock` (FR-004).
  - A problem in a credential names its index (`credentials[3] must be 1 to 256 visible ASCII characters`), never its value. Rejection-response problems are prefixed `unauthorized_response:`.
  - The `body`/`body_text` conflict of `unauthorized_response` is reported on `auth` by the DTO mapping.
- **Data Plane:**
  - A rejection whose custom response fails to render answers `500 render_failed` or `response_too_large` through `writeRenderFailure`, at once (AC-023).
  - `Authorize` cannot fail. The access log records the outcome `unauthorized` with the mock ID and status. Headers are never logged.
- **Storage:**
  - A record with an invalid `auth` block fails `FromSnapshot` like any other invalid record (embedded-storage behavior).
  - A file with a format version other than 1 or 2 is refused, as today.

## Testing Strategy

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit, integration | `internal/adapters/inbound/httpadmin/mocks_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-002 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |
| AC-003 | unit, integration | `internal/adapters/outbound/storage/embedded/record_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-004 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-005 | unit | `internal/domain/mock/auth_test.go` |
| AC-006 | unit | `internal/domain/mock/auth_test.go` |
| AC-007 | unit | `internal/domain/mock/auth_test.go` |
| AC-008 | unit | `internal/domain/mock/auth_test.go` |
| AC-009 | unit | `internal/domain/mock/auth_test.go` |
| AC-010 | unit | `internal/domain/mock/auth_test.go` |
| AC-011 | unit | `internal/domain/mock/auth_test.go` |
| AC-012 | unit | `internal/domain/mock/auth_test.go` |
| AC-013 | unit | `internal/domain/mock/mock_test.go` |
| AC-014 | unit, integration | `internal/adapters/inbound/httpmock/handler_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-015 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-016 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-017 | unit, integration | `internal/adapters/inbound/httpmock/handler_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-018 | unit | `internal/domain/mock/auth_test.go` |
| AC-019 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-020 | integration | `cmd/mockserver/main_integration_test.go` |
| AC-021 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-022 | unit | `internal/application/admin/service_test.go` |
| AC-023 | unit | `internal/adapters/inbound/httpmock/handler_test.go` |
| AC-024 | unit, integration | `internal/adapters/inbound/httpmock/log_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-025 | unit | `internal/adapters/inbound/httpadmin/mocks_test.go` |

- **NFR-001:** a benchmark in `internal/domain/mock/auth_bench_test.go` reports the p99 of `Accepts` over 16 credentials, for accepted and rejected values, like the existing p99 benchmarks.
- **NFR-002:** a test in the same file builds 16 credentials of equal length and, for each prefix length from 0 to the full length, measures 10,000 rejections of a wrong value that shares that prefix with one credential. It compares the medians. It always runs and logs the spread, but asserts the 5% bound only with `MOCKSERVER_CI_REFERENCE=1`, like the load tests, so a noisy machine does not fail the default suite.

## Decisions

### ADR-001: Authentication as part of the mock rules
- **Context:** FR-001 sets authentication per mock, and FR-007 applies it after the mock is chosen. The domain already owns every rule a mock carries.
- **Decision:** `Auth` is a value object in `internal/domain/mock`, validated by `build` and carried by `Mock`. The engine only exposes it, and the HTTP adapter only orders the steps and writes the result.
- **Consequences:** a later protocol adapter (brief Phase 3) reuses the same check. `crypto/subtle` is standard library, so the domain stays dependency-free.

### ADR-002: Constant-time comparison against every credential
- **Context:** FR-002, FR-003 and NFR-002 require that the time to reject a value does not reveal how close it is to an accepted credential. `subtle.ConstantTimeCompare` is constant-time for equal lengths, and returns at once for different lengths.
- **Decision:** `Accepts` compares the presented value with every credential, combining the results with a bitwise OR and never returning early.
- **Consequences:** the cost is linear in the number of credentials, at most 16 by default and well within NFR-001. Length is not hidden. This is accepted because credentials here are test fixtures and NFR-002 is about shared prefixes.

### ADR-003: The rejection reuses the response machinery
- **Context:** FR-006 gives `unauthorized_response` the rules of `response`, including templates and limits.
- **Decision:** `ParseAuth` compiles the rejection with `ParseResponse`, adding a status range check (400 to 599). `RenderRejection` renders it with the same `requestValues` and maximum as `Render`. `httpmock` writes it with `writeMock`. The default rejection is an engine response written with `writeEngineError` plus `WWW-Authenticate`.
- **Consequences:** no second template or limit path. The custom rejection carries only its declared headers (AC-019), and the default carries the engine headers (AC-014).

### ADR-004: Storage format version 2
- **Context:** stored records reject unknown members, and the embedded store refuses a format version it does not know (embedded-storage/ADR-004). A record with `auth` is a format change: an older server reading it would report the store as damaged.
- **Decision:**
  - Records gain the optional `auth` member, and the format version becomes 2.
  - The server reads versions 1 and 2. A version 1 file needs no record changes, because no version 1 record has `auth`.
  - Opening a version 1 file upgrades its `format_version` to 2 in one transaction before the load.
- **Consequences:** a downgrade to a server that reads only version 1 fails at startup with the clear "unsupported format version" error, instead of a misleading "damaged" one, even when no mock is protected. The embedded-storage rule "open never writes" gains this one exception, limited to the version marker.

### ADR-005: Credentials stay visible in the Admin API
- **Context:** the functional spec keeps credentials as test fixtures readable by any identity (Constraints), and admin-api/AC-028 requires that a read representation can be sent back as an update.
- **Decision:** the representation returns the credentials as registered. Logs, validation messages and Data Plane responses never include them.
- **Consequences:** GET→PUT works unchanged. The README warns against real secrets.

## Risks

- **Timing test noise:** NFR-002 measures nanosecond differences. Mitigation: medians over 10,000 samples, the assertion only under `MOCKSERVER_CI_REFERENCE=1`, and the comparison structure is also checked by code review against ADR-002.
- **Format upgrade on open:** a crash during the version upgrade could leave the marker unchanged. Mitigation: the upgrade is one bbolt transaction, so the marker is either 1 or 2, and both are readable.
- **Credential leaks through new code paths:** a future log or error that includes request headers or definitions could expose credentials. Mitigation: a unit test (AC-024, AC-025) that searches every log record and error body for a sentinel credential, kept as a regression guard.
