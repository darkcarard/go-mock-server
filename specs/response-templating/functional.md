---
id: response-templating
title: Response Templating
status: draft
version: 1
depends_on: [mock-domain, admin-api]
---

# Response Templating: Functional Specification

## Summary

This feature lets a mock's response body and response header values include values taken from the incoming request: path parameters, query parameters and headers. Values are inserted as strings unless an explicit type filter (`int`, `float`, `bool`) turns them into a JSON number or boolean. Templates are checked when a mock is registered, and rendered for each request by the Data Plane, which `mock-engine` will build.

## Problem & Goals

A static response cannot echo the request, so one mock per ID or per tenant would be needed to make a client see its own values back. Dynamic responses must not open a door to code execution (SSTI) or produce malformed JSON, and a wrong conversion must fail loudly instead of guessing.

Goals:

- A developer can echo any path parameter, query parameter or header into a JSON or text response body, or into a response header value, with a single, documented placeholder syntax.
- Typed output only on explicit request: a value is a string unless a type filter says otherwise, and a value that cannot be converted is an error.
- Every template error that can be found at registration is reported then, all at once, so the Data Plane only fails on values that depend on the request.
- A rendered JSON body is always valid JSON, and a rendered header value is always a single valid header line, whatever the request carries.

## Non-Goals

- Request-body sources (`body.<path>`), deferred by the brief.
- Expressions, conditionals, loops, functions or any filter other than the type filters defined here. Default values for missing values are added by `template-defaults`.
- An escape for a literal `{{`: in this version every `{{` starts a placeholder.
- Templating response header names.
- Templating the status code, the delay or the match criteria.
- Binary bodies (deferred by the brief).
- How the Data Plane turns a render failure into an HTTP response, how requests are routed, and how headers are read off the wire (feature `mock-engine`).

## Users & Scenarios

- **Developer creating resources:** registers `POST /users/{id}` with status `201` and the header `Location: /users/{{path.id}}`, and expects the header to carry the requested ID.
- **Developer:** registers `GET /api/v1/user/{user_id}` with the body `{"user_id": "{{path.user_id | int}}", "user_ref": "{{path.user_id}}"}` and expects `GET /api/v1/user/123` to return `{"user_id": 123, "user_ref": "123"}`.
- **CI suite:** echoes a correlation header (`{{header.X-Request-Id}}`) and a query parameter into the response, to assert that its client sends them.
- **Developer making a mistake:** registers a body that refers to `{{path.userid}}` on a path whose parameter is `user_id`, and is told at registration which placeholder is wrong.
- **Mock resolution (Data Plane):** given a mock and the request that matched it, asks for the rendered body and gets either the bytes to send or an error naming the failing placeholder.

## Functional Requirements

### FR-001: Placeholder syntax
The system must recognize a placeholder as `{{`, a source (`path`, `query` or `header`), a `.`, a name, an optional `|` followed by one type filter, and `}}`, with optional spaces around the source reference, the `|` and the filter. `template-defaults` adds an optional `default` filter before the type filter.

- **AC-001:** Given the body text `id={{path.id}}` or `id={{ path.id }}`, or the JSON body `{"id": "{{path.id|int}}"}`, when the template is validated, then each is accepted with one placeholder on the source `path` and the name `id`.
- **AC-002:** Given a placeholder with an unknown source (`{{cookie.sid}}`), no name (`{{path.}}`), an unknown filter (`{{path.id | upper}}`), two filters (`{{path.id | int | float}}`), or a `{{` that is never closed, when the template is validated, then it is rejected with an error that names the `body` field and describes the faulty placeholder.

### FR-002: Value sources
The system must take a `path` value from the matched path parameter of that name, a `query` value from the first value of the query parameter of that name compared case-sensitively, and a `header` value from the first value of the header of that name compared case-insensitively.

