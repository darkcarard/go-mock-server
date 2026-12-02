---
id: mock-engine
title: Mock Engine
status: draft
version: 1
depends_on: [mock-domain, admin-api, response-templating]
---

# Mock Engine: Functional Specification

<!--
Describe WHAT the system must do and WHY. Do not describe HOW.
Guardrails: docs/SPEC_GUIDELINES.md. Run `sdd spec lint` before approving.
-->

## Summary

This feature delivers the Data Plane: a second listener that answers HTTP requests with the mocks registered through the Admin API. It selects the namespace, resolves the winning mock with the `mock-domain` precedence rules, renders its response with `response-templating`, applies its delay, and answers a default response when nothing matches. It also serves the health and readiness endpoints under a reserved path prefix.

## Problem & Goals

Developers and CI suites can register mocks (`admin-api`), but no request can reach them yet: there is no listener that serves mocked responses. The brief's core promise, a stand-in for an unavailable API that test suites can call, is still missing.

Goals:

- Every active mock answers the requests it matches, in its namespace, with its declared status, headers, rendered body and delay.
- Resolution is deterministic and never touches storage: an acknowledged Admin write is visible to the next Data Plane request.
- Every request the engine cannot answer with a mock gets a stable, machine-readable error response that tells the caller why.
- Resolution overhead stays within the brief's budget of p99 < 1 ms at 10,000 registered mocks.
- Orchestrators and scripts can tell when the server is alive and ready to serve.

## Non-Goals

- Authentication on mocked endpoints (brief §3.2, "optional, configurable"); deferred to a later feature and recorded in `docs/BACKLOG.md`.
- Persistence, rebuilding the index from storage at startup, and the background purge (feature `embedded-storage`); this feature serves the volatile in-memory repository of `admin-api`.
- Matching on the request body, and request-body template sources (deferred by the brief).
- Answering `HEAD` with a `GET` mock, automatic `OPTIONS` or CORS handling: a request matches only mocks of its own method.
- A diagnostic response header naming the mock that answered; responses carry only what the mock declares.
- A configurable body for the no-match response; only its status is configurable.
- TLS, rate limiting and request journaling on the Data Plane.
- Multi-instance index synchronization (brief Phase 2).
- Selecting the namespace by listener, port or host name; a client that cannot send a header uses the namespace prefix of FR-016.
- Inbound adapters for the other protocols of brief Phase 3.

## Users & Scenarios

- **Developer:** registers `GET /api/v1/user/{user_id}` in the `default` namespace and points their application at the Data Plane. `GET /api/v1/user/123` answers the rendered body with `user_id: 123`; a typo in the path answers `404` naming the method and path, so the mistake is obvious.
- **CI suite:** registers its mocks in namespace `suite-42`, sends `X-Mock-Namespace: suite-42` on every request, and runs in parallel with other suites that mock the same routes in other namespaces. It registers a mock with `delay_ms: 5000` to check its client's 2-second timeout; when the client gives up, the server stops waiting too.
- **Application under test that cannot send headers:** its production HTTP client only lets the test change the base URL. The suite sets it to `http://127.0.0.1:8080/_mockserver/ns/suite-42`, so `GET /api/v1/user/123` reaches the Data Plane as `/_mockserver/ns/suite-42/api/v1/user/123` and is answered by the mock `GET /api/v1/user/{user_id}` of namespace `suite-42`, without any change to the client's code.
- **Test author debugging a mock:** a mock whose template needs `?q=` is called without it and answers `500` with `render_failed`, naming `query.q`, instead of a malformed body.
- **Orchestrator or startup script:** polls `/_mockserver/readyz` and starts the test suite once it answers `200`.

## Functional Requirements

### FR-001: Data Plane listener
The system must start a Data Plane listener, separate from the Admin listener, on a configured address that defaults to `127.0.0.1:8080`, and must refuse to start when that address is invalid, cannot be bound, or equals the Admin address.

