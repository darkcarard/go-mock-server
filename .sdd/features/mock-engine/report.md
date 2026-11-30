# Validation report: mock-engine

- Result: **PASSED**
- Feature: Mock Engine
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-11-30T14:53:44Z
- Branch `sdd/mock-engine` at `90ab160c66`
- functional.md approved at `sha256:495ec23ef527` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:234ba4524e55` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:6820f8597d27` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 11.204s]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

No problems found.

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Reserved path prefix in the domain | approved | `13a0dda4ff` | T1.1 |
| G2 Index and delay ports | approved | `7069bedd66` | T2.1 |
| G3 Engine use cases and the admin index hook | approved | `1253d4086f` | T3.1, T3.2, T3.3, T3.4, T3.5, T3.6 |
| G4 Routing index, sleeper and random source | approved | `05edeb521f` | T4.1, T4.2, T4.3 |
| G5 Data Plane building blocks | approved | `60a11e6b8e` | T5.1, T5.2, T5.3 |
| G6 Data Plane handler | approved | `5ae690838c` | T6.1, T6.2, T6.3, T6.4, T6.5, T6.6 |
| G7 Data Plane configuration | approved | `261d756444` | T7.1 |
| G8 Entrypoint and end-to-end checks | approved | `90ab160c66` | T8.1, T8.2, T8.3, T8.4 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | Data Plane listener | Config additions, Wiring | T7.1, T8.2, T8.3 | 261d756444, 90ab160c66 | cmd/mockserver/main_test.go:273, internal/config/server_test.go:17, internal/config/server_test.go:47, internal/config/server_test.go:269, internal/config/server_test.go:291 |
| FR-002 | — | Graceful shutdown of both listeners | Wiring, httpmock.Readiness | T8.1, T8.2, T8.3 | 90ab160c66 | cmd/mockserver/main_integration_test.go:670, cmd/mockserver/main_test.go:330, cmd/mockserver/serve_test.go:33, cmd/mockserver/serve_test.go:139, cmd/mockserver/serve_test.go:186, internal/config/server_test.go:291 |
| FR-003 | — | Namespace selection | httpmock.Handler | T5.3, T6.1 | 60a11e6b8e, 5ae690838c | internal/adapters/inbound/httpmock/request_test.go:56 |
| FR-004 | — | Request path matching | httpmock.Handler, Routing index | T4.1, T5.3, T6.1 | 05edeb521f, 60a11e6b8e, 5ae690838c | internal/adapters/inbound/httpmock/request_test.go:12, internal/adapters/outbound/index/index_test.go:78, internal/adapters/outbound/index/index_test.go:96, internal/adapters/outbound/index/index_test.go:111 |
| FR-005 | — | Resolution among active mocks | engine.Service, Routing index | T3.1, T4.1, T6.1, T8.3 | 1253d4086f, 05edeb521f, 5ae690838c, 90ab160c66 | internal/adapters/inbound/httpmock/handler_test.go:347, internal/adapters/outbound/index/index_test.go:122, internal/application/engine/service_test.go:71, internal/application/engine/service_test.go:93 |
| FR-006 | — | Header and query values | httpmock.Handler | T5.3, T6.2 | 60a11e6b8e, 5ae690838c | internal/adapters/inbound/httpmock/request_test.go:93, internal/adapters/inbound/httpmock/request_test.go:112, internal/adapters/inbound/httpmock/request_test.go:137, internal/adapters/inbound/httpmock/request_test.go:151, internal/adapters/inbound/httpmock/request_test.go:174 |
| FR-007 | — | Matched response | httpmock.Handler, engine.Service | T3.2, T6.2, T8.3 | 1253d4086f, 5ae690838c, 90ab160c66 | internal/adapters/inbound/httpmock/handler_test.go:605, internal/application/engine/render_test.go:36, internal/application/engine/render_test.go:97, internal/application/engine/render_test.go:114, internal/domain/mock/response_test.go:428, internal/domain/mock/response_test.go:439, internal/domain/mock/response_test.go:462, internal/domain/mock/response_test.go:471 |
| FR-008 | — | Default no-match response | httpmock.Handler, Config additions | T6.1, T7.1 | 5ae690838c, 261d756444 | internal/adapters/inbound/httpmock/request_test.go:36, internal/config/server_test.go:17, internal/config/server_test.go:47, internal/config/server_test.go:316 |
| FR-009 | — | Render failures | httpmock.Handler, engine.Service | T3.2, T6.2 | 1253d4086f, 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:823, internal/application/engine/render_test.go:62, internal/application/engine/render_test.go:83, internal/application/engine/render_test.go:133 |
| FR-010 | — | Response delay | engine.Service, Sleeper, Random, httpmock.Handler | T2.1, T3.3, T4.3, T6.3, T8.3 | 7069bedd66, 1253d4086f, 05edeb521f, 5ae690838c, 90ab160c66 | internal/adapters/inbound/httpmock/handler_test.go:713, internal/adapters/inbound/httpmock/handler_test.go:727, internal/adapters/outbound/clock/random_test.go:5, internal/adapters/outbound/clock/random_test.go:21, internal/adapters/outbound/clock/sleeper_test.go:31, internal/adapters/outbound/clock/sleeper_test.go:43, internal/adapters/outbound/clock/sleeper_test.go:56, internal/adapters/outbound/clock/sleeper_test.go:69, internal/application/engine/service_test.go:128, internal/application/engine/service_test.go:194, internal/application/engine/service_test.go:207 |
| FR-011 | — | Admin writes visible to the Data Plane | admin.Service` change, Routing index, engine.RebuildIndex | T2.1, T3.4, T3.5, T3.6, T4.1, T8.2, T8.3 | 7069bedd66, 1253d4086f, 05edeb521f, 90ab160c66 | cmd/mockserver/main_test.go:273, internal/adapters/outbound/index/index_test.go:159, internal/adapters/outbound/index/index_test.go:179, internal/adapters/outbound/index/index_test.go:199, internal/adapters/outbound/index/index_test.go:217, internal/adapters/outbound/index/index_test.go:229, internal/adapters/outbound/index/index_test.go:243, internal/adapters/outbound/index/index_test.go:288, internal/application/admin/service_test.go:1178, internal/application/admin/service_test.go:1277, internal/application/engine/rebuild_test.go:56, internal/application/engine/rebuild_test.go:80, internal/application/engine/rebuild_test.go:95 |
| FR-012 | — | Reserved path prefix | Reserved-prefix rule, httpmock.Handler | T1.1, T5.2, T6.6 | 13a0dda4ff, 60a11e6b8e, 5ae690838c | internal/domain/mock/path_test.go:226 |
| FR-013 | — | Health and readiness endpoints | httpmock.Handler, httpmock.Readiness, Wiring | T5.1, T5.2, T8.2, T8.3 | 60a11e6b8e, 90ab160c66 | cmd/mockserver/main_integration_test.go:656, cmd/mockserver/main_test.go:273, internal/adapters/inbound/httpmock/respond_test.go:83, internal/adapters/inbound/httpmock/respond_test.go:95, internal/adapters/inbound/httpmock/respond_test.go:108 |
| FR-014 | — | Engine error responses | httpmock.Handler | T5.1, T6.2 | 60a11e6b8e, 5ae690838c | internal/adapters/inbound/httpmock/respond_test.go:20, internal/adapters/inbound/httpmock/respond_test.go:35, internal/adapters/inbound/httpmock/respond_test.go:71 |
| FR-015 | — | Request logging | httpmock.accessLog | T6.4 | 5ae690838c | internal/adapters/inbound/httpmock/log_test.go:130, internal/adapters/inbound/httpmock/log_test.go:164, internal/adapters/inbound/httpmock/request_test.go:36 |
| NFR-001 | — | With 10,000 active mocks spread over 100 namespaces, resolving and answering a r… | Routing index, engine.Service, httpmock.Handler | T3.1, T4.2, T6.5 | 1253d4086f, 05edeb521f, 5ae690838c | internal/adapters/inbound/httpmock/handler_bench_test.go:108, internal/adapters/inbound/httpmock/handler_bench_test.go:129, internal/adapters/outbound/index/index_bench_test.go:65 |
| NFR-002 | — | While Admin writes run at 100 per second, Data Plane resolution latency for the … | Routing index | T4.2, T8.4 | 05edeb521f, 90ab160c66 | cmd/mockserver/load_integration_test.go:142, internal/adapters/outbound/index/index_bench_test.go:90, internal/adapters/outbound/index/index_bench_test.go:109 |
| NFR-003 | — | A mock without a delay and with a static 1 KiB body sustains ≥ 20,000 requests p… | httpmock.Handler, Routing index | T6.5 | 5ae690838c | internal/adapters/inbound/httpmock/handler_bench_test.go:137 |
| NFR-004 | — | With 1,000 concurrent requests on mocks with `delay_ms: 500`, every response is … | Sleeper, httpmock.Handler | T8.4 | 90ab160c66 | cmd/mockserver/load_integration_test.go:276 |
| NFR-005 | — | With 10,000 concurrent requests waiting on a 30-second delay whose clients then … | Sleeper | T4.3, T8.4 | 05edeb521f, 90ab160c66 | cmd/mockserver/load_integration_test.go:334 |
| AC-001 | FR-001 | Given no Data Plane address configuration, when the server starts, then it serve… | integration | T8.3 | 90ab160c66 | cmd/mockserver/main_integration_test.go:492 |
| AC-002 | FR-001 | Given a Data Plane address set to `0.0.0.0:9090`, when the server starts, then i… | integration | T8.3 | 90ab160c66 | cmd/mockserver/main_integration_test.go:519 |
| AC-003 | FR-001 | Given a Data Plane address that cannot be bound, or that equals the Admin addres… | unit, integration | T7.1, T8.2 | 261d756444, 90ab160c66 | cmd/mockserver/main_integration_test.go:310, cmd/mockserver/main_test.go:370, cmd/mockserver/main_test.go:403, internal/config/server_test.go:231, internal/config/server_test.go:246 |
| AC-004 | FR-001 | Given a running server, when an Admin API route such as `GET /admin/v1/mocks` is… | integration | T8.3 | 90ab160c66 | cmd/mockserver/main_integration_test.go:546 |
| AC-005 | FR-002 | Given a Data Plane request in flight with no delay, when the server receives a t… | unit, integration | T8.1, T8.3 | 90ab160c66 | cmd/mockserver/main_integration_test.go:670, cmd/mockserver/serve_test.go:33 |
| AC-006 | FR-002 | Given a Data Plane request waiting on a 30-second delay, when the server receive… | unit | T8.1 | 90ab160c66 | cmd/mockserver/serve_test.go:139, internal/adapters/inbound/httpmock/handler_test.go:767 |
| AC-007 | FR-003 | Given an active mock `GET /items` only in namespace `suite-a`, when `GET /items`… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:179 |
| AC-008 | FR-003 | Given active mocks `GET /items` in `default` and in `suite-a` with different bod… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:189 |
| AC-009 | FR-003 | Given the header `X-Mock-Namespace` with the value `Suite_42`, or an empty value… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:198 |
| AC-010 | FR-003 | Given the header `X-Mock-Namespace` sent twice with `suite-a` and then `suite-b`… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:213 |
| AC-011 | FR-004 | Given an active mock `GET /users/{id}`, when `GET //users/42/` is requested, the… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:222 |
| AC-012 | FR-004 | Given an active mock `GET /Users`, when `GET /users` is requested, then the no-m… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:236 |
| AC-013 | FR-004 | Given an active mock `GET /files/{name}`, when `GET /files/a%2Fb` is requested, … | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:245 |
| AC-014 | FR-004 | Given an active mock `GET /café`, when `GET /caf%C3%A9` is requested, then the m… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:259 |
| AC-015 | FR-004 | Given an active mock `GET /search`, when `GET /search?q=x` is requested, then th… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:267 |
| AC-016 | FR-005 | Given active mocks `GET /users/me` and `GET /users/{id}`, when `GET /users/me` i… | unit | T3.1, T4.1 | 1253d4086f, 05edeb521f | internal/adapters/outbound/index/index_test.go:55, internal/application/engine/service_test.go:21 |
| AC-017 | FR-005 | Given an active mock `GET /items` and no `HEAD` mock, when `HEAD /items` is requ… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:275 |
| AC-018 | FR-005 | Given a mock deleted through the Admin API, whether within or after its retentio… | unit, integration | T4.1, T8.3 | 05edeb521f, 90ab160c66 | cmd/mockserver/main_integration_test.go:635, internal/adapters/outbound/index/index_test.go:134 |
| AC-019 | FR-005 | Given a mock with `ttl_seconds: 60` created at 10:00:00, when it is requested at… | unit | T3.1 | 1253d4086f | internal/application/engine/service_test.go:51 |
| AC-020 | FR-005 | Given a request with a method that no mock may declare, such as `TRACE` or `FETC… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:283 |
| AC-021 | FR-006 | Given an active mock with the query criterion `tag=a` whose body contains `{{que… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:381 |
| AC-022 | FR-006 | Given an active mock with the header criterion `X-Env: prod` whose body contains… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:395 |
| AC-023 | FR-006 | Given an active mock with the header criterion `X-Env: prod`, when a request car… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:410 |
| AC-024 | FR-006 | Given an active mock with the query criterion `name=a b`, when `?name=a%20b` or … | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:421 |
| AC-025 | FR-007 | Given the mock `GET /api/v1/user/{user_id}` with status `200` and the body `{"us… | unit, integration | T6.2, T8.3 | 5ae690838c, 90ab160c66 | cmd/mockserver/main_integration_test.go:567, internal/adapters/inbound/httpmock/handler_test.go:432 |
| AC-026 | FR-007 | Given a mock with status `201`, the header `Location: /users/{{path.id}}` and a … | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:451 |
| AC-027 | FR-007 | Given a mock with the header `Content-Type: application/{{query.fmt}}`, when it … | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:471 |
| AC-028 | FR-007 | Given a mock with status `204` and no body, when it answers, then the response h… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:493 |
| AC-029 | FR-007 | Given a mock whose body has no placeholders, when it answers any matching reques… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:505 |
| AC-030 | FR-008 | Given no configuration and no matching mock, when `POST /orders?x=1` is requeste… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:293 |
| AC-031 | FR-008 | Given the no-match status configured as `501`, when an unmatched request is serv… | unit | T6.1 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:309 |
| AC-032 | FR-008 | Given the no-match status configured as `200`, `600` or `abc`, when the server s… | unit | T7.1, T8.2 | 261d756444, 90ab160c66 | cmd/mockserver/main_integration_test.go:310, cmd/mockserver/main_test.go:415, internal/config/server_test.go:304 |
| AC-033 | FR-009 | Given a mock with `delay_ms: 2000` whose body contains `{{query.q}}`, when it is… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:518 |
| AC-034 | FR-009 | Given a mock whose body contains `{{path.id \| int}}`, when `/users/abc` is requ… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:536 |
| AC-035 | FR-009 | Given a maximum rendered size of 1 MiB and a mock whose rendering for a request … | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:550 |
| AC-036 | FR-010 | Given a mock with `delay_ms: 300`, when it is requested, then the response is no… | unit, integration | T3.3, T8.3 | 1253d4086f, 90ab160c66 | cmd/mockserver/main_integration_test.go:588, internal/adapters/inbound/httpmock/handler_test.go:679, internal/application/engine/service_test.go:115, internal/application/engine/service_test.go:181 |
| AC-037 | FR-010 | Given a mock with `min_delay_ms: 100` and `max_delay_ms: 500`, when it is reques… | unit | T3.3 | 1253d4086f | internal/application/engine/service_test.go:142, internal/application/engine/service_test.go:164 |
| AC-038 | FR-010 | Given a mock with `delay_ms: 30000`, when the client disconnects after 1 second,… | unit | T4.3, T6.3 | 05edeb521f, 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:737, internal/adapters/inbound/httpmock/handler_test.go:767, internal/adapters/outbound/clock/sleeper_test.go:13 |
| AC-039 | FR-010 | Given a request waiting on a 5-second delay, when another request to a mock with… | integration | T8.3 | 90ab160c66 | cmd/mockserver/main_integration_test.go:588 |
| AC-040 | FR-011 | Given a create of `GET /new` that returned `201`, when `GET /new` is requested i… | unit, integration | T3.6, T8.3 | 1253d4086f, 90ab160c66 | cmd/mockserver/main_integration_test.go:635, internal/application/admin/service_test.go:1157 |
| AC-041 | FR-011 | Given an update of a mock's body that returned `200`, when a matching request st… | unit | T3.6 | 1253d4086f | internal/application/admin/service_test.go:1157 |
| AC-042 | FR-011 | Given a bulk delete of namespace `suite-a` that returned `200`, when a request t… | unit | T3.6 | 1253d4086f | internal/application/admin/service_test.go:1203 |
| AC-043 | FR-011 | Given a write that fails with `500` because storing it fails, when a matching re… | unit | T3.6 | 1253d4086f | internal/application/admin/service_test.go:1237 |
| AC-044 | FR-011 | Given a request already waiting on its mock's delay, when that mock is updated o… | unit | T6.3 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:852 |
| AC-045 | FR-012 | Given the path `/_mockserver/healthz` or `/_mockserver/x/{id}`, when a mock is c… | unit | T1.1, T6.6 | 13a0dda4ff, 5ae690838c | internal/adapters/inbound/httpadmin/mocks_test.go:729, internal/adapters/inbound/httpadmin/mocks_test.go:744, internal/domain/mock/path_test.go:193 |
| AC-046 | FR-012 | Given the paths `/_mockserverx` and `/api/_mockserver`, when a mock is created w… | unit | T1.1 | 13a0dda4ff | internal/domain/mock/path_test.go:215 |
| AC-047 | FR-012 | Given a Data Plane request to `/_mockserver/unknown`, when it is served, then th… | unit | T5.2 | 60a11e6b8e | internal/adapters/inbound/httpmock/handler_test.go:323, internal/adapters/inbound/httpmock/health_test.go:103 |
| AC-048 | FR-013 | Given a running server, when `GET /_mockserver/healthz` is requested, then the r… | unit, integration | T5.2, T8.3 | 60a11e6b8e, 90ab160c66 | cmd/mockserver/main_integration_test.go:656, internal/adapters/inbound/httpmock/health_test.go:38 |
| AC-049 | FR-013 | Given a server whose listeners accept requests and whose index is loaded, when `… | unit | T5.2 | 60a11e6b8e | internal/adapters/inbound/httpmock/health_test.go:52 |
| AC-050 | FR-013 | Given a server that has received a termination signal and is draining, when `GET… | unit | T5.2, T8.2 | 60a11e6b8e, 90ab160c66 | cmd/mockserver/main_test.go:308, internal/adapters/inbound/httpmock/health_test.go:62 |
| AC-051 | FR-013 | Given `POST /_mockserver/healthz`, when it is served, then the response has stat… | unit | T5.2 | 60a11e6b8e | internal/adapters/inbound/httpmock/health_test.go:76 |
| AC-052 | FR-013 | Given the header `X-Mock-Namespace: Suite_42`, when `GET /_mockserver/healthz` i… | unit | T5.2 | 60a11e6b8e | internal/adapters/inbound/httpmock/handler_test.go:336, internal/adapters/inbound/httpmock/health_test.go:94 |
| AC-053 | FR-014 | Given a no-match `404`, a `400 invalid_namespace` and a `500 render_failed`, whe… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:566 |
| AC-054 | FR-014 | Given a mock that declares only `Content-Type: text/plain`, when it answers, the… | unit | T6.2 | 5ae690838c | internal/adapters/inbound/httpmock/handler_test.go:582 |
| AC-055 | FR-015 | Given a request `GET /users/42?token=s3cr3t` with `Authorization: Bearer abc` th… | unit | T6.4 | 5ae690838c | internal/adapters/inbound/httpmock/log_test.go:67 |
| AC-056 | FR-015 | Given a client that disconnects during a delay, when its log entry is written, t… | unit | T6.4 | 5ae690838c | internal/adapters/inbound/httpmock/log_test.go:99 |
