---
id: admin-api
title: Admin API
status: draft
version: 1
depends_on: [mock-domain, admin-auth]
---

# Admin API: Functional Specification

## Summary

This feature delivers the Admin API: the HTTP interface through which developers and CI suites create, read, update, delete, restore, lock, unlock, list and bulk-delete mocks. It applies the `mock-domain` validation rules and the `admin-auth` authentication and authorization policy at every endpoint, and it makes the server runnable as a process with its own Admin listener. Deletion is logical: a deleted mock stops being served but can be restored until a retention period ends. Until `embedded-storage` exists, mocks are kept in memory only.

## Problem & Goals

`mock-domain` defines what a valid mock is and `admin-auth` defines who may do what with it, but nothing yet lets a caller register a mock: there is no process to start and no endpoint to call. Developers and CI suites need a predictable, programmatic interface to manage mocks, including cleaning up after a test run (brief §3.1.5).

Goals:

- Every management operation of the brief (create, get, update, delete, lock, unlock, list with filters and pagination, bulk delete by namespace) is available through one versioned HTTP API.
- Every request is authenticated and every mutation is authorized by the `admin-auth` policy, with no endpoint able to bypass it.
- Every rejection has a stable status code and machine-readable error code, so that clients and CI scripts can react to it without parsing messages.
- A successful write is visible to the very next read.
- No deletion, single or bulk, is irreversible right away: a mock deleted by mistake can be restored for a configurable retention period (24 hours by default).
- The server starts from environment configuration with safe defaults, and refuses to start with an invalid configuration.

## Non-Goals

- Durable storage: mocks are lost when the process stops until feature `embedded-storage` provides persistence, startup rebuild and the background purge of expired mocks.
- The Data Plane: the mock listener, the routing index, request resolution, delays and the default `404` (feature `mock-engine`). This feature starts only the Admin listener.
- Health and readiness endpoints (`/healthz`, `/readyz`) (features `mock-engine` and `embedded-storage`).
- Placeholder syntax and its validation inside response bodies (feature `response-templating`).
- Partial updates (`PATCH`); an update always replaces the whole definition.
- Filtering by path prefix, full-text search, sorting options other than the fixed order, and total counts in listings.
- Bulk operations other than bulk delete (bulk create, bulk lock).
- Configuration through a file or command-line flags; the brief's optional config file is deferred.
- TLS on the Admin listener; the default bind address is loopback.
- Rate limiting of Admin requests.
- Immediate, irreversible deletion (purge): every deletion is logical and becomes permanent only when the retention period ends.
- Recovering a mock after its retention period has ended.

## Users & Scenarios

- **Developer (editor):** starts the server locally, registers a mock for an endpoint under development with `POST`, reads it back, adjusts it with `PUT`, locks it before a demo, and lists the mocks of a namespace to see what is registered.
- **CI suite (editor):** registers the mocks it needs in its own namespace at the start of a run, gets `409` if a mock with the same signature already exists, and bulk-deletes its namespace at the end, reading the skipped mocks from the response. The next run can register the same mocks again right away, because deleted mocks do not count as duplicates.
- **Administrator (admin):** configures the API keys and server limits through the environment, lists mocks by owner or locked state, and unlocks and removes mocks a team left behind. When a team reports that its mocks disappeared, lists the deleted mocks of that namespace, sees who deleted them, and restores them.
- **Client tooling:** scripts that page through listings with a cursor and branch on error codes such as `mock_not_found`, `mock_duplicate` or `mock_locked`.

## Functional Requirements

### FR-001: Server startup
The system must start as a single process that loads its configuration from the environment, validates it, and only then listens for Admin API requests on the configured address, which defaults to `127.0.0.1:8081`.

- **AC-001:** Given valid API keys and no other configuration, when the server starts, then it accepts Admin API requests on `127.0.0.1:8081` and not on any other interface.
- **AC-002:** Given an Admin address set to `127.0.0.1:9091`, when the server starts, then it accepts Admin API requests on that address.
- **AC-003:** Given an invalid API key configuration as defined by admin-auth/FR-002, when the server starts, then the process exits with a non-zero status before listening, and its error output states the cause without any key value.
- **AC-004:** Given an Admin address that cannot be bound, for example because it is in use, when the server starts, then the process exits with a non-zero status and an error that names the address.

### FR-002: Configurable limits
The system must take the Admin request body limit and the `mock-domain` server maximums from configuration, use documented defaults for any value not set, and refuse to start when a value is not a positive integer or when the body limit is smaller than the template limit.

