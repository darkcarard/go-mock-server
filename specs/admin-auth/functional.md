---
id: admin-auth
title: Admin Authentication and Authorization
status: draft
version: 1
depends_on: [mock-domain]
---

# Admin Authentication and Authorization: Functional Specification

## Summary

This feature protects mock management. It authenticates every Admin API request with a static API key bound to an identity and a role (`admin` or `editor`), and it defines the authorization policy for mocks: who may read, create, update, delete, lock and unlock them, and how locked mocks are protected. The `admin-api` feature applies this policy in its endpoints instead of redefining it.

## Problem & Goals

Developers and CI suites share one mock server. Without access control, anyone who can reach the Admin API could create, overwrite or delete another team's mocks, and a suite's carefully prepared mocks could disappear in the middle of a run. The brief requires security by design: strict access control on mock management (brief §2, §3.2).

Goals:

- No Admin API request is served without a valid API key, reads included.
- A mock can be changed or deleted only by its owner or by an `admin`.
- A locked mock cannot be changed or deleted by anyone until it is explicitly unlocked.
- Rejections are explicit and distinguishable (not authenticated, not allowed, locked), and never leak secrets.
- A misconfigured set of API keys is detected at startup, not at the first request.

## Non-Goals

- Admin API endpoints, request and response formats, pagination, listing filters and security headers on Admin responses (feature `admin-api`).
- Network isolation of the Admin listener (bind address and port) and process wiring (feature `admin-api` and the entrypoint).
- Health and readiness endpoints; they are not part of the Admin API (features `mock-engine` and `embedded-storage`).
- Authentication on mocked (Data Plane) endpoints.
- JWT or any other credential type; the brief defers it behind the same authentication capability.
- Managing API keys through the API, hot-reloading keys, or key expiry; keys change only through configuration and a restart.
- Rate limiting or lockout after failed authentication attempts.

## Users & Scenarios

- **Developer (editor):** registers mocks for the endpoints they work on, reads every mock on the server to understand what is registered, and updates or deletes only their own mocks. Locks a mock so that nobody, including themselves by mistake, changes it while a demo or a test run depends on it.
- **CI suite (editor):** authenticates with its own key, registers mocks in its namespace, and at the end bulk-deletes that namespace; mocks it does not own or that are locked are left untouched and reported.
- **Administrator (admin):** configures the API keys, and can update, delete, lock or unlock any mock, for example to clean up after a team that left a locked mock behind. Must still unlock a locked mock before changing or deleting it.
- **Unauthenticated caller:** any request without a valid key is rejected before any mock data is read or changed.

## Functional Requirements

### FR-001: API key configuration
The system must load its API keys from configuration at startup, each entry binding one secret key to an identity ID and a role, where the role is `admin` or `editor`.

- **AC-001:** Given a configuration with the entries (`key-A`, `alice`, `admin`) and (`key-B`, `ci-orders`, `editor`), when the server starts, then a request with `key-A` is authenticated as `alice` with role `admin` and a request with `key-B` as `ci-orders` with role `editor`.
- **AC-002:** Given a configuration where the identity `ci-orders` has two entries with different keys and the same role, when the server starts, then both keys authenticate as `ci-orders`, so that a key can be rotated without downtime.

### FR-002: Reject invalid key configuration at startup
The system must refuse to start when the API key configuration is invalid, with an error that names the offending entry by its position and identity ID and never includes a key value.

- **AC-003:** Given a configuration with no API key entries, when the server starts, then startup fails with an error stating that at least one key is required.
- **AC-004:** Given an entry whose key is shorter than 32 characters, longer than 256 characters, or contains a character outside printable ASCII or a space, when the server starts, then startup fails with an error naming that entry.
- **AC-005:** Given two entries with the same key, when the server starts, then startup fails with an error naming both entries.
- **AC-006:** Given an entry whose role is not `admin` or `editor`, when the server starts, then startup fails with an error naming that entry and the allowed roles.
- **AC-007:** Given an entry whose identity ID is empty, longer than 64 characters, or contains a character other than ASCII letters, digits, `-`, `_` and `.`, when the server starts, then startup fails with an error naming that entry.
- **AC-008:** Given two entries for the same identity ID with different roles, when the server starts, then startup fails with an error naming that identity.
- **AC-009:** Given any invalid configuration, when startup fails, then neither the error nor the logs contain any configured key value.

