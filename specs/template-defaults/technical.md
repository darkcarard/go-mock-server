---
id: template-defaults
title: Template Defaults
status: draft
version: 1
language: go
functional_hash: "sha256:dfa6c557eb3116dc4360ca893116cf9c2bbfb29972408bc2662bf3d110692575"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Template Defaults: Technical Specification

## Overview

The change stays inside `internal/domain/template`. The placeholder parser is rewritten as a small left-to-right scanner that understands a quoted `default:'…'` literal, because the current `strings.Split(inner, "|")` would cut a literal that contains `|`. A parsed placeholder carries its default. Every check that does not depend on the request runs at compile time, so the Data Plane never fails because of a default. These checks cover the `path` source, `{{` inside the literal, conversion by the type filter, and CR, LF or NUL in a header value. At render time, a missing value with a default takes the default as its value and follows exactly the same path as a received value: escaping, conversion, header checks and the size budget. `mock`, `admin-api`, `mock-engine` and the storage adapters do not change. Stored mocks keep their template text and are recompiled when they load, through `mock.New` → `ParseResponse`.

## Architecture

The layers are those of response-templating. Only the first one changes:

`domain/template → domain/mock → application → adapters`

- **domain/template**: the grammar, compile-time validation and rendering of defaults. Standard library only.
- **domain/mock**, **application**, **adapters**: unchanged. `ParseResponse` already turns each template `Problem` into a `FieldError` named `body` or `response_headers[]`, `admin-api` already returns definitions verbatim, and the stores already rebuild mocks through `mock.New`.
- **docs**: the README templates section documents the syntax.

Registration flow (unchanged): `httpadmin → admin.Service → mock.New/Replace → ParseResponse → template.CompileJSON / CompileText / CompileHeaderValue → parsePlaceholder`.

Render flow (unchanged): `httpmock → engine → mock.Response.Render → template.Template.AppendRender → lookup` (falls back to the default when the value is missing).

## Components

| Component | Package | Responsibility |
|---|---|---|
| `template.parsePlaceholder` | `internal/domain/template` | Rewritten as a scanner: reference, then an optional default, then an optional type filter (FR-001, FR-002, FR-003). It validates the default against the type filter (FR-006). Templates valid before parse to the same placeholder (FR-008). |
| `template.placeholder` | `internal/domain/template` | Gains `def string` and `hasDefault bool`. |
| `template.compileFlat` | `internal/domain/template` | For `ctxHeader`, rejects a default that contains CR, LF or NUL (FR-007). |
| `template.CompileJSON` | `internal/domain/template` | Unchanged logic. A default inside a JSON string is read from the decoded string value, so JSON escaping in the source applies to it. |
| `template.lookup` | `internal/domain/template` | Returns the default when the request value is missing and the placeholder has one (FR-004, FR-005). |
| `template.Template.AppendRender` | `internal/domain/template` | Unchanged: a defaulted value is escaped, converted, checked and budgeted like a received one (FR-004, FR-006, FR-007). |
| README templates section | `README.md` | Documents `default:'…'`, its order with type filters and the empty-versus-missing rule. |

## Data Model

```go
type placeholder struct {
	source     Source
	name       string
	lookup     string
	filter     Filter
	def        string // the default literal, without quotes
	hasDefault bool   // false: a missing value fails the rendering
	ctx        emitContext
}
```

Invariants, established at compile time:

- `hasDefault` implies `source != SourcePath` (FR-003).
- `def` contains no `'`, no `{{` and no `}}` (FR-001, FR-002).
- `hasDefault && filter != FilterNone` implies `appendConverted(nil, def, filter)` succeeds (FR-006).
- `hasDefault && ctx == ctxHeader` implies `def` contains no CR, LF or NUL (FR-007).

Placeholder grammar, after the text between `{{` and `}}` is extracted (response-templating/FR-001, extended):

