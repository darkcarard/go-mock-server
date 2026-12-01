---
id: data-plane-auth
title: Data Plane Authentication
status: draft
version: 1
depends_on: [mock-domain, admin-api, mock-engine, response-templating, embedded-storage]
---

# Data Plane Authentication: Functional Specification

## Summary

This feature lets a mock require a credential, so that the Data Plane can simulate a protected API. A mock may declare an optional `auth` block with one scheme, either a Bearer token or an API key in a named header, and the credentials it accepts. A request that matches the mock but lacks an accepted credential gets a rejection, `401` by default or a response the mock declares, instead of the mock's response. It delivers the "optional, configurable authentication on mocked endpoints" of brief §3.2, which mock-engine left out.

## Problem & Goals

Clients under test often call APIs that require a token or an API key, and need tests for both the happy path and the rejected one. Today a mock answers any request that matches it, so a client that forgets its credential still gets a successful response, and the rejection path can only be imitated with a header criterion on `Authorization` plus a separate `401` mock. That workaround needs two mocks per route, and does not express "any of these tokens".

Goals:

- A developer can mark a mock as protected and list the tokens or API keys it accepts, in the same definition as the rest of the mock.
- A request without an accepted credential gets a realistic rejection: a standard `401` by default, or the protected API's own error format when the mock declares one.
- Protection does not change how a mock is matched, so existing precedence, duplicate and ambiguity rules stay as they are.
- Credentials never appear in logs or error messages, and are compared in constant time.

## Non-Goals

- Authentication configured per namespace or server-wide; it is set per mock.
- Basic authentication, API keys in the query string, cookies, mutual TLS, OAuth flows and JWT validation (signature, expiry, claims): a Bearer token is compared as an opaque string.
- More than one scheme on the same mock.
- Using authentication as a match criterion: a failed credential never makes the request fall through to another mock.
- Hiding, hashing or redacting the accepted credentials in the Admin API: they are test fixtures, returned as registered.
- Rate limiting or lockout after failed attempts.
- Authentication of server endpoints under `/_mockserver`.

## Users & Scenarios

- **Developer testing a client of a protected API:** registers `GET /orders` with `auth: {scheme: bearer, credentials: ["test-token"]}`. Their client with `Authorization: Bearer test-token` gets the orders; the same client with an expired or missing token gets `401` and must handle it.
- **Developer imitating a provider's error format:** adds an `unauthorized_response` with status `401`, a `WWW-Authenticate` header and the provider's JSON error body, so the client's error parsing is exercised against the real shape.
- **CI suite rotating keys:** registers a mock with `auth: {scheme: api_key, header: X-API-Key, credentials: ["old-key", "new-key"]}` and checks that its client works with either key during a rotation.
- **Platform team reviewing logs:** reads Data Plane logs that show which requests were rejected for authentication, without any token or key in them.

## Functional Requirements

### FR-001: Protected mock definition
The system must accept an optional `auth` object in a mock definition, with a `scheme`, the `credentials` it accepts, a `header` name for the API key scheme, and an optional `unauthorized_response`, must keep a mock without `auth` unprotected, and must return the `auth` object exactly as registered when the mock is read, including after a server restart.

- **AC-001:** Given a definition with `auth: {"scheme": "bearer", "credentials": ["t1", "t2"]}`, when it is created and then read, then the response has status `201`, and the read representation contains that `auth` object unchanged.
- **AC-002:** Given the representation of a protected mock returned by a read, when its owner sends it unchanged as an update, then the update is accepted and the mock's definition, `auth` included, is unchanged.
- **AC-003:** Given a protected mock in the embedded store, when the server restarts, then the mock is read with the same `auth` object and still rejects a request without an accepted credential.
- **AC-004:** Given a mock without `auth`, when it is requested without any credential, then it answers with its response, as before this feature.

### FR-002: Bearer scheme
The system must accept a request to a mock with the `bearer` scheme only when its first `Authorization` header value is the scheme name `Bearer`, compared case-insensitively, followed by one space and a token that equals one of the mock's credentials exactly.

