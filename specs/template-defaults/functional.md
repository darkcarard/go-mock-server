---
id: template-defaults
title: Template Defaults
status: draft
version: 1
depends_on: [response-templating]
---

# Template Defaults: Functional Specification

## Summary

This feature lets a `query` or `header` placeholder declare a literal default value, written `{{header.X-Request-Id | default:'none'}}`, that is rendered when the request does not carry that value. It lifts the response-templating Non-Goal on default values and extends response-templating/FR-001 (placeholder syntax) and FR-007 (missing values); every other response-templating rule still applies.

## Problem & Goals

Under response-templating/FR-007, a placeholder whose query parameter or header is absent fails the response with a render failure. A mock that echoes an optional value, such as a correlation header that production clients do not always send, therefore forces the client under test to send it. The client's code then differs between tests and production, and the mock is no longer transparent to it.

Goals:

- A mock can echo an optional query parameter or header, and still answer when the request does not carry it, without any change to the client under test.
- Defaults stay plain substitution: a default is a literal written in the template, never an expression or a reference to another value.
- Every default that can be checked at registration is checked then, including its conversion by a type filter, so the Data Plane never fails because of a default.
- Templates without defaults behave exactly as before.

## Non-Goals

- Defaults on `path` placeholders: a matched request always carries its path parameters.
- Defaults computed from expressions, from other placeholders, from the clock or from random values.
- Applying a default to a value that is present but empty.
- Escape sequences inside a default literal, and therefore a `'` inside one.
- A mock-wide or server-wide switch that renders every missing value as empty or as a fixed text.
- Defaults for request-body sources, which response-templating defers.
- Changing how a render failure reaches the client (feature `mock-engine`).

## Users & Scenarios

- **Developer testing an existing client:** registers a mock whose `X-Trace` response header is `{{header.X-Request-Id | default:'none'}}`. Their production client sends no `X-Request-Id`, and the mock answers `X-Trace: none` without a code change; a client that does send it gets its own value back.
- **Developer mocking pagination:** registers the body `{"page": "{{query.page | default:'1' | int}}"}`. `GET /items` answers `{"page": 1}` and `GET /items?page=3` answers `{"page": 3}`.
- **Developer making a mistake:** registers `{{query.page | default:'first' | int}}` and is told at registration that the default does not convert to `int`, instead of finding out from a failing request.
- **CI suite asserting what its client sends:** keeps placeholders without a default, so a missing value still fails loudly, as under response-templating/FR-007.

## Functional Requirements

### FR-001: Default syntax
The system must accept in a `query` or `header` placeholder, after the source reference and before the optional type filter, one `default` filter written `default:` followed by a literal enclosed in single quotes, with optional spaces around the `|` and the `:`, where the literal is any text without a `'`, including the empty text.

- **AC-001:** Given the template `{{header.X-Request-Id | default:'none'}}`, `{{query.page|default:'1'|int}}` or `{{ query.note | default : '' }}`, when it is validated, then it is accepted with one placeholder whose default is `none`, `1` or the empty text respectively.
- **AC-002:** Given a placeholder with a default whose quote is never closed (`default:'x`), a default without quotes (`default:x`), a `default` without a literal, two defaults, or a default after a type filter (`{{query.p | int | default:'1'}}`), when the template is validated, then it is rejected with an error that names the field and describes the faulty placeholder.

### FR-002: Placeholder delimiters inside a default
The system must reject a default literal that contains `{{` or `}}`.

- **AC-003:** Given the template `{{query.q | default:'a{{b'}}` or `{{query.q | default:'a}}b'}}`, when it is validated, then it is rejected with an error that names the field and describes the faulty placeholder.

### FR-003: Sources that take a default
The system must reject a default on a `path` placeholder.

- **AC-004:** Given the mock path `/users/{id}` and the template `{{path.id | default:'0'}}`, when it is validated, then it is rejected with an error that names the field and the placeholder `path.id`.

### FR-004: Rendering a missing value
The system must render a placeholder's default in place of a query parameter or header that the request does not carry, exactly as a received value with the same content would be rendered.

