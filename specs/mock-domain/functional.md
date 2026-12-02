---
id: mock-domain
title: Mock Domain Model
status: draft
version: 1
depends_on: []
---

# Mock Domain Model: Functional Specification

## Summary

This feature defines the mock definition model shared by the Control Plane and the Data Plane: what a mock is, which namespace it belongs to, how long it lives, what makes two mocks duplicates (their signature), which mock wins when several could answer the same request (match precedence), and which definitions are valid. It serves every later feature (`admin-auth`, `admin-api`, `response-templating`, `mock-engine`, `embedded-storage`), which build on these rules instead of redefining them.

## Problem & Goals

Developers and CI suites register mocks concurrently and expect every request to resolve to exactly one predictable mock. Without a single, explicit model, the Admin API and the resolution engine could disagree about what is a duplicate, which mock wins, or when a mock has expired. That would make tests flaky and allow silent overwrites.

Goals:

- One definition of a valid mock, enforced the same way wherever a mock is created or updated.
- Deterministic resolution: for a given set of active mocks and a given request, the same mock always wins, and ambiguous registrations are rejected at registration time.
- Isolation between parallel suites through namespaces, and automatic expiry through an optional TTL.
- Every invalid definition is rejected with an error that names the offending field.

## Non-Goals

- Authentication, roles, ownership checks and lock enforcement (feature `admin-auth`).
- HTTP endpoints, DTOs, pagination and listing filters (feature `admin-api`).
- Placeholder syntax, template sources and type filters (feature `response-templating`).
- The routing index, request-time matching performance, delay execution and the default `404` response (feature `mock-engine`).
- Persistence and the background purge of expired mocks (feature `embedded-storage`).
- Matching on the request body, and binary response bodies (deferred by the brief).
- Rejecting or resolving `.` and `..` segments in request paths on the Data Plane (feature `mock-engine`): a request path is matched segment by segment, and a path parameter may capture `.` or `..` like any other text.

## Users & Scenarios

- **Developer:** registers a mock for an endpoint that does not exist yet, possibly with a path parameter, and expects any conflicting registration to be rejected instead of silently replacing theirs.
- **CI suite:** registers a set of mocks in its own namespace, optionally with a TTL, runs its tests in parallel with other suites that use the same routes in other namespaces, and relies on its mocks expiring if the cleanup step never runs.
- **Mock resolution (Data Plane):** given a request and its namespace, asks which active mock wins, and gets the same answer every time.

## Functional Requirements

### FR-001: Mock identity and ownership fields
The system must give every mock a server-assigned unique ID, an `owner_id` taken from the authenticated identity that created it, a `locked` flag that defaults to `false`, and a creation time, and must keep the ID, `owner_id` and creation time unchanged across updates.

- **AC-001:** Given a valid definition and the identity `alice`, when the mock is created, then it receives a new unique ID, `owner_id` is `alice`, `locked` is `false` and its creation time is the current time.
- **AC-002:** Given a definition that carries an `owner_id` or an ID, when the mock is created, then those values are ignored and replaced by the server-assigned ID and the creating identity.
- **AC-003:** Given an existing mock, when it is updated with a new definition, then its ID, `owner_id` and creation time are unchanged.

### FR-002: Namespace assignment
The system must assign every mock to exactly one namespace, using `default` when none is given, and must accept only namespace names of 1 to 63 characters made of lowercase letters, digits and `-`, starting and ending with a letter or digit.

- **AC-004:** Given a definition without a namespace, when it is validated, then the mock belongs to the namespace `default`.
- **AC-005:** Given the namespace `suite-42`, when the definition is validated, then it is accepted.
- **AC-006:** Given the namespace `Suite_42`, `-suite`, an empty string, or a 64-character name, when the definition is validated, then it is rejected with an error that names the `namespace` field.

### FR-003: HTTP method
The system must require exactly one HTTP method among `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE` and `OPTIONS`, accepting it in any letter case and storing it in upper case.