The defaults are: Admin request body 262,144 bytes (256 KiB), `delay_ms` 30,000, `ttl_seconds` 86,400, template size 65,536 bytes (64 KiB), match criteria 16, response headers 32, and deleted-mock retention 86,400 seconds (24 hours).

- **AC-005:** Given no limit configuration, when a mock with `delay_ms: 30000` is created, then it is accepted, and when one with `delay_ms: 30001` is created, then it is rejected as invalid naming `delay_ms`.
- **AC-006:** Given a maximum delay configured as `5000`, when a mock with `delay_ms: 5001` is created, then it is rejected as invalid naming `delay_ms`.
- **AC-007:** Given a limit configured as `0`, `-1` or `abc`, when the server starts, then the process exits with a non-zero status and an error that names that setting.
- **AC-008:** Given a body limit of 32 KiB and a template limit of 64 KiB, when the server starts, then the process exits with a non-zero status and an error that names both settings.

### FR-003: Graceful shutdown
The system must, on an interrupt or termination signal, stop accepting new Admin requests, let in-flight requests finish for up to 10 seconds, and then exit with status `0`.

- **AC-009:** Given a running server with no request in flight, when it receives a termination signal, then it stops listening and the process exits with status `0`.
- **AC-010:** Given a request in flight, when the server receives a termination signal, then that request completes with its normal response, and a new connection attempt made after the signal is refused.

### FR-004: Every route authenticated
The system must authenticate every request to the Admin listener before routing it, so that unknown routes and unsupported methods are answered only to authenticated callers.

- **AC-011:** Given a request without a valid API key to an unknown route such as `GET /admin/v1/unknown` or `GET /`, when it is served, then the response is the `admin-auth` unauthenticated response (`401`), not `404`.
- **AC-012:** Given an authenticated request to an unknown route, when it is served, then the response has status `404` and error code `not_found`.
- **AC-013:** Given an authenticated `PATCH /admin/v1/mocks/{id}`, when it is served, then the response has status `405`, error code `method_not_allowed`, and an `Allow` header listing the supported methods.

### FR-005: Create a mock
The system must create a mock from `POST /admin/v1/mocks`, owned by the calling identity, and answer `201` with the mock's representation and a `Location` header with its URL.

- **AC-014:** Given the editor `bob` and a valid definition, when `bob` posts it, then the response has status `201`, a `Location` header `/admin/v1/mocks/<id>`, and a body whose `owner_id` is `bob`, `locked` is `false` and `id` is a new ID.
- **AC-015:** Given a definition that also carries `id`, `owner_id`, `locked`, `created_at`, `updated_at` or `expires_at`, when it is posted, then those values are ignored and the server-assigned values are returned.
- **AC-016:** Given an active mock, when a definition with the same signature is posted, then the response has status `409`, error code `mock_duplicate`, and the error names the existing mock's ID.
- **AC-017:** Given an active mock `GET /items` with header criterion `X-Env: prod`, when a mock `GET /items` with query criterion `page=1` is posted in the same namespace, then the response has status `409`, error code `mock_ambiguous`, and the error names the conflicting mock's ID.
- **AC-018:** Given a definition with an invalid namespace and an invalid status code, when it is posted, then the response has status `400`, error code `invalid_mock`, and a list naming both the `namespace` and `status_code` fields.

### FR-006: Request body handling
The system must accept a request body only as a single JSON object with content type `application/json`, within the configured body limit, and must reject any other body before applying it.

- **AC-019:** Given a `POST` or `PUT` with content type `text/plain` or no content type, when it is served, then the response has status `415` and error code `unsupported_media_type`.
- **AC-020:** Given content type `application/json; charset=utf-8`, when a valid definition is posted, then it is accepted.
- **AC-021:** Given a body that is not valid JSON, is a JSON value other than an object, or has data after the object, when it is posted, then the response has status `400` and error code `malformed_request`.
- **AC-022:** Given a body with an unknown field such as `stauts_code` or `response.bdy`, when it is posted, then the response has status `400`, error code `unknown_field`, and the error names the field by its full path.
- **AC-023:** Given a body one byte larger than the configured body limit, when it is posted, then the response has status `413`, error code `request_too_large`, and no mock is created.

### FR-007: Mock representation
The system must represent a mock in requests and responses as one JSON object with the fields below, so that the representation returned by a read can be sent back unchanged as an update.

