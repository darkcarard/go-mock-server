---
id: response-templating
title: Response Templating
status: draft
version: 1
language: go
functional_hash: "sha256:143833dc0a9144d7adfbed49dc93851df9128515a82ed441c8f0be099296d310"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Response Templating: Technical Specification

## Overview

A new domain package, `internal/domain/template`, compiles a template once, when a mock is registered, into an immutable list of parts: literal text and resolved placeholders. Rendering walks the parts, looks each value up in the request, converts or escapes it, and appends to a caller-supplied buffer. It never parses or re-serializes the body on the request path. `mock.Response` keeps the compiled body template and one compiled template per response header value. `mock.New` and `mock.Replace` report template errors next to every other field error, so `admin-api` rejects them with `400 invalid_mock` without code changes. The Data Plane (`mock-engine`) will call `Response.Render`; this feature delivers that call, its errors and its configuration limit, but no HTTP handler.

## Architecture

Layers, each depending only on the ones before it:

`domain/template → domain/mock → config`

- **domain/template**: syntax, compilation, conversion, escaping and rendering. Standard library only. It knows nothing about mocks: path parameter names arrive as a list, and request values come through a small `Values` interface.
- **domain/mock**: `ParseResponse` compiles the body and header-value templates, and `Response.Render` renders a whole response. `build` passes the parsed path's parameter names to `ParseResponse`.
- **config**: reads the maximum rendered size from the environment.

No package in `application`, `ports` or `adapters` changes, except tests in `httpadmin` that pin the end-to-end behaviour of AC-022.

Request flow, once `mock-engine` exists:

`Data Plane handler → engine (match → mock.Response.Render(values, maxRendered, buf)) → write status, rendered headers, rendered body`

Registration flow:

`httpadmin → admin.Service → mock.New/Replace → build → ParsePath → ParseResponse(…, pathParams, checkPathParams) → template.CompileJSON / CompileText / CompileHeaderValue`

## Components

| Component | Package | Responsibility |
|---|---|---|
| `template.parsePlaceholder` | `internal/domain/template` | Parses the text between `{{` and `}}` into source, name and optional filter (FR-001). |
| `template.CompileText` | `internal/domain/template` | Splits a text body into literal and placeholder parts; rejects type filters (FR-005, FR-010). |
| `template.CompileHeaderValue` | `internal/domain/template` | Same as `CompileText`, for a response header value; marks the parts so rendering rejects CR, LF and NUL (FR-009). |
| `template.CompileJSON` | `internal/domain/template` | Scans valid JSON, finds string tokens, rejects placeholders in member names, and compiles string values that contain `{{` (FR-003, FR-004, FR-005). |
| `template.scanJSON` | `internal/domain/template` | A minimal scanner over bytes that `json.Valid` already accepted: reports each string token's byte range and whether it is a member name. |
| `template.Template` | `internal/domain/template` | Immutable compiled template: parts, the literal byte count and a static fast path (FR-008). |
| `template.Template.AppendRender` | `internal/domain/template` | Renders into `dst`, enforcing the remaining rendered-size budget (FR-002, FR-003, FR-006, FR-007, FR-011). |
| `template.appendConverted` | `internal/domain/template` | `int`, `float` and `bool` conversion rules (FR-006). |
| `template.appendJSONString` | `internal/domain/template` | JSON string escaping of a value, including invalid UTF-8 (FR-003, NFR-003). |
| `mock.ParseResponse` | `internal/domain/mock` | Gains `pathParams []string` and `checkPathParams bool` arguments and compiles templates once the body passed its other checks (FR-008). |
| `mock.Response.StaticBody` | `internal/domain/mock` | Returns the stored body without copying when it has no placeholders, for the Data Plane fast path (NFR-002). |
| `mock.Response.Render` | `internal/domain/mock` | Renders header values then the body under one size budget; returns rendered headers and body (FR-009, FR-011). |
| `config` | `internal/config` | `MOCKSERVER_MAX_RENDERED_BYTES`, default 1 MiB (FR-011). |

