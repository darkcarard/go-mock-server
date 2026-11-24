# Validation report: admin-auth

- Result: **PASSED**
- Feature: Admin Authentication and Authorization
- Validated by darkcarard <1944688+darkcarard@users.noreply.github.com> at 2026-11-24T16:58:39Z
- Branch `sdd/admin-auth` at `2f099a0550`
- functional.md approved at `sha256:41b88deb2764` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- technical.md approved at `sha256:80a761a29c08` by darkcarard <1944688+darkcarard@users.noreply.github.com>
- plan.md approved at `sha256:82735a2f162d` by darkcarard <1944688+darkcarard@users.noreply.github.com>

## Integration tests

```text
integration: passed  [go test -race -tags=integration ./..., 1.368s]
```

## Consistency checks

spec ↔ spec, spec ↔ plan, approvals and plan ↔ code.

- internal/domain/mock/criteria_test.go:186: warning: covers AC-045, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/delay_test.go:25: warning: covers AC-037, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/delay_test.go:46: warning: covers AC-038, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/errors_test.go:9: warning: covers FR-013, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/errors_test.go:41: warning: covers FR-013, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/errors_test.go:48: warning: covers FR-013, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:104: warning: covers FR-014, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:138: warning: covers FR-014, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:169: warning: covers AC-039, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:189: warning: covers AC-040, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:205: warning: covers AC-041, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:232: warning: covers AC-042, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:248: warning: covers AC-046, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:263: warning: covers FR-013, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/mock_test.go:283: warning: covers AC-049, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/precedence_test.go:106: warning: covers AC-043, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/precedence_test.go:119: warning: covers NFR-003, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/registration_test.go:135: warning: covers AC-047, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/registration_test.go:152: warning: covers AC-048, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/response_test.go:111: warning: covers AC-044, which is not defined in specs/admin-auth/functional.md
- internal/domain/mock/response_test.go:143: warning: covers FR-013, which is not defined in specs/admin-auth/functional.md

## Groups

| Group | Status | Commit | Tasks |
|---|---|---|---|
| G1 Auth errors, identities and lock transition | approved | `5bef74f14e` | T1.1, T1.2, T1.3 |
| G2 Authorization policy and bulk deletion | approved | `59e4f20db7` | T2.1, T2.2 |
| G3 Keyring | approved | `5b0c043780` | T3.1, T3.2 |
| G4 Key loader | approved | `b0e12bea2f` | T4.1 |
| G5 HTTP authentication and errors | approved | `2f099a0550` | T5.1, T5.2 |

## Traceability