- **AC-005:** Given a mock with the `bearer` scheme and the credentials `t1` and `t2`, when it is requested with `Authorization: Bearer t2` or `Authorization: bearer t1`, then the mock answers with its response.
- **AC-006:** Given the same mock, when it is requested without `Authorization`, with `Authorization: Bearer t3`, `Authorization: Bearer T1`, `Authorization: Basic dDE6eA==`, `Authorization: Bearer` or `Authorization: t1`, then the rejection is returned.

### FR-003: API key scheme
The system must accept a request to a mock with the `api_key` scheme only when the first value of the request header named by the mock's `header`, compared case-insensitively, equals one of the mock's credentials exactly.

- **AC-007:** Given a mock with the `api_key` scheme, the header `X-API-Key` and the credentials `k1` and `k2`, when it is requested with `x-api-key: k2`, then the mock answers with its response.
- **AC-008:** Given the same mock, when it is requested without `X-API-Key`, with `X-API-Key: k3`, with `X-API-Key: K1`, or with `Authorization: Bearer k1`, then the rejection is returned.
- **AC-009:** Given the same mock, when it is requested with `X-API-Key` sent twice, first `k3` and then `k1`, then the rejection is returned.

### FR-004: Validation of the auth block
The system must reject a definition whose `auth` has a scheme other than `bearer` or `api_key`, no credentials, more credentials than a server-wide maximum, a credential that is not 1 to 256 visible ASCII characters without spaces, a `header` on the `bearer` scheme, or, on the `api_key` scheme, a missing `header`, a `header` that is not a valid header name, or the header `Authorization` or `X-Mock-Namespace`, and must report every such failure together with the definition's other validation failures.

- **AC-010:** Given an `auth` with the scheme `basic`, an empty `credentials` list, a credential `a b`, or a credential of 257 characters, when the definition is posted, then the response has status `400`, error code `invalid_mock`, and the error names the `auth` field.
- **AC-011:** Given a maximum of 16 credentials and an `auth` with 17, when the definition is posted, then it is rejected with `400 invalid_mock` naming the `auth` field and the maximum.
- **AC-012:** Given an `auth` with the `bearer` scheme and a `header`, or the `api_key` scheme without a `header`, with the header `X Key`, or with the header `Authorization` or `X-Mock-Namespace`, when the definition is posted, then it is rejected with `400 invalid_mock` naming the `auth` field.
- **AC-013:** Given an invalid `auth` and an invalid status code in the same definition, when it is posted, then one `400 invalid_mock` response lists both failures.

### FR-005: Default rejection
The system must, when a request matches a protected mock without an accepted credential and the mock has no `unauthorized_response`, answer `401` with a `WWW-Authenticate` header of `Bearer realm="mockserver"` for the `bearer` scheme or `ApiKey header="<header>"` for the `api_key` scheme, and the JSON body `{"error":{"code":"unauthorized","message","mock_id"}}`.

- **AC-014:** Given a mock with the `bearer` scheme and no `unauthorized_response`, when it is requested without a credential, then the response has status `401`, `WWW-Authenticate: Bearer realm="mockserver"`, `Content-Type: application/json`, `Cache-Control: no-store`, error code `unauthorized` and the mock's ID.
- **AC-015:** Given a mock with the `api_key` scheme on the header `X-API-Key` and no `unauthorized_response`, when it is requested with a wrong key, then the response has status `401` and `WWW-Authenticate: ApiKey header="X-API-Key"`.
- **AC-016:** Given a request with `Authorization: Bearer wrong-token`, when it is rejected, then the response body does not contain `wrong-token`.

### FR-006: Custom rejection response
The system must accept in `auth.unauthorized_response` the same fields and rules as a mock's `response`, with a status code from 400 to 599, and must send it instead of the default rejection, rendering its templates as for a mock's response and adding no header it does not declare.