## Data Model

```go
package template

type Source uint8   // SourcePath, SourceQuery, SourceHeader
type Filter uint8   // FilterNone, FilterInt, FilterFloat, FilterBool
type emitContext uint8 // ctxText, ctxJSONString, ctxJSONValue, ctxHeader (unexported)

// part is either a literal or a placeholder.
type part struct {
	literal string // emitted verbatim; already JSON-encoded where the context needs it
	ph      *placeholder
}

type placeholder struct {
	source Source
	name   string  // as written; reported in errors
	lookup string  // lower-cased for SourceHeader (mock-domain FirstHeader contract)
	filter Filter
	ctx    emitContext // how the value is emitted
}

// Template is immutable after compilation and safe for concurrent use.
type Template struct {
	parts       []part
	literalSize int    // bytes of all literals, for buffer sizing and the size budget
	static      string // the whole output when there are no placeholders
	isStatic    bool
}
```

Invariants:

- A `Template` with no placeholders has exactly one literal equal to the registered bytes, so it renders byte-for-byte (AC-023).
- In a JSON body, a string token with placeholders becomes: an opening `"` in a literal, the decoded literal runs re-encoded with `appendJSONString`, placeholders in `ctxJSONString`, and a closing `"` in a literal. A string token that is exactly one placeholder with a type filter becomes a single `ctxJSONValue` placeholder with no quotes around it (FR-005). Every other byte of the body is kept as it was registered.
- Placeholders are recognized in the decoded value of a JSON string, so `\u007b\u007b` counts as `{{`. A literal run decoded and re-encoded may change escaping (for example `\u0041` becomes `A`); its value is unchanged.
- Literals are `string`, so the static fast path hands out the stored body with no copy. This settles `docs/BACKLOG.md` item `mock-engine` #2 (no-copy body accessor); the item is removed from the backlog when this spec is approved.

Placeholder grammar, after trimming spaces next to `{{`, `}}` and `|`:

```
placeholder = source "." name [ "|" filter ]
source      = "path" | "query" | "header"
filter      = "int" | "float" | "bool"
name        = path: mock-domain parameter name; header: one or more RFC 9110 tchar;
              query: one or more bytes other than space, "|", "{", "}"
```

`mock.Response` gains `body *template.Template` and `headerTemplates []*template.Template` (one per header, in declared order). The stored body bytes and `Body()` stay as they are, so `admin-api` keeps returning the definition verbatim.

## Interfaces / APIs

```go
package template

// Values gives access to the request values a template reads. mock-engine
// implements it over the matched path parameters and the request.
type Values interface {
	PathParam(name string) (string, bool)
	FirstQuery(name string) (string, bool)
	FirstHeader(lowerName string) (string, bool)
}

// pathParams are the mock path's parameter names. With checkPathParams, a
// {{path.x}} whose name is not listed is a problem; callers pass false only
// when the mock path itself is invalid. Problems come in source order.
func CompileText(src string, pathParams []string, checkPathParams bool) (*Template, []Problem)
func CompileHeaderValue(src string, pathParams []string, checkPathParams bool) (*Template, []Problem)
func CompileJSON(src []byte, pathParams []string, checkPathParams bool) (*Template, []Problem)

// Problem is one registration-time template error.
type Problem struct {
	Placeholder string // the text between and including {{ }}, or "" when not applicable
	Reason      string
}

// AppendRender appends the rendered template to dst. budget is the number of
// bytes it may append; exceeding it returns a *RenderError with
// ReasonTooLarge.
func (t *Template) AppendRender(dst []byte, v Values, budget int) ([]byte, error)

// Static returns the whole output when the template has no placeholders.
func (t *Template) Static() (string, bool)

func (t *Template) HasPlaceholders() bool
```

