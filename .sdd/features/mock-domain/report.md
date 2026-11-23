# Validation report: mock-domain

- Result: **PASSED**
- Feature: Mock Domain Model
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-11-23T17:52:35Z
- Branch `sdd/mock-domain` at `8056c31472`
- functional.md approved at `sha256:739405166a3a` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:48f04b56b0c1` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:8d6be1563f51` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 1.272s]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

No problems found.

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Module, errors and simple value objects | approved | `6844ee87eb` | T1.1, T1.2, T1.3 |
| G2 Path template and match criteria | approved | `7014b41993` | T2.1, T2.2 |
| G3 Response and delay | approved | `a70719d9af` | T3.1, T3.2 |
| G4 Mock entity and signature | approved | `c2afb60d26` | T4.1, T4.2, T4.3 |
| G5 Registration rules and match precedence | approved | `8056c31472` | T5.1, T5.2, T5.3 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | Mock identity and ownership fields | Definition & Mock, ID | T1.2, T4.2 | 6844ee87eb, c2afb60d26 | internal/domain/mock/id_test.go:14, internal/domain/mock/id_test.go:45, internal/domain/mock/id_test.go:58, internal/domain/mock/id_test.go:86, internal/domain/mock/mock_test.go:96, internal/domain/mock/mock_test.go:302 |
| FR-002 | — | Namespace assignment | Namespace, Definition & Mock | T1.3, T4.2 | 6844ee87eb, c2afb60d26 | — |
| FR-003 | — | HTTP method | Method | T1.3 | 6844ee87eb | — |
| FR-004 | — | Path template and normalization | Path template | T2.1 | 7014b41993 | internal/domain/mock/path_test.go:104, internal/domain/mock/path_test.go:121, internal/domain/mock/path_test.go:182 |
| FR-005 | — | Match criteria | Criteria | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:125, internal/domain/mock/criteria_test.go:178, internal/domain/mock/criteria_test.go:208 |
| FR-006 | — | Signature and duplicate detection | Signature, Registration rules | T4.1, T5.1 | c2afb60d26, 8056c31472 | internal/domain/mock/errors_test.go:56, internal/domain/mock/errors_test.go:88, internal/domain/mock/registration_test.go:164, internal/domain/mock/registration_test.go:186, internal/domain/mock/signature_test.go:31, internal/domain/mock/signature_test.go:40, internal/domain/mock/signature_test.go:65, internal/domain/mock/signature_test.go:110 |
| FR-007 | — | Match precedence | Precedence, Path template, Criteria | T2.1, T5.2 | 7014b41993, 8056c31472 | internal/domain/mock/path_test.go:143, internal/domain/mock/precedence_test.go:184 |
| FR-008 | — | Ambiguous registration rejected | Registration rules, Criteria | T2.2, T5.1 | 7014b41993, 8056c31472 | internal/domain/mock/criteria_test.go:227, internal/domain/mock/errors_test.go:56, internal/domain/mock/errors_test.go:88, internal/domain/mock/registration_test.go:164, internal/domain/mock/registration_test.go:175 |
| FR-009 | — | Response specification | Response | T3.1 | a70719d9af | internal/domain/mock/response_test.go:143, internal/domain/mock/response_test.go:153, internal/domain/mock/response_test.go:173, internal/domain/mock/response_test.go:182 |
| FR-010 | — | Delay specification | Delay, Limits | T3.2 | a70719d9af | internal/domain/mock/delay_test.go:38 |
| FR-011 | — | Time to live and expiry | Definition & Mock, Limits | T4.2, T5.2 | c2afb60d26, 8056c31472 | — |
| FR-012 | — | Size limits | Response, Criteria, Limits | T2.2, T3.1 | 7014b41993, a70719d9af | internal/domain/mock/response_test.go:128 |
| FR-013 | — | Validation error reporting | Errors, Definition & Mock | T1.1, T4.2 | 6844ee87eb, c2afb60d26 | internal/domain/mock/errors_test.go:9, internal/domain/mock/errors_test.go:41, internal/domain/mock/errors_test.go:48, internal/domain/mock/mock_test.go:263, internal/domain/mock/response_test.go:143 |
| FR-014 | — | Update semantics | Definition & Mock, Registration rules | T4.2, T5.1 | c2afb60d26, 8056c31472 | internal/domain/mock/mock_test.go:104, internal/domain/mock/mock_test.go:138 |
| NFR-001 | — | Validating a single definition at the maximum allowed sizes takes p99 < 100 µs o… | Definition & Mock | T4.3 | c2afb60d26 | internal/domain/mock/mock_bench_test.go:50, internal/domain/mock/mock_bench_test.go:69 |
| NFR-002 | — | Choosing the winning mock among 50 candidates that share a method and path shape… | Precedence | T5.3 | 8056c31472 | internal/domain/mock/precedence_bench_test.go:51, internal/domain/mock/precedence_bench_test.go:64 |
| NFR-003 | — | Given the same set of active mocks and the same request, precedence selection re… | Precedence | T5.2 | 8056c31472 | internal/domain/mock/precedence_test.go:119 |
| AC-001 | FR-001 | Given a valid definition and the identity `alice`, when the mock is created, the… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:53 |
| AC-002 | FR-001 | Given a definition that carries an `owner_id` or an ID, when the mock is created… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:74 |
| AC-003 | FR-001 | Given an existing mock, when it is updated with a new definition, then its ID, `… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:104 |
| AC-004 | FR-002 | Given a definition without a namespace, when it is validated, then the mock belo… | unit | T1.3, T4.2 | 6844ee87eb, c2afb60d26 | internal/domain/mock/mock_test.go:156, internal/domain/mock/namespace_test.go:10 |
| AC-005 | FR-002 | Given the namespace `suite-42`, when the definition is validated, then it is acc… | unit | T1.3 | 6844ee87eb | internal/domain/mock/namespace_test.go:21 |
| AC-006 | FR-002 | Given the namespace `Suite_42`, `-suite`, an empty string, or a 64-character nam… | unit | T1.3 | 6844ee87eb | internal/domain/mock/namespace_test.go:36 |
| AC-007 | FR-003 | Given the method `get`, when the definition is validated, then it is accepted an… | unit | T1.3 | 6844ee87eb | internal/domain/mock/method_test.go:5 |
| AC-008 | FR-003 | Given a missing method or the method `FETCH`, when the definition is validated, … | unit | T1.3 | 6844ee87eb | internal/domain/mock/method_test.go:33 |
| AC-009 | FR-004 | Given the path `/api/v1/user/{user_id}`, when the definition is validated, then … | unit | T2.1 | 7014b41993 | internal/domain/mock/path_test.go:17, internal/domain/mock/path_test.go:95 |
| AC-010 | FR-004 | Given the path `//api//users/`, when it is normalized, then the result is `/api/… | unit | T2.1 | 7014b41993 | internal/domain/mock/path_test.go:33 |
| AC-011 | FR-004 | Given the paths `/Users` and `/users`, when they are normalized, then they remai… | unit | T2.1 | 7014b41993 | internal/domain/mock/path_test.go:53 |
| AC-012 | FR-004 | Given a path that does not start with `/`, contains `?` or `#`, has a parameter … | unit | T2.1 | 7014b41993 | internal/domain/mock/path_test.go:62 |
| AC-013 | FR-005 | Given a mock with the header criterion `X-Env: prod`, when a request carries the… | unit | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:50 |
| AC-014 | FR-005 | Given a mock with the header criterion `X-Env: prod`, when a request carries `X-… | unit | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:50 |
| AC-015 | FR-005 | Given a mock with the query criterion `page=1`, when a request carries `?page=1`… | unit | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:72 |
| AC-016 | FR-005 | Given a request that carries several values for a criterion's header or query pa… | unit | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:94 |
| AC-017 | FR-005 | Given a definition that declares the same header name twice (in any letter case)… | unit | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:136, internal/domain/mock/criteria_test.go:170 |
| AC-018 | FR-006 | Given an active mock `GET /users/{id}` in namespace `default`, when a mock `GET … | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:75 |
| AC-019 | FR-006 | Given an active mock `GET /users/{id}` in namespace `suite-a`, when the same moc… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:83 |
| AC-020 | FR-006 | Given two definitions whose criteria are the same set declared in a different or… | unit | T4.1 | c2afb60d26 | internal/domain/mock/signature_test.go:18 |
| AC-021 | FR-006 | Given an expired mock that has not been purged yet, when a mock with the same si… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:93 |
| AC-022 | FR-007 | Given active mocks `GET /users/me` and `GET /users/{id}`, when a request `GET /u… | unit | T5.2 | 8056c31472 | internal/domain/mock/precedence_test.go:34 |
| AC-023 | FR-007 | Given active mocks `GET /users/{id}/orders` and `GET /users/me/{section}`, when … | unit | T5.2 | 8056c31472 | internal/domain/mock/precedence_test.go:46 |
| AC-024 | FR-007 | Given active mocks `GET /items` with no criteria and `GET /items` with the crite… | unit | T5.2 | 8056c31472 | internal/domain/mock/precedence_test.go:57 |
| AC-025 | FR-007 | Given an active mock `GET /users/{id}`, when a request `GET /users/` is resolved… | unit | T5.2 | 8056c31472 | internal/domain/mock/path_test.go:143, internal/domain/mock/path_test.go:175, internal/domain/mock/precedence_test.go:67 |
| AC-026 | FR-007 | Given no active mock that matches the request, when it is resolved, then the res… | unit | T5.2 | 8056c31472 | internal/domain/mock/precedence_test.go:78 |
| AC-027 | FR-008 | Given an active mock `GET /items` with `X-Env: prod`, when a mock `GET /items` w… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:104 |
| AC-028 | FR-008 | Given an active mock `GET /items` with `X-Env: prod`, when a mock `GET /items` w… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:104 |
| AC-029 | FR-008 | Given an active mock `GET /items` with `X-Env: prod`, when a mock `GET /items` w… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:104 |
| AC-030 | FR-009 | Given status `201`, the header `Location: /users/1` and the JSON body `{"user_id… | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:18 |
| AC-031 | FR-009 | Given the status `199` or `600`, when the definition is validated, then it is re… | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:35 |
| AC-032 | FR-009 | Given a JSON body that is not valid JSON, when the definition is validated, then… | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:52 |
| AC-033 | FR-009 | Given a raw text body without a `Content-Type` response header, when the definit… | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:64 |
| AC-034 | FR-009 | Given a JSON body and no `Content-Type` response header, when the definition is … | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:77 |
| AC-035 | FR-009 | Given the status `204` or `304` and a non-empty body, when the definition is val… | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:96 |
| AC-036 | FR-010 | Given `delay_ms: 250` and a server maximum of `30000`, when the definition is va… | unit | T3.2 | a70719d9af | internal/domain/mock/delay_test.go:10 |
| AC-037 | FR-010 | Given `min_delay_ms: 100` and `max_delay_ms: 500`, when the definition is valida… | unit | T3.2 | a70719d9af | internal/domain/mock/delay_test.go:25 |
| AC-038 | FR-010 | Given `delay_ms` together with a range, only one of `min_delay_ms` and `max_dela… | unit | T3.2 | a70719d9af | internal/domain/mock/delay_test.go:46 |
| AC-039 | FR-011 | Given `ttl_seconds: 60` and a mock created at 10:00:00, when the time is 10:00:5… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:169 |
| AC-040 | FR-011 | Given a mock without `ttl_seconds`, when any amount of time passes, then it neve… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:189 |
| AC-041 | FR-011 | Given a mock created at 10:00:00 with `ttl_seconds: 60`, when it is updated at 1… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:205 |
| AC-042 | FR-011 | Given `ttl_seconds` of `0`, a negative value, or a value above the server maximu… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:232 |
| AC-043 | FR-011 | Given an expired mock, when a request it would match is resolved, then the mock … | unit | T5.2 | 8056c31472 | internal/domain/mock/precedence_test.go:106 |
| AC-044 | FR-012 | Given a maximum template size of 64 KiB, when a definition with a 64 KiB body is… | unit | T3.1 | a70719d9af | internal/domain/mock/response_test.go:111 |
| AC-045 | FR-012 | Given a maximum of 16 match criteria, when a definition declares 17, then it is … | unit | T2.2 | 7014b41993 | internal/domain/mock/criteria_test.go:186 |
| AC-046 | FR-013 | Given a definition with an invalid namespace and an invalid status code, when it… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:248 |
| AC-047 | FR-014 | Given an existing mock, when it is updated with its own unchanged definition, th… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:135 |
| AC-048 | FR-014 | Given two active mocks `A` and `B` with different signatures, when `A` is update… | unit | T5.1 | 8056c31472 | internal/domain/mock/registration_test.go:152 |
| AC-049 | FR-014 | Given an existing mock with a delay, when it is updated with a definition withou… | unit | T4.2 | c2afb60d26 | internal/domain/mock/mock_test.go:283 |