- **AC-001:** Given no Data Plane address configuration, when the server starts, then it serves mocked responses on `127.0.0.1:8080` and not on any other interface.
- **AC-002:** Given a Data Plane address set to `0.0.0.0:9090`, when the server starts, then it serves mocked responses on port `9090` of every interface.
- **AC-003:** Given a Data Plane address that cannot be bound, or that equals the Admin address, when the server starts, then the process exits with a non-zero status and an error that names the Data Plane address setting.
- **AC-004:** Given a running server, when an Admin API route such as `GET /admin/v1/mocks` is requested on the Data Plane listener, then it is resolved as a mocked request, and when a mocked route is requested on the Admin listener, then it is answered by the Admin API, never by a mock.

### FR-002: Graceful shutdown of both listeners
The system must, on an interrupt or termination signal, stop accepting new requests on both listeners, let in-flight requests on both finish within the shutdown period of admin-api/FR-003, cancel any delay still pending when that period ends, and then exit with status `0`.

- **AC-005:** Given a Data Plane request in flight with no delay, when the server receives a termination signal, then that request completes with its normal response and a new connection attempt to either listener is refused.
- **AC-006:** Given a Data Plane request waiting on a 30-second delay, when the server receives a termination signal, then the process exits with status `0` within the shutdown period without waiting for the delay to end.

### FR-003: Namespace selection
The system must resolve each Data Plane request in the namespace named by its namespace prefix (FR-016) or, without one, by its `X-Mock-Namespace` header, use `default` when the request carries neither, and reject a request whose header value is not a valid namespace name as defined by mock-domain/FR-002.

- **AC-007:** Given an active mock `GET /items` only in namespace `suite-a`, when `GET /items` is requested with `X-Mock-Namespace: suite-a`, then that mock answers, and when it is requested with `X-Mock-Namespace: suite-b` or without the header, then the no-match response is returned.
- **AC-008:** Given active mocks `GET /items` in `default` and in `suite-a` with different bodies, when `GET /items` is requested without the header, then the `default` mock answers.
- **AC-009:** Given the header `X-Mock-Namespace` with the value `Suite_42`, or an empty value, when the request is served, then the response has status `400` and error code `invalid_namespace`.
- **AC-010:** Given the header `X-Mock-Namespace` sent twice with `suite-a` and then `suite-b`, when the request is served, then it is resolved in `suite-a`.

### FR-004: Request path matching
The system must match the request path against mock paths after normalizing it as in mock-domain/FR-004, comparing static segments case-sensitively after percent-decoding each segment, and must take each path parameter value as the percent-decoded content of its segment.

- **AC-011:** Given an active mock `GET /users/{id}`, when `GET //users/42/` is requested, then the mock answers with `path.id` equal to `42`.
- **AC-012:** Given an active mock `GET /Users`, when `GET /users` is requested, then the no-match response is returned.
- **AC-013:** Given an active mock `GET /files/{name}`, when `GET /files/a%2Fb` is requested, then the mock answers with `path.name` equal to `a/b`, and when `GET /files/a/b` is requested, then the no-match response is returned.
- **AC-014:** Given an active mock `GET /café`, when `GET /caf%C3%A9` is requested, then the mock answers.
- **AC-015:** Given an active mock `GET /search`, when `GET /search?q=x` is requested, then the mock answers, because the query string is not part of the path.

### FR-005: Resolution among active mocks
The system must answer each request with the mock chosen by mock-domain/FR-007 among the active mocks of the request's namespace whose method equals the request method exactly, and must treat a deleted or expired mock exactly like an absent one, without waiting for it to be purged.

