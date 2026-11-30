# Validation report: embedded-storage

- Result: **PASSED**
- Feature: Embedded Storage
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-11-30T21:16:13Z
- Branch `sdd/embedded-storage` at `2e2b25810e`
- functional.md approved at `sha256:ce8710885a1e` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:fda34d8bd561` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:841323f4db6d` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 1m6.132s]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

No problems found.

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Snapshot API and purge rule | approved | `c0993b28f0` | T1.1, T1.2 |
| G2 Port additions and their in-memory implementations | approved | `9232c428ed` | T2.1, T2.2, T2.3, T2.4 |
| G3 Purge use case | approved | `620f198bec` | T3.1, T3.2 |
| G4 Embedded repository | approved | `1905f2a79b` | T4.1, T4.2, T4.3, T4.4 |
| G5 Loading gate | approved | `4f08533e3e` | T5.1, T5.2 |
| G6 Storage configuration | approved | `1bd5abb893` | T6.1 |
| G7 Entrypoint and end-to-end checks | approved | `2e2b25810e` | T7.1, T7.2, T7.3, T7.4 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | Mocks survive a restart | Snapshot API, Record codec, Embedded repository | T1.1, T4.1, T4.3, T7.3 | c0993b28f0, 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:116, cmd/mockserver/storage_integration_test.go:151, internal/adapters/outbound/storage/embedded/record_test.go:119, internal/adapters/outbound/storage/embedded/record_test.go:154, internal/adapters/outbound/storage/embedded/record_test.go:170, internal/adapters/outbound/storage/embedded/record_test.go:187, internal/adapters/outbound/storage/embedded/repository_test.go:75, internal/adapters/outbound/storage/embedded/repository_test.go:107, internal/adapters/outbound/storage/embedded/repository_test.go:123, internal/adapters/outbound/storage/embedded/repository_test.go:294, internal/domain/mock/snapshot_test.go:53, internal/domain/mock/snapshot_test.go:92, internal/domain/mock/snapshot_test.go:107 |
| FR-002 | — | Durable, all-or-nothing writes | Embedded repository | T3.2, T4.3, T7.3 | 620f198bec, 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:171, cmd/mockserver/storage_integration_test.go:187, internal/adapters/outbound/storage/embedded/repository_test.go:144, internal/adapters/outbound/storage/embedded/repository_test.go:192, internal/adapters/outbound/storage/embedded/repository_test.go:217, internal/adapters/outbound/storage/embedded/repository_test.go:325, internal/application/admin/service_test.go:281 |
| FR-003 | — | Data directory | Config additions, Embedded repository, Wiring | T4.2, T6.1, T7.1, T7.3 | 1905f2a79b, 1bd5abb893, 2e2b25810e | cmd/mockserver/main_test.go:638, cmd/mockserver/main_test.go:734, cmd/mockserver/storage_integration_test.go:233, cmd/mockserver/storage_integration_test.go:254, internal/adapters/outbound/storage/embedded/open_test.go:113, internal/adapters/outbound/storage/embedded/open_test.go:135, internal/adapters/outbound/storage/embedded/open_test.go:185, internal/config/server_test.go:337, internal/config/server_test.go:398 |
| FR-004 | — | Storage mode | Config additions, Wiring | T6.1, T7.1, T7.3 | 1bd5abb893, 2e2b25810e | cmd/mockserver/main_test.go:734, cmd/mockserver/storage_integration_test.go:272, internal/config/server_test.go:337, internal/config/server_test.go:367, internal/config/server_test.go:407 |
| FR-005 | — | One process per data directory | Embedded repository | T4.2, T7.3 | 1905f2a79b, 2e2b25810e | cmd/mockserver/main_test.go:656, cmd/mockserver/storage_integration_test.go:171, cmd/mockserver/storage_integration_test.go:291, internal/adapters/outbound/storage/embedded/open_test.go:220, internal/adapters/outbound/storage/embedded/open_test.go:339 |
| FR-006 | — | Unreadable stores are left untouched | Embedded repository, Record codec, Snapshot API | T1.1, T4.1, T4.2, T7.1, T7.3 | c0993b28f0, 1905f2a79b, 2e2b25810e | cmd/mockserver/main_test.go:656, cmd/mockserver/main_test.go:686, cmd/mockserver/storage_integration_test.go:310, internal/adapters/outbound/storage/embedded/open_test.go:244, internal/adapters/outbound/storage/embedded/open_test.go:321, internal/adapters/outbound/storage/embedded/record_test.go:215, internal/adapters/outbound/storage/embedded/repository_test.go:238, internal/domain/mock/snapshot_test.go:141, internal/domain/mock/snapshot_test.go:153, internal/domain/mock/snapshot_test.go:166 |
| FR-007 | — | Not ready while loading | Loading gate, Wiring | T5.1, T5.2, T7.1 | 4f08533e3e, 2e2b25810e | cmd/mockserver/main_test.go:529, cmd/mockserver/main_test.go:571, cmd/mockserver/main_test.go:612, cmd/mockserver/main_test.go:778, cmd/mockserver/storage_integration_test.go:337, internal/adapters/inbound/httpadmin/router_test.go:349, internal/adapters/inbound/httpadmin/router_test.go:418, internal/adapters/inbound/httpmock/handler_test.go:917, internal/adapters/inbound/httpmock/handler_test.go:941, internal/adapters/inbound/httpmock/handler_test.go:978 |
| FR-008 | — | Background purge | Purge rule, Port additions, Purge use case, Memory purge, Index removal, Embedded repository, Wiring | T1.2, T2.1, T2.2, T2.3, T2.4, T3.1, T4.4, T6.1, T7.2, T7.3 | c0993b28f0, 9232c428ed, 620f198bec, 1905f2a79b, 1bd5abb893, 2e2b25810e | cmd/mockserver/purge_test.go:78, cmd/mockserver/purge_test.go:93, cmd/mockserver/purge_test.go:107, cmd/mockserver/purge_test.go:137, cmd/mockserver/purge_test.go:159, cmd/mockserver/storage_integration_test.go:363, internal/adapters/outbound/index/index_test.go:301, internal/adapters/outbound/index/index_test.go:327, internal/adapters/outbound/index/index_test.go:341, internal/adapters/outbound/index/index_test.go:356, internal/adapters/outbound/storage/embedded/purge_test.go:68, internal/adapters/outbound/storage/embedded/purge_test.go:92, internal/adapters/outbound/storage/embedded/purge_test.go:117, internal/adapters/outbound/storage/embedded/purge_test.go:142, internal/adapters/outbound/storage/embedded/purge_test.go:158, internal/adapters/outbound/storage/memory/repository_test.go:366, internal/adapters/outbound/storage/memory/repository_test.go:393, internal/adapters/outbound/storage/memory/repository_test.go:422, internal/adapters/outbound/storage/memory/repository_test.go:438, internal/adapters/outbound/storage/memory/repository_test.go:457, internal/adapters/outbound/storage/memory/repository_test.go:487, internal/application/admin/purge_test.go:66, internal/application/admin/purge_test.go:122, internal/application/admin/purge_test.go:145, internal/application/admin/purge_test.go:198, internal/application/admin/purge_test.go:225, internal/application/admin/purge_test.go:246, internal/application/admin/purge_test.go:277, internal/application/admin/purge_test.go:302, internal/config/server_test.go:337, internal/config/server_test.go:385, internal/config/server_test.go:407, internal/domain/mock/deletion_test.go:111 |
| FR-009 | — | Startup report | Wiring | T7.1 | 2e2b25810e | cmd/mockserver/main_test.go:529, cmd/mockserver/main_test.go:734 |
| NFR-001 | — | In embedded mode, with 10,000 stored mocks, creating a mock through the Admin AP… | Embedded repository | T4.3, T7.4 | 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_load_integration_test.go:114, internal/adapters/outbound/storage/embedded/repository_test.go:344 |
| NFR-002 | — | In embedded mode, with 10,000 stored mocks, `GET /_mockserver/readyz` answers `2… | Embedded repository, Snapshot API, Wiring | T7.1, T7.4 | 2e2b25810e | cmd/mockserver/storage_load_integration_test.go:114 |
| NFR-003 | — | While a purge pass removes 10,000 mocks, Data Plane resolution latency for the w… | Purge use case, Index removal | T2.3, T3.1, T7.4 | 9232c428ed, 620f198bec, 2e2b25810e | cmd/mockserver/storage_load_integration_test.go:168, internal/adapters/outbound/index/index_bench_test.go:154, internal/application/admin/purge_test.go:198 |
| NFR-004 | — | After 10 cycles of creating 10,000 mocks with a TTL and purging them, the data d… | Embedded repository | T4.4, T7.4 | 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_load_integration_test.go:256, internal/adapters/outbound/storage/embedded/purge_test.go:178 |
| AC-001 | FR-001 | Given a mock created by `bob` and then locked, when the server is stopped and st… | unit, integration | T1.1, T4.1, T4.3, T7.3 | c0993b28f0, 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:116, internal/adapters/outbound/storage/embedded/record_test.go:119, internal/adapters/outbound/storage/embedded/repository_test.go:75, internal/domain/mock/snapshot_test.go:53 |
| AC-002 | FR-001 | Given a mock deleted by `alice` at `2026-11-25T10:00:00Z` with a retention of 24… | unit, integration | T4.1, T4.3, T7.3 | 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:116, internal/adapters/outbound/storage/embedded/record_test.go:154, internal/adapters/outbound/storage/embedded/repository_test.go:75 |
| AC-003 | FR-001 | Given a mock deleted with `purge_at` `2026-11-26T10:00:00Z`, when the server res… | unit | T4.3 | 1905f2a79b | internal/adapters/outbound/storage/embedded/repository_test.go:107 |
| AC-004 | FR-001 | Given a mock with `ttl_seconds: 3600` created at `10:00:00Z`, when the server re… | unit | T1.1, T4.1, T4.3 | c0993b28f0, 1905f2a79b | internal/adapters/outbound/storage/embedded/record_test.go:170, internal/adapters/outbound/storage/embedded/repository_test.go:75, internal/domain/mock/snapshot_test.go:53, internal/domain/mock/snapshot_test.go:72 |
| AC-005 | FR-001 | Given a mock updated after a restart, when the server restarts again, then a get… | unit | T4.3 | 1905f2a79b | internal/adapters/outbound/storage/embedded/repository_test.go:123 |
| AC-006 | FR-001 | Given a listing cursor issued before a restart, when it is used after the restar… | integration | T7.3 | 2e2b25810e | cmd/mockserver/storage_integration_test.go:151 |
| AC-007 | FR-002 | Given a create that was answered `201`, when the server process is killed withou… | integration | T7.3 | 2e2b25810e | cmd/mockserver/storage_integration_test.go:171 |
| AC-008 | FR-002 | Given a bulk delete of 50 mocks during which the server process is killed, when … | unit, integration | T4.3, T7.3 | 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:187, internal/adapters/outbound/storage/embedded/repository_test.go:144 |
| AC-009 | FR-002 | Given a data directory that can no longer be written, when a mock is created, th… | unit | T3.2, T4.3 | 620f198bec, 1905f2a79b | internal/adapters/outbound/storage/embedded/repository_test.go:192, internal/application/admin/service_test.go:281 |
| AC-010 | FR-003 | Given no `MOCKSERVER_DATA_DIR` and no `./data` directory, when the server starts… | integration | T7.3 | 2e2b25810e | cmd/mockserver/storage_integration_test.go:233 |
| AC-011 | FR-003 | Given `MOCKSERVER_DATA_DIR` naming a directory that cannot be created or written… | unit, integration | T4.2, T7.1, T7.3 | 1905f2a79b, 2e2b25810e | cmd/mockserver/main_test.go:638, cmd/mockserver/storage_integration_test.go:254, internal/adapters/outbound/storage/embedded/open_test.go:185 |
| AC-012 | FR-004 | Given `MOCKSERVER_STORAGE=memory`, when mocks are registered and the server rest… | integration | T7.3 | 2e2b25810e | cmd/mockserver/storage_integration_test.go:272 |
| AC-013 | FR-004 | Given `MOCKSERVER_STORAGE=disk`, when the server starts, then the process exits … | unit | T6.1 | 1bd5abb893 | internal/config/server_test.go:367 |
| AC-014 | FR-005 | Given a running server on a data directory, when a second server is started on t… | unit, integration | T4.2, T7.3 | 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:291, internal/adapters/outbound/storage/embedded/open_test.go:220 |
| AC-015 | FR-005 | Given a server on a data directory that was killed without a chance to shut down… | integration | T7.3 | 2e2b25810e | cmd/mockserver/storage_integration_test.go:171 |
| AC-016 | FR-006 | Given a data directory whose files are damaged, when the server starts, then the… | unit, integration | T4.2, T7.3 | 1905f2a79b, 2e2b25810e | cmd/mockserver/storage_integration_test.go:310, internal/adapters/outbound/storage/embedded/open_test.go:244 |
| AC-017 | FR-006 | Given a data directory written in a storage format version newer than the server… | unit | T4.2 | 1905f2a79b | internal/adapters/outbound/storage/embedded/open_test.go:321 |
| AC-018 | FR-007 | Given a server loading its stored mocks, when `GET /_mockserver/readyz` is reque… | unit | T5.1, T7.1 | 4f08533e3e, 2e2b25810e | cmd/mockserver/main_test.go:571, internal/adapters/inbound/httpmock/handler_test.go:917 |
| AC-019 | FR-007 | Given a server loading its stored mocks, when a Data Plane request or an Admin A… | unit | T5.1, T5.2 | 4f08533e3e | cmd/mockserver/main_test.go:571, internal/adapters/inbound/httpadmin/router_test.go:349, internal/adapters/inbound/httpmock/handler_test.go:941 |
| AC-020 | FR-007 | Given 100 stored mocks, when loading ends, then `GET /_mockserver/readyz` answer… | unit, integration | T7.1, T7.3 | 2e2b25810e | cmd/mockserver/main_test.go:529, cmd/mockserver/storage_integration_test.go:337 |
| AC-021 | FR-008 | Given 3 expired mocks, 2 deleted mocks past their `purge_at`, 1 deleted mock wit… | unit, integration | T2.2, T3.1, T4.4, T7.2, T7.3 | 9232c428ed, 620f198bec, 1905f2a79b, 2e2b25810e | cmd/mockserver/purge_test.go:78, cmd/mockserver/storage_integration_test.go:363, internal/adapters/outbound/storage/embedded/purge_test.go:68, internal/adapters/outbound/storage/memory/repository_test.go:366, internal/application/admin/purge_test.go:66 |
| AC-022 | FR-008 | Given a deleted mock that its owner restores before its `purge_at`, when a purge… | unit | T2.2, T3.1 | 9232c428ed, 620f198bec | internal/adapters/outbound/storage/memory/repository_test.go:422, internal/application/admin/purge_test.go:122, internal/application/admin/purge_test.go:145 |
| AC-023 | FR-008 | Given `MOCKSERVER_PURGE_INTERVAL_SECONDS` of `0`, a negative value or `abc`, whe… | unit | T6.1 | 1bd5abb893 | internal/config/server_test.go:385 |
| AC-024 | FR-008 | Given a purge pass that finds nothing to remove, when it runs, then it logs noth… | unit | T7.2 | 2e2b25810e | cmd/mockserver/purge_test.go:93 |
| AC-025 | FR-009 | Given 100 stored mocks of which 10 are deleted within their retention period, wh… | unit | T7.1 | 2e2b25810e | cmd/mockserver/main_test.go:529 |
