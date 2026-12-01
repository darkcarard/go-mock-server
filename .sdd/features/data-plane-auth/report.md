# Validation report: data-plane-auth

- Result: **PASSED**
- Feature: Data Plane Authentication
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-12-01T18:17:02Z
- Branch `sdd/data-plane-auth` at `5d69b6d7cd`
- functional.md approved at `sha256:494c49716ca8` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:8a9a0ffd62d1` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:0c6c5e9143ef` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 1m6.315s]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

No problems found.

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Auth in the mock domain | approved | `e402b72adc` | T1.1, T1.2, T1.3 |
| G2 Engine use cases | approved | `1e5465c03f` | T2.1, T2.2 |
| G3 Adapters | approved | `ffa1206ff8` | T3.1, T3.2, T3.3 |
| G4 Configuration and end-to-end checks | approved | `62dabcbdac` | T4.1, T4.2 |
| G5 Documentation | approved | `5d69b6d7cd` | T5.1 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | Protected mock definition | mock.Mock.Auth, httpadmin.authDTO, embedded.recordAuth | T1.3, T3.2, T3.3, T4.2, T5.1 | e402b72adc, ffa1206ff8, 62dabcbdac, 5d69b6d7cd | internal/adapters/inbound/httpadmin/dto_test.go:334, internal/adapters/inbound/httpadmin/dto_test.go:378, internal/config/server_test.go:18, internal/domain/mock/mock_test.go:492, internal/domain/mock/snapshot_test.go:202 |
| FR-002 | — | Bearer scheme | mock.Auth.Accepts | T1.2, T5.1 | e402b72adc, 5d69b6d7cd | — |
| FR-003 | — | API key scheme | mock.Auth.Accepts | T1.2, T5.1 | e402b72adc, 5d69b6d7cd | — |
| FR-004 | — | Validation of the auth block | mock.ParseAuth, mock.Limits.MaxAuthCredentials, config | T1.1, T1.3, T3.2, T4.1 | e402b72adc, ffa1206ff8, 62dabcbdac | internal/adapters/inbound/httpadmin/dto_test.go:358, internal/config/server_test.go:18 |
| FR-005 | — | Default rejection | httpmock.writeDefaultRejection, mock.Auth.Challenge | T1.2, T3.1, T4.2, T5.1 | e402b72adc, ffa1206ff8, 62dabcbdac, 5d69b6d7cd | — |
| FR-006 | — | Custom rejection response | mock.ParseAuth, engine.Service.RenderRejection, httpmock.handler.serveMock | T1.1, T2.1, T3.1, T4.2, T5.1 | e402b72adc, 1e5465c03f, ffa1206ff8, 62dabcbdac, 5d69b6d7cd | — |
| FR-007 | — | Authentication after matching | httpmock.handler.serveMock, engine.Service.Authorize, mock.Mock.Auth | T1.3, T2.1, T2.2, T3.1, T4.2, T5.1 | e402b72adc, 1e5465c03f, ffa1206ff8, 62dabcbdac, 5d69b6d7cd | — |
| FR-008 | — | Credentials never logged | httpmock access log, mock.ParseAuth | T3.1, T4.2 | ffa1206ff8, 62dabcbdac | internal/config/server_test.go:18 |
| NFR-001 | — | Checking a request against a protected mock with 16 accepted credentials adds p9… | mock.Auth.Accepts | T1.2 | e402b72adc | internal/domain/mock/auth_bench_test.go:36 |
| NFR-002 | — | For a mock with 16 accepted credentials, the time to reject a wrong credential d… | mock.Auth.Accepts | T1.2 | e402b72adc | internal/domain/mock/auth_bench_test.go:73 |
| AC-001 | FR-001 | Given a definition with `auth: {"scheme": "bearer", "credentials": ["t1", "t2"]}… | unit, integration | T3.2, T4.2 | ffa1206ff8, 62dabcbdac | cmd/mockserver/main_integration_test.go:851, internal/adapters/inbound/httpadmin/mocks_test.go:777 |
| AC-002 | FR-001 | Given the representation of a protected mock returned by a read, when its owner … | unit | T3.2 | ffa1206ff8 | internal/adapters/inbound/httpadmin/mocks_test.go:790 |
| AC-003 | FR-001 | Given a protected mock in the embedded store, when the server restarts, then the… | unit, integration | T3.3, T4.2 | ffa1206ff8, 62dabcbdac | cmd/mockserver/storage_integration_test.go:446, internal/adapters/outbound/storage/embedded/open_test.go:356, internal/adapters/outbound/storage/embedded/record_test.go:300 |
| AC-004 | FR-001 | Given a mock without `auth`, when it is requested without any credential, then i… | unit | T2.1, T3.1 | 1e5465c03f, ffa1206ff8 | internal/adapters/inbound/httpmock/handler_test.go:1032, internal/application/engine/auth_test.go:42 |
| AC-005 | FR-002 | Given a mock with the `bearer` scheme and the credentials `t1` and `t2`, when it… | unit | T1.2 | e402b72adc | internal/domain/mock/auth_test.go:226 |
| AC-006 | FR-002 | Given the same mock, when it is requested without `Authorization`, with `Authori… | unit | T1.2 | e402b72adc | internal/domain/mock/auth_test.go:226 |
| AC-007 | FR-003 | Given a mock with the `api_key` scheme, the header `X-API-Key` and the credentia… | unit | T1.2 | e402b72adc | internal/domain/mock/auth_test.go:261 |
| AC-008 | FR-003 | Given the same mock, when it is requested without `X-API-Key`, with `X-API-Key: … | unit | T1.2 | e402b72adc | internal/domain/mock/auth_test.go:261 |
| AC-009 | FR-003 | Given the same mock, when it is requested with `X-API-Key` sent twice, first `k3… | unit | T1.2 | e402b72adc | internal/domain/mock/auth_test.go:261 |
| AC-010 | FR-004 | Given an `auth` with the scheme `basic`, an empty `credentials` list, a credenti… | unit | T1.1 | e402b72adc | internal/domain/mock/auth_test.go:80, internal/domain/mock/auth_test.go:135 |
| AC-011 | FR-004 | Given a maximum of 16 credentials and an `auth` with 17, when the definition is … | unit | T1.1, T4.1 | e402b72adc, 62dabcbdac | internal/domain/mock/auth_test.go:80 |
| AC-012 | FR-004 | Given an `auth` with the `bearer` scheme and a `header`, or the `api_key` scheme… | unit | T1.1 | e402b72adc | internal/domain/mock/auth_test.go:80 |
| AC-013 | FR-004 | Given an invalid `auth` and an invalid status code in the same definition, when … | unit | T1.3 | e402b72adc | internal/domain/mock/mock_test.go:520 |
| AC-014 | FR-005 | Given a mock with the `bearer` scheme and no `unauthorized_response`, when it is… | unit, integration | T3.1, T4.2 | ffa1206ff8, 62dabcbdac | cmd/mockserver/main_integration_test.go:851, internal/adapters/inbound/httpmock/handler_test.go:1039 |
| AC-015 | FR-005 | Given a mock with the `api_key` scheme on the header `X-API-Key` and no `unautho… | unit | T3.1 | ffa1206ff8 | internal/adapters/inbound/httpmock/handler_test.go:1063 |
| AC-016 | FR-005 | Given a request with `Authorization: Bearer wrong-token`, when it is rejected, t… | unit | T3.1 | ffa1206ff8 | cmd/mockserver/main_integration_test.go:851, internal/adapters/inbound/httpmock/handler_test.go:1039 |
| AC-017 | FR-006 | Given a mock whose `unauthorized_response` has status `403`, the header `WWW-Aut… | unit, integration | T2.1, T3.1, T4.2 | 1e5465c03f, ffa1206ff8, 62dabcbdac | cmd/mockserver/main_integration_test.go:851, internal/adapters/inbound/httpmock/handler_test.go:1073, internal/application/engine/auth_test.go:72 |
| AC-018 | FR-006 | Given an `unauthorized_response` with status `200`, or with an invalid template,… | unit | T1.1 | e402b72adc | internal/domain/mock/auth_test.go:149 |
| AC-019 | FR-006 | Given a mock whose `unauthorized_response` declares only `Content-Type: text/pla… | unit | T3.1 | ffa1206ff8 | internal/adapters/inbound/httpmock/handler_test.go:1097 |
| AC-020 | FR-007 | Given a protected mock `GET /users/me` and an unprotected mock `GET /users/{id}`… | integration | T4.2 | 62dabcbdac | cmd/mockserver/main_integration_test.go:851 |
| AC-021 | FR-007 | Given a protected mock with `delay_ms: 2000`, when it is requested without a cre… | unit | T3.1 | ffa1206ff8 | internal/adapters/inbound/httpmock/handler_test.go:1123 |
| AC-022 | FR-007 | Given an active mock `GET /orders` without `auth`, when a definition with the sa… | unit | T1.3, T2.2 | e402b72adc, 1e5465c03f | internal/application/admin/service_test.go:1329, internal/domain/mock/signature_test.go:119 |
| AC-023 | FR-007 | Given a protected mock whose `unauthorized_response` body needs `{{query.q}}`, w… | unit | T3.1 | ffa1206ff8 | internal/adapters/inbound/httpmock/handler_test.go:1141, internal/application/engine/auth_test.go:100 |
| AC-024 | FR-008 | Given a request with `Authorization: Bearer secret-token` rejected by a protecte… | unit, integration | T3.1, T4.2 | ffa1206ff8, 62dabcbdac | cmd/mockserver/main_integration_test.go:851, internal/adapters/inbound/httpmock/log_test.go:177 |
| AC-025 | FR-008 | Given a definition with the credential `admin-visible-key` and an invalid status… | unit | T3.2 | ffa1206ff8 | internal/adapters/inbound/httpadmin/mocks_test.go:814 |