- **AC-016:** Given active mocks `GET /users/me` and `GET /users/{id}`, when `GET /users/me` is requested, then the `/users/me` mock answers, and when `GET /users/7` is requested, then the `/users/{id}` mock answers.
- **AC-017:** Given an active mock `GET /items` and no `HEAD` mock, when `HEAD /items` is requested, then the no-match response is returned.
- **AC-018:** Given a mock deleted through the Admin API, whether within or after its retention period, when a request it used to match is served, then the response is the one that would be returned had the mock never existed.
- **AC-019:** Given a mock with `ttl_seconds: 60` created at 10:00:00, when it is requested at 10:00:59, then it answers, and when it is requested at 10:01:00, then the response is the one that would be returned had the mock never existed.
- **AC-020:** Given a request with a method that no mock may declare, such as `TRACE` or `FETCH`, when it is served, then the no-match response is returned.

### FR-006: Header and query values
The system must compare header names case-insensitively, compare header values, query names and query values exactly as received with no whitespace trimming, and use only the first value of a repeated header or query parameter, both for match criteria and for template values.

- **AC-021:** Given an active mock with the query criterion `tag=a` whose body contains `{{query.tag}}`, when `?tag=a&tag=b` is requested, then the mock answers with `a` rendered, and when `?tag=b&tag=a` is requested, then it does not match.
- **AC-022:** Given an active mock with the header criterion `X-Env: prod` whose body contains `{{header.X-Tag}}`, when a request carries `x-env: prod` and the header `X-Tag` twice with `a` and then `b`, then the mock answers with `a` rendered.
- **AC-023:** Given an active mock with the header criterion `X-Env: prod`, when a request carries `X-Env: prod ` with a trailing space, then the criterion is not satisfied.
- **AC-024:** Given an active mock with the query criterion `name=a b`, when `?name=a%20b` or `?name=a+b` is requested, then the criterion is satisfied.

### FR-007: Matched response
The system must answer a matched request with the mock's status code, its rendered response headers, and its rendered body, taking the `Content-Type` from the rendered headers and defaulting to `application/json` for a JSON body, and must serve a body without placeholders byte-for-byte as registered.

- **AC-025:** Given the mock `GET /api/v1/user/{user_id}` with status `200` and the body `{"user_id": "{{path.user_id | int}}", "user_ref": "{{path.user_id}}"}`, when `GET /api/v1/user/123` is requested, then the response has status `200`, `Content-Type: application/json`, and the body `{"user_id": 123, "user_ref": "123"}`.
- **AC-026:** Given a mock with status `201`, the header `Location: /users/{{path.id}}` and a text body with `Content-Type: text/plain`, when it answers for `/users/9`, then the response has status `201`, `Location: /users/9`, `Content-Type: text/plain`, and the rendered text body.
- **AC-027:** Given a mock with the header `Content-Type: application/{{query.fmt}}`, when it answers `?fmt=xml`, then the response has `Content-Type: application/xml`.
- **AC-028:** Given a mock with status `204` and no body, when it answers, then the response has status `204` and no body.
- **AC-029:** Given a mock whose body has no placeholders, when it answers any matching request, then the response body is byte-for-byte the registered body.

### FR-008: Default no-match response
The system must answer a request that no active mock matches with a configured status, `404` by default, and the JSON body `{"error":{"code":"no_mock_matched","message","method","path","namespace"}}`, and must refuse to start when the configured status is not an integer from 400 to 599.

- **AC-030:** Given no configuration and no matching mock, when `POST /orders?x=1` is requested in namespace `suite-a`, then the response has status `404`, `Content-Type: application/json`, error code `no_mock_matched`, `method` `POST`, `path` `/orders` and `namespace` `suite-a`.
- **AC-031:** Given the no-match status configured as `501`, when an unmatched request is served, then the response has status `501` with the same body.
- **AC-032:** Given the no-match status configured as `200`, `600` or `abc`, when the server starts, then the process exits with a non-zero status and an error that names that setting.

### FR-009: Render failures
The system must answer `500` with the JSON body `{"error":{"code","message","mock_id"}}` when rendering a matched mock fails, with code `response_too_large` when the rendered size limit of response-templating/FR-011 is exceeded and `render_failed` for any other rendering failure, naming the failing placeholder in the message, and without applying the mock's delay.

