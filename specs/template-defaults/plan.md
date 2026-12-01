---
id: template-defaults
title: Template Defaults
status: draft
version: 1
functional_hash: "sha256:dfa6c557eb3116dc4360ca893116cf9c2bbfb29972408bc2662bf3d110692575"
technical_hash: "sha256:8bfe5d08dea68b6297df0a94a02397f104a19f85c61b7c4983cf178c7d20d3b2"
---

# Template Defaults: Implementation Plan

## G1: Default grammar and compile-time validation
- layer: domain/template
- depends_on: []
- goal: Templates with `default:'…'` compile into placeholders that carry their default, every invalid default is rejected at registration, and every template valid before still parses the same way.

### T1.1: Scanning placeholder parser with defaults
- covers: [FR-001, FR-002, FR-003, FR-006, FR-008, AC-001, AC-002, AC-003, AC-004, AC-012, AC-017]
- files: [internal/domain/template/placeholder.go, internal/domain/template/placeholder_test.go, internal/domain/template/template.go]
- done_when: parsePlaceholder reads the reference, an optional default and an optional type filter left to right (ADR-001). It fills `def` and `hasDefault`, and reports each default problem with the reason wording fixed in the technical spec. A table of every placeholder form valid under response-templating parses to the same source, name, lookup and filter, with no default.
- verify: go test -race ./internal/domain/template -run 'TestParsePlaceholder'

Replace `strings.Split(inner, "|")` with a scanner. The reference ends at the first `|`. A slot starting with `default` reads `:` and a single-quoted literal. Any other slot reads `int`, `float` or `bool`. Enforce at most one default, at most one type filter, and the default before the filter. Reject a literal with `{{`, report a literal cut short by `}}` as an unclosed default value, reject a default on `path`, and reject a default that `appendConverted` cannot convert under the placeholder's filter (ADR-003). `template.go` documents the extended grammar in the package comment.

### T1.2: Compile-time checks per context
- covers: [FR-002, FR-003, FR-006, FR-007, AC-002, AC-003, AC-004, AC-012, AC-015]
- files: [internal/domain/template/compile.go, internal/domain/template/compile_test.go, internal/domain/template/compile_json_test.go, internal/domain/mock/response_test.go]
- done_when: CompileText, CompileHeaderValue and CompileJSON report the default problems from T1.1 as Problems. CompileHeaderValue also rejects a default with CR, LF or NUL. Through mock.ParseResponse, those problems become field errors on `body` or `response_headers[]` that name the placeholder and, for a conversion, the filter.
- verify: go test -race ./internal/domain/template ./internal/domain/mock -run 'TestCompile|TestParseResponse'

`compileFlat` checks `hasDefault` placeholders in `ctxHeader` for CR, LF and NUL. JSON tests show that a default inside a JSON string is read from the decoded value (`a\"b\\c` in the source is the literal `a"b\c`), and that a default with a type filter keeps the whole-string rule. The mock test pins the field names for AC-012 and AC-015.

## G2: Rendering defaults
- layer: domain/template
- depends_on: [G1]
- goal: A missing query or header value with a default renders the default, exactly as a received value would render, in every context, within the existing performance budget.

### T2.1: Fall back to the default for a missing value
- covers: [FR-004, FR-005, FR-006, FR-007, FR-008, AC-005, AC-006, AC-007, AC-008, AC-009, AC-010, AC-011, AC-013, AC-014, AC-016]
- files: [internal/domain/template/render.go, internal/domain/template/render_test.go]
- done_when: lookup returns the default when the request lacks the value and the placeholder has one (ADR-002). A present value, even an empty one, always wins. A present value that does not convert still fails with ReasonConversion. A placeholder without a default still fails with ReasonMissing.
- verify: go test -race ./internal/domain/template -run 'TestAppendRender'

Table-driven render tests for JSON string, typed JSON value, text body and header value contexts, with the value missing, present and empty.

### T2.2: Benchmark and fuzz for defaults
- covers: [NFR-001, NFR-002]
- files: [internal/domain/template/render_bench_test.go, internal/domain/template/render_fuzz_test.go]
- done_when: A benchmark renders a 64 KiB JSON body with 100 defaulted placeholders, all missing, and reports p99 like the existing benchmarks. A fuzz target that JSON-encodes a fuzzed default literal into a body, skips literals rejected at compile time and asserts `json.Valid` on the render passes its seed corpus and 10,000 generated inputs.
- verify: go test -race ./internal/domain/template -run 'FuzzRenderDefault' && go test ./internal/domain/template -run '^$' -bench 'BenchmarkAppendRender_.*Default' -benchtime 2000x

## G3: End-to-end checks and documentation
- layer: adapters
- depends_on: [G2]
- goal: The built server registers, serves, returns and reloads templates with defaults, and the README documents the syntax.

### T3.1: Integration tests over the built binary
- covers: [FR-004, FR-006, FR-008, FR-009, AC-005, AC-011, AC-012, AC-017, AC-018]
- files: [cmd/mockserver/main_integration_test.go, cmd/mockserver/storage_integration_test.go]
- done_when: Over HTTP, a mock with `{{header.X-Request-Id | default:'none'}}` and `{{query.page | default:'1' | int}}` answers with and without the values. A definition with `default:'first' | int` gets `400 invalid_mock` naming the placeholder and the filter. After a restart of the embedded store, both the defaulted mock and a mock without defaults are returned verbatim by the Admin API and render as before.
- verify: go test -race -tags=integration ./cmd/mockserver -run 'TestMockserver_.*Default|TestStorage_.*Default'

### T3.2: Document defaults in the README
- covers: [FR-001, FR-005, FR-006]
- files: [README.md]
- done_when: The Templates section describes `default:'…'`, its position before a type filter, that it applies only to `query` and `header` and only when the value is missing (not empty), the JSON escaping of quotes, and that a bad default is rejected at registration. The "Missing values" bullet mentions the default.
- verify: gofmt -l . && go vet ./... && go test -race ./...