```go
package mock

func ParseResponse(status int, headers []Header, kind BodyKind, body []byte,
	pathParams []string, checkPathParams bool, lim Limits) (Response, []FieldError)

// Render renders the header values, then the body, with at most maxRendered
// bytes in total. bodyBuf is reused for the body when it has capacity.
func (r Response) Render(v template.Values, maxRendered int, bodyBuf []byte) (Rendered, error)

type Rendered struct {
	Headers []Header // same order as declared; values rendered
	Body    []byte
}

// StaticBody returns the stored body without copying when it has no
// placeholders ("" and true without a body).
func (r Response) StaticBody() (string, bool)
```

`Response.ContentType()` keeps returning the declared value, which may hold placeholders; the rendered value is the `Content-Type` entry of `Rendered.Headers`.

`build` passes `path.ParamNames()` and `checkPathParams` set to whether the path is valid (a path without parameters has nil names and is still checked), so an invalid path does not also produce an "unknown path parameter" error for every `{{path.x}}`.

Configuration:

| Variable | Default | Rule |
|---|---|---|
| `MOCKSERVER_MAX_RENDERED_BYTES` | `1048576` | positive; must be ≥ `MOCKSERVER_MAX_TEMPLATE_BYTES`, or startup fails |

It is exposed as `config.Server.MaxRenderedBytes`. `mock-engine` passes it to `Response.Render`.

Contract with `mock-engine` (recorded in its backlog items): `FirstHeader` receives a lower-cased name, and values are returned verbatim; a `*template.RenderError` (matched by `errors.Is(err, template.ErrRenderFailed)`) is turned into an HTTP response there.

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | template.parsePlaceholder, template.CompileText, template.CompileJSON | |
| FR-002 | template.Template.AppendRender, mock.ParseResponse | unknown path parameter rejected at compile time |
| FR-003 | template.appendJSONString, template.CompileJSON, template.Template.AppendRender | |
| FR-004 | template.scanJSON, template.CompileJSON | |
| FR-005 | template.CompileJSON, template.CompileText | |
| FR-006 | template.appendConverted | |
| FR-007 | template.Template.AppendRender | |
| FR-008 | mock.ParseResponse, template.Template | |
| FR-009 | template.CompileHeaderValue, mock.Response.Render | |
| FR-010 | template.CompileText, template.CompileJSON | |
| FR-011 | template.Template.AppendRender, mock.Response.Render, config | |
| NFR-001 | template.Template.AppendRender | benchmark |
| NFR-002 | template.Template, mock.Response.StaticBody | static fast path |
| NFR-003 | template.appendJSONString | fuzz test |

## Error Handling

Registration time: each `Problem` becomes a `mock.FieldError`, with `Field` set to `body` for the body and `response_headers[]` for a header (the name of the header goes into `Reason`). They join the other field errors of `build`, so `mock.ValidationError` lists them all (FR-008) and `admin-api` maps them to `400 invalid_mock` unchanged. Template compilation runs only after the body passed its size, JSON and content-type checks, because those failures already make the template meaningless.

Problem reasons (fixed wording, tested):

| Case | Reason |
|---|---|
| unclosed `{{` | `unclosed placeholder` |
| bad source / empty name / bad name characters | `unknown source "cookie"` / `missing name` / `invalid name` |
| unknown filter / two filters | `unknown filter "upper"` / `only one filter is allowed` |
| unknown path parameter | `unknown path parameter "user"` |
| filter outside a whole JSON string | `a type filter must be the whole JSON string value` |
| filter in text or header | `type filters are only allowed in JSON bodies` |
| placeholder in a member name | `placeholders are not allowed in member names` |

Render time: `AppendRender` stops at the first failure and returns a `*template.RenderError`:

```go
var ErrRenderFailed = errors.New("render failed")

type RenderError struct {
	Reason      RenderReason // ReasonMissing, ReasonConversion, ReasonForbiddenChar, ReasonTooLarge
	Source      Source
	Name        string
	Filter      Filter
	Target      string // "body" or the response header name
	MaxRendered int    // set for ReasonTooLarge
}
func (e *RenderError) Error() string
func (e *RenderError) Is(target error) bool // true for ErrRenderFailed
```