- **AC-003:** Given the mock path `/users/{id}` and the request `/users/42`, when `{{path.id}}` is rendered, then the result is `42`.
- **AC-004:** Given the request query `?tag=a&tag=b`, when `{{query.tag}}` is rendered, then the result is `a`.
- **AC-005:** Given the request header `x-request-id: abc`, when `{{header.X-Request-Id}}` is rendered, then the result is `abc`.
- **AC-006:** Given the mock path `/users/{id}`, when a body containing `{{path.user}}` is validated, then it is rejected with an error that names the `body` field and the unknown path parameter `user`.

### FR-003: String values by default
The system must insert a value without a type filter as text, exactly as received, and inside a JSON body as part of a JSON string, escaped so that the rendered body is valid JSON.

- **AC-007:** Given the JSON body `{"ref": "user-{{path.id}}"}` and the path value `7`, when it is rendered, then the body is `{"ref": "user-7"}`.
- **AC-008:** Given the JSON body `{"q": "{{query.q}}"}` and the query value `a"b\c` followed by a newline, when it is rendered, then the body is valid JSON whose `q` member equals that value.
- **AC-009:** Given the text body `Hello {{query.name}}` with `Content-Type: text/plain` and the query value `<b>"x"</b>`, when it is rendered, then the body is `Hello <b>"x"</b>`.

### FR-004: Placeholder positions in JSON bodies
The system must accept placeholders in a JSON body only inside string values, and must reject a JSON body that has a placeholder in an object member name.

- **AC-010:** Given the JSON body `{"{{path.id}}": 1}`, when it is validated, then it is rejected with an error that names the `body` field.
- **AC-011:** Given the JSON body `{"items": ["{{path.id}}", {"n": "{{query.n}}"}]}`, when it is validated, then it is accepted with two placeholders.

### FR-005: Type filters
The system must render a placeholder with a type filter as a JSON number (`int`, `float`) or JSON boolean (`bool`) in place of the whole string, and must accept a type filter only in a JSON body, in a string value that contains nothing but that placeholder.

- **AC-012:** Given the JSON body `{"id": "{{path.id | int}}"}` and the path value `123`, when it is rendered, then the body is `{"id": 123}`.
- **AC-013:** Given the JSON body `{"price": "{{query.p | float}}"}` and the query value `9.5`, when it is rendered, then `price` is the JSON number `9.5`.
- **AC-014:** Given the JSON body `{"ok": "{{query.ok | bool}}"}` and the query value `true`, when it is rendered, then `ok` is the JSON boolean `true`.
- **AC-015:** Given the JSON body `{"ref": "id-{{path.id | int}}"}`, or a text body containing `{{path.id | int}}`, when it is validated, then it is rejected with an error that names the `body` field.

### FR-006: Conversion rules
The system must convert a value for `int` only when it is an optional `-` followed by decimal digits within the signed 64-bit range, for `float` only when it is a finite decimal number in JSON number notation, and for `bool` only when it is exactly `true` or `false`, and must fail the rendering otherwise.

- **AC-016:** Given the filter `int` and the value `abc`, `1.5`, `+1`, ` 1` or `9223372036854775808`, when it is rendered, then rendering fails with an error that names the source, the name and the filter.
- **AC-017:** Given the filter `float` and the value `NaN`, `Inf`, `1e999` or `.5`, when it is rendered, then rendering fails with an error that names the source, the name and the filter.
- **AC-018:** Given the filter `bool` and the value `True`, `1` or `yes`, when it is rendered, then rendering fails with an error that names the source, the name and the filter.
- **AC-019:** Given the filter `int` and the value `-0042`, when it is rendered, then the output is the JSON number `-42`.

### FR-007: Missing values
The system must fail the rendering when a `query` or `header` placeholder without a default refers to a value that the request does not carry. A placeholder with a default renders it instead, as `template-defaults` specifies.

- **AC-020:** Given the body `{"q": "{{query.q}}"}` and a request without the query parameter `q`, when it is rendered, then rendering fails with an error that names `query.q` as missing.
- **AC-021:** Given a request with the query parameter `q` present but empty (`?q=`), when `{{query.q}}` is rendered, then the result is the empty string.

