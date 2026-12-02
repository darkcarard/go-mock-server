---
id: response-templating
title: Response Templating
status: draft
version: 1
functional_hash: "sha256:143833dc0a9144d7adfbed49dc93851df9128515a82ed441c8f0be099296d310"
technical_hash: "sha256:fc8b65e0e6c878e5a3fe7253a00096bf674b8f78b91dffb14fc83564690d342a"
---

# Response Templating: Implementation Plan

## G1: Placeholder syntax, conversion and escaping
- layer: domain/template
- depends_on: []
- goal: The `template` package exists with its types, the placeholder parser, the type conversions and JSON string escaping, each tested on its own.

### T1.1: Package types and placeholder parser
- covers: [FR-001, AC-001, AC-002]
- files: [internal/domain/template/template.go, internal/domain/template/placeholder.go, internal/domain/template/placeholder_test.go]
- done_when: `parsePlaceholder` returns source, name, lookup name and filter for valid inner text, and the fixed Problem reasons of the technical spec for unknown source, missing or invalid name, unknown filter and two filters.
- verify: TestParsePlaceholder_

Add `Source`, `Filter`, `emitContext`, `part`, `placeholder`, `Template`, `Values` and `Problem` (technical spec, Data Model and Interfaces). `parsePlaceholder` trims spaces around the reference, `|` and the filter, validates the name per source (path parameter rules, RFC 9110 tchar for headers, the query rule) and lower-cases the lookup name for headers.

### T1.2: Render errors and type conversions
- covers: [FR-006, AC-016, AC-017, AC-018, AC-019]
- files: [internal/domain/template/errors.go, internal/domain/template/errors_test.go, internal/domain/template/convert.go, internal/domain/template/convert_test.go]
- done_when: `appendConverted` accepts and rejects exactly the values of FR-006 (rejecting `+1` and leading spaces explicitly), emits `-42` for `-0042` and the float text as received; `RenderError.Error()` names source, name and filter, never the value, and matches `ErrRenderFailed`.
- verify: TestConvert_, TestRenderError_

`ErrRenderFailed`, `RenderReason` and `RenderError` as in Error Handling. `float` checks JSON number grammar before `strconv.ParseFloat(…, 64)` (ADR-004).

### T1.3: JSON string escaping
- covers: [FR-003, AC-008, NFR-003]
- files: [internal/domain/template/escape.go, internal/domain/template/escape_test.go, internal/domain/template/escape_fuzz_test.go]
- done_when: `appendJSONString` escapes quotes, backslashes, control characters, U+2028 and U+2029, replaces invalid UTF-8 with `�`, and the fuzz test plus 10,000 seeded random values always yield valid JSON that decodes to the expected string.
- verify: TestAppendJSONString_, FuzzAppendJSONString

ADR-006. The function appends string content only, without the surrounding quotes, so compiled literals supply them.

## G2: Template compilation
- layer: domain/template
- depends_on: [G1]
- goal: Text bodies, header values and JSON bodies compile into immutable templates, and every registration-time template error is reported.

### T2.1: Text and header-value compilation
- covers: [FR-001, AC-001, AC-002, FR-002, AC-006, FR-005, AC-015, FR-010, AC-027, FR-009, AC-025]
- files: [internal/domain/template/compile.go, internal/domain/template/compile_test.go]
- done_when: `CompileText` and `CompileHeaderValue` split a source into literal and placeholder parts, report every problem (unclosed `{{`, bad placeholder, unknown path parameter, any type filter), keep `}}` outside a placeholder as literal text, and set the static fast path when there are no placeholders.
- verify: TestCompileText_, TestCompileHeaderValue_

Header-value placeholders use `ctxHeader`, so rendering rejects CR, LF and NUL. Unknown path parameters are checked only when `checkPathParams` is true (false only for an invalid mock path).

### T2.2: JSON scanner
- covers: [FR-004, AC-010, AC-011]
- files: [internal/domain/template/scan.go, internal/domain/template/scan_test.go]
- done_when: `scanJSON` reports the byte range of every string token in valid JSON and whether it is a member name, across nesting, escapes and whitespace.
- verify: TestScanJSON_

ADR-003. The scanner only runs on input that passed `json.Valid`.

### T2.3: JSON compilation
- covers: [FR-001, AC-001, AC-002, FR-003, AC-007, FR-004, AC-010, AC-011, FR-005, AC-012, AC-015, FR-010, AC-027]
- files: [internal/domain/template/compile_json.go, internal/domain/template/compile_json_test.go]
- done_when: `CompileJSON` keeps every byte outside placeholder-bearing strings, rejects placeholders in member names, compiles string values with `ctxJSONString` parts, turns a string that is exactly one filtered placeholder into a `ctxJSONValue` part without quotes, and rejects a filter anywhere else.
- verify: TestCompileJSON_

Strings are decoded only when they contain `{{` or `\u`; literal runs are re-encoded with `appendJSONString`.

