# Validation report: template-defaults

- Result: **PASSED**
- Feature: Template Defaults
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-12-01T16:41:51Z
- Branch `sdd/template-defaults` at `85d314065c`
- functional.md approved at `sha256:dfa6c557eb31` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:8bfe5d08dea6` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:1711816b13f6` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 477ms]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

No problems found.

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Default grammar and compile-time validation | approved | `9ce1f6d158` | T1.1, T1.2 |
| G2 Rendering defaults | approved | `f7e269b437` | T2.1, T2.2 |
| G3 End-to-end checks and documentation | approved | `85d314065c` | T3.1, T3.2 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | Default syntax | template.parsePlaceholder | T1.1, T3.2 | 9ce1f6d158, 85d314065c | — |
| FR-002 | — | Placeholder delimiters inside a default | template.parsePlaceholder | T1.1, T1.2 | 9ce1f6d158 | — |
| FR-003 | — | Sources that take a default | template.parsePlaceholder | T1.1, T1.2 | 9ce1f6d158 | — |
| FR-004 | — | Rendering a missing value | template.lookup, template.Template.AppendRender | T2.1, T3.1 | f7e269b437, 85d314065c | — |
| FR-005 | — | Present values win | template.lookup | T2.1, T3.2 | f7e269b437, 85d314065c | — |
| FR-006 | — | Defaults with type filters | template.parsePlaceholder, template.Template.AppendRender | T1.1, T1.2, T2.1, T3.1, T3.2 | 9ce1f6d158, f7e269b437, 85d314065c | — |
| FR-007 | — | Defaults in response header values | template.compileFlat, template.Template.AppendRender | T1.2, T2.1 | 9ce1f6d158, f7e269b437 | — |
| FR-008 | — | Placeholders without a default | template.parsePlaceholder | T1.1, T2.1, T3.1 | 9ce1f6d158, f7e269b437, 85d314065c | — |
| FR-009 | — | Defaults in stored definitions | template.CompileJSON | T3.1 | 85d314065c | — |
| NFR-001 | — | Rendering a 64 KiB JSON body with 100 placeholders, all with a default and all m… | template.Template.AppendRender | T2.2 | f7e269b437 | internal/domain/template/render_bench_test.go:158 |
| NFR-002 | — | For 10,000 randomly generated default literals that are accepted at registration… | template.parsePlaceholder, template.CompileJSON, template.Template.AppendRender | T2.2 | f7e269b437 | internal/domain/template/render_fuzz_test.go:60 |
| AC-001 | FR-001 | Given the template `{{header.X-Request-Id \| default:'none'}}`, `{{query.page\|d… | unit | T1.1 | 9ce1f6d158 | internal/domain/template/compile_json_test.go:135, internal/domain/template/compile_test.go:219, internal/domain/template/placeholder_test.go:89 |
| AC-002 | FR-001 | Given a placeholder with a default whose quote is never closed (`default:'x`), a… | unit | T1.1, T1.2 | 9ce1f6d158 | internal/domain/template/compile_test.go:199, internal/domain/template/placeholder_test.go:118 |
| AC-003 | FR-002 | Given the template `{{query.q \| default:'a{{b'}}` or `{{query.q \| default:'a}}… | unit | T1.1, T1.2 | 9ce1f6d158 | internal/domain/template/compile_test.go:199, internal/domain/template/placeholder_test.go:118 |
| AC-004 | FR-003 | Given the mock path `/users/{id}` and the template `{{path.id \| default:'0'}}`,… | unit | T1.1, T1.2 | 9ce1f6d158 | internal/domain/mock/response_test.go:480, internal/domain/template/compile_test.go:199, internal/domain/template/placeholder_test.go:118 |
| AC-005 | FR-004 | Given the JSON body `{"trace": "{{header.X-Request-Id \| default:'none'}}"}`, wh… | unit, integration | T2.1, T3.1 | f7e269b437, 85d314065c | cmd/mockserver/main_integration_test.go:792, internal/domain/template/render_test.go:325 |
| AC-006 | FR-004 | Given the JSON body `{"note": "{{query.note \| default:''}}"}` and a request wit… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:325 |
| AC-007 | FR-004 | Given a JSON body whose placeholder has the default literal `a"b\c` and a reques… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:325, internal/domain/template/render_test.go:374 |
| AC-008 | FR-004 | Given the text body `Hello {{query.name \| default:'guest'}}` with `Content-Type… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:325 |
| AC-009 | FR-005 | Given the template `{{query.q \| default:'x'}}` and the request query `?q=`, whe… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:325, internal/domain/template/render_test.go:402 |
| AC-010 | FR-005 | Given the template `{{header.X-Env \| default:'dev'}}` and the request header `X… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:325 |
| AC-011 | FR-006 | Given the JSON body `{"page": "{{query.page \| default:'1' \| int}}"}`, when a r… | unit, integration | T2.1, T3.1 | f7e269b437, 85d314065c | cmd/mockserver/main_integration_test.go:792, internal/domain/template/render_test.go:325 |
| AC-012 | FR-006 | Given the template `{{query.page \| default:'first' \| int}}`, `{{query.p \| def… | unit, integration | T1.1, T1.2, T3.1 | 9ce1f6d158, 85d314065c | cmd/mockserver/main_integration_test.go:827, internal/domain/mock/response_test.go:480, internal/domain/template/compile_json_test.go:135, internal/domain/template/compile_test.go:199, internal/domain/template/placeholder_test.go:118 |
| AC-013 | FR-006 | Given the template `{{query.page \| default:'1' \| int}}` and the request query … | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:386, internal/domain/template/render_test.go:402 |
| AC-014 | FR-007 | Given the response header `X-Trace: {{header.X-Request-Id \| default:'none'}}` a… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:325 |
| AC-015 | FR-007 | Given a response header value whose placeholder has a default literal containing… | unit | T1.2 | 9ce1f6d158 | internal/domain/mock/response_test.go:493, internal/domain/template/compile_test.go:240 |
| AC-016 | FR-008 | Given the JSON body `{"q": "{{query.q}}"}` and a request without the query param… | unit | T2.1 | f7e269b437 | internal/domain/template/render_test.go:415 |
| AC-017 | FR-008 | Given a mock registered before this feature, when the server loads it from stora… | unit, integration | T1.1, T3.1 | 9ce1f6d158, 85d314065c | cmd/mockserver/storage_integration_test.go:411, internal/domain/template/placeholder_test.go:161 |
| AC-018 | FR-009 | Given a mock registered with the body `{"page": "{{query.page \| default:'1' \| … | integration | T3.1 | 85d314065c | cmd/mockserver/storage_integration_test.go:411 |