| Field | Type | In requests | Meaning |
|---|---|---|---|
| `id` | string | ignored | Server-assigned mock ID. |
| `owner_id` | string | ignored | Identity that created the mock. |
| `locked` | boolean | ignored | Lock state; changed only by lock and unlock. |
| `created_at`, `updated_at` | string | ignored | RFC 3339 timestamps in UTC. |
| `expires_at` | string or `null` | ignored | Expiry time, `null` when the mock has no TTL. |
| `deleted_at`, `purge_at` | string or `null` | ignored | Deletion time and the end of its retention period; `null` unless the mock is deleted. |
| `deleted_by` | string or `null` | ignored | Identity that deleted the mock; `null` unless the mock is deleted. |
| `namespace` | string | optional | Defaults to `default`. |
| `method`, `path` | string | required | Request method and path template. |
| `match.headers`, `match.query` | object of string to string | optional | Header and query criteria; header names are returned lower-cased. |
| `response.status_code` | integer | required | Response status. |
| `response.headers` | array of `{name, value}` | optional | Response headers in order; names may repeat. |
| `response.body` | any JSON value | optional | A JSON body, returned as the same JSON value. |
| `response.body_text` | string | optional | A raw text body; requires a `Content-Type` response header. |
| `delay_ms`, `min_delay_ms`, `max_delay_ms` | integer | optional | Fixed delay or random range, in milliseconds. |
| `ttl_seconds` | integer | optional | Time to live. |

- **AC-024:** Given a mock created with `response.body` `{"user_id": "{{path.user_id | int}}", "tags": ["a"]}`, when it is read, then `response.body` is that same JSON value, not a string.
- **AC-025:** Given a mock created with `response.body_text` `<ok/>` and the header `Content-Type: application/xml`, when it is read, then `response.body_text` is `<ok/>` and `response.body` is absent.
- **AC-026:** Given a definition with both `response.body` and `response.body_text`, when it is posted, then the response has status `400`, error code `invalid_mock`, and the error names the `body` field.
- **AC-027:** Given a mock without a TTL, when it is read, then `expires_at` is `null`, and given a mock with `ttl_seconds: 60` created at `2026-11-25T10:00:00Z`, then `expires_at` is `2026-11-25T10:01:00Z`.
- **AC-028:** Given the representation returned by reading a mock, when its owner sends it unchanged as an update, then the update is accepted and the mock's definition is unchanged.

### FR-008: Get a mock
The system must return the representation of an active mock from `GET /admin/v1/mocks/{id}` to any authenticated identity, and answer `404` with error code `mock_not_found` for an ID that does not name an active mock.

- **AC-029:** Given a mock owned by `alice`, when the editor `bob` gets it by ID, then the response has status `200` and the mock's representation.
- **AC-030:** Given an ID that was never created, an ID of a deleted mock, an ID of an expired mock, or a value that is not a valid ID, when it is requested, then the response has status `404`, error code `mock_not_found`, and the error names the requested ID.

### FR-009: Update a mock
The system must replace the whole definition of an active mock from `PUT /admin/v1/mocks/{id}`, after the `admin-auth` ownership and lock checks, and answer `200` with the updated representation.

- **AC-031:** Given an unlocked mock with a delay owned by `bob`, when `bob` puts a valid definition without a delay, then the response has status `200` and the returned mock has no delay, a new `updated_at`, and the same `id`, `owner_id` and `created_at`.
- **AC-032:** Given an unlocked mock owned by `bob`, when the editor `carol` puts a valid definition, then the response has status `403`, error code `forbidden`, and the mock is unchanged.
- **AC-033:** Given a locked mock owned by `bob`, when `bob` puts a valid definition, then the response has status `423`, error code `mock_locked`, and the mock is unchanged.
- **AC-034:** Given a mock owned by `bob`, when the editor `carol` puts an invalid definition, then the response has status `403`, because authorization is checked before the definition is validated.
- **AC-035:** Given an unlocked mock owned by `bob`, when `bob` puts an invalid definition, then the response has status `400` with error code `invalid_mock`, and the mock is unchanged.
- **AC-036:** Given two active mocks `A` and `B`, when the owner of `A` puts the signature of `B` on `A`, then the response has status `409`, error code `mock_duplicate`, names `B`'s ID, and `A` is unchanged.
- **AC-037:** Given an ID that does not name an active mock, when a definition is put to it, then the response has status `404` with error code `mock_not_found`, and no mock is created.