### FR-003: Authenticate every Admin API request
The system must authenticate every Admin API request, including reads and requests to unknown routes, from an `Authorization` header with the `Bearer` scheme, before any mock data is read or changed.

- **AC-010:** Given a configured key, when a request carries `Authorization: Bearer <key>`, then the request proceeds with the identity and role bound to that key.
- **AC-011:** Given a request without an `Authorization` header, when it reaches any Admin API route, read routes included, then it is rejected as unauthenticated.
- **AC-012:** Given a request whose `Authorization` header uses another scheme, has no token, has extra whitespace-separated parts, or carries a key that is not configured, when it reaches the Admin API, then it is rejected as unauthenticated.
- **AC-013:** Given a request with the scheme written as `bearer` or `BEARER`, when it carries a configured key, then it is authenticated, because the scheme name is case-insensitive while the key is case-sensitive.
- **AC-014:** Given an unauthenticated request to a route that does not exist, when it reaches the Admin API, then it is rejected as unauthenticated rather than as not found, so that route existence is not disclosed.
- **AC-015:** Given a request with several `Authorization` headers, when it reaches the Admin API, then it is rejected as unauthenticated.

### FR-004: Uniform unauthenticated response
The system must answer every unauthenticated Admin API request with status `401`, a `WWW-Authenticate: Bearer` header and the same error body whatever the cause, so that callers cannot tell a missing key from a wrong one.

- **AC-016:** Given a request with a missing header and another with a wrong key, when both are rejected, then both responses have status `401`, the header `WWW-Authenticate: Bearer` and byte-identical bodies.

### FR-005: Secrets never disclosed
The system must never include an API key or the value of an `Authorization` header in a response, a log entry or an error message.

- **AC-017:** Given a request with a wrong key, when it is rejected and logged, then neither the response nor any log entry contains the submitted value.
- **AC-018:** Given a request with a valid key, when it is processed and logged, then the logs identify the caller by identity ID only.

### FR-006: Read access
The system must allow any authenticated identity, whatever its role, to read every mock, including mocks owned by other identities.

- **AC-019:** Given a mock owned by `alice`, when the editor `bob` reads it or lists mocks, then the mock is returned to `bob`.

### FR-007: Create access
The system must allow any authenticated identity, whatever its role, to create mocks, recording that identity as the owner.

- **AC-020:** Given the editor `bob`, when `bob` creates a valid mock, then the mock is created with `owner_id` `bob`.

### FR-008: Update and delete require ownership or admin
The system must allow an update or a deletion of a mock only when the caller is the mock's owner or has the `admin` role, and must reject any other caller as forbidden without changing the mock.

- **AC-021:** Given an unlocked mock owned by `bob`, when `bob` updates or deletes it, then the operation is allowed.
- **AC-022:** Given an unlocked mock owned by `bob`, when the admin `alice` updates or deletes it, then the operation is allowed and `owner_id` stays `bob`.
- **AC-023:** Given an unlocked mock owned by `bob`, when the editor `carol` updates or deletes it, then the operation is rejected as forbidden and the mock is unchanged.
- **AC-024:** Given a mock owned by an identity that is no longer configured, when an admin updates or deletes it, then the operation is allowed, and when any editor tries, then it is rejected as forbidden.

### FR-009: Locked mocks cannot be changed
The system must reject an update or a deletion of a locked mock as locked, for every caller including its owner and admins, without changing the mock.

- **AC-025:** Given a locked mock owned by `bob`, when `bob` or the admin `alice` updates or deletes it, then the operation is rejected as locked and the mock is unchanged.
- **AC-026:** Given a locked mock owned by `bob`, when the editor `carol` updates or deletes it, then the operation is rejected as forbidden, because the ownership check comes before the lock check.