```
placeholder = sp ref sp [ "|" sp default sp ] [ "|" sp filter sp ]
ref         = source "." name
default     = "default" sp ":" sp "'" literal "'"
literal     = *( any byte except "'" )      ; may be empty; no "{{" or "}}"
filter      = "int" | "float" | "bool"
sp          = *" "
```

The name of the reference ends at the first `|`, or at the end. A query name that contains `'` or `:` therefore keeps working.

No storage, DTO or configuration changes: the template text is stored as registered.

## Interfaces / APIs

No exported signature changes. `CompileText`, `CompileHeaderValue`, `CompileJSON`, `AppendRender`, `Problem` and `RenderError` keep their contracts.

New `Problem` reasons (fixed wording, tested):

| Case | Reason |
|---|---|
| `default` without `:` or without an opening `'` | `a default must be written default:'value'` |
| quote never closed (including a literal cut short by `}}`) | `unclosed default value` |
| text after the closing `'` that is not `\|` and a filter | `unexpected text after the default` |
| second default | `only one default is allowed` |
| default after the type filter | `the default must come before the type filter` |
| `{{` inside the literal | `a default must not contain "{{" or "}}"` |
| default on a `path` placeholder | `path placeholders cannot have a default` |
| default that does not convert | `the default is not a valid int` (or `float`, `bool`) |
| default with CR, LF or NUL in a header value | `the default contains a forbidden character (CR, LF or NUL)` |

The existing reasons `only one filter is allowed` and `unknown filter "x"` keep their meaning for two type filters and for an unknown filter name.

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | template.parsePlaceholder | |
| FR-002 | template.parsePlaceholder | a `}}` in the literal ends the placeholder early and is reported as an unclosed default value |
| FR-003 | template.parsePlaceholder | |
| FR-004 | template.lookup, template.Template.AppendRender | |
| FR-005 | template.lookup | the default is read only when the lookup reports the value as absent |
| FR-006 | template.parsePlaceholder, template.Template.AppendRender | |
| FR-007 | template.compileFlat, template.Template.AppendRender | |
| FR-008 | template.parsePlaceholder | legacy-grammar equivalence tests |
| FR-009 | template.CompileJSON | no change needed in mock, admin-api or the stores; pinned by integration tests |
| NFR-001 | template.Template.AppendRender | benchmark |
| NFR-002 | template.parsePlaceholder, template.CompileJSON, template.Template.AppendRender | fuzz test |

## Error Handling

- **Registration:** every default problem is a `template.Problem`, which `mock.ParseResponse` maps to a `FieldError` on `body` or `response_headers[]`. `admin-api` answers `400 invalid_mock` listing all of them, together with the definition's other errors (response-templating/FR-008). The `Placeholder` of a `Problem` is the placeholder text, cut by `excerpt`. The default literal is part of the mock definition, not of a request, so quoting it in the error is safe.
- **Render:** a placeholder with a default cannot fail as `ReasonMissing`. Because of the compile-time invariants, it cannot fail as `ReasonConversion` or `ReasonForbiddenChar` either when the default is used. When the request carries the value, every existing failure still applies (AC-013). `ReasonTooLarge` applies to defaults like any value.