| ID | Parent | Title | Technical | Plan | Commits | Tests |
|---|---|---|---|---|---|---|
| FR-001 | — | API key configuration | Key loader, Keyring, Identity & role | T1.2, T3.2, T4.1 | 5bef74f14e, 5b0c043780, b0e12bea2f | internal/domain/auth/keyring_test.go:253, internal/domain/mock/id_test.go:14, internal/domain/mock/id_test.go:45, internal/domain/mock/id_test.go:58, internal/domain/mock/id_test.go:86, internal/domain/mock/mock_test.go:96, internal/domain/mock/mock_test.go:302 |
| FR-002 | — | Reject invalid key configuration at startup | Keyring, Key loader, Auth errors | T1.1, T3.1, T4.1 | 5bef74f14e, 5b0c043780, b0e12bea2f | internal/domain/auth/errors_test.go:48 |
| FR-003 | — | Authenticate every Admin API request | Auth middleware, Keyring | T5.2 | 2f099a0550 | — |
| FR-004 | — | Uniform unauthenticated response | Auth middleware, Error writer | T5.1, T5.2 | 2f099a0550 | internal/domain/mock/path_test.go:104, internal/domain/mock/path_test.go:121, internal/domain/mock/path_test.go:182 |
| FR-005 | — | Secrets never disclosed | Auth middleware, Keyring, Key loader | T3.1, T3.2, T4.1, T5.2 | 5b0c043780, b0e12bea2f, 2f099a0550 | internal/domain/mock/criteria_test.go:125, internal/domain/mock/criteria_test.go:178, internal/domain/mock/criteria_test.go:208 |
| FR-006 | — | Read access | Policy | T2.1 | 59e4f20db7 | internal/domain/mock/errors_test.go:56, internal/domain/mock/errors_test.go:88, internal/domain/mock/registration_test.go:164, internal/domain/mock/registration_test.go:186, internal/domain/mock/signature_test.go:31, internal/domain/mock/signature_test.go:40, internal/domain/mock/signature_test.go:65, internal/domain/mock/signature_test.go:110 |
| FR-007 | — | Create access | Identity & role | T1.2 | 5bef74f14e | internal/domain/mock/path_test.go:143, internal/domain/mock/precedence_test.go:184 |
| FR-008 | — | Update and delete require ownership or admin | Policy | T2.1 | 59e4f20db7 | internal/domain/mock/criteria_test.go:227, internal/domain/mock/errors_test.go:56, internal/domain/mock/errors_test.go:88, internal/domain/mock/registration_test.go:164, internal/domain/mock/registration_test.go:175 |
| FR-009 | — | Locked mocks cannot be changed | Policy | T2.1 | 59e4f20db7 | internal/domain/mock/response_test.go:143, internal/domain/mock/response_test.go:153, internal/domain/mock/response_test.go:173, internal/domain/mock/response_test.go:182 |
| FR-010 | — | Lock and unlock | Policy, Lock transition | T1.3, T2.1 | 5bef74f14e, 59e4f20db7 | internal/domain/mock/delay_test.go:38 |
| FR-011 | — | Bulk deletion policy | Bulk deletion | T2.2 | 59e4f20db7 | — |
| FR-012 | — | Distinguishable rejection outcomes | Error writer, Auth errors | T1.1, T5.1 | 5bef74f14e, 2f099a0550 | internal/domain/auth/errors_test.go:11, internal/domain/mock/response_test.go:128 |
| NFR-001 | — | Authenticating a request takes p99 < 50 µs with 100 configured keys on the CI re… | Keyring | T3.2 | 5b0c043780 | internal/domain/mock/mock_bench_test.go:50, internal/domain/mock/mock_bench_test.go:69 |
| NFR-002 | — | The time to reject a wrong key differs by less than 5% between a key that shares… | Keyring | T3.2 | 5b0c043780 | internal/domain/mock/precedence_bench_test.go:51, internal/domain/mock/precedence_bench_test.go:64 |
| AC-001 | FR-001 | Given a configuration with the entries (`key-A`, `alice`, `admin`) and (`key-B`,… | unit | T3.2, T4.1 | 5b0c043780, b0e12bea2f | internal/config/adminkeys_test.go:45, internal/domain/auth/keyring_test.go:227, internal/domain/auth/keyring_test.go:286, internal/domain/mock/mock_test.go:53 |
| AC-002 | FR-001 | Given a configuration where the identity `ci-orders` has two entries with differ… | unit | T3.2 | 5b0c043780 | internal/domain/auth/keyring_test.go:227, internal/domain/auth/keyring_test.go:286, internal/domain/mock/mock_test.go:74 |
| AC-003 | FR-002 | Given a configuration with no API key entries, when the server starts, then star… | unit | T3.1, T4.1 | 5b0c043780, b0e12bea2f | internal/config/adminkeys_test.go:91, internal/config/adminkeys_test.go:109, internal/domain/auth/keyring_test.go:53, internal/domain/mock/mock_test.go:104 |
| AC-004 | FR-002 | Given an entry whose key is shorter than 32 characters, longer than 256 characte… | unit | T3.1 | 5b0c043780 | internal/domain/auth/keyring_test.go:64, internal/domain/auth/keyring_test.go:197, internal/domain/mock/mock_test.go:156, internal/domain/mock/namespace_test.go:10 |
| AC-005 | FR-002 | Given two entries with the same key, when the server starts, then startup fails … | unit | T3.1 | 5b0c043780 | internal/domain/auth/keyring_test.go:107, internal/domain/auth/keyring_test.go:166, internal/domain/auth/keyring_test.go:197, internal/domain/mock/namespace_test.go:21 |
| AC-006 | FR-002 | Given an entry whose role is not `admin` or `editor`, when the server starts, th… | unit | T3.1 | 5b0c043780 | internal/domain/auth/keyring_test.go:127, internal/domain/auth/keyring_test.go:197, internal/domain/mock/namespace_test.go:36 |
| AC-007 | FR-002 | Given an entry whose identity ID is empty, longer than 64 characters, or contain… | unit | T1.2, T3.1 | 5bef74f14e, 5b0c043780 | internal/domain/auth/identity_test.go:40, internal/domain/auth/keyring_test.go:142, internal/domain/auth/keyring_test.go:197, internal/domain/mock/method_test.go:5 |
| AC-008 | FR-002 | Given two entries for the same identity ID with different roles, when the server… | unit | T3.1 | 5b0c043780 | internal/domain/auth/keyring_test.go:179, internal/domain/mock/method_test.go:33 |
| AC-009 | FR-002 | Given any invalid configuration, when startup fails, then neither the error nor … | unit | T3.1, T4.1 | 5b0c043780, b0e12bea2f | internal/config/adminkeys_test.go:119, internal/config/adminkeys_test.go:210, internal/domain/auth/keyring_test.go:64, internal/domain/auth/keyring_test.go:107, internal/domain/auth/keyring_test.go:142, internal/domain/auth/keyring_test.go:166, internal/domain/auth/keyring_test.go:197, internal/domain/mock/path_test.go:17, internal/domain/mock/path_test.go:95 |
| AC-010 | FR-003 | Given a configured key, when a request carries `Authorization: Bearer <key>`, th… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:74, internal/domain/mock/path_test.go:33 |
| AC-011 | FR-003 | Given a request without an `Authorization` header, when it reaches any Admin API… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:105, internal/domain/mock/path_test.go:53 |
| AC-012 | FR-003 | Given a request whose `Authorization` header uses another scheme, has no token, … | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:105, internal/adapters/inbound/httpadmin/auth_test.go:183, internal/domain/mock/path_test.go:62 |
| AC-013 | FR-003 | Given a request with the scheme written as `bearer` or `BEARER`, when it carries… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:74, internal/adapters/inbound/httpadmin/auth_test.go:105, internal/domain/mock/criteria_test.go:50 |
| AC-014 | FR-003 | Given an unauthenticated request to a route that does not exist, when it reaches… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:156, internal/domain/mock/criteria_test.go:50 |
| AC-015 | FR-003 | Given a request with several `Authorization` headers, when it reaches the Admin … | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:105, internal/adapters/inbound/httpadmin/auth_test.go:183, internal/domain/mock/criteria_test.go:72 |
| AC-016 | FR-004 | Given a request with a missing header and another with a wrong key, when both ar… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:105, internal/adapters/inbound/httpadmin/auth_test.go:156, internal/domain/mock/criteria_test.go:94 |
| AC-017 | FR-005 | Given a request with a wrong key, when it is rejected and logged, then neither t… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:105, internal/domain/mock/criteria_test.go:136, internal/domain/mock/criteria_test.go:170 |
| AC-018 | FR-005 | Given a request with a valid key, when it is processed and logged, then the logs… | unit | T5.2 | 2f099a0550 | internal/adapters/inbound/httpadmin/auth_test.go:74, internal/domain/mock/registration_test.go:75 |
| AC-019 | FR-006 | Given a mock owned by `alice`, when the editor `bob` reads it or lists mocks, th… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/registration_test.go:83 |
| AC-020 | FR-007 | Given the editor `bob`, when `bob` creates a valid mock, then the mock is create… | unit | T1.2 | 5bef74f14e | internal/domain/auth/identity_test.go:80, internal/domain/mock/signature_test.go:18 |
| AC-021 | FR-008 | Given an unlocked mock owned by `bob`, when `bob` updates or deletes it, then th… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/registration_test.go:93 |
| AC-022 | FR-008 | Given an unlocked mock owned by `bob`, when the admin `alice` updates or deletes… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/precedence_test.go:34 |
| AC-023 | FR-008 | Given an unlocked mock owned by `bob`, when the editor `carol` updates or delete… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/precedence_test.go:46 |
| AC-024 | FR-008 | Given a mock owned by an identity that is no longer configured, when an admin up… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:105, internal/domain/mock/precedence_test.go:57 |
| AC-025 | FR-009 | Given a locked mock owned by `bob`, when `bob` or the admin `alice` updates or d… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/path_test.go:143, internal/domain/mock/path_test.go:175, internal/domain/mock/precedence_test.go:67 |
| AC-026 | FR-009 | Given a locked mock owned by `bob`, when the editor `carol` updates or deletes i… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/precedence_test.go:78 |
| AC-027 | FR-010 | Given an unlocked mock owned by `bob`, when `bob` locks it, then the mock become… | unit | T1.3, T2.1 | 5bef74f14e, 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/auth/policy_test.go:117, internal/domain/mock/mock_test.go:323, internal/domain/mock/registration_test.go:104 |
| AC-028 | FR-010 | Given a locked mock owned by `bob`, when the admin `alice` unlocks it, then the … | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:117, internal/domain/mock/registration_test.go:104 |
| AC-029 | FR-010 | Given a mock owned by `bob`, when the editor `carol` locks or unlocks it, then t… | unit | T2.1 | 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/mock/registration_test.go:104 |
| AC-030 | FR-010 | Given a mock that is already locked, when its owner locks it again, then the ope… | unit | T1.3, T2.1 | 5bef74f14e, 59e4f20db7 | internal/domain/auth/policy_test.go:56, internal/domain/auth/policy_test.go:117, internal/domain/mock/mock_test.go:375, internal/domain/mock/response_test.go:18 |
| AC-031 | FR-010 | Given a mock with a TTL, when it is locked or unlocked, then its definition, upd… | unit | T1.3 | 5bef74f14e | internal/domain/mock/mock_test.go:323, internal/domain/mock/response_test.go:35 |
| AC-032 | FR-011 | Given a namespace with an unlocked mock of `bob`, a locked mock of `bob` and an … | unit | T2.2 | 59e4f20db7 | internal/domain/auth/bulk_test.go:18, internal/domain/mock/response_test.go:52 |
| AC-033 | FR-011 | Given the same namespace, when the admin `alice` bulk-deletes it, then both unlo… | unit | T2.2 | 59e4f20db7 | internal/domain/auth/bulk_test.go:18, internal/domain/mock/response_test.go:64 |
| AC-034 | FR-011 | Given a bulk deletion in which every selected mock is skipped, when it completes… | unit | T2.2 | 59e4f20db7 | internal/domain/auth/bulk_test.go:60, internal/domain/mock/response_test.go:77 |
| AC-035 | FR-012 | Given an editor who updates another identity's mock, when the update is rejected… | unit | T5.1 | 2f099a0550 | internal/adapters/inbound/httpadmin/errors_test.go:50, internal/domain/mock/response_test.go:96 |
| AC-036 | FR-012 | Given an owner who deletes their own locked mock, when the deletion is rejected,… | unit | T5.1 | 2f099a0550 | internal/adapters/inbound/httpadmin/errors_test.go:66, internal/domain/mock/delay_test.go:10 |
