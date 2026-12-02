---
id: mock-domain
title: Mock Domain Model
status: draft
version: 1
functional_hash: "sha256:f5bf6271de3403ba88269815686bdc0e18f8e3c2b4d8644fdccdba575a3ad501"
technical_hash: "sha256:510dcb2b704fb10465f748bbbf20a8719fb1240ad8a9638a4346d18a6840828f"
---

# Mock Domain Model: Implementation Plan

All code lives in `internal/domain/mock` (package `mock`) and uses only the standard library. Every test carries a `// covers: AC-###` comment and is named `Test<Unit>_<Scenario>_<Expected>`. Each group must pass `gofmt -l .` (no output), `go vet ./...` and `go test -race ./...`.

## G1: Module, errors and simple value objects
- layer: domain/value-objects
- depends_on: []
- goal: The Go module exists and the package exposes the domain errors, `Limits`, `ID`, `Namespace` and `Method`, all with passing unit tests.

### T1.1: Go module, domain errors and limits
- covers: [FR-013]
- files: [go.mod, internal/domain/mock/errors.go, internal/domain/mock/errors_test.go, internal/domain/mock/limits.go]
- done_when: `go build ./...` succeeds; `ValidationError` lists its `FieldError`s in a stable order and satisfies `errors.Is(err, ErrInvalidMock)`; `ConflictError` unwraps to its `Kind` (`ErrMockAlreadyExists` or `ErrMockAmbiguous`) and exposes `ConflictingID`.
- verify: TestValidationError_.*|TestConflictError_.*

Create `go.mod` (`module github.com/darkcarard/go-mock-server`, `go 1.27`, ADR-001). Add the sentinels `ErrInvalidMock`, `ErrMockAlreadyExists` and `ErrMockAmbiguous` (ADR-005), the types `FieldError`, `ValidationError` (with `Is`) and `ConflictError` (with `Unwrap`), and the `Limits` struct with documented fields.

### T1.2: UUIDv4 mock IDs
- covers: [FR-001]
- files: [internal/domain/mock/id.go, internal/domain/mock/id_test.go]
- done_when: `NewID` produces a lowercase UUIDv4 from a given reader (version and variant bits set), wraps reader errors, and `ParseID` accepts exactly that format.
- verify: TestNewID_.*|TestParseID_.*

Implement `ID`, `NewID(io.Reader)` and `ParseID` (ADR-006). Tests use a fixed byte reader and a failing reader.

### T1.3: Namespace and method value objects
- covers: [FR-002, AC-004, AC-005, AC-006, FR-003, AC-007, AC-008]
- files: [internal/domain/mock/namespace.go, internal/domain/mock/namespace_test.go, internal/domain/mock/method.go, internal/domain/mock/method_test.go]
- done_when: `ParseNamespace(nil)` returns `default`; `suite-42` is accepted; `Suite_42`, `-suite`, `""` and a 64-character name fail with a `namespace` field error; `ParseMethod("get")` returns `GET`; `""` and `FETCH` fail with a `method` field error.
- verify: TestParseNamespace_.*|TestParseMethod_.*

Implement `Namespace`, `DefaultNamespace`, `ParseNamespace(*string)`, `Method` and `ParseMethod`, both returning a `FieldError` on failure so the entity can collect them.

## G2: Path template and match criteria
- layer: domain/value-objects
- depends_on: [G1]
- goal: Mock paths are parsed, normalized and matched against request segments, and match criteria are canonicalized, evaluated and compared for mutual exclusion.

### T2.1: Path template, normalization and matching
- covers: [FR-004, AC-009, AC-010, AC-011, AC-012, FR-007]
- files: [internal/domain/mock/path.go, internal/domain/mock/path_test.go]
- done_when: `/api/v1/user/{user_id}` parses with one parameter; `//api//users/` normalizes to `/api/users`; `/Users` and `/users` stay different; every invalid form listed in AC-012 fails with a `path` field error; `Shape()` ignores parameter names; `NormalizeRequestPath` mirrors the normalization (ADR-008); `Match` captures parameters and never matches an empty or missing segment.
- verify: TestParsePath_.*|TestNormalizeRequestPath_.*|TestPathTemplate_Match_.*|TestPathTemplate_Shape_.*

Implement `Segment`, `PathTemplate` (normalized form, segments, shape, parameter names), `ParsePath`, `NormalizeRequestPath`, `Match` and `Params`.