## Testing Strategy

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit | `internal/domain/template/placeholder_test.go` |
| AC-002 | unit | `internal/domain/template/placeholder_test.go`, `internal/domain/template/compile_test.go` |
| AC-003 | unit | `internal/domain/template/compile_test.go` |
| AC-004 | unit | `internal/domain/template/compile_test.go` |
| AC-005 | unit, integration | `internal/domain/template/render_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-006 | unit | `internal/domain/template/render_test.go` |
| AC-007 | unit | `internal/domain/template/render_test.go` |
| AC-008 | unit | `internal/domain/template/render_test.go` |
| AC-009 | unit | `internal/domain/template/render_test.go` |
| AC-010 | unit | `internal/domain/template/render_test.go` |
| AC-011 | unit, integration | `internal/domain/template/render_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-012 | unit, integration | `internal/domain/template/compile_test.go`, `cmd/mockserver/main_integration_test.go` |
| AC-013 | unit | `internal/domain/template/render_test.go` |
| AC-014 | unit | `internal/domain/template/render_test.go` |
| AC-015 | unit | `internal/domain/template/compile_test.go`, `internal/domain/mock/response_test.go` |
| AC-016 | unit | `internal/domain/template/render_test.go` |
| AC-017 | unit, integration | `internal/domain/template/placeholder_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-018 | integration | `cmd/mockserver/storage_integration_test.go` |

- **Legacy-grammar equivalence (AC-017):** a table of every placeholder form valid under response-templating, including spaces, each filter, and query names with `'` and `:`. Each entry must parse to the same source, name, lookup and filter as before, with no default. The existing `template` and `mock` test suites must pass unchanged.
- **NFR-001:** a benchmark beside the existing ones in `render_bench_test.go`: a 64 KiB JSON body with 100 defaulted placeholders, all missing, reporting p99.
- **NFR-002:** a fuzz target in `render_fuzz_test.go`. It builds `{"v": "{{query.v | default:'<lit>'}}"}` with a fuzzed literal, JSON-encodes the literal into the source and skips literals rejected at compile time. Then it checks that `json.Valid` holds for the render without `v`. The CI run uses 10,000 inputs.

## Decisions

### ADR-001: A scanning parser instead of splitting on "|"
- **Context:** `parsePlaceholder` splits the inner text on `|`. A default literal may contain `|` (FR-001 allows any text without `'`), so splitting would cut it, and counting `|` no longer tells how many filters there are.
- **Decision:** parse left to right. First the reference, up to the first `|` or the end. Then zero, one or two filter slots: a slot that starts with `default` reads `:` and a quoted literal up to the next `'`, and any other slot reads a type filter name. Order and counts are enforced as the slots are read.
- **Consequences:** the grammar stays a plain scanner with no backtracking and no general tokenizer. Templates valid before parse identically, and dedicated equivalence tests check it. Error reasons for two type filters and unknown filters keep their wording.

### ADR-002: A defaulted value renders through the same path as a received value
- **Context:** the default could be pre-rendered once per context at compile time (escaped for JSON, converted for a type filter), or treated at render time as if the request had carried it.
- **Decision:** `lookup` returns the default as the value. `AppendRender` escapes, converts, checks and budgets it exactly as it does a received value. The compile-time checks guarantee that conversion and header checks succeed.
- **Consequences:** one code path, so FR-004 ("exactly as a received value") holds by construction. The extra cost is a conversion of a short literal per render, well within NFR-001. Pre-rendering can be added later without changing behavior if a benchmark asks for it.

### ADR-003: Compile-time validation of defaults
- **Context:** a default is part of the mock definition, so everything about it is known at registration, and a bad default would otherwise fail every request that omits the value.
- **Decision:** reject at compile time a default on a `path` placeholder, a literal with `{{`, a default that does not convert under its type filter, and, in header values, a literal with CR, LF or NUL. Header values are the only context with a character restriction. A JSON string escapes any character, and a text body takes any text.
- **Consequences:** the Data Plane never fails because of a default (Problem & Goals). The header-context check runs in `compileFlat`, the only place that knows the context before rendering. `parsePlaceholder` stays context-free apart from the type filter check, which it can do alone.

## Risks

- **Parser regression on existing templates:** a rewritten parser could reject or reinterpret a template that was valid before, breaking stored mocks at load. Mitigation: the legacy-grammar equivalence table, the unchanged existing test suites, and the storage integration test that restarts the server with templated mocks (AC-017, AC-018).
- **JSON escaping confusion:** users may write `default:"x"` or forget that `"` inside a JSON body needs `\"`. Mitigation: the error for an unquoted default states the exact form `default:'value'`, and the README shows a JSON example.
- **Performance:** a defaulted typed value is converted on each render. Mitigation: the NFR-001 benchmark, and ADR-002 leaves room for pre-rendering.