### FR-010: Lock and unlock
The system must allow the owner of a mock or an `admin` to lock or unlock it, must reject any other caller as forbidden, and must not change the mock's definition, update time or expiry time when doing so.

- **AC-027:** Given an unlocked mock owned by `bob`, when `bob` locks it, then the mock becomes locked.
- **AC-028:** Given a locked mock owned by `bob`, when the admin `alice` unlocks it, then the mock becomes unlocked and can then be updated or deleted.
- **AC-029:** Given a mock owned by `bob`, when the editor `carol` locks or unlocks it, then the operation is rejected as forbidden and the lock state is unchanged.
- **AC-030:** Given a mock that is already locked, when its owner locks it again, then the operation succeeds and the mock stays locked; unlocking an unlocked mock likewise succeeds.
- **AC-031:** Given a mock with a TTL, when it is locked or unlocked, then its definition, update time and expiry time are unchanged.

### FR-011: Bulk deletion policy
The system must, for a bulk deletion, delete only the selected mocks the caller is allowed to delete, skip every other selected mock, and report each skipped mock with its ID and the reason (`forbidden` or `locked`).

- **AC-032:** Given a namespace with an unlocked mock of `bob`, a locked mock of `bob` and an unlocked mock of `carol`, when `bob` bulk-deletes the namespace, then only the first mock is deleted, and the other two are reported as skipped with reasons `locked` and `forbidden`.
- **AC-033:** Given the same namespace, when the admin `alice` bulk-deletes it, then both unlocked mocks are deleted and the locked one is reported as skipped with reason `locked`.
- **AC-034:** Given a bulk deletion in which every selected mock is skipped, when it completes, then nothing is deleted and the outcome is reported as a success with every skipped mock listed, not as an error.

### FR-012: Distinguishable rejection outcomes
The system must report authorization rejections as distinct outcomes, forbidden with status `403` and locked with status `423`, each with an error body that names the mock ID.

- **AC-035:** Given an editor who updates another identity's mock, when the update is rejected, then the response has status `403` and its body names the mock ID.
- **AC-036:** Given an owner who deletes their own locked mock, when the deletion is rejected, then the response has status `423` and its body states that the mock must be unlocked first.

## Non-Functional Requirements

- **NFR-001:** Authenticating a request takes p99 < 50 µs with 100 configured keys on the CI reference machine.
- **NFR-002:** The time to reject a wrong key differs by less than 5% between a key that shares its first 31 characters with a configured key and a key that shares none, measured as the median over 100,000 attempts.

## Constraints

- API keys are compared in constant time (CLAUDE.md security rules), which NFR-002 measures.
- Authentication and authorization rules must not depend on a transport protocol, so that Admin adapters for the protocols planned in later phases can reuse them (brief §2); only the `Authorization` header parsing and the status codes in FR-003, FR-004 and FR-012 are HTTP-specific.
- The identity that creates a mock becomes its `owner_id`, and request bodies can never set it (`mock-domain` FR-001).
- Roles are exactly `admin` and `editor` in this version; a new role requires a spec change.

## Open Questions


## Glossary

- **API key:** a secret string configured on the server and presented by a caller as a bearer token to authenticate.
- **Identity:** the authenticated principal bound to an API key, named by its identity ID; it becomes the `owner_id` of the mocks it creates.
- **Role:** the permission level of an identity: `admin` may manage every mock; `editor` may manage only the mocks it owns.
- **Owner:** the identity recorded as a mock's `owner_id`.
- **Locked mock:** a mock whose `locked` flag is `true`; it cannot be updated or deleted until it is unlocked.
- **Unauthenticated:** a request with no valid API key.
- **Forbidden:** an authenticated request whose identity is not allowed to perform the operation on that mock.
- **Bulk deletion:** a single operation that deletes every mock selected by namespace and optionally by owner.