### T2.2: Match criteria
- covers: [FR-005, AC-013, AC-014, AC-015, AC-016, AC-017, FR-008, FR-012, AC-045]
- files: [internal/domain/mock/criteria.go, internal/domain/mock/criteria_test.go]
- done_when: `x-env: prod` satisfies `X-Env: prod`; `X-Env: Prod`, a missing header, `?Page=1` and `?page=2` do not satisfy their criteria; only the first value is compared (through a fake `RequestAttributes`); duplicate header names (any case) or query names fail naming the criterion; 17 criteria with a maximum of 16 fail with a `criteria` field error; `Excludes` is true only when both share a name with a different value.
- verify: TestParseCriteria_.*|TestCriteria_Satisfied_.*|TestCriteria_Excludes_.*

Implement `Criterion`, `Criteria` (lower-cased header names, sorted lists, `Len`), `ParseCriteria(headers, query []Criterion, lim Limits)`, `RequestAttributes`, `Satisfied` and `Excludes`.

## G3: Response and delay
- layer: domain/value-objects
- depends_on: [G1]
- goal: Response specifications and delay specifications are validated against the server limits and stored in their final form.

### T3.1: Response specification
- covers: [FR-009, AC-030, AC-031, AC-032, AC-033, AC-034, AC-035, FR-012, AC-044]
- files: [internal/domain/mock/response.go, internal/domain/mock/response_test.go]
- done_when: The AC-030 response is accepted; status `199` and `600` fail on `status_code`; invalid JSON, text without `Content-Type`, and a body on `204`/`304` fail on `body`; a JSON body without `Content-Type` gets `application/json`; a body of exactly `MaxTemplateBytes` passes and one byte more fails on `body`; more than `MaxResponseHeaders` headers fail on `response_headers`; input slices are copied.
- verify: TestParseResponse_.*

Implement `BodyKind`, `Header`, `Response` and `ParseResponse(status int, headers []Header, kind BodyKind, body []byte, lim Limits)`, collecting every `FieldError`.

### T3.2: Delay specification
- covers: [FR-010, AC-036, AC-037, AC-038]
- files: [internal/domain/mock/delay.go, internal/domain/mock/delay_test.go]
- done_when: `delay_ms: 250` gives a fixed delay; `100`–`500` gives a range; a fixed delay with a range, a half range, `min > max`, a negative value and a value above `MaxDelayMs` each fail naming the offending field; no values give `DelayNone`.
- verify: TestParseDelay_.*

Implement `DelayKind`, `Delay` (with getters) and `ParseDelay(delayMs, minMs, maxMs *int64, lim Limits)`.

## G4: Mock entity and signature
- layer: domain/entity
- depends_on: [G2, G3]
- goal: A validated, immutable `Mock` can be created and replaced from a `Definition`, carries its signature and expiry, and reports every validation failure at once.

### T4.1: Signature
- covers: [FR-006, AC-020]
- files: [internal/domain/mock/signature.go, internal/domain/mock/signature_test.go]
- done_when: Signatures are equal for the same criteria declared in a different order or with header names in a different case, and for paths that differ only in parameter names; values containing separator characters cannot make two different definitions collide.
- verify: TestComputeSignature_.*

Implement `Signature` and `computeSignature(Namespace, Method, PathTemplate, Criteria)` with escaped values (ADR-004).

### T4.2: Definition, Mock, TTL and update
- covers: [FR-001, AC-001, AC-002, AC-003, FR-002, AC-004, FR-011, AC-039, AC-040, AC-041, AC-042, FR-013, AC-046, FR-014, AC-049]
- files: [internal/domain/mock/definition.go, internal/domain/mock/mock.go, internal/domain/mock/mock_test.go]
- done_when: `New` sets the given ID and owner, `locked=false`, `createdAt=now`; `Replace` keeps ID, owner, `createdAt` and `locked`; a nil namespace becomes `default`; TTL boundaries at 10:00:59/10:01:00 hold; no TTL never expires; an update resets or removes the expiry; `ttl_seconds` of 0, negative or above the maximum fails; an invalid namespace and status code are both reported; an update without delay clears it; mutating the input after `New` does not change the mock; an empty owner fails on `owner_id`.
- verify: TestNew_.*|TestMock_Replace_.*|TestMock_IsActive_.*

Implement `Definition`, `OwnerID`, `Mock` with getters that copy, `New`, `Replace` and `IsActive`, composing the value-object parsers and collecting all `FieldError`s (ADR-002, ADR-003).

