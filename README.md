# Go Mock Server

A mock server for HTTP/REST APIs. You register mocks through an authenticated Admin API, and a separate Data Plane listener answers requests with them: path parameters, header and query matching, templated JSON or text responses, fixed or random delays, and optional Bearer or API key authentication. Mocks are stored on disk by default, so they survive restarts.

- **Two listeners.** The Admin API (Control Plane) and the mocked endpoints (Data Plane) run on separate addresses, both on loopback by default.
- **Secure Admin API.** Every Admin request needs an API key. Mocks have owners, roles decide who may change them, and locked mocks cannot be changed until they are unlocked.
- **Fast resolution.** The Data Plane resolves requests from an in-memory routing index and never reads storage on the request path.
- **Isolation for test suites.** Namespaces keep suites apart, and an optional TTL removes a mock on its own.

Standard library Go, with [bbolt](https://github.com/etcd-io/bbolt) as the only third-party module.

## Quick start

Requirements: the Go version in `go.mod`.

```sh
go build -o mockserver ./cmd/mockserver

export MOCKSERVER_ADMIN_KEYS='[
  {"identity":"alice","role":"admin","key":"alice-key-0123456789abcdefghijklmnop"},
  {"identity":"bob","role":"editor","key":"bob-key-0123456789abcdefghijklmnopqr"}
]'
./mockserver
```

The server logs JSON records to stderr. The Admin API listens on `127.0.0.1:8081`, the Data Plane on `127.0.0.1:8080`, and mocks are stored in `./data`. Use real random keys outside a demo, for example `openssl rand -base64 33`.

Register the simplest mock, a method, a path and a response, then call it:

```sh
BOB='Authorization: Bearer bob-key-0123456789abcdefghijklmnopqr'

curl -s -X POST localhost:8081/admin/v1/mocks -H "$BOB" -H 'Content-Type: application/json' -d '{
  "method": "GET",
  "path": "/hello",
  "response": {"status_code": 200, "body": {"message": "hello from the mock server"}}
}'

curl -i localhost:8080/hello
# 200 OK, {"message":"hello from the mock server"}
```

Clients call a mock as they would call the real API: the server requires no special header or query parameter. Everything else is optional. This mock adds a path parameter, a query criterion, a template that echoes a request header, and a delay:

```sh
curl -s -X POST localhost:8081/admin/v1/mocks -H "$BOB" -H 'Content-Type: application/json' -d '{
  "method": "GET",
  "path": "/users/{id}",
  "match": {"query": {"verbose": "true"}},
  "delay_ms": 200,
  "response": {
    "status_code": 200,
    "headers": [{"name": "X-Trace", "value": "{{header.X-Request-Id}}"}],
    "body": {"id": "{{path.id | int}}", "name": "user-{{path.id}}"}
  }
}'

curl -i "localhost:8080/users/42?verbose=true" -H 'X-Request-Id: abc'
# After 200 ms: 200 OK, X-Trace: abc, {"id":42,"name":"user-42"}

curl -i localhost:8080/users/42
# 404 no_mock_matched: the query criterion restricts which requests match

curl -i "localhost:8080/users/42?verbose=true"
# 500 render_failed: the template needs X-Request-Id, which this request lacks
```

To answer clients that do not send the header, give the placeholder a default, `{{header.X-Request-Id | default:'none'}}`; see [Templates](#templates).

![Quick start: register a mock and call it](docs/demo/gifs/01-quick-start.gif)

For guided tours of the main features (Admin API security, matching rules, persistence, TTL, delete and restore), see the runnable scenarios in [docs/demo](docs/demo/README.md).

## Configuration

Everything is configured through environment variables. An unset or empty variable takes its default, except `MOCKSERVER_DATA_DIR`, which may not be set to an empty value. Invalid values stop the server at startup with an error that names every faulty variable.

### API keys

Set exactly one of these:

| Variable | Content |
|---|---|
| `MOCKSERVER_ADMIN_KEYS_FILE` | Path of a JSON file with the key entries (recommended). |
| `MOCKSERVER_ADMIN_KEYS` | The same JSON, inline. |

The JSON is an array of `{"identity", "role", "key"}` entries:

- **`role`:** `admin` or `editor`.
- **`key`:** 32 to 256 printable ASCII characters without spaces.

Each key must be unique. An identity may have several keys, for example to rotate them, but always the same role. The server refuses to start without at least one valid key. Key values never appear in logs or error messages.

### Server

| Variable | Default | Meaning |
|---|---|---|
| `MOCKSERVER_ADMIN_ADDR` | `127.0.0.1:8081` | Admin API listener. |
| `MOCKSERVER_DATA_ADDR` | `127.0.0.1:8080` | Data Plane listener. It must differ from the Admin address. |
| `MOCKSERVER_STORAGE` | `embedded` | `embedded` stores mocks on disk; `memory` keeps them only while the process runs. |
| `MOCKSERVER_DATA_DIR` | `./data` | Directory of the embedded store, created with mode `0700` when missing. |
| `MOCKSERVER_PURGE_INTERVAL_SECONDS` | `60` | Time between background purges of expired mocks and deleted mocks past their retention. |
| `MOCKSERVER_DELETED_RETENTION_SECONDS` | `86400` | How long a deleted mock stays restorable. |
| `MOCKSERVER_NO_MATCH_STATUS` | `404` | Status of the no-match response, from 400 to 599. |

### Limits

| Variable | Default | Caps |
|---|---|---|
| `MOCKSERVER_ADMIN_MAX_BODY_BYTES` | `262144` | Admin request body size. It must not be smaller than the template limit. |
| `MOCKSERVER_MAX_DELAY_MS` | `30000` | `delay_ms` and `max_delay_ms`. |
| `MOCKSERVER_MAX_TTL_SECONDS` | `86400` | `ttl_seconds`. |
| `MOCKSERVER_MAX_TEMPLATE_BYTES` | `65536` | Size of a response body template. |
| `MOCKSERVER_MAX_CRITERIA` | `16` | Header plus query match criteria of one mock. |
| `MOCKSERVER_MAX_RESPONSE_HEADERS` | `32` | Response headers of one mock. |
| `MOCKSERVER_MAX_RENDERED_BYTES` | `1048576` | Rendered body plus rendered header values of one response. |
| `MOCKSERVER_MAX_AUTH_CREDENTIALS` | `16` | Accepted credentials in the `auth` block of one mock. |

Limits apply when a mock is created or updated. A stored mock still loads after a limit is lowered.

## Defining mocks

```json
{
  "namespace": "checkout-suite",
  "method": "POST",
  "path": "/orders/{id}/items",
  "match": {
    "headers": {"X-Env": "qa"},
    "query": {"dry_run": "true"}
  },
  "min_delay_ms": 50,
  "max_delay_ms": 150,
  "ttl_seconds": 3600,
  "response": {
    "status_code": 201,
    "headers": [{"name": "Location", "value": "/orders/{{path.id}}/items/1"}],
    "body": {"order": "{{path.id}}", "qty": "{{query.qty | int}}"}
  }
}
```

| Field | Rules |
|---|---|
| `namespace` | Optional, `default` when absent. Selected on the Data Plane with the `/_mockserver/ns/<ns>` path prefix or the `X-Mock-Namespace` request header (see [Data Plane](#data-plane)). |
| `method` | An HTTP method, case-insensitive. |
| `path` | Starts with `/`. A `{name}` segment is a path parameter; it matches one non-empty segment. Repeated and trailing slashes are normalized. A `.` or `..` segment is rejected, since most clients resolve it before sending; `...` or `.well-known` are ordinary text. Paths under `/_mockserver` are reserved. |
| `match.headers`, `match.query` | Exact-value criteria. Header names are case-insensitive; query names and every value are case-sensitive. Only the first value of a repeated header or parameter counts. |
| `response.status_code` | 200 to 599. |
| `response.headers` | An ordered list; repeated names are allowed. |
| `response.body` | A JSON value, served as `application/json` unless a `Content-Type` header is set. |
| `response.body_text` | A raw text body instead of `body`. It needs an explicit `Content-Type` header. |
| `delay_ms`, or `min_delay_ms` and `max_delay_ms` | A fixed delay, or a random delay within a range, applied before the response is sent. |
| `ttl_seconds` | The mock expires that many seconds after its creation or last update. |

### Templates

Placeholders take values from the request:

| Placeholder | Value |
|---|---|
| `{{path.id}}` | The matched path parameter `id`. |
| `{{query.page}}` | The first value of the query parameter `page`. |
| `{{header.X-Request-Id}}` | The first value of that request header. |

- **Strings by default.** A value is inserted as text, escaped so that a JSON body stays valid JSON.
- **Type filters.** To produce a JSON number or boolean, add a filter: `"{{path.id | int}}"`, `"{{query.p | float}}"` or `"{{query.ok | bool}}"`. A filtered placeholder must be the whole JSON string value, and a value that does not convert fails the request with `500 render_failed`.
- **Missing values.** A query or header value that the request does not carry fails the request with `500 render_failed`, unless the placeholder has a default.
- **Defaults.** A `query` or `header` placeholder can name a literal to use when the request does not carry the value, so a client under test does not have to send it:

  ```json
  {
    "trace": "{{header.X-Request-Id | default:'none'}}",
    "page": "{{query.page | default:'1' | int}}",
    "note": "{{query.note | default:''}}"
  }
  ```

  - The default comes after the name and before the type filter, in single quotes. It may be empty, and may not contain `'`, `{{` or `}}`.
  - It is used only when the value is missing. A value that is present wins, even when it is empty (`?page=`), and a present value that does not convert still fails with `500 render_failed`.
  - It is rendered exactly like a received value: escaped in a JSON string, converted by the type filter.
  - Inside a JSON body the template is a JSON string, so a `"` in the default is written `\"`: `"{{query.q | default:'say \"hi\"'}}"`.
  - `path` placeholders take no default, because a matched request always carries its path parameters.
  - A default is checked when the mock is registered: one that does not convert under its type filter (`default:'first' | int`), or that holds a CR, LF or NUL character in a response header value, is rejected with `400 invalid_mock`.
- **Where placeholders go.** They are allowed in body string values and in response header values, never in JSON member names or header names.
- **Literal braces.** A literal `{{` is not allowed in a body or header value.
- **Validation.** Templates are checked when the mock is registered, and every problem is reported in one `400 invalid_mock` response.

Templating is plain substitution. No expression is ever evaluated.

### Which mock answers

Only active mocks answer. A mock is active when it is neither deleted nor expired. Among the active mocks of the request's namespace and method that match it:

1. A static path segment wins over a parameter at the first position where the paths differ: `/users/me` wins over `/users/{id}`.
2. With the same path shape, the mock with more match criteria wins.

Two mocks with the same namespace, method, normalized path and criteria are duplicates. Registering the second one returns `409 mock_duplicate`. A registration that would let one request match two mocks with equal precedence returns `409 mock_ambiguous`.

### Authentication

A mock can require a credential, to simulate a protected API. Add an `auth` block with one scheme and the credentials it accepts:

```json
{
  "method": "GET",
  "path": "/orders",
  "response": {"status_code": 200, "body": {"orders": []}},
  "auth": {"scheme": "bearer", "credentials": ["test-token", "other-token"]}
}
```

```json
"auth": {"scheme": "api_key", "header": "X-API-Key", "credentials": ["key-1"]}
```

| Field | Rules |
|---|---|
| `scheme` | `bearer`: the request needs `Authorization: Bearer <token>`. The word `Bearer` is case-insensitive; the token is compared exactly. `api_key`: the request needs the header named by `header`. |
| `header` | Required with `api_key`, not allowed with `bearer`. A header name other than `Authorization` and `X-Mock-Namespace`. |
| `credentials` | 1 to `MOCKSERVER_MAX_AUTH_CREDENTIALS` accepted values, each 1 to 256 visible ASCII characters without spaces. Any one of them is accepted. |
| `unauthorized_response` | Optional. The response sent when the credential is missing or wrong, with the fields and template rules of `response` and a status from 400 to 599. |

- **Only the first value counts.** As for match criteria, only the first `Authorization` or API key header value of a request is checked.
- **Default rejection.** Without `unauthorized_response`, a request without an accepted credential gets `401` with the JSON body `{"error":{"code":"unauthorized","message":"...","mock_id":"..."}}`, `Cache-Control: no-store`, and `WWW-Authenticate: Bearer realm="mockserver"` or `ApiKey header="<header>"`. The presented credential is never repeated.
- **Custom rejection.** To imitate a provider's error format, declare it:

  ```json
  "unauthorized_response": {
    "status_code": 401,
    "headers": [{"name": "WWW-Authenticate", "value": "Bearer error=\"invalid_token\""}],
    "body": {"message": "request {{header.X-Request-Id | default:'none'}} is not authorized"}
  }
  ```

  It is rendered like a response and carries only the headers it declares.
- **Checked after matching.** The mock that answers is chosen first, by the rules above; authentication does not take part in them. A request that matches a protected `/users/me` without a credential gets its rejection, never the response of a `/users/{id}` mock. Two mocks that differ only in `auth` are duplicates.
- **No delay on rejection.** A rejection is sent at once. The mock's delay applies only to accepted requests.
- **Logs.** The Data Plane log records a rejected request with the outcome `unauthorized`. Credentials and `Authorization` values are never logged.

> **The credentials are test fixtures, not secrets.** They are stored with the mock and returned by the Admin API to every authenticated identity, so that a mock read can be sent back as an update. Never use real tokens or keys.

## Admin API

Every endpoint requires `Authorization: Bearer <key>`, including reads. Request bodies must be `application/json`, and unknown fields are rejected.

| Method and path | Action |
|---|---|
| `POST /admin/v1/mocks` | Create a mock owned by the caller: `201`. |
| `GET /admin/v1/mocks` | List mocks (see below). |
| `DELETE /admin/v1/mocks?namespace=<ns>[&owner=<id>]` | Delete every mock of a namespace that the caller may delete: `200` with `deleted` and `skipped`. |
| `GET /admin/v1/mocks/{id}` | Get a mock. |
| `PUT /admin/v1/mocks/{id}` | Replace a mock's definition, keeping its ID and owner. |
| `DELETE /admin/v1/mocks/{id}` | Delete a mock: `204`. It stays restorable for the retention period. |
| `POST /admin/v1/mocks/{id}/lock`, `/unlock` | Lock or unlock a mock. |
| `POST /admin/v1/mocks/{id}/restore` | Restore a deleted mock within its retention period. |

- **Listing.**
  - **Filters:** `namespace`, `method`, `path`, `status_code`, `owner` and `locked` are exact-match filters that combine with AND. `deleted=true` lists deleted mocks that are still restorable.
  - **Pages:** pages hold 50 mocks by default; `limit` sets 1 to 500. To get the next page, pass `next_cursor` back as `cursor`. Cursors do not survive a restart.
- **Permissions.**
  - Any identity can read every mock.
  - Only the owner or an `admin` can update, delete, lock, unlock or restore a mock.
  - A locked mock cannot be updated or deleted until it is unlocked.
  - A bulk delete skips the mocks the caller may not delete and the locked ones, and lists each with the reason `forbidden` or `locked`.
- **Errors.** Every error has the body `{"error":{"code":"...","message":"...","mock_id":"..."}}`, plus a `fields` array for an invalid definition:

| Status | Codes |
|---|---|
| 400 | `malformed_request`, `unknown_field`, `invalid_mock`, `invalid_query` |
| 401 | `unauthenticated` |
| 403 | `forbidden` |
| 404 | `mock_not_found`, `not_found` |
| 405 | `method_not_allowed` |
| 409 | `mock_duplicate`, `mock_ambiguous` |
| 413 | `request_too_large` |
| 415 | `unsupported_media_type` |
| 423 | `mock_locked` |
| 500 | `internal` |
| 503 | `not_ready` (the server is still loading its mocks) |

## Data Plane

- **Namespaces.** A request is resolved in one namespace, chosen in this order:
  - **Path prefix.** A path that starts with `/_mockserver/ns/<ns>` is resolved in `<ns>`, and only the rest of the path is matched: `GET /_mockserver/ns/suite-42/api/v1/user/123` reaches the mock `GET /api/v1/user/{user_id}` of namespace `suite-42`. Use it when the client under test can change its base URL but not its headers: set the base URL to `http://127.0.0.1:8080/_mockserver/ns/suite-42`. Templates, the no-match body and the access log see the path without the prefix, and the prefix is applied once, so it never reaches the health endpoints.
  - **Header.** Without the prefix, send `X-Mock-Namespace: <ns>`.
  - **Default.** With neither, `default` is used.

  A request may carry both the prefix and the header only when they name the same namespace.
- **Responses the server generates.** These are JSON, with `Cache-Control: no-store`:
  - **No match:** `404 no_mock_matched`, or the status set with `MOCKSERVER_NO_MATCH_STATUS`.
  - **Render failures:** `500 render_failed` or `500 response_too_large`, sent at once, without the mock's delay.
  - **Authentication:** `401 unauthorized` for a protected mock without an accepted credential and without a custom rejection (see [Authentication](#authentication)).
  - **Invalid namespace:** `400 invalid_namespace`, for an invalid `X-Mock-Namespace` value, or a path prefix whose name is missing or invalid (`/_mockserver/ns`, `/_mockserver/ns/Suite_42/...`).
  - **Namespace conflict:** `400 namespace_conflict`, when the path prefix and `X-Mock-Namespace` name different namespaces.
- **Health.**
  - `GET /_mockserver/healthz` answers `200` while the process runs.
  - `GET /_mockserver/readyz` answers `200` once the mocks are loaded and both listeners are up, and `503` while loading or shutting down.

## Storage

- **Embedded mode (default).** Mocks are stored in `<MOCKSERVER_DATA_DIR>/mocks.db`.
  - **Durability:** every acknowledged write is on disk, and a bulk delete is all or nothing, even if the process is killed.
  - **Restarts:** after a restart, every mock comes back unchanged, including its lock state, deletion details and expiry time.
  - **One process per directory:** only one server may use a data directory at a time.
  - **Damaged data:** a damaged store, or one written in a newer storage format, stops the server at startup without being changed.
- **Memory mode** (`MOCKSERVER_STORAGE=memory`). Mocks live only as long as the process, and nothing is written to disk.
- **Startup.** Both listeners accept connections at once. Until the mocks are loaded, every request other than `healthz` and `readyz` answers `503 not_ready`. When loading ends, the server logs `storage loaded` with the mode, the data directory and the number of mocks.
- **Purge.** In both modes, a background purge removes expired mocks and deleted mocks past their retention.

The server stops gracefully on `SIGINT` or `SIGTERM`. Readiness turns `503` first, in-flight requests get up to 10 seconds to finish, and then the store is closed.

## Development

```sh
gofmt -l .                                  # must print nothing
go vet ./...
go test -race ./...                         # unit tests
go test -race -tags=integration ./...       # integration tests against the built binary
MOCKSERVER_CI_REFERENCE=1 go test -tags=integration -run 'TestLoad|TestStorageLoad' -v ./cmd/mockserver/
```

The last command runs the load tests and asserts the performance thresholds. Without the race detector, it checks for example a Data Plane p99 below 1 ms with 10,000 mocks and a create p99 below 20 ms with 10,000 stored mocks.

- **Architecture.** The code is hexagonal (ports and adapters), with the Control Plane and Data Plane kept apart. [CLAUDE.md](CLAUDE.md) describes the layout and the project rules.
- **Methodology.** Features are built spec-first with [Quipu SDD](https://github.com/darkcarard/quipu-sdd). Their functional and technical specs, with every requirement, acceptance criterion and design decision, live in [`specs/`](specs/).
- **Scope and roadmap.** See [docs/BRIEF.md](docs/BRIEF.md). Deferred follow-ups are tracked in [docs/BACKLOG.md](docs/BACKLOG.md).

## License

Go Mock Server is licensed under the [Apache License 2.0](LICENSE). Copyright 2026 darkcarard.