### FR-010: Delete a mock
The system must delete an active mock logically from `DELETE /admin/v1/mocks/{id}` after the `admin-auth` ownership and lock checks, recording the deletion time and the deleting identity, and answer `204` with no body.

- **AC-038:** Given an unlocked mock owned by `bob` and a retention of 24 hours, when the admin `alice` deletes it at `2026-11-25T10:00:00Z`, then the response has status `204`, a later get of that ID returns `404`, and listing with `deleted=true` returns it with `deleted_at` `2026-11-25T10:00:00Z`, `deleted_by` `alice` and `purge_at` `2026-11-26T10:00:00Z`.
- **AC-039:** Given an unlocked mock owned by `bob`, when the editor `carol` deletes it, then the response has status `403` and the mock still exists.
- **AC-040:** Given a locked mock owned by `bob`, when the admin `alice` deletes it, then the response has status `423` and the mock still exists.
- **AC-041:** Given an ID that does not name an active mock, including the ID of a mock that is already deleted, when it is deleted, then the response has status `404` with error code `mock_not_found`.

### FR-011: Lock and unlock a mock
The system must lock an active mock from `POST /admin/v1/mocks/{id}/lock` and unlock it from `POST /admin/v1/mocks/{id}/unlock`, after the `admin-auth` lock policy, and answer `200` with the resulting representation.

- **AC-042:** Given an unlocked mock owned by `bob`, when `bob` locks it, then the response has status `200`, `locked` is `true`, and `updated_at` and `expires_at` are unchanged.
- **AC-043:** Given a locked mock owned by `bob`, when the admin `alice` unlocks it, then the response has status `200` and `locked` is `false`, and a following update by `bob` is accepted.
- **AC-044:** Given a mock owned by `bob`, when the editor `carol` locks or unlocks it, then the response has status `403` and the lock state is unchanged.
- **AC-045:** Given a locked mock, when its owner locks it again, then the response has status `200` and `locked` is `true`.
- **AC-046:** Given an ID that does not name an active mock, when it is locked or unlocked, then the response has status `404` with error code `mock_not_found`.

### FR-012: List mocks with filters
The system must list active mocks, or with `deleted=true` deleted mocks within their retention period, from `GET /admin/v1/mocks` to any authenticated identity, optionally filtered by `namespace`, `method`, `path`, `status_code`, `owner`, `locked` and `deleted`, where every filter is an exact match after the same normalization the mock received, and several filters combine with AND.

- **AC-047:** Given mocks in namespaces `a` and `b`, when the list is requested with `namespace=a`, then only the mocks of `a` are returned.
- **AC-048:** Given a mock with path `/users/{id}`, when the list is requested with `path=//users/{id}/`, then that mock is returned, and when it is requested with `path=/users`, then it is not.
- **AC-049:** Given locked and unlocked mocks of `bob` and `carol`, when the list is requested with `owner=bob&locked=true`, then only `bob`'s locked mocks are returned.
- **AC-050:** Given `method=get`, when the list is requested, then it filters by `GET`.
- **AC-051:** Given an expired mock, when the list is requested, then that mock is not returned.
- **AC-052:** Given an unknown query parameter, a repeated filter, or an invalid value such as `method=FETCH`, `status_code=abc` or `locked=yes`, when the list is requested, then the response has status `400`, error code `invalid_query`, and the error names the parameter.
- **AC-068:** Given an active mock and a deleted mock in namespace `a`, when the list is requested with `namespace=a`, then only the active mock is returned, and when it is requested with `namespace=a&deleted=true`, then only the deleted mock is returned.
- **AC-053:** Given no mock matches the filters, when the list is requested, then the response has status `200` and `mocks` is an empty array `[]`.

### FR-013: Cursor pagination
The system must return listings in pages, ordered by creation time and then by ID, with a page size set by `limit` (default 50, from 1 to 500), and an opaque `next_cursor` that is present only when more mocks may follow.

- **AC-054:** Given 120 matching mocks and no `limit`, when the caller follows `next_cursor` until it is absent, then it receives pages of 50, 50 and 20 mocks, in creation order, each mock exactly once.
- **AC-055:** Given a listing in progress, when mocks are created or deleted between two page requests, then every mock that existed for the whole iteration is returned exactly once.
- **AC-056:** Given `limit=0`, `limit=501`, `limit=abc`, or a `cursor` that the server did not issue, when the list is requested, then the response has status `400` and error code `invalid_query` naming the parameter.
- **AC-057:** Given a `cursor` issued for one set of filters, when it is used with different filters, then the response has status `400` and error code `invalid_query` naming `cursor`.