- **AC-007:** Given the method `get`, when the definition is validated, then it is accepted and stored as `GET`.
- **AC-008:** Given a missing method or the method `FETCH`, when the definition is validated, then it is rejected with an error that names the `method` field.

### FR-004: Path template and normalization
The system must accept a path that starts with `/` and contains no query string or fragment, where a segment is either static text or a parameter `{name}` that occupies the whole segment, and must normalize it by collapsing repeated `/` and removing a trailing `/` (except for the root path `/`), keeping letter case as given. It must reject a path that has a segment equal to `.` or `..` when a mock is created or updated.

- **AC-009:** Given the path `/api/v1/user/{user_id}`, when the definition is validated, then it is accepted with one parameter named `user_id`.
- **AC-010:** Given the path `//api//users/`, when it is normalized, then the result is `/api/users`.
- **AC-011:** Given the paths `/Users` and `/users`, when they are normalized, then they remain different paths.
- **AC-012:** Given a path that does not start with `/`, contains `?` or `#`, has a parameter that does not fill its segment (such as `/user-{id}`), has an invalid parameter name (anything other than a letter or `_` followed by letters, digits or `_`), or repeats a parameter name, when the definition is validated, then it is rejected with an error that names the `path` field.

- **AC-050:** Given the path `/a/../b`, `/a/./b`, `/..` or `/files/../{name}`, when a definition with it is created or updated, then it is rejected with an error that names the `path` field and says that `.` and `..` segments are not allowed.
- **AC-051:** Given the path `/a/.../b`, `/a/..b/c` or `/.well-known/openid`, when the definition is validated, then it is accepted, because none of its segments is exactly `.` or `..`.
- **AC-052:** Given a mock with the path `/a/../b` stored before this rule, when the server rebuilds it from storage, then it loads and answers as before, and an update that keeps that path is rejected with an error that names the `path` field.

### FR-005: Match criteria
The system must let a mock declare optional header and query criteria, each requiring an exact value for a named header or query parameter, where header names are compared case-insensitively and header values, query names and query values are compared case-sensitively.

- **AC-013:** Given a mock with the header criterion `X-Env: prod`, when a request carries the header `x-env: prod`, then the criterion is satisfied.
- **AC-014:** Given a mock with the header criterion `X-Env: prod`, when a request carries `X-Env: Prod` or does not carry `X-Env`, then the criterion is not satisfied.
- **AC-015:** Given a mock with the query criterion `page=1`, when a request carries `?page=1`, then the criterion is satisfied, and when it carries `?Page=1` or `?page=2`, then it is not.
- **AC-016:** Given a request that carries several values for a criterion's header or query parameter, when the criterion is evaluated, then only the first value is compared.
- **AC-017:** Given a definition that declares the same header name twice (in any letter case) or the same query name twice, when it is validated, then it is rejected with an error that names the duplicated criterion.

### FR-006: Signature and duplicate detection
The system must compute a signature from the namespace, the method, the normalized path with parameter names ignored, and the set of match criteria, and must reject the creation of a mock whose signature equals that of an active mock as a duplicate.

- **AC-018:** Given an active mock `GET /users/{id}` in namespace `default`, when a mock `GET /users/{user_id}` with no criteria is created in `default`, then it is rejected as a duplicate.
- **AC-019:** Given an active mock `GET /users/{id}` in namespace `suite-a`, when the same mock is created in namespace `suite-b`, then it is accepted.
- **AC-020:** Given two definitions whose criteria are the same set declared in a different order or with header names in a different letter case, when their signatures are compared, then they are equal.
- **AC-021:** Given an expired mock that has not been purged yet, when a mock with the same signature is created, then it is accepted.

### FR-007: Match precedence
The system must choose, among the active mocks of the request's namespace and method whose path and criteria match the request, the mock whose path has a static segment at the first segment position where the candidate paths differ, and among candidates with the same path shape, the one with the most match criteria.

