---
id: data-plane-auth
title: Data Plane Authentication
status: draft
version: 1
functional_hash: "sha256:494c49716ca80fa5855f9ad7ec8f53628538385a92e54be25eed6385cfc7056e"
technical_hash: "sha256:8a9a0ffd62d1c230f3956bfde9370374be9e033ef68ffafa78965e880de71a7e"
---

# Data Plane Authentication: Implementation Plan

## G1: Auth in the mock domain
- layer: domain/mock
- depends_on: []
- goal: A mock can carry a validated auth block that decides, in constant time, whether a request's attributes hold an accepted credential, and the block survives construction, replacement and snapshots without entering the signature.

### T1.1: Auth block validation
- covers: [FR-004, FR-006, AC-010, AC-011, AC-012, AC-018]
- files: [internal/domain/mock/auth.go, internal/domain/mock/auth_test.go, internal/domain/mock/definition.go, internal/domain/mock/limits.go]
- done_when: ParseAuth accepts a valid bearer or api_key block and rejects every case of FR-004 and an unauthorized_response with a status outside 400–599 or a faulty template, each as a FieldError on `auth` whose reason names indexes, never credential values. The rejection response is compiled with ParseResponse.
- verify: go test -race ./internal/domain/mock -run 'TestParseAuth'

Add `AuthDefinition`, `ResponseDefinition`, `Definition.Auth`, `Limits.MaxAuthCredentials`, the `Auth` type with its scheme, header, lookup name, credentials and optional rejection `Response`, and `ParseAuth` (ADR-001, ADR-003).

### T1.2: Credential check and challenge
- covers: [FR-002, FR-003, FR-005, AC-005, AC-006, AC-007, AC-008, AC-009, NFR-001, NFR-002]
- files: [internal/domain/mock/auth.go, internal/domain/mock/auth_test.go, internal/domain/mock/auth_bench_test.go]
- done_when: Auth.Accepts parses `Bearer <token>` (scheme case-insensitive, one space) or reads the first value of the API key header, and compares it with every credential with subtle.ConstantTimeCompare without returning early (ADR-002). Challenge returns `Bearer realm="mockserver"` or `ApiKey header="<header>"`. The benchmark reports p99 over 16 credentials, and the timing test logs the median spread per shared prefix length and asserts the 5% bound only with MOCKSERVER_CI_REFERENCE=1.
- verify: go test -race ./internal/domain/mock -run 'TestAuth' && go test ./internal/domain/mock -run '^$' -bench 'BenchmarkAuthAccepts' -benchtime 2000x

### T1.3: Mocks carry the auth block
- covers: [FR-001, FR-004, FR-007, AC-013, AC-022]
- files: [internal/domain/mock/mock.go, internal/domain/mock/snapshot.go, internal/domain/mock/mock_test.go, internal/domain/mock/snapshot_test.go, internal/domain/mock/signature_test.go]
- done_when: build calls ParseAuth with the path's parameter names and collects its errors with the others. Mock.Auth returns the block. Snapshot and FromSnapshot round-trip it, and unlimitedLimits sets MaxAuthCredentials to math.MaxInt. Two definitions that differ only in auth have equal signatures.
- verify: go test -race ./internal/domain/mock -run 'TestNew|TestReplace|TestSnapshot|TestSignature'

## G2: Engine use cases
- layer: application/engine
- depends_on: [G1]
- goal: The Data Plane use cases can tell whether a matched mock lets a request through and render its custom rejection, and registration keeps treating auth-only differences as duplicates.

### T2.1: Authorize and RenderRejection
- covers: [FR-006, FR-007, AC-004, AC-017]
- files: [internal/application/engine/auth.go, internal/application/engine/auth_test.go]
- done_when: Authorize is true for an unprotected mock and otherwise delegates to Auth.Accepts. RenderRejection renders the unauthorized_response with the request's values under the configured maximum rendered size, returning the domain's RenderError unchanged on failure.
- verify: go test -race ./internal/application/engine -run 'TestAuthorize|TestRenderRejection'

### T2.2: Auth-only differences are duplicates
- covers: [FR-007, AC-022]
- files: [internal/application/admin/service_test.go]
- done_when: Creating a mock whose definition equals an active one except for an auth block fails with ErrMockAlreadyExists.
- verify: go test -race ./internal/application/admin -run 'TestCreate.*Auth'

