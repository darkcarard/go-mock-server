---
id: mock-domain
title: Mock Domain Model
status: draft
version: 1
language: go
functional_hash: "sha256:f5bf6271de3403ba88269815686bdc0e18f8e3c2b4d8644fdccdba575a3ad501"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Mock Domain Model: Technical Specification

## Overview

This feature creates the Go module (`github.com/darkcarard/go-mock-server`) and the package `internal/domain/mock`. That package holds the mock entity, its value objects (namespace, method, path template, match criteria, response, delay, TTL), the signature, the registration rules (duplicate and ambiguity checks) and the match-precedence selection.

Everything is pure Go and uses only the standard library. Functions receive time, IDs and server limits as arguments, so they are deterministic and need no fakes. Use cases (`admin-api`), the routing index (`mock-engine`) and storage (`embedded-storage`) are out of scope: they call this package.

Mocks are immutable values. Creation and update return a new `*Mock`, never mutate one, so later features can publish them through an atomically swapped index without locks.

## Architecture

There is one layer, `domain`. Inside it, tasks build up in three tiers, each depending only on the tier before it:

`domain/value-objects → domain/entity → domain/rules`

- **value-objects:** `Namespace`, `Method`, `PathTemplate`, `Criteria`, `Response`, `Delay`, `Limits`, `ID`, plus the validation error types.
- **entity:** `Definition` (unvalidated input) and `Mock` (validated, immutable), with `New`, `Replace`, `IsActive` and `Signature`.
- **rules:** `CheckRegistration` (FR-006, FR-008, FR-014) and `Select` (FR-007).

Dependency rule: `internal/domain/mock` imports only the standard library: `encoding/json` (only `json.Valid`), `errors`, `fmt`, `io`, `slices`, `sort`, `strings`, `time`. It never imports `net/http`, `net/textproto` or anything under `internal/adapters`.

## Components

| Component | File(s) in `internal/domain/mock` | Responsibility |
|---|---|---|
| Module | `go.mod` (repo root) | Declares `module github.com/darkcarard/go-mock-server`, `go 1.27`, with no requirements. |
| Errors | `errors.go` | The sentinels `ErrInvalidMock`, `ErrMockAlreadyExists` and `ErrMockAmbiguous`; the types `FieldError`, `ValidationError` and `ConflictError`. |
| Limits | `limits.go` | `Limits` struct with the server-wide maximums, received as a value. |
| ID | `id.go` | `ID` type, `NewID(r io.Reader) (ID, error)` (UUIDv4) and `ParseID(string) (ID, error)`. |
| Namespace | `namespace.go` | `Namespace` type, `DefaultNamespace`, `ParseNamespace(string) (Namespace, error)`. |
| Method | `method.go` | `Method` type and the allowed set; `ParseMethod` upper-cases its input. |
| Path template | `path.go` | `PathTemplate`: parsing, normalization, segments, shape, parameter names; `NormalizeRequestPath` and `Match(segments) (Params, bool)`. |
| Criteria | `criteria.go` | `Criterion`, `Criteria` (canonical, sorted), `Satisfied(RequestAttributes) bool`, `Excludes(other Criteria) bool`. |
| Response | `response.go` | `BodyKind`, `Header`, `Response` and their validation; the default JSON content type. |
| Delay | `delay.go` | `Delay` with `DelayNone`, `DelayFixed` or `DelayRange`, and its validation. |
| Definition & Mock | `definition.go`, `mock.go` | `Definition` input; `Mock` entity with `New`, `Replace`, `IsActive`, `ExpiresAt`. `New` and `Replace` also reject dot segments in the path (ADR-009). |
| Signature | `signature.go` | `Signature` (a comparable string key) computed from namespace, method, shape and criteria. |
| Registration rules | `registration.go` | `CheckRegistration(candidate *Mock, existing []*Mock, now time.Time) error`. |
| Precedence | `precedence.go` | `Select(candidates []*Mock, req Request, now time.Time) (*Mock, Params, bool)`. |

## Data Model

All types live in package `mock`. Unexported fields keep invariants: a value obtained from a constructor is always valid.