### FR-014: Bulk delete by namespace
The system must logically delete, from `DELETE /admin/v1/mocks?namespace=<ns>` with an optional `owner` filter, every active mock of that namespace that the caller may delete under the `admin-auth` bulk deletion policy, and answer `200` with the deleted IDs and the skipped mocks with their reasons.

- **AC-058:** Given a namespace with an unlocked mock of `bob`, a locked mock of `bob` and an unlocked mock of `carol`, when `bob` bulk-deletes it, then the response has status `200`, `deleted` lists the first mock's ID, and `skipped` lists the other two with reasons `locked` and `forbidden`.
- **AC-059:** Given the same namespace, when the admin `alice` bulk-deletes it with `owner=carol`, then only `carol`'s mock is deleted and `skipped` is `[]`.
- **AC-060:** Given an empty namespace, or a namespace in which every mock is skipped, when it is bulk-deleted, then the response has status `200`, and every empty list is rendered as `[]`, never `null` or absent.
- **AC-069:** Given a namespace with two active mocks of `bob` and one mock of `bob` that is already deleted, when `bob` bulk-deletes it, then `deleted` lists only the two active mocks, and all three are listed with `deleted=true`.
- **AC-061:** Given a bulk delete without `namespace`, or with an invalid namespace, when it is requested, then the response has status `400`, error code `invalid_query`, and nothing is deleted.

### FR-015: Uniform error responses
The system must answer every rejected Admin request with the `admin-auth` JSON error body `{"error":{"code","message","mock_id"}}`, a stable error code, and no internal detail, extended with `fields` for invalid definitions.

| Status | Code | Cause |
|---|---|---|
| 400 | `malformed_request`, `unknown_field`, `invalid_mock`, `invalid_query` | Body or query cannot be accepted. |
| 401 | `unauthenticated` | admin-auth/FR-004. |
| 403 | `forbidden` | admin-auth/FR-008, admin-auth/FR-010. |
| 404 | `mock_not_found`, `not_found` | Unknown mock or route. |
| 405 | `method_not_allowed` | Unsupported method on a known route. |
| 409 | `mock_duplicate`, `mock_ambiguous` | mock-domain/FR-006, mock-domain/FR-008. |
| 413 | `request_too_large` | Body over the configured limit. |
| 415 | `unsupported_media_type` | Body not `application/json`. |
| 423 | `mock_locked` | admin-auth/FR-009. |
| 500 | `internal` | Unexpected failure. |

- **AC-062:** Given an invalid definition, when it is rejected, then the body's `error.fields` is an array of objects with `field` and `message`, one per invalid field.
- **AC-063:** Given an unexpected internal failure while serving a request, when it is answered, then the response has status `500`, error code `internal`, and the body contains no error text, stack trace or stored data.