### FR-008: Registration-time validation
The system must validate every template, body and header values alike, when a mock is created or updated, report every template failure in one invalid-mock error together with the other validation failures of the definition, and leave a body without placeholders unchanged.

- **AC-022:** Given a body with two faulty placeholders and an invalid status code, when the definition is posted to the Admin API, then the response has status `400`, error code `invalid_mock`, and lists both placeholders and the `status_code` field.
- **AC-023:** Given a JSON or text body without any `{{`, when it is rendered for any request, then the output is byte-for-byte the registered body.

### FR-009: Placeholders in response header values
The system must accept placeholders without a type filter in response header values, render them as text, and must reject placeholders in response header names and type filters in header values.

- **AC-024:** Given the mock path `/users/{id}`, the header `Location: /users/{{path.id}}` and the request `/users/42`, when the response is rendered, then the header value is `/users/42`.
- **AC-025:** Given a response header named `X-{{path.id}}`, or the header value `{{path.id | int}}`, when the definition is validated, then it is rejected with an error that names the `response_headers` field.
- **AC-026:** Given the header value `{{query.next}}` and a query value that contains a carriage return, a line feed or a NUL byte, when the response is rendered, then rendering fails with an error that names `query.next` and the header.

### FR-010: No literal placeholder opener
The system must treat every `{{` in a body or header value as the start of a placeholder, and must treat a `}}` outside a placeholder as literal text.

- **AC-027:** Given the text body `use {{ and }} freely`, when it is validated, then it is rejected with an error that names the `body` field.
- **AC-028:** Given the text body `a }} b`, when it is rendered, then the output is `a }} b`.

### FR-011: Rendered size limit
The system must fail the rendering when the rendered body plus the rendered response header values would exceed a server-wide maximum rendered size, so that a small template cannot amplify request values into an oversized response.

- **AC-029:** Given a maximum rendered size of 1 MiB and a body with 1,000 `{{header.X-Big}}` placeholders, when a request carries a 2 KiB `X-Big` header, then rendering fails with an error that names the maximum rendered size.
- **AC-030:** Given a maximum rendered size of 1 MiB and a template whose rendered body and header values total exactly 1 MiB, when it is rendered, then rendering succeeds.

## Non-Functional Requirements

- **NFR-001:** Rendering a 64 KiB JSON body with 100 placeholders takes p99 < 200 µs on the CI reference machine, so that it fits within the brief's p99 < 1 ms resolution budget.
- **NFR-002:** Rendering a body without placeholders adds p99 < 1 µs over serving the stored body.
- **NFR-003:** For 10,000 randomly generated request values (any bytes valid as header, query or path values), every rendered JSON body is valid JSON in 100% of cases.

## Constraints

- Templates are plain placeholder substitution: no expression evaluation and no general-purpose template engine (CLAUDE.md, brief §3.2).
- The rules in this spec must not depend on any transport protocol: sources are read through the request attributes defined by `mock-domain`, so later protocols can reuse them.
- The template size limit is the server-wide maximum template size defined by `mock-domain` (size limits); this feature adds no separate template size limit. The maximum rendered size (FR-011) is a configuration value; this feature does not define its default.
- `admin-api` already rejects invalid definitions with `400 invalid_mock`, listing every failure; this feature adds template failures to the same list without changing that contract.
- How a render failure reaches the client is defined by `mock-engine`; this feature only requires the failure to name the source, the name and, when present, the filter.

## Open Questions


## Glossary

- **Template:** a response body or response header value that may contain placeholders.
- **Placeholder:** a `{{source.name}}` or `{{source.name | filter}}` reference inside a template.
- **Source:** where a placeholder's value comes from: `path`, `query` or `header`.
- **Type filter:** `int`, `float` or `bool`; turns a placeholder into a JSON number or boolean instead of a string.
- **Rendering:** producing the response body for one request by replacing every placeholder with its value.
- **Render failure:** a rendering that cannot complete because a value is missing or cannot be converted.