- `type ID string`: a lowercase UUIDv4 (`xxxxxxxx-xxxx-4xxx-[89ab]xxx-xxxxxxxxxxxx`).
- `type OwnerID string`: the authenticated identity's ID. It is an opaque, non-empty string here; `admin-auth` defines identities.
- `type Namespace string`: matches `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`. `DefaultNamespace = "default"`.
- `type Method string`: one of `GET HEAD POST PUT PATCH DELETE OPTIONS`.
- `PathTemplate`
  - `normalized string`: for example `/api/v1/user/{user_id}`.
  - `segments []Segment`, where `Segment{Static string; Param string}` sets exactly one of the two fields.
  - `shape string`: the normalized path with every parameter replaced by `{}`. Example: `/api/v1/user/{}`.
  - Parsing rules: the path starts with `/`; it contains no `?` or `#`; repeated `/` are collapsed; a trailing `/` is removed, except for `/`. A segment containing `{` or `}` must be exactly `{name}`, with `name` matching `^[A-Za-z_][A-Za-z0-9_]*$`. Parameter names are unique.
- `Criterion{Name, Value string}`. `Criteria{headers, query []Criterion}`:
  - Header names are stored lower-cased; query names as given.
  - Each list is sorted by name; names are unique within a list and non-empty.
  - `Len()` is the total number of criteria.
- `Header{Name, Value string}`: a response header, kept in declared order. Repeated names are allowed (for example `Set-Cookie`).
- `BodyKind`: `BodyNone`, `BodyJSON` or `BodyText`.
- `Response`
  - Fields: `statusCode int`, `headers []Header`, `bodyKind BodyKind`, `body []byte` (stored verbatim, already serialized), `contentType string`.
  - `contentType` is the `Content-Type` header when given (header name compared case-insensitively). Otherwise it is `application/json` for `BodyJSON` and empty for `BodyNone`.
- `Delay{kind DelayKind; min, max int64}`, in milliseconds. A fixed delay has `min == max`.
- `Limits{MaxDelayMs int64; MaxTTLSeconds int64; MaxTemplateBytes int; MaxCriteria int; MaxResponseHeaders int}`.
- `Definition`: the unvalidated input, built by inbound adapters.
  - `Namespace *string` (nil means absent and becomes `default`; an empty string is rejected, per AC-006), `Method string`, `Path string`.
  - `Headers, Query []Criterion`.
  - `StatusCode int`, `ResponseHeaders []Header`, `BodyKind BodyKind`, `Body []byte`.
  - `DelayMs, MinDelayMs, MaxDelayMs *int64` and `TTLSeconds *int64`. Pointers distinguish "absent" from `0`, which AC-042 requires.
  - It deliberately has no ID or owner field (AC-002).
- `Mock`: immutable.
  - Fields: `id ID`, `owner OwnerID`, `locked bool`, `createdAt time.Time`, `updatedAt time.Time`, `namespace`, `method`, `path`, `criteria`, `response`, `delay`, `ttl *int64`, `expiresAt time.Time` (zero means never), `signature Signature`.
  - Exported getters only. Slices are copied on construction and in getters, so callers cannot mutate a published `Mock`.
- `Signature string`: `namespace + "\x00" + method + "\x00" + shape + "\x00" + criteria canonical form`. In the canonical form, headers come first, then query, as `h:name=value` / `q:name=value` joined by `\x1f`. Values are escaped so they cannot forge separators.
- `Params map[string]string`: path parameter values captured by `Match`.

## Interfaces / APIs

Public API of `internal/domain/mock`:

```go
func New(id ID, owner OwnerID, def Definition, now time.Time, lim Limits) (*Mock, error)
func (m *Mock) Replace(def Definition, now time.Time, lim Limits) (*Mock, error) // keeps id, owner, createdAt, locked
func (m *Mock) IsActive(now time.Time) bool                                       // now.Before(expiresAt) or no TTL
func (m *Mock) Signature() Signature

func CheckRegistration(candidate *Mock, existing []*Mock, now time.Time) error
func Select(candidates []*Mock, req Request, now time.Time) (*Mock, Params, bool)

func NewID(r io.Reader) (ID, error)
func NormalizeRequestPath(p string) []string

// Request is what a Data Plane adapter supplies for matching. Segments are the
// request path after NormalizeRequestPath, each segment already percent-decoded
// by the adapter.
type Request struct {
    Namespace Namespace
    Method    Method
    Segments  []string
    Attrs     RequestAttributes
}

type RequestAttributes interface {
    FirstHeader(lowerName string) (string, bool) // first value only (AC-016)
    FirstQuery(name string) (string, bool)       // first value only (AC-016)
}
```

Contracts with other features:

- `admin-api` creates IDs with `NewID(crypto/rand.Reader)`. It takes `now` from its injected `Clock` and `Limits` from configuration, and passes `existing` (the active mocks with the candidate's namespace, method and shape) to `CheckRegistration` before persisting.
- `mock-engine` narrows the candidates with its radix tree (namespace, method, segment count) and calls `Select`. `Select` re-checks path match, criteria and `IsActive`, so a coarse candidate set is still correct.
- `embedded-storage` persists `Mock` through an exported snapshot type added by that feature. This feature does not define a serialization format.

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | Definition & Mock, ID | `New` sets id, owner, `locked=false` and `createdAt=now`; `Replace` preserves them. |
| FR-002 | Namespace, Definition & Mock | A nil namespace becomes `default`; an empty string is rejected. |
| FR-003 | Method | |
| FR-004 | Path template, Definition & Mock | Dot segments are rejected by `New` and `Replace`, not by `ParsePath` (ADR-009). |
| FR-005 | Criteria | |
| FR-006 | Signature, Registration rules | |
| FR-007 | Precedence, Path template, Criteria | |
| FR-008 | Registration rules, Criteria | Uses `Criteria.Excludes`. |
| FR-009 | Response | |
| FR-010 | Delay, Limits | |
| FR-011 | Definition & Mock, Limits | `expiresAt = now + ttl` on `New` and `Replace`. |
| FR-012 | Response, Criteria, Limits | |
| FR-013 | Errors, Definition & Mock | `New` and `Replace` collect every `FieldError` before returning. |
| FR-014 | Definition & Mock, Registration rules | `CheckRegistration` skips the candidate's own ID. |
| NFR-001 | Definition & Mock | Benchmark `BenchmarkNew_MaxSizes`. |
| NFR-002 | Precedence | Benchmark `BenchmarkSelect_50Candidates`. |
| NFR-003 | Precedence | Total order with tie-breakers; tested with shuffled input. |

## Error Handling

- **Dot segments:** `New` and `Replace` add one `path` field error, reason `must not contain '.' or '..' segments`, when the path parses but has a segment equal to `.` or `..` (AC-050). A path that fails `ParsePath` reports only that failure, as before.
- **Validation:** `New` and `Replace` return `*ValidationError{Fields []FieldError}`. Each `FieldError` has a `Field`, which is the JSON field name the user wrote (`namespace`, `method`, `path`, `headers[X-Env]`, `query[page]`, `status_code`, `body`, `response_headers`, `delay_ms`, `min_delay_ms`, `max_delay_ms`, `ttl_seconds`, `criteria`, `owner_id`), and a `Reason`. `ValidationError.Is(ErrInvalidMock)` is true. Fields are reported in a fixed order so error output is stable.
- **Conflicts:** `CheckRegistration` returns `*ConflictError{Kind error; ConflictingID ID}`.
  - `Kind` is `ErrMockAlreadyExists` (equal signature) or `ErrMockAmbiguous` (FR-008).
  - `Unwrap()` returns `Kind`, so callers use `errors.Is`.
  - The duplicate check runs first: an equal signature is reported as a duplicate, not as ambiguous.
- **ID generation:** `NewID` wraps a read failure as `fmt.Errorf("generating mock id: %w", err)`.
- Inbound adapters map `ErrInvalidMock` to 400 and both conflict errors to 409. That mapping is outside this feature.
- Nothing panics on user input. `Select` returns `ok=false` for no match.

## Testing Strategy

Unit tests are table-driven and live next to the code in `internal/domain/mock`. Each one carries a `// covers: AC-###` comment. Time is a fixed `time.Time`, and IDs come from a deterministic `io.Reader`. NFR-001 and NFR-002 are benchmarks run manually with `go test -bench`; NFR-003 is a unit test.

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit | `internal/domain/mock/mock_test.go` |
| AC-002 | unit | `internal/domain/mock/mock_test.go` (`Definition` has no id/owner; `New` uses its arguments) |
| AC-003 | unit | `internal/domain/mock/mock_test.go` |
| AC-004 | unit | `internal/domain/mock/namespace_test.go` |
| AC-005 | unit | `internal/domain/mock/namespace_test.go` |
| AC-006 | unit | `internal/domain/mock/namespace_test.go` |
| AC-007 | unit | `internal/domain/mock/method_test.go` |
| AC-008 | unit | `internal/domain/mock/method_test.go` |
| AC-009 | unit | `internal/domain/mock/path_test.go` |
| AC-010 | unit | `internal/domain/mock/path_test.go` |
| AC-011 | unit | `internal/domain/mock/path_test.go` |
| AC-012 | unit | `internal/domain/mock/path_test.go` |
| AC-013 | unit | `internal/domain/mock/criteria_test.go` |
| AC-014 | unit | `internal/domain/mock/criteria_test.go` |
| AC-015 | unit | `internal/domain/mock/criteria_test.go` |
| AC-016 | unit | `internal/domain/mock/criteria_test.go` |
| AC-017 | unit | `internal/domain/mock/criteria_test.go` |
| AC-018 | unit | `internal/domain/mock/registration_test.go` |
| AC-019 | unit | `internal/domain/mock/registration_test.go` |
| AC-020 | unit | `internal/domain/mock/signature_test.go` |
| AC-021 | unit | `internal/domain/mock/registration_test.go` |
| AC-022 | unit | `internal/domain/mock/precedence_test.go` |
| AC-023 | unit | `internal/domain/mock/precedence_test.go` |
| AC-024 | unit | `internal/domain/mock/precedence_test.go` |
| AC-025 | unit | `internal/domain/mock/precedence_test.go` |
| AC-026 | unit | `internal/domain/mock/precedence_test.go` |
| AC-027 | unit | `internal/domain/mock/registration_test.go` |
| AC-028 | unit | `internal/domain/mock/registration_test.go` |
| AC-029 | unit | `internal/domain/mock/registration_test.go` |
| AC-030 | unit | `internal/domain/mock/response_test.go` |
| AC-031 | unit | `internal/domain/mock/response_test.go` |
| AC-032 | unit | `internal/domain/mock/response_test.go` |
| AC-033 | unit | `internal/domain/mock/response_test.go` |
| AC-034 | unit | `internal/domain/mock/response_test.go` |
| AC-035 | unit | `internal/domain/mock/response_test.go` |
| AC-036 | unit | `internal/domain/mock/delay_test.go` |
| AC-037 | unit | `internal/domain/mock/delay_test.go` |
| AC-038 | unit | `internal/domain/mock/delay_test.go` |
| AC-039 | unit | `internal/domain/mock/mock_test.go` |
| AC-040 | unit | `internal/domain/mock/mock_test.go` |
| AC-041 | unit | `internal/domain/mock/mock_test.go` |
| AC-042 | unit | `internal/domain/mock/mock_test.go` |
| AC-043 | unit | `internal/domain/mock/precedence_test.go` |
| AC-044 | unit | `internal/domain/mock/response_test.go` |
| AC-045 | unit | `internal/domain/mock/criteria_test.go` |
| AC-046 | unit | `internal/domain/mock/mock_test.go` |
| AC-047 | unit | `internal/domain/mock/registration_test.go` |
| AC-048 | unit | `internal/domain/mock/registration_test.go` |
| AC-049 | unit | `internal/domain/mock/mock_test.go` |
| AC-050 | unit | `internal/domain/mock/mock_test.go` |
| AC-051 | unit | `internal/domain/mock/mock_test.go` |
| AC-052 | unit | `internal/domain/mock/snapshot_test.go` |

## Decisions

### ADR-001: Module path and Go version
- **Context:** The repository has no `go.mod`. CLAUDE.md requires using the Go version pinned there.
- **Decision:** `module github.com/darkcarard/go-mock-server`, `go 1.27`, with no third-party requirements.
- **Consequences:** Every later feature imports `github.com/darkcarard/go-mock-server/internal/...`. Renaming the module later means rewriting imports.

### ADR-002: Pure domain functions with time, IDs and limits as arguments
- **Context:** CLAUDE.md asks for injected time and randomness and for port methods that take `context.Context`. Domain rules never do I/O or block.
- **Decision:** Domain functions receive `now time.Time`, an already generated `ID` and `Limits` as plain arguments. They take no `context.Context` and define no ports. The `Clock` and `IDGenerator` ports are defined by `admin-api`, which owns the use cases that need them.
- **Consequences:** Tests are trivial and deterministic. Callers must pass a coherent `now`, the same one to `New` and `CheckRegistration`.

### ADR-003: Immutable `Mock` values
- **Context:** The routing index will be read concurrently and swapped atomically (`atomic.Pointer`), per CLAUDE.md.
- **Decision:** `Mock` has unexported fields and getters that return copies. `Replace` returns a new `*Mock` instead of mutating the receiver.
- **Consequences:** Published mocks are safe to share between goroutines without locks. An update allocates a new value, which is acceptable because the Control Plane is low-frequency.

### ADR-004: Signature as a canonical string key
- **Context:** Duplicate detection must ignore parameter names, criteria order and header name case (AC-018, AC-020), and must be cheap to compare and usable as a map key.
- **Decision:** `Signature` is a string built from the namespace, the method, the path shape (parameters as `{}`) and the sorted, canonicalized criteria. Separators are control characters, and values are escaped.
- **Consequences:** Equality is plain string comparison, and later features can key maps by signature. The format is internal and may change without migration, because it is always recomputed from the definition.

### ADR-005: Separate `ErrMockAmbiguous` sentinel
- **Context:** FR-008 rejects registrations that are not duplicates but would tie at match time. Clients benefit from telling "duplicate" apart from "ambiguous".
- **Decision:** Add `ErrMockAmbiguous` alongside `ErrMockAlreadyExists`. Both are carried in `ConflictError` with the conflicting mock's ID, and both map to `409 Conflict`.
- **Consequences:** This extends the error list in CLAUDE.md by one sentinel. Adapters must map both.

### ADR-006: UUIDv4 IDs from an injected reader
- **Context:** FR-001 needs a server-assigned unique ID. Dependencies are limited to the standard library, and randomness must be injectable.
- **Decision:** `NewID(r io.Reader)` reads 16 bytes, sets the version (4) and variant bits, and formats them as a lowercase UUID string. Production passes `crypto/rand.Reader`; tests pass a fixed reader.
- **Consequences:** IDs carry no time order, so pagination must sort by `createdAt`. That is a concern for `admin-api`.

### ADR-007: Deterministic precedence with tie-breakers
- **Context:** FR-007 orders candidates by static-before-parameter, then by criteria count. FR-008 prevents equal-precedence ties at registration, but `Select` must stay deterministic even with a stale or coarse candidate set (NFR-003).
- **Decision:** `Select` filters candidates that are active, have the same method and namespace, match the path and satisfy the criteria. It then picks the maximum under a total order:
  1. Compare path segments left to right; at the first position where one is static and the other a parameter, the static one wins.
  2. More criteria wins.
  3. Earlier `createdAt` wins.
  4. The lexicographically smaller `ID` wins.
  It is a single linear pass with no sorting and no allocation beyond the captured `Params`.
- **Consequences:** The result does not depend on input order. Rules 3 and 4 are never reached for mocks that passed `CheckRegistration`.

### ADR-008: Request path normalization mirrors mock path normalization
- **Context:** FR-004 makes `/users/` and `/users` the same mock path, so requests need the same treatment for matching to be consistent. AC-025 requires that a parameter never match an empty segment.
- **Decision:** `NormalizeRequestPath` collapses repeated `/` and drops the trailing `/`, then splits into segments. Percent-decoding of each segment is the Data Plane adapter's job (`mock-engine`), done after splitting so an encoded `/` stays inside its segment.
- **Consequences:** `GET /users/` resolves like `GET /users` and never matches `/users/{id}`. Empty segments cannot reach the matcher.

### ADR-009: Dot segments rejected at registration, not in `ParsePath`
- **Context:** FR-004 now rejects `.` and `..` segments when a mock is created or updated, but a mock stored before the rule must still load (FR-004 constraint, AC-052). `ParsePath` serves three callers: `build` for `New` and `Replace`, `build` again for `FromSnapshot` (embedded-storage/ADR-003), and the Admin listing `path` filter.
- **Decision:** `ParsePath` keeps accepting dot segments as static text. `build` takes an unexported flag that `New` and `Replace` set and `FromSnapshot` leaves unset; with it, a path that parsed and has a static segment equal to `.` or `..` adds a `path` field error to the others, so FR-013 still reports every failure at once. A parameter segment is never a dot segment, and a percent-encoded dot (`%2E`) is literal text in a mock path, as mock paths are stored literally (mock-engine/ADR-009).
- **Consequences:** No exported API changes. A data directory with such a mock still loads and the mock still answers. Updating it requires a new path; locking, unlocking, deleting and restoring it do not rebuild the definition and keep working. The listing `path` filter still accepts `/a/../b`, so such a mock can be found by its path.

## Risks

- **The ambiguity check is O(n) over mocks with the same namespace, method and shape.** Mitigation: `admin-api` and `mock-engine` pass only that bucket, which is small in practice. `CheckRegistration` does no allocation per comparison.
- **The signature format could collide if escaping is wrong.** Mitigation: unit tests with values containing the separator characters, and a property-style test that distinct canonical criteria produce distinct signatures.
- **Benchmarks for NFR-001 and NFR-002 do not fail the build.** Mitigation: the plan's last task records the benchmark results in the group review; a regression gate can be added to CI in Phase 2.
- **Mutable slices could leak from `Definition` into `Mock`.** Mitigation: constructors copy every slice and byte buffer. A unit test mutates the input after `New` and asserts the mock is unchanged.