`Error()` names the source, the name and the filter (AC-016–AC-018, AC-020, AC-026), or the maximum (AC-029). It never includes the offending value, because values come from requests and may hold secrets (CLAUDE.md logging rules).

## Testing Strategy

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit | `internal/domain/template/compile_test.go` |
| AC-002 | unit | `internal/domain/template/compile_test.go` |
| AC-003 | unit | `internal/domain/template/render_test.go` |
| AC-004 | unit | `internal/domain/template/render_test.go` |
| AC-005 | unit | `internal/domain/template/render_test.go` |
| AC-006 | unit | `internal/domain/template/compile_test.go`, `internal/domain/mock/response_test.go` |
| AC-007 | unit | `internal/domain/template/render_test.go` |
| AC-008 | unit | `internal/domain/template/render_test.go` |
| AC-009 | unit | `internal/domain/template/render_test.go` |
| AC-010 | unit | `internal/domain/template/compile_test.go` |
| AC-011 | unit | `internal/domain/template/compile_test.go` |
| AC-012 | unit | `internal/domain/template/render_test.go` |
| AC-013 | unit | `internal/domain/template/render_test.go` |
| AC-014 | unit | `internal/domain/template/render_test.go` |
| AC-015 | unit | `internal/domain/template/compile_test.go` |
| AC-016 | unit | `internal/domain/template/convert_test.go` |
| AC-017 | unit | `internal/domain/template/convert_test.go` |
| AC-018 | unit | `internal/domain/template/convert_test.go` |
| AC-019 | unit | `internal/domain/template/convert_test.go` |
| AC-020 | unit | `internal/domain/template/render_test.go` |
| AC-021 | unit | `internal/domain/template/render_test.go` |
| AC-022 | unit, integration | `internal/domain/mock/mock_test.go`, `internal/adapters/inbound/httpadmin/mocks_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-023 | unit | `internal/domain/template/render_test.go` |
| AC-024 | unit | `internal/domain/mock/response_test.go` |
| AC-025 | unit | `internal/domain/mock/response_test.go` |
| AC-026 | unit | `internal/domain/mock/response_test.go` |
| AC-027 | unit | `internal/domain/template/compile_test.go` |
| AC-028 | unit | `internal/domain/template/render_test.go` |
| AC-029 | unit | `internal/domain/template/render_test.go`, `internal/domain/mock/response_test.go` |
| AC-030 | unit | `internal/domain/mock/response_test.go` |

Tests use a hand-written `fakeValues` map type. NFR-001 and NFR-002 are benchmarks in `internal/domain/template/render_bench_test.go` reporting p99. NFR-003 is a native Go fuzz test (`FuzzRenderJSON`) whose seed corpus includes quotes, backslashes, control characters, invalid UTF-8, U+2028 and U+2029; it asserts `json.Valid` and that the decoded member equals the value (with invalid UTF-8 replaced by U+FFFD). In CI it runs as a regular test over the seed corpus plus a deterministic set of 10,000 values from a seeded random source. Configuration tests live in `internal/config/server_test.go`.

## Decisions

### ADR-001: Template as a domain value, not a `TemplateRenderer` port
- **Context:** CLAUDE.md lists a `TemplateRenderer` driven port. Rendering is pure computation with no I/O and a single sensible implementation, and registration must run the same parser to validate templates inside `mock.New`.
- **Decision:** Put compilation and rendering in `internal/domain/template` and store the compiled template in `mock.Response`. Do not add a port.
- **Consequences:** No indirection on the hot path, and validation and rendering share one parser. CLAUDE.md's list of ports is out of date; it should be updated to drop `TemplateRenderer` (the user decides when). Swapping the template language later would mean changing the domain, which is intended: the syntax is a product rule.

### ADR-002: Compile at registration, render from parts
- **Context:** The brief targets p99 < 1 ms per resolution, and a body may be 64 KiB. Parsing or re-marshalling JSON per request would cost tens of microseconds and allocate.
- **Decision:** Compile once into literal and placeholder parts; rendering only appends literals, escaped values and converted numbers to a reused buffer.
- **Consequences:** Rendering is linear in the output size with at most one allocation. The compiled form lives in memory next to the stored body (roughly doubling a template's footprint), and it is rebuilt from the stored body on startup, so storage adapters need not persist it.

### ADR-003: Own JSON string scanner over `encoding/json` tokens
- **Context:** `json.Decoder.Token` returns decoded values but not their byte offsets, and re-encoding the whole document would change formatting and number spelling, breaking byte-for-byte output for the parts without placeholders.
- **Decision:** Write a small scanner (about 150 lines) that runs after `json.Valid` and only tracks string tokens, member-name position and nesting; decode a string with `strconv.Unquote`-compatible rules only when it contains `{{` or `\u`.
- **Consequences:** Formatting outside the strings that hold placeholders is preserved exactly. The scanner trusts `json.Valid` for structure and is covered by tests and by the fuzz test.

### ADR-004: Typed placeholder only as the whole string
- **Context:** FR-005 renders a filtered placeholder as a JSON number or boolean in place of the string.
- **Decision:** A typed placeholder replaces the whole string token, quotes included. `int` emits `strconv.AppendInt` of the parsed value (so `-0042` becomes `-42`). `float` checks JSON number grammar, then `strconv.ParseFloat(…, 64)` for finiteness and range, and emits the value text as received, so no precision is lost to a round trip.
- **Consequences:** Output is always valid JSON. `1.50` is emitted as `1.50`, not `1.5`.

### ADR-005: One size budget for headers and body
- **Context:** FR-011 caps the rendered body plus header values, to stop amplification of request values.
- **Decision:** `Response.Render` starts with `maxRendered` and subtracts each rendered header value, then passes the remainder to the body's `AppendRender`, which checks it before each append and fails as soon as it would go over. The default is 1 MiB; startup rejects a maximum below the template maximum, since a body at the template limit could then never render. Equal limits are accepted, but do not guarantee that such a body renders, because header values share the budget.
- **Consequences:** A failing request never appends past the budget: a JSON string value whose escaping could exceed it is measured exactly before it is appended. Header names and the status line are not counted; they are bounded by the definition limits.

### ADR-006: Invalid UTF-8 in values becomes U+FFFD
- **Context:** Header and query values may carry any bytes, and NFR-003 requires valid JSON for every input.
- **Decision:** `appendJSONString` follows `encoding/json`: it escapes `"`, `\` and control characters, escapes U+2028 and U+2029, and replaces each invalid UTF-8 byte with `�`. Text bodies and headers insert the bytes unchanged, except that header values reject CR, LF and NUL (FR-009).
- **Consequences:** A JSON body never carries the client's raw invalid bytes; text bodies do, which matches "exactly as received" in FR-003.

## Risks

- **Scanner bugs could produce invalid JSON.** Mitigated by running only on `json.Valid` input, by table tests on nesting, escapes and member names, and by the NFR-003 fuzz test, which also checks the literal parts.
- **The `ParseResponse` signature change touches `mock-domain` and its callers.** The only callers are `build` and tests; the change is mechanical and covered by the existing mock-domain tests.
- **Startup rebuild cost.** Compiling every template at startup adds work proportional to the total template size (about 64 KiB × number of mocks); at 10,000 mocks this is well under a second, and `embedded-storage` already rebuilds the index there.
- **Memory.** The compiled form roughly doubles each template's footprint. Acceptable at the MVP's scale; revisit if `MOCKSERVER_MAX_TEMPLATE_BYTES` grows a lot.