- **AC-022:** Given active mocks `GET /users/me` and `GET /users/{id}`, when a request `GET /users/me` is resolved, then `/users/me` wins.
- **AC-023:** Given active mocks `GET /users/{id}/orders` and `GET /users/me/{section}`, when a request `GET /users/me/orders` is resolved, then `/users/me/{section}` wins.
- **AC-024:** Given active mocks `GET /items` with no criteria and `GET /items` with the criterion `X-Env: prod`, when a request `GET /items` with `X-Env: prod` is resolved, then the mock with the criterion wins, and without that header the mock with no criteria wins.
- **AC-025:** Given an active mock `GET /users/{id}`, when a request `GET /users/` is resolved, then the mock does not match, because a parameter never matches an empty segment.
- **AC-026:** Given no active mock that matches the request, when it is resolved, then the result is "no match".

### FR-008: Ambiguous registration rejected
The system must reject the creation or update of a mock when an active mock in the same namespace, with the same method and path shape, has the same number of match criteria and no criterion on the same header or query name with a different value, because a single request could match both with equal precedence.

- **AC-027:** Given an active mock `GET /items` with `X-Env: prod`, when a mock `GET /items` with `X-Env: staging` is created, then it is accepted.
- **AC-028:** Given an active mock `GET /items` with `X-Env: prod`, when a mock `GET /items` with the query criterion `page=1` is created, then it is rejected as ambiguous, naming the conflicting mock ID.
- **AC-029:** Given an active mock `GET /items` with `X-Env: prod`, when a mock `GET /items` with `X-Env: prod` and `page=1` is created, then it is accepted.

### FR-009: Response specification
The system must require a response with a status code from 200 to 599, optional response headers, and an optional body that is either JSON, which must be valid JSON, or raw text, which requires a `Content-Type` response header.

- **AC-030:** Given status `201`, the header `Location: /users/1` and the JSON body `{"user_id": "{{path.user_id | int}}"}`, when the definition is validated, then it is accepted.
- **AC-031:** Given the status `199` or `600`, when the definition is validated, then it is rejected with an error that names the `status_code` field.
- **AC-032:** Given a JSON body that is not valid JSON, when the definition is validated, then it is rejected with an error that names the `body` field.
- **AC-033:** Given a raw text body without a `Content-Type` response header, when the definition is validated, then it is rejected with an error that names the `body` field.
- **AC-034:** Given a JSON body and no `Content-Type` response header, when the definition is validated, then the response content type is `application/json`.
- **AC-035:** Given the status `204` or `304` and a non-empty body, when the definition is validated, then it is rejected with an error that names the `body` field.

### FR-010: Delay specification
The system must accept either no delay, a fixed delay `delay_ms`, or a random range `min_delay_ms`–`max_delay_ms`, with every value a non-negative integer no greater than the server-wide maximum delay.

- **AC-036:** Given `delay_ms: 250` and a server maximum of `30000`, when the definition is validated, then it is accepted as a fixed delay.
- **AC-037:** Given `min_delay_ms: 100` and `max_delay_ms: 500`, when the definition is validated, then it is accepted as a random range.
- **AC-038:** Given `delay_ms` together with a range, only one of `min_delay_ms` and `max_delay_ms`, `min_delay_ms` greater than `max_delay_ms`, a negative value, or a value above the server maximum, when the definition is validated, then it is rejected with an error that names the offending field.

### FR-011: Time to live and expiry
The system must accept an optional `ttl_seconds`, a positive integer no greater than the server-wide maximum, set the expiry time to the time of creation or update plus `ttl_seconds`, and consider a mock expired from its expiry time onwards.