- **AC-033:** Given a mock with `delay_ms: 2000` whose body contains `{{query.q}}`, when it is requested without `q`, then the response has status `500`, error code `render_failed`, the mock's ID, a message that names `query.q`, and it is sent without waiting for the delay.
- **AC-034:** Given a mock whose body contains `{{path.id | int}}`, when `/users/abc` is requested, then the response has status `500`, error code `render_failed`, and a message that names `path.id`.
- **AC-035:** Given a maximum rendered size of 1 MiB and a mock whose rendering for a request would exceed it, when that request is served, then the response has status `500` and error code `response_too_large`.

### FR-010: Response delay
The system must wait the mock's fixed delay, or a duration drawn uniformly from its range with both bounds included, before sending a matched response, must stop waiting and send nothing when the client disconnects, and must not delay any other request.

- **AC-036:** Given a mock with `delay_ms: 300`, when it is requested, then the response is not sent before 300 ms have passed.
- **AC-037:** Given a mock with `min_delay_ms: 100` and `max_delay_ms: 500`, when it is requested 1,000 times, then every delay is between 100 ms and 500 ms inclusive, and both halves of that range are drawn from.
- **AC-038:** Given a mock with `delay_ms: 30000`, when the client disconnects after 1 second, then the server stops waiting for that request and no response is written.
- **AC-039:** Given a request waiting on a 5-second delay, when another request to a mock without a delay is served at the same time, then that other response is not delayed.

### FR-011: Admin writes visible to the Data Plane
The system must make every acknowledged Admin write (create, update, delete, restore and bulk delete) visible to every Data Plane request that starts after the acknowledgment, and must resolve each request against a set of mocks that reflects all or none of each write.

- **AC-040:** Given a create of `GET /new` that returned `201`, when `GET /new` is requested immediately afterwards, then the new mock answers.
- **AC-041:** Given an update of a mock's body that returned `200`, when a matching request starts afterwards, then it answers the new body.
- **AC-042:** Given a bulk delete of namespace `suite-a` that returned `200`, when a request to any of the deleted mocks starts afterwards, then the no-match response is returned, while skipped locked mocks keep answering.
- **AC-043:** Given a write that fails with `500` because storing it fails, when a matching request is served afterwards, then it answers as before the write.
- **AC-044:** Given a request already waiting on its mock's delay, when that mock is updated or deleted, then the request completes with the response it had already resolved.

### FR-012: Reserved path prefix
The system must reserve the path prefix `/_mockserver` for server endpoints: it must reject the creation or update of a mock whose normalized path is `/_mockserver` or starts with `/_mockserver/`, and must never resolve a Data Plane request under that prefix as a mock, except the rest of a request under the namespace prefix `/_mockserver/ns/` (FR-016).

- **AC-045:** Given the path `/_mockserver/healthz` or `/_mockserver/x/{id}`, when a mock is created or updated, then it is rejected with status `400`, error code `invalid_mock`, and an error that names the `path` field.
- **AC-046:** Given the paths `/_mockserverx` and `/api/_mockserver`, when a mock is created with either, then it is accepted, because neither is under the reserved prefix.
- **AC-047:** Given a Data Plane request to `/_mockserver/unknown`, when it is served, then the response has status `404` and error code `not_found`, whatever the configured no-match status.

### FR-013: Health and readiness endpoints
The system must answer `GET /_mockserver/healthz` with `200` while the process is serving, and `GET /_mockserver/readyz` with `200` once both listeners accept requests and the mock index is loaded, and `503` otherwise, both with a JSON body that states the status and ignoring the namespace header.