## G3: Rendering
- layer: domain/template
- depends_on: [G2]
- goal: A compiled template renders against request values within a byte budget, meeting the performance targets.

### T3.1: AppendRender and Static
- covers: [FR-002, AC-003, AC-004, AC-005, FR-003, AC-007, AC-008, AC-009, FR-005, AC-012, AC-013, AC-014, FR-006, AC-016, AC-017, AC-018, AC-019, FR-007, AC-020, AC-021, FR-008, AC-023, FR-010, AC-028, FR-011, AC-029]
- files: [internal/domain/template/render.go, internal/domain/template/render_test.go, internal/domain/template/fakes_test.go]
- done_when: `AppendRender` looks up each value, fails on a missing value, converts or escapes it per context, fails before exceeding the budget with `ReasonTooLarge`, and `Static` returns the registered text unchanged for templates without placeholders.
- verify: TestAppendRender_, TestStatic_

`fakeValues` is a hand-written map-backed `Values`. Render tests compile real templates from G2.

### T3.2: Render benchmarks and JSON validity fuzz
- covers: [NFR-001, NFR-002, NFR-003, FR-003]
- files: [internal/domain/template/render_bench_test.go, internal/domain/template/render_fuzz_test.go]
- done_when: Benchmarks render a 64 KiB JSON body with 100 placeholders and a static body, reporting p99; `FuzzRenderJSON` asserts every rendered body is valid JSON and decodes to the inserted value.
- verify: BenchmarkAppendRender_, FuzzRenderJSON

The fuzz seed corpus covers quotes, backslashes, control characters, invalid UTF-8, U+2028 and U+2029.

## G4: Templates in the mock model
- layer: domain/mock
- depends_on: [G3]
- goal: Mock registration validates templates next to every other field, and a mock's response renders as a whole under one size budget.

### T4.1: Compile templates in ParseResponse
- covers: [FR-008, AC-022, FR-002, AC-006, FR-009, AC-025]
- files: [internal/domain/mock/response.go, internal/domain/mock/response_test.go, internal/domain/mock/mock.go, internal/domain/mock/mock_test.go]
- done_when: `ParseResponse` takes `pathParams` and `checkPathParams`, compiles the body after its existing checks and each header value, maps problems to `body` and `response_headers[]` field errors, and `build` passes the parsed path's parameter names (or skips path checks when the path is invalid); `mock.New` lists two placeholder errors and `status_code` together.
- verify: TestParseResponse_, TestNew_

Existing `ParseResponse` callers in tests gain the new argument.

### T4.2: Response.Render
- covers: [FR-009, AC-024, AC-026, FR-011, AC-029, AC-030]
- files: [internal/domain/mock/render.go, internal/domain/mock/response_test.go]
- done_when: `Response.Render` renders header values in declared order, then the body, sharing one `maxRendered` budget; a render failure reports the header name as target; exactly `maxRendered` bytes succeeds and one more fails. `Response.StaticBody` returns a body without placeholders without copying.
- verify: TestResponseRender_

ADR-005. The code goes in a new `render.go` next to `response.go`; the tests join `response_test.go`, as the technical spec lists.

## G5: Configuration and end-to-end checks
- layer: config
- depends_on: [G4]
- goal: The maximum rendered size is configurable, and the Admin API rejects faulty templates end to end.

### T5.1: Maximum rendered size setting
- covers: [FR-011]
- files: [internal/config/server.go, internal/config/server_test.go]
- done_when: `MOCKSERVER_MAX_RENDERED_BYTES` defaults to 1048576, must be positive, and startup fails when it is below `MOCKSERVER_MAX_TEMPLATE_BYTES`; it is exposed as `Server.MaxRenderedBytes`.
- verify: TestLoadServer_MaxRenderedBytes_

### T5.2: Admin API rejects faulty templates
- covers: [FR-008, AC-022]
- files: [internal/adapters/inbound/httpadmin/mocks_test.go, cmd/mockserver/main_integration_test.go]
- done_when: Posting a body with two faulty placeholders and an invalid status code returns `400 invalid_mock` listing both placeholders and `status_code`, in the handler test and against the running binary; a valid template is accepted with `201`.
- verify: TestCreateMock_FaultyTemplate_ReturnsInvalidMock, TestMockserver_FaultyTemplate_

## Amendment A1: Align placeholder syntax and missing values with template defaults
- motivation: `template-defaults` added a `default` filter, so a placeholder may now carry a default before its type filter, and a missing `query` or `header` value renders that default instead of failing. FR-001 (one filter), FR-007 (always fail on a missing value) and the Non-Goal on default values still described the behavior before it, so this spec contradicted another approved spec. The code already behaves as the edited text says and every existing AC still holds unchanged (AC-001, AC-002 and AC-020 use placeholders without a default), so this is a spec-only amendment with no groups: it is not a fix, because no code changes, and not an erratum, because FR-001 and FR-007 change what they require.