## G3: Adapters
- layer: adapters
- depends_on: [G2]
- goal: The Data Plane rejects requests without an accepted credential as specified, the Admin API reads and writes the auth block, and the embedded store persists it under format version 2.

### T3.1: Data Plane rejection
- covers: [FR-005, FR-006, FR-007, FR-008, AC-004, AC-014, AC-015, AC-016, AC-017, AC-019, AC-021, AC-023, AC-024]
- files: [internal/adapters/inbound/httpmock/handler.go, internal/adapters/inbound/httpmock/respond.go, internal/adapters/inbound/httpmock/log.go, internal/adapters/inbound/httpmock/handler_test.go, internal/adapters/inbound/httpmock/log_test.go]
- done_when: serveMock calls Authorize before Render. A rejection is written at once, without the delay: the rendered unauthorized_response through writeMock, a render failure through writeRenderFailure, or the default 401 with WWW-Authenticate and code `unauthorized`. The access log records the outcome `unauthorized` and never a credential.
- verify: go test -race ./internal/adapters/inbound/httpmock -run 'TestHandler.*Auth|TestLog.*Auth'

### T3.2: Auth in the Admin API representation
- covers: [FR-001, FR-004, AC-001, AC-002, AC-025]
- files: [internal/adapters/inbound/httpadmin/dto.go, internal/adapters/inbound/httpadmin/dto_test.go, internal/adapters/inbound/httpadmin/mocks_test.go]
- done_when: The request and response representations carry `auth` (scheme, header, credentials, unauthorized_response), omitted when absent. A read representation sent back as an update leaves the mock unchanged. A body/body_text conflict in unauthorized_response is reported on `auth`. A 400 for a definition with a credential never contains that credential.
- verify: go test -race ./internal/adapters/inbound/httpadmin -run 'Test.*Auth'

### T3.3: Embedded store format version 2
- covers: [FR-001, AC-003]
- files: [internal/adapters/outbound/storage/embedded/record.go, internal/adapters/outbound/storage/embedded/open.go, internal/adapters/outbound/storage/embedded/record_test.go, internal/adapters/outbound/storage/embedded/open_test.go]
- done_when: Records encode and decode the optional `auth` member. The store reads format versions 1 and 2, writes 2 for a new file, and upgrades a version 1 file's marker to 2 in one transaction on open (ADR-004). A file of any other version is still refused unchanged.
- verify: go test -race ./internal/adapters/outbound/storage/embedded -run 'TestRecord.*Auth|TestOpen.*Version'

## G4: Configuration and end-to-end checks
- layer: config and entrypoint
- depends_on: [G3]
- goal: The server reads the credential limit from its environment, and the built binary protects, rejects, persists and logs as specified.

### T4.1: MOCKSERVER_MAX_AUTH_CREDENTIALS
- covers: [FR-004, AC-011]
- files: [internal/config/server.go, internal/config/server_test.go]
- done_when: The variable is read as a positive integer with default 16 and passed into mock.Limits. An invalid value stops startup with an error naming it.
- verify: go test -race ./internal/config -run 'TestLoadServer'

### T4.2: Integration tests over the built binary
- covers: [FR-001, FR-005, FR-006, FR-007, FR-008, AC-001, AC-003, AC-014, AC-017, AC-020, AC-024]
- files: [cmd/mockserver/main_integration_test.go, cmd/mockserver/storage_integration_test.go]
- done_when: Over HTTP, a protected mock answers an accepted token and rejects a missing one with the default 401, a custom rejection renders its template, a protected `/users/me` rejects instead of falling through to `/users/{id}`, the rejection is logged without the token, and a protected mock keeps its auth block and rejection after a restart of the embedded store.
- verify: go test -race -tags=integration ./cmd/mockserver -run 'TestMockserver_.*Auth|TestStorage_.*Auth'

## G5: Documentation
- layer: docs
- depends_on: [G4]
- goal: Users can protect a mock from the README alone, and know that its credentials are test fixtures.

### T5.1: Document auth in the README
- covers: [FR-001, FR-002, FR-003, FR-005, FR-006, FR-007]
- files: [README.md]
- done_when: The README documents the `auth` block with a bearer and an api_key example, the default and custom rejection, that auth is checked after matching and skips the delay, the MOCKSERVER_MAX_AUTH_CREDENTIALS limit, and warns that the credentials are returned by the Admin API and must not be real secrets.
- verify: gofmt -l . && go vet ./... && go test -race ./...
