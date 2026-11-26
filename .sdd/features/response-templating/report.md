# Validation report: response-templating

- Result: **PASSED**
- Feature: Response Templating
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-11-26T16:23:53Z
- Branch `sdd/response-templating` at `96ac85b947`
- functional.md approved at `sha256:8e1c0eb23179` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:0a0fde12241f` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:ee01df902c75` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 1.829s]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

- cmd/mockserver/main_integration_test.go:345: warning: covers AC-065, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:279: warning: covers FR-015, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:279: warning: covers AC-063, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:370: warning: covers AC-032, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:370: warning: covers AC-033, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:370: warning: covers AC-035, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:370: warning: covers AC-037, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:417: warning: covers AC-038, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:448: warning: covers AC-039, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:448: warning: covers AC-040, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:448: warning: covers AC-041, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:466: warning: covers AC-042, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:466: warning: covers AC-043, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:466: warning: covers AC-044, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:497: warning: covers FR-018, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:497: warning: covers AC-070, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:497: warning: covers AC-071, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:548: warning: covers FR-012, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:548: warning: covers FR-013, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:575: warning: covers FR-012, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:575: warning: covers AC-053, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:586: warning: covers FR-012, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:586: warning: covers FR-013, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:586: warning: covers AC-052, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:586: warning: covers AC-056, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:611: warning: covers FR-012, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:637: warning: covers FR-014, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:637: warning: covers AC-058, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:666: warning: covers FR-014, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:666: warning: covers AC-059, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:679: warning: covers FR-014, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:679: warning: covers AC-060, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:692: warning: covers FR-014, which is not defined in specs/response-templating/functional.md
- internal/adapters/inbound/httpadmin/mocks_test.go:692: warning: covers AC-061, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:39: warning: covers AC-031, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:56: warning: covers AC-032, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:68: warning: covers AC-033, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:81: warning: covers AC-034, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:100: warning: covers AC-035, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:115: warning: covers AC-044, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:132: warning: covers FR-012, which is not defined in specs/response-templating/functional.md
- internal/domain/mock/response_test.go:147: warning: covers FR-013, which is not defined in specs/response-templating/functional.md

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Placeholder syntax, conversion and escaping | approved | `cc4ebc8a22` | T1.1, T1.2, T1.3 |
| G2 Template compilation | approved | `62791bc0e2` | T2.1, T2.2, T2.3 |
| G3 Rendering | approved | `d226a501cf` | T3.1, T3.2 |
| G4 Templates in the mock model | approved | `8398e36efa` | T4.1, T4.2 |
| G5 Configuration and end-to-end checks | approved | `96ac85b947` | T5.1, T5.2 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | Placeholder syntax | template.parsePlaceholder, template.CompileText, template.CompileJSON | T1.1, T2.1, T2.3 | cc4ebc8a22, 62791bc0e2 | — |
| FR-002 | — | Value sources | template.Template.AppendRender, mock.ParseResponse | T2.1, T3.1, T4.1 | 62791bc0e2, d226a501cf, 8398e36efa | — |
| FR-003 | — | String values by default | template.appendJSONString, template.CompileJSON, template.Template.AppendRender | T1.3, T2.3, T3.1, T3.2 | cc4ebc8a22, 62791bc0e2, d226a501cf | — |
| FR-004 | — | Placeholder positions in JSON bodies | template.scanJSON, template.CompileJSON | T2.2, T2.3 | 62791bc0e2 | — |
| FR-005 | — | Type filters | template.CompileJSON, template.CompileText | T2.1, T2.3, T3.1 | 62791bc0e2, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:37, internal/adapters/inbound/httpadmin/mocks_test.go:62, internal/adapters/inbound/httpadmin/mocks_test.go:77, internal/adapters/inbound/httpadmin/mocks_test.go:89, internal/adapters/inbound/httpadmin/mocks_test.go:102 |
| FR-006 | — | Conversion rules | template.appendConverted | T1.2, T3.1 | cc4ebc8a22, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:149, internal/adapters/inbound/httpadmin/mocks_test.go:164 |
| FR-007 | — | Missing values | template.Template.AppendRender | T3.1 | d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:344 |
| FR-008 | — | Registration-time validation | mock.ParseResponse, template.Template | T3.1, T4.1, T5.2 | d226a501cf, 8398e36efa, 96ac85b947 | internal/adapters/inbound/httpadmin/mocks_test.go:204, internal/adapters/inbound/httpadmin/mocks_test.go:221, internal/adapters/inbound/httpadmin/mocks_test.go:240 |
| FR-009 | — | Placeholders in response header values | template.CompileHeaderValue, mock.Response.Render | T2.1, T4.1, T4.2 | 62791bc0e2, 8398e36efa | internal/adapters/inbound/httpadmin/mocks_test.go:325, internal/adapters/inbound/httpadmin/mocks_test.go:344, internal/adapters/inbound/httpadmin/mocks_test.go:370, internal/domain/mock/response_test.go:147, internal/domain/mock/response_test.go:157, internal/domain/mock/response_test.go:177, internal/domain/mock/response_test.go:186 |
| FR-010 | — | No literal placeholder opener | template.CompileText, template.CompileJSON | T2.1, T2.3, T3.1 | 62791bc0e2, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:417, internal/adapters/inbound/httpadmin/mocks_test.go:448, internal/adapters/inbound/httpadmin/mocks_test.go:611 |
| FR-011 | — | Rendered size limit | template.Template.AppendRender, mock.Response.Render, config | T3.1, T4.2, T5.1 | d226a501cf, 8398e36efa, 96ac85b947 | internal/adapters/inbound/httpadmin/mocks_test.go:466, internal/config/server_test.go:168, internal/config/server_test.go:180, internal/config/server_test.go:188, internal/config/server_test.go:200 |
| NFR-001 | — | Rendering a 64 KiB JSON body with 100 placeholders takes p99 < 200 µs on the CI … | template.Template.AppendRender | T3.2 | d226a501cf | internal/domain/template/render_bench_test.go:58 |
| NFR-002 | — | Rendering a body without placeholders adds p99 < 1 µs over serving the stored bo… | template.Template, mock.Response.StaticBody | T3.2 | d226a501cf | internal/domain/template/render_bench_test.go:88 |
| NFR-003 | — | For 10,000 randomly generated request values (any bytes valid as header, query o… | template.appendJSONString | T1.3, T3.2 | cc4ebc8a22, d226a501cf | internal/domain/template/escape_fuzz_test.go:5, internal/domain/template/escape_test.go:45, internal/domain/template/render_fuzz_test.go:12 |
| AC-001 | FR-001 | Given the body text `id={{path.id}}` or `id={{ path.id }}`, or the JSON body `{"… | unit | T1.1, T2.1, T2.3 | cc4ebc8a22, 62791bc0e2 | cmd/mockserver/main_integration_test.go:225, internal/domain/template/compile_json_test.go:35, internal/domain/template/compile_test.go:20, internal/domain/template/placeholder_test.go:5 |
| AC-002 | FR-001 | Given a placeholder with an unknown source (`{{cookie.sid}}`), no name (`{{path.… | unit | T1.1, T2.1, T2.3 | cc4ebc8a22, 62791bc0e2 | cmd/mockserver/main_integration_test.go:269, internal/domain/mock/response_test.go:233, internal/domain/template/compile_json_test.go:109, internal/domain/template/compile_test.go:61, internal/domain/template/placeholder_test.go:35 |
| AC-003 | FR-002 | Given the mock path `/users/{id}` and the request `/users/42`, when `{{path.id}}… | unit | T3.1 | d226a501cf | cmd/mockserver/main_integration_test.go:280, internal/domain/template/render_test.go:57 |
| AC-004 | FR-002 | Given the request query `?tag=a&tag=b`, when `{{query.tag}}` is rendered, then t… | unit | T3.1 | d226a501cf | cmd/mockserver/main_integration_test.go:280, internal/domain/template/render_test.go:58 |
| AC-005 | FR-002 | Given the request header `x-request-id: abc`, when `{{header.X-Request-Id}}` is … | unit | T3.1 | d226a501cf | internal/domain/template/render_test.go:59 |
| AC-006 | FR-002 | Given the mock path `/users/{id}`, when a body containing `{{path.user}}` is val… | unit | T2.1, T4.1 | 62791bc0e2, 8398e36efa | internal/domain/mock/response_test.go:215, internal/domain/template/compile_json_test.go:115, internal/domain/template/compile_test.go:81 |
| AC-007 | FR-003 | Given the JSON body `{"ref": "user-{{path.id}}"}` and the path value `7`, when i… | unit | T2.3, T3.1 | 62791bc0e2, d226a501cf | cmd/mockserver/main_integration_test.go:280, internal/domain/template/compile_json_test.go:38, internal/domain/template/render_test.go:79 |
| AC-008 | FR-003 | Given the JSON body `{"q": "{{query.q}}"}` and the query value `a"b\c` followed … | unit | T1.3, T3.1 | cc4ebc8a22, d226a501cf | cmd/mockserver/main_integration_test.go:280, internal/domain/template/escape_test.go:39, internal/domain/template/render_fuzz_test.go:12, internal/domain/template/render_test.go:100 |
| AC-009 | FR-003 | Given the text body `Hello {{query.name}}` with `Content-Type: text/plain` and t… | unit | T3.1 | d226a501cf | cmd/mockserver/main_integration_test.go:325, internal/domain/template/render_test.go:113 |
| AC-010 | FR-004 | Given the JSON body `{"{{path.id}}": 1}`, when it is validated, then it is rejec… | unit | T2.2, T2.3 | 62791bc0e2 | internal/domain/template/compile_json_test.go:93, internal/domain/template/scan_test.go:27 |
| AC-011 | FR-004 | Given the JSON body `{"items": ["{{path.id}}", {"n": "{{query.n}}"}]}`, when it … | unit | T2.2, T2.3 | 62791bc0e2 | internal/domain/template/compile_json_test.go:44, internal/domain/template/compile_json_test.go:67, internal/domain/template/scan_test.go:27 |
| AC-012 | FR-005 | Given the JSON body `{"id": "{{path.id \| int}}"}` and the path value `123`, whe… | unit | T2.3, T3.1 | 62791bc0e2, d226a501cf | internal/domain/template/compile_json_test.go:40, internal/domain/template/render_test.go:80 |
| AC-013 | FR-005 | Given the JSON body `{"price": "{{query.p \| float}}"}` and the query value `9.5… | unit | T3.1 | d226a501cf | internal/domain/template/render_test.go:81 |
| AC-014 | FR-005 | Given the JSON body `{"ok": "{{query.ok \| bool}}"}` and the query value `true`,… | unit | T3.1 | d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:37, internal/domain/template/render_test.go:82 |
| AC-015 | FR-005 | Given the JSON body `{"ref": "id-{{path.id \| int}}"}`, or a text body containin… | unit | T2.1, T2.3 | 62791bc0e2 | internal/adapters/inbound/httpadmin/mocks_test.go:62, internal/domain/mock/response_test.go:233, internal/domain/template/compile_json_test.go:97, internal/domain/template/compile_test.go:140 |
| AC-016 | FR-006 | Given the filter `int` and the value `abc`, `1.5`, `+1`, ` 1` or `92233720368547… | unit | T1.2, T3.1 | cc4ebc8a22, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:77, internal/domain/template/convert_test.go:40, internal/domain/template/render_test.go:126 |
| AC-017 | FR-006 | Given the filter `float` and the value `NaN`, `Inf`, `1e999` or `.5`, when it is… | unit | T1.2, T3.1 | cc4ebc8a22, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:89, internal/domain/template/convert_test.go:40, internal/domain/template/render_test.go:127 |
| AC-018 | FR-006 | Given the filter `bool` and the value `True`, `1` or `yes`, when it is rendered,… | unit | T1.2, T3.1 | cc4ebc8a22, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:102, internal/domain/template/convert_test.go:40, internal/domain/template/render_test.go:128 |
| AC-019 | FR-006 | Given the filter `int` and the value `-0042`, when it is rendered, then the outp… | unit | T1.2, T3.1 | cc4ebc8a22, d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:164, internal/domain/template/convert_test.go:12, internal/domain/template/render_test.go:83 |
| AC-020 | FR-007 | Given the body `{"q": "{{query.q}}"}` and a request without the query parameter … | unit | T3.1 | d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:149, internal/domain/template/render_test.go:155 |
| AC-021 | FR-007 | Given a request with the query parameter `q` present but empty (`?q=`), when `{{… | unit | T3.1 | d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:164, internal/domain/template/render_test.go:171 |
| AC-022 | FR-008 | Given a body with two faulty placeholders and an invalid status code, when the d… | unit, integration | T4.1, T5.2 | 8398e36efa, 96ac85b947 | cmd/mockserver/main_integration_test.go:390, internal/adapters/inbound/httpadmin/mocks_test.go:121, internal/adapters/inbound/httpadmin/mocks_test.go:164, internal/domain/mock/mock_test.go:441 |
| AC-023 | FR-008 | Given a JSON or text body without any `{{`, when it is rendered for any request,… | unit | T3.1 | d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:164, internal/domain/mock/response_test.go:279, internal/domain/template/compile_json_test.go:78, internal/domain/template/compile_test.go:157, internal/domain/template/render_test.go:196 |
| AC-024 | FR-009 | Given the mock path `/users/{id}`, the header `Location: /users/{{path.id}}` and… | unit | T4.2 | 8398e36efa | internal/domain/mock/response_test.go:320 |
| AC-025 | FR-009 | Given a response header named `X-{{path.id}}`, or the header value `{{path.id \|… | unit | T2.1, T4.1 | 62791bc0e2, 8398e36efa | internal/domain/mock/response_test.go:255, internal/domain/template/compile_test.go:182 |
| AC-026 | FR-009 | Given the header value `{{query.next}}` and a query value that contains a carria… | unit | T4.2 | 8398e36efa | internal/domain/mock/response_test.go:339 |
| AC-027 | FR-010 | Given the text body `use {{ and }} freely`, when it is validated, then it is rej… | unit | T2.1, T2.3 | 62791bc0e2 | internal/domain/template/compile_json_test.go:109, internal/domain/template/compile_test.go:61 |
| AC-028 | FR-010 | Given the text body `a }} b`, when it is rendered, then the output is `a }} b`. | unit | T3.1 | d226a501cf | internal/adapters/inbound/httpadmin/mocks_test.go:344, internal/domain/template/compile_test.go:149, internal/domain/template/render_test.go:196 |
| AC-029 | FR-011 | Given a maximum rendered size of 1 MiB and a body with 1,000 `{{header.X-Big}}` … | unit | T3.1, T4.2 | d226a501cf, 8398e36efa | internal/adapters/inbound/httpadmin/mocks_test.go:204, internal/domain/mock/response_test.go:363, internal/domain/template/render_test.go:223 |
| AC-030 | FR-011 | Given a maximum rendered size of 1 MiB and a template whose rendered body and he… | unit | T4.2 | 8398e36efa | internal/adapters/inbound/httpadmin/mocks_test.go:240, internal/domain/mock/response_test.go:22, internal/domain/mock/response_test.go:378 |