- **AC-017:** Given a mock whose `unauthorized_response` has status `403`, the header `WWW-Authenticate: Bearer error="invalid_token"` and the body `{"message": "token {{header.X-Request-Id | default:'none'}} rejected"}`, when it is requested with a wrong token and `X-Request-Id: r1`, then the response has status `403`, that header, and the body `{"message": "token r1 rejected"}`.
- **AC-018:** Given an `unauthorized_response` with status `200`, or with an invalid template, when the definition is posted, then it is rejected with `400 invalid_mock` naming the `auth` field.
- **AC-019:** Given a mock whose `unauthorized_response` declares only `Content-Type: text/plain`, when the rejection is sent, then it carries no `Cache-Control`, `WWW-Authenticate` or other header added by the server.

### FR-007: Authentication after matching
The system must choose the mock for a request by the rules of mock-engine and mock-domain without regard to `auth`, check the credential only on the chosen mock, send the rejection without applying the mock's delay, and treat two definitions that differ only in `auth` as duplicates.

- **AC-020:** Given a protected mock `GET /users/me` and an unprotected mock `GET /users/{id}`, when `GET /users/me` is requested without a credential, then the rejection of the protected mock is returned, not the response of `GET /users/{id}`.
- **AC-021:** Given a protected mock with `delay_ms: 2000`, when it is requested without a credential, then the rejection is sent without waiting for the delay, and when it is requested with an accepted credential, then its response is sent after the delay.
- **AC-022:** Given an active mock `GET /orders` without `auth`, when a definition with the same namespace, method, path and criteria plus an `auth` block is posted, then the response has status `409` and error code `mock_duplicate`.
- **AC-023:** Given a protected mock whose `unauthorized_response` body needs `{{query.q}}`, when it is requested without a credential and without `q`, then the response has status `500` and error code `render_failed`, sent without the delay.

### FR-008: Credentials never logged
The system must never write a credential, an `Authorization` value or the value of a mock's API key header to any log entry or error message, and must record in the Data Plane log entry of a rejected request that it was rejected for authentication.

- **AC-024:** Given a request with `Authorization: Bearer secret-token` rejected by a protected mock, when the Data Plane log is read, then its entry for the request records the rejection for authentication, the mock ID and status `401`, and no log entry contains `secret-token`.
- **AC-025:** Given a definition with the credential `admin-visible-key` and an invalid status code, when it is posted, then neither the `400` response nor any log entry contains `admin-visible-key`.

## Non-Functional Requirements

- **NFR-001:** Checking a request against a protected mock with 16 accepted credentials adds p99 < 10 µs to resolution on the CI reference machine, within the brief's p99 < 1 ms Data Plane budget.
- **NFR-002:** For a mock with 16 accepted credentials, the time to reject a wrong credential does not depend on which accepted credential it shares the longest prefix with: over 10,000 attempts per prefix length, the median times differ by less than 5%.

## Constraints

- Credentials are compared in constant time (`crypto/subtle.ConstantTimeCompare`, CLAUDE.md security rules).
- The maximum number of credentials per mock is server configuration, 16 by default, like the other DoS limits.
- The accepted credentials are part of the mock definition: they are stored, persisted and returned by the Admin API like the rest of it, to any authenticated identity (admin-api/FR-008). The README must warn that they are test credentials and must not be real secrets.
- Existing stored mocks, which have no `auth`, load and answer unchanged.
- The `unauthorized_response` follows the response rules of mock-domain and response-templating, including the size and template limits and the maximum rendered size.
- Standard library only.

## Open Questions

## Glossary

- **Protected mock:** a mock whose definition has an `auth` block.
- **Scheme:** how the credential travels: `bearer` (`Authorization: Bearer <token>`) or `api_key` (a named request header).
- **Credential:** a token or API key that a protected mock accepts.
- **Rejection:** the response sent when a request matches a protected mock without an accepted credential: the default `401`, or the mock's `unauthorized_response`.