- **AC-005:** Given the JSON body `{"trace": "{{header.X-Request-Id | default:'none'}}"}`, when a request without `X-Request-Id` is rendered, then the body is `{"trace": "none"}`, and when a request with `X-Request-Id: abc` is rendered, then the body is `{"trace": "abc"}`.
- **AC-006:** Given the JSON body `{"note": "{{query.note | default:''}}"}` and a request without the query parameter `note`, when it is rendered, then the body is `{"note": ""}`.
- **AC-007:** Given a JSON body whose placeholder has the default literal `a"b\c` and a request without that value, when it is rendered, then the body is valid JSON whose member equals `a"b\c`.
- **AC-008:** Given the text body `Hello {{query.name | default:'guest'}}` with `Content-Type: text/plain` and a request without `name`, when it is rendered, then the body is `Hello guest`.

### FR-005: Present values win
The system must render the request's value whenever the request carries the query parameter or header, even when that value is empty, and must not use the default in that case.

- **AC-009:** Given the template `{{query.q | default:'x'}}` and the request query `?q=`, when it is rendered, then the result is the empty text.
- **AC-010:** Given the template `{{header.X-Env | default:'dev'}}` and the request header `X-Env: qa`, when it is rendered, then the result is `qa`.

### FR-006: Defaults with type filters
The system must convert a default with the placeholder's type filter under the response-templating conversion rules, must reject at registration a default that does not convert, and must fail the rendering, without falling back to the default, when a present request value does not convert.

- **AC-011:** Given the JSON body `{"page": "{{query.page | default:'1' | int}}"}`, when a request without `page` is rendered, then `page` is the JSON number `1`, and when the request query is `?page=3`, then `page` is the JSON number `3`.
- **AC-012:** Given the template `{{query.page | default:'first' | int}}`, `{{query.p | default:'' | float}}` or `{{query.ok | default:'yes' | bool}}`, when it is validated, then it is rejected with an error that names the field, the placeholder and the filter.
- **AC-013:** Given the template `{{query.page | default:'1' | int}}` and the request query `?page=x`, when it is rendered, then rendering fails with an error that names `query.page` and the filter `int`.

### FR-007: Defaults in response header values
The system must accept defaults in response header values and must reject a default literal in a response header value that contains a carriage return, a line feed or a NUL byte.

- **AC-014:** Given the response header `X-Trace: {{header.X-Request-Id | default:'none'}}` and a request without `X-Request-Id`, when the response is rendered, then the header value is `none`.
- **AC-015:** Given a response header value whose placeholder has a default literal containing a line feed, when the definition is validated, then it is rejected with an error that names the `response_headers` field.

### FR-008: Placeholders without a default
The system must keep the response-templating behavior for every placeholder that has no default, including the render failure for a missing value.

- **AC-016:** Given the JSON body `{"q": "{{query.q}}"}` and a request without the query parameter `q`, when it is rendered, then rendering fails with an error that names `query.q` as missing.
- **AC-017:** Given a mock registered before this feature, when the server loads it from storage and renders it, then its responses are identical to those it produced before.

### FR-009: Defaults in stored definitions
The system must return a template with its defaults exactly as registered when the mock is read through the Admin API, and must keep them across a server restart.

- **AC-018:** Given a mock registered with the body `{"page": "{{query.page | default:'1' | int}}"}`, when it is read through the Admin API, then the body contains that template unchanged, and when the server restarts, then a request without `page` still renders `{"page": 1}`.

## Non-Functional Requirements

- **NFR-001:** Rendering a 64 KiB JSON body with 100 placeholders, all with a default and all missing from the request, takes p99 < 200 µs on the CI reference machine, the response-templating/NFR-001 budget.
- **NFR-002:** For 10,000 randomly generated default literals that are accepted at registration, every JSON body rendered with them is valid JSON in 100% of cases.

## Constraints

- Defaults are plain placeholder substitution: no expression evaluation and no general-purpose template engine (CLAUDE.md, brief §3.2).
- Every response-templating rule not changed here still applies to a placeholder with a default, including registration-time validation in one `400 invalid_mock` error (response-templating/FR-008), the template size limit, and the maximum rendered size (response-templating/FR-011), which counts a rendered default like any other rendered value.
- A default literal is written inside the template text. In a JSON body that text is a JSON string, so the literal follows JSON string escaping there: the default `a"b` is written `a\"b` in the JSON source.
- Existing stored mocks must load and render unchanged; this feature adds no migration.

## Open Questions

## Glossary

- **Default:** the literal in a `default:'…'` filter, rendered when its placeholder's value is missing.
- **Missing value:** a query parameter or header that the request does not carry at all.
- **Empty value:** a query parameter or header that the request carries with an empty value, such as `?q=`; it is not missing.
- **Placeholder, source, type filter, rendering, render failure:** as defined by response-templating.