### T4.3: Validation benchmark
- covers: [NFR-001]
- files: [internal/domain/mock/mock_bench_test.go]
- done_when: `BenchmarkNew_MaxSizes` builds a definition at every configured maximum (body, criteria, response headers) and runs `New`; its result is recorded in the group review.
- verify: BenchmarkNew_MaxSizes

Add the benchmark for NFR-001. It does not fail the build (see the Risks in the technical spec).

## G5: Registration rules and match precedence
- layer: domain/rules
- depends_on: [G4]
- goal: Duplicate and ambiguous registrations are rejected with the conflicting mock's ID, and `Select` deterministically picks the winning active mock for a request.

### T5.1: Duplicate and ambiguity checks
- covers: [FR-006, AC-018, AC-019, AC-021, FR-008, AC-027, AC-028, AC-029, FR-014, AC-047, AC-048]
- files: [internal/domain/mock/registration.go, internal/domain/mock/registration_test.go]
- done_when: `GET /users/{user_id}` conflicts with `GET /users/{id}` in the same namespace as `ErrMockAlreadyExists`; another namespace and an expired mock do not conflict; `X-Env: staging` is accepted next to `X-Env: prod`; `page=1` next to `X-Env: prod` fails with `ErrMockAmbiguous` naming the conflicting ID; `X-Env: prod` plus `page=1` is accepted; a mock replaced by itself is accepted; updating `A` to the signature of `B` fails as a duplicate.
- verify: TestCheckRegistration_.*

Implement `CheckRegistration(candidate, existing, now)`: skip the candidate's own ID and inactive mocks, check the signature first, then the ambiguity rule with `Criteria.Excludes` on equal namespace, method, shape and criteria count.

### T5.2: Match precedence
- covers: [FR-007, AC-022, AC-023, AC-024, AC-025, AC-026, FR-011, AC-043, NFR-003]
- files: [internal/domain/mock/precedence.go, internal/domain/mock/precedence_test.go]
- done_when: `/users/me` beats `/users/{id}`; `/users/me/{section}` beats `/users/{id}/orders`; the criteria-count rule holds with and without `X-Env: prod`; `GET /users/` does not match `/users/{id}`; no match returns `ok=false`; an expired mock never wins; 10,000 runs over shuffled candidates (seeded `math/rand/v2` in the test only) always return the same mock, including when the tie-breakers on `createdAt` and `ID` are needed.
- verify: TestSelect_.*

Implement `Request` and `Select` as one linear pass under the total order in ADR-007, returning the captured `Params`.

### T5.3: Precedence benchmark
- covers: [NFR-002]
- files: [internal/domain/mock/precedence_bench_test.go]
- done_when: `BenchmarkSelect_50Candidates` runs `Select` over 50 active candidates sharing method and shape; its result is recorded in the group review.
- verify: BenchmarkSelect_50Candidates

Add the benchmark for NFR-002. It does not fail the build.

## Amendment A1: Reject dot segments in mock paths
- motivation: A mock path such as `/a/../b` was accepted as static text, although most HTTP clients resolve dot segments before sending, so such a mock is unreachable for them and its intent is unclear. FR-004 now rejects `.` and `..` segments when a mock is created or updated, while mocks stored before the rule still load. It changes what FR-004 accepts, so it is not a fix, and it is one rule in one package, so it is not a new feature. The backlog's second item, reporting every path error at once, was dropped: FR-013 already holds per field.

## G6: Dot segments in mock paths
- layer: domain/rules
- depends_on: [G5]
- goal: Creating or updating a mock whose path has a `.` or `..` segment fails with a `path` error, while a stored mock with such a path still rebuilds.

### T6.1: Registration rule for dot segments
- covers: [FR-004, FR-013, AC-050, AC-051, AC-052]
- files: [internal/domain/mock/mock.go, internal/domain/mock/snapshot.go, internal/domain/mock/mock_test.go, internal/domain/mock/snapshot_test.go]
- done_when: `New` and `Replace` reject a path that parses and has a static segment equal to `.` or `..` with one `path` field error reported together with the definition's other failures; `/a/.../b`, `/a/..b/c` and `/.well-known/openid` are accepted; `FromSnapshot` rebuilds a snapshot whose path is `/a/../b`, and `Replace` on the rebuilt mock with the same path fails on `path`.
- verify: TestNew_.*|TestMock_Replace_.*|TestFromSnapshot_.*

`build` takes an unexported flag set by `New` and `Replace` only (ADR-009); `ParsePath` is unchanged.

### T6.2: README path rule
- covers: [FR-004]
- files: [README.md]
- done_when: The README's `path` field row says that `.` and `..` segments are rejected.
- verify: TestNew_.*