- **AC-039:** Given `ttl_seconds: 60` and a mock created at 10:00:00, when the time is 10:00:59, then the mock is active, and when the time is 10:01:00, then it is expired.
- **AC-040:** Given a mock without `ttl_seconds`, when any amount of time passes, then it never expires.
- **AC-041:** Given a mock created at 10:00:00 with `ttl_seconds: 60`, when it is updated at 10:00:30 with `ttl_seconds: 60`, then it expires at 10:01:30, and when it is updated without `ttl_seconds`, then it no longer expires.
- **AC-042:** Given `ttl_seconds` of `0`, a negative value, or a value above the server maximum, when the definition is validated, then it is rejected with an error that names the `ttl_seconds` field.
- **AC-043:** Given an expired mock, when a request it would match is resolved, then the mock does not take part in matching.

### FR-012: Size limits
The system must reject a definition whose body exceeds the server-wide maximum template size, or whose number of match criteria or response headers exceeds its server-wide maximum.

- **AC-044:** Given a maximum template size of 64 KiB, when a definition with a 64 KiB body is validated, then it is accepted, and when its body is one byte larger, then it is rejected with an error that names the `body` field.
- **AC-045:** Given a maximum of 16 match criteria, when a definition declares 17, then it is rejected with an error that names the criteria fields.

### FR-013: Validation error reporting
The system must report every validation failure of a definition at once, each naming the offending field and the reason, rather than only the first failure.

- **AC-046:** Given a definition with an invalid namespace and an invalid status code, when it is validated, then the result is an invalid-mock error listing both the `namespace` and the `status_code` failures.

### FR-014: Update semantics
The system must apply an update as a full replacement of the mock's definition, validated with the same rules as a creation, excluding the mock itself from duplicate and ambiguity checks.

- **AC-047:** Given an existing mock, when it is updated with its own unchanged definition, then the update is accepted.
- **AC-048:** Given two active mocks `A` and `B` with different signatures, when `A` is updated to the signature of `B`, then the update is rejected as a duplicate.
- **AC-049:** Given an existing mock with a delay, when it is updated with a definition without a delay, then the mock no longer has a delay.

## Non-Functional Requirements

- **NFR-001:** Validating a single definition at the maximum allowed sizes takes p99 < 100 µs on the CI reference machine.
- **NFR-002:** Choosing the winning mock among 50 candidates that share a method and path shape takes p99 < 10 µs, so that resolution stays within the brief's p99 < 1 ms budget at 10,000 registered mocks.
- **NFR-003:** Given the same set of active mocks and the same request, precedence selection returns the same mock in 100% of 10,000 repeated runs with randomized insertion order.

## Constraints

- The rules in this spec must not depend on any transport protocol, so that the protocols planned for later phases can reuse them (brief §2).
- Server-wide maximums (delay, `ttl_seconds`, template size, number of match criteria and of response headers) are configuration values; this feature validates against them but does not define their defaults.
- Ownership and locking policy (who may update, delete, lock or unlock a mock) is defined by `admin-auth`; this feature only defines the `owner_id` and `locked` fields.
- Validating placeholder syntax inside bodies is defined by `response-templating`; this feature only requires a JSON body to be valid JSON.
- The dot-segment rule of FR-004 applies only when a mock is created or updated. A mock rebuilt from storage is not rejected for it, in the same way that `embedded-storage` does not apply the current limits to stored mocks, so a data directory that loaded before this rule still loads.

## Open Questions


## Glossary

- **Mock:** a registered definition that pairs request match rules with a response specification.
- **Namespace:** an isolated group of mocks; mocks in different namespaces never conflict or match each other's requests.
- **Signature:** the identity of a mock's match rules (namespace, method, normalized path, match criteria); two mocks with the same signature are duplicates.
- **Match criteria:** the header and query conditions a request must satisfy, in addition to method and path.
- **Active mock:** a mock that has not expired.
- **Normalized path:** a path after collapsing repeated `/` and removing the trailing `/`; letter case is preserved.
- **Path shape:** the sequence of static and parameter segments of a normalized path, with parameter names ignored.
- **Ambiguous registration:** a registration that would let one request match two mocks with equal precedence.
- **Expiry time:** the time of the last creation or update plus `ttl_seconds`.