- **AC-048:** Given a running server, when `GET /_mockserver/healthz` is requested, then the response has status `200` and the body `{"status":"ok"}`.
- **AC-049:** Given a server whose listeners accept requests and whose index is loaded, when `GET /_mockserver/readyz` is requested, then the response has status `200` and the body `{"status":"ready"}`.
- **AC-050:** Given a server that has received a termination signal and is draining, when `GET /_mockserver/readyz` is requested on a connection still open, then the response has status `503` and the body `{"status":"not_ready"}`.
- **AC-051:** Given `POST /_mockserver/healthz`, when it is served, then the response has status `405`, error code `method_not_allowed`, and the header `Allow: GET`.
- **AC-052:** Given the header `X-Mock-Namespace: Suite_42`, when `GET /_mockserver/healthz` is requested, then the response has status `200`.

### FR-014: Engine error responses
The system must send every response it generates itself (no-match, render failure, invalid namespace, namespace conflict, health and readiness, reserved-path errors) with `Content-Type: application/json` and `Cache-Control: no-store`, and must not add any header to a matched mock's response that the mock does not declare, other than the protocol headers needed to deliver it.

- **AC-053:** Given a no-match `404`, a `400 invalid_namespace` and a `500 render_failed`, when each response is received, then each has `Content-Type: application/json` and `Cache-Control: no-store`.
- **AC-054:** Given a mock that declares only `Content-Type: text/plain`, when it answers, then the response carries no `Cache-Control`, `X-Mock-*` or security header added by the server.

### FR-015: Request logging
The system must log one structured entry per Data Plane request with its namespace, method, normalized path, the matched mock ID if any, the status sent, and the duration, and must never log header values, query strings or request bodies.

- **AC-055:** Given a request `GET /users/42?token=s3cr3t` with `Authorization: Bearer abc` that a mock answers, when its log entry is written, then it contains the namespace, `GET`, `/users/42`, the mock ID, the status and the duration, and contains neither `s3cr3t` nor `abc`.
- **AC-056:** Given a client that disconnects during a delay, when its log entry is written, then it records that the client disconnected and no status was sent.

### FR-016: Namespace prefix
The system must treat a Data Plane request whose path starts with the segments `_mockserver` and `ns` as a request in the namespace named by the next segment, valid as defined by mock-domain/FR-002, whose path is the rest after that segment, or `/` when nothing follows. It must reject the request when that segment is missing or not a valid namespace name, and when the request also carries an `X-Mock-Namespace` header whose first value names a different namespace.

- **AC-057:** Given an active mock `GET /items` only in namespace `suite-a`, when `GET /_mockserver/ns/suite-a/items` is requested without the header, then that mock answers, and when `GET /_mockserver/ns/suite-b/items` is requested, then the no-match response is returned.
- **AC-058:** Given an active mock `GET /users/{id}` in namespace `suite-a` whose body is `{"id": "{{path.id}}", "q": "{{query.q}}"}`, when `GET /_mockserver/ns/suite-a/users/42?q=x` is requested, then the body is `{"id": "42", "q": "x"}`.
- **AC-059:** Given an active mock `GET /` in namespace `suite-a`, when `GET /_mockserver/ns/suite-a` or `GET /_mockserver/ns/suite-a/` is requested, then that mock answers.
- **AC-060:** Given a request to `/_mockserver/ns/Suite_42/items`, `/_mockserver/ns/` or `/_mockserver/ns`, when it is served, then the response has status `400` and error code `invalid_namespace`.
- **AC-061:** Given an active mock `GET /items` in namespace `suite-a`, when `GET /_mockserver/ns/suite-a/items` is requested with `X-Mock-Namespace: suite-a`, then that mock answers; with `X-Mock-Namespace: suite-b`, then the response has status `400` and error code `namespace_conflict`; and with `X-Mock-Namespace: Suite_42`, then the response has status `400` and error code `invalid_namespace`.
- **AC-062:** Given no matching mock, when `POST /_mockserver/ns/suite-a/orders?x=1` is requested, then the no-match response has `method` `POST`, `path` `/orders` and `namespace` `suite-a`, and a `400 namespace_conflict` has `Content-Type: application/json` and `Cache-Control: no-store`.
- **AC-063:** Given a running server, when `GET /_mockserver/ns/suite-a/_mockserver/healthz` is requested, then the no-match response is returned with `path` `/_mockserver/healthz`, because the rest of the path is only ever resolved as a mock path.
- **AC-064:** Given a request `GET /_mockserver/ns/suite-a/users/42?token=s3cr3t` that a mock answers, when its log entry is written, then it contains the namespace `suite-a` and the path `/users/42`, and does not contain `s3cr3t`.