### FR-016: Security headers
The system must send, on every Admin response including errors and `401`, the headers `X-Content-Type-Options: nosniff`, `Cache-Control: no-store`, `X-Frame-Options: DENY`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` and `Referrer-Policy: no-referrer`.

- **AC-064:** Given a successful get, a `404`, a `413` and a `401`, when each response is received, then each carries all five headers with those exact values.

### FR-017: Writes are atomic and immediately visible
The system must apply each create, update, delete, restore, lock and unlock completely or not at all, and must make an acknowledged change visible to every request that starts after the acknowledgment.

- **AC-065:** Given a create that returned `201`, when the mock is read immediately afterwards by another identity, then it is returned.
- **AC-066:** Given a write that fails because storing it fails, when it is answered with `500`, then a following read shows the state from before the write.
- **AC-067:** Given 100 concurrent creates of definitions with the same signature, when they complete, then exactly one returns `201` and the other 99 return `409` with error code `mock_duplicate`.

### FR-018: Restore a deleted mock
The system must restore a deleted mock within its retention period from `POST /admin/v1/mocks/{id}/restore` when the caller is the mock's owner or an `admin`, making it active again with its definition, owner, lock state, creation, update and expiry times unchanged, and answer `200` with its representation.

- **AC-070:** Given a mock of `bob` deleted by mistake, when `bob` restores it within the retention period, then the response has status `200`, `deleted_at`, `deleted_by` and `purge_at` are `null`, every other field is as before the deletion, and a get of that ID returns it.
- **AC-071:** Given a deleted mock owned by `bob`, when the admin `alice` restores it, then it is restored, and when the editor `carol` restores it, then the response has status `403`, error code `forbidden`, and the mock stays deleted.
- **AC-072:** Given an ID that does not name a deleted mock within its retention period, including an active mock and a mock whose retention period has ended, when it is restored, then the response has status `404` with error code `mock_not_found`.
- **AC-073:** Given a deleted mock whose own `expires_at` has passed, when it is restored, then the response has status `404` with error code `mock_not_found` and the mock stays deleted.

### FR-019: Deleted mocks do not take part in registration
The system must treat deleted mocks as absent when checking duplicates and ambiguity for a create or an update, and must check a restored mock against the active mocks as if it were being created.

- **AC-074:** Given a deleted mock, when a definition with the same signature is posted, then it is accepted with a new ID.
- **AC-075:** Given a deleted mock and an active mock with the same signature, when the deleted mock is restored, then the response has status `409`, error code `mock_duplicate`, names the active mock's ID, and the deleted mock stays deleted and restorable.

### FR-020: End of the retention period
The system must make a deleted mock permanently unrecoverable once its `purge_at` time is reached: it can no longer be listed, read or restored.

- **AC-076:** Given a mock deleted at `2026-11-25T10:00:00Z` with a retention of 24 hours, when the time is `2026-11-26T09:59:59Z`, then it is listed with `deleted=true` and can be restored, and when the time is `2026-11-26T10:00:00Z`, then it is not listed and restoring it returns `404`.
- **AC-077:** Given a retention configured as `3600`, when a mock is deleted at `10:00:00Z`, then its `purge_at` is `11:00:00Z`.

## Non-Functional Requirements

- **NFR-001:** Creating a mock takes p99 < 5 ms with 10,000 active mocks registered, on the CI reference machine.
- **NFR-002:** Listing one page of 500 mocks takes p99 < 20 ms with 10,000 active mocks registered, on the CI reference machine.
- **NFR-003:** A single-mock get, measured with 50 concurrent clients, sustains ≥ 5,000 requests per second on the CI reference machine.

## Constraints

- Validation, signature, duplicate and ambiguity rules are those of `mock-domain`; authentication and authorization are those of `admin-auth`. This feature applies them and must not redefine them.
- `owner_id` always comes from the authenticated identity, never from the request body (CLAUDE.md security rules, admin-auth/FR-007).
- The Admin and Data Plane listeners are separate (brief §3.2); this feature starts only the Admin listener, and the Admin API never serves mocked responses.
- The `401`, `403` and `423` responses and their error body are those already delivered by `admin-auth` (FR-004, FR-012), and their codes must not change.
- Configuration comes from environment variables only, like the API keys of `admin-auth`.
- Deleted mocks never answer Data Plane requests; feature `mock-engine` must treat them like absent mocks.
- The architecture layout in `CLAUDE.md` must list `internal/config`, introduced by `admin-auth`.

## Open Questions


## Glossary

- **Admin API:** the authenticated HTTP interface on the Admin listener used to manage mocks.
- **Admin listener:** the network address on which the Admin API is served, separate from the Data Plane listener.
- **Active mock:** a mock that has not expired (`mock-domain`) and has not been deleted; only active mocks can be read, updated, locked or unlocked, and expired mocks are invisible to the Admin API.
- **Deleted mock:** a mock removed by a single or bulk delete; it no longer answers requests or counts for duplicates, and can be restored until its retention period ends.
- **Retention period:** how long a deleted mock stays restorable, from `deleted_at` to `purge_at`; configurable, 24 hours by default.
- **Restore:** making a deleted mock active again with the same ID and definition.
- **Mock representation:** the JSON object that describes a mock in Admin requests and responses (FR-007).
- **Read-only fields:** `id`, `owner_id`, `locked`, `created_at`, `updated_at` and `expires_at`; accepted in requests and ignored.
- **Cursor:** an opaque value returned by a listing that lets the caller request the next page with the same filters.
- **Bulk delete:** a single request that logically deletes every mock of a namespace, optionally of one owner, that the caller is allowed to delete.
- **Error code:** the stable, machine-readable `error.code` of an error response.
- **Skipped mock:** a mock selected by a bulk delete but not deleted, reported with reason `forbidden` or `locked`.