## Non-Functional Requirements

- **NFR-001:** With 10,000 active mocks spread over 100 namespaces, resolving and answering a request for a mock with a 1 KiB body and 5 placeholders, excluding any configured delay, takes p99 < 1 ms on the CI reference machine.
- **NFR-002:** While Admin writes run at 100 per second, Data Plane resolution latency for the workload of NFR-001 stays at p99 < 1 ms.
- **NFR-003:** A mock without a delay and with a static 1 KiB body sustains ≥ 20,000 requests per second with 50 concurrent clients on the CI reference machine.
- **NFR-004:** With 1,000 concurrent requests on mocks with `delay_ms: 500`, every response is sent no earlier than 500 ms and p99 no later than 550 ms after its request was received.
- **NFR-005:** With 10,000 concurrent requests waiting on a 30-second delay whose clients then disconnect, the server releases every waiting request within 1 second of the disconnects.

## Constraints

- Matching, precedence, expiry and the meaning of match criteria are those of `mock-domain`; rendering, sources and type filters are those of `response-templating`; deletion and retention are those of `admin-api`. This feature applies them and must not redefine them.
- The Data Plane never reads storage while serving a request (brief §3.3); it reads only the in-memory index.
- Resolution must not depend on HTTP, so that the other protocol adapters of brief Phase 3 can reuse it (brief §2).
- The Admin and Data Plane listeners stay separate (brief §3.2); neither serves the other's routes.
- Delays are capped by the server-wide maximum already enforced at registration (mock-domain/FR-010); this feature introduces no new delay limit.
- Configuration comes from environment variables only, like the rest of the server (admin-api constraints).
- The reserved-prefix rule of FR-012 extends the path validation of mock-domain/FR-004 and is reported like any other validation failure (mock-domain/FR-013). It is specified here, without reopening `mock-domain` or `admin-api`, and this feature's plan carries the changes to their code.
- The namespace prefix of FR-016 only selects the namespace and the path: everything else about the request (method, path matching of FR-004, header and query values, templates, delays, the readiness gate while the index loads, and the authentication of `data-plane-auth`) applies to the rest of the path exactly as to a request without the prefix.
- When `embedded-storage` rebuilds the index at startup, `/_mockserver/readyz` must answer `503` until the rebuild completes; this feature defines readiness for the in-memory repository, whose index starts empty and loaded.

## Open Questions


## Glossary

- **Data Plane:** the listener and engine that answer requests with registered mocks.
- **Data Plane listener:** the network address on which mocked responses are served, separate from the Admin listener.
- **Mock index:** the in-memory structure the Data Plane resolves requests against; it reflects every acknowledged Admin write.
- **Resolution:** choosing, for one request, the namespace and the winning active mock, or concluding there is none.
- **No-match response:** the response sent when no active mock matches a request.
- **Engine response:** any response the server generates itself rather than a mock: no-match, render failure, invalid namespace, namespace conflict, health, readiness and reserved-path errors.
- **Reserved prefix:** the path prefix `/_mockserver`, used for server endpoints and never resolved as a mock, except the rest of a request under the namespace prefix.
- **Namespace prefix:** the leading path `/_mockserver/ns/<namespace>` of a Data Plane request, which selects its namespace; the rest of the path is matched as the request path.
- **Render failure:** a matched mock whose response cannot be rendered for a given request (response-templating/FR-006, response-templating/FR-007, response-templating/FR-009, response-templating/FR-011).
- **Active mock:** a mock that has not expired (`mock-domain`) and has not been deleted (`admin-api`).
