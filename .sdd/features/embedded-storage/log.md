# Journal: embedded-storage

<!-- Generated from journal.jsonl. Do not edit. -->

| # | Time (UTC) | Actor | Phase | Action | Status | IDs | Detail |
|---|---|---|---|---|---|---|---|
| 1 | 2026-11-30T15:08:08Z | agent:claude-code | functional-drafting | spec.create | info |  | created specs/embedded-storage/functional.md from template ("Embedded Storage") |
| 2 | 2026-11-30T15:17:01Z | user:1944688+darkcarard@users.noreply.github.com | functional-drafting | spec.approve | started | functional |  |
| 3 | 2026-11-30T15:17:01Z | user:1944688+darkcarard@users.noreply.github.com | functional-approved | spec.approve | completed (#2) | functional, FR-001, AC-001, AC-002, AC-003, AC-004, AC-005, AC-006, FR-002, AC-007, AC-008, AC-009, FR-003, AC-010, AC-011, FR-004, AC-012, AC-013, FR-005, AC-014, AC-015, FR-006, AC-016, AC-017, FR-007, AC-018, AC-019, AC-020, FR-008, AC-021, AC-022, AC-023, AC-024, FR-009, AC-025, NFR-001, NFR-002, NFR-003, NFR-004 | functional.md approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 4 | 2026-11-30T17:42:36Z | agent:claude-code | technical-drafting | spec.create | info |  | created specs/embedded-storage/technical.md from template ("Embedded Storage") |
| 5 | 2026-11-30T17:45:52Z | user:1944688+darkcarard@users.noreply.github.com | technical-drafting | spec.approve | started | technical |  |
| 6 | 2026-11-30T17:45:52Z | user:1944688+darkcarard@users.noreply.github.com | technical-approved | spec.approve | completed (#5) | technical, ADR-001, ADR-002, ADR-003, ADR-004, ADR-005, ADR-006, ADR-007, ADR-008, ADR-009 | technical.md approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 7 | 2026-11-30T17:47:11Z | agent:claude-code | plan-drafting | plan.create | info |  | created specs/embedded-storage/plan.md from template ("Embedded Storage") |
| 8 | 2026-11-30T17:48:18Z | user:1944688+darkcarard@users.noreply.github.com | plan-drafting | plan.approve | started | plan |  |
| 9 | 2026-11-30T17:48:18Z | user:1944688+darkcarard@users.noreply.github.com | plan-approved | plan.approve | completed (#8) | plan | plan.md approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 10 | 2026-11-30T17:48:38Z | user:1944688+darkcarard@users.noreply.github.com | implementing | implement.start | info |  | worktree .sdd/worktrees/embedded-storage on branch sdd/embedded-storage |
| 11 | 2026-11-30T17:48:38Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.start | info | G1 | Snapshot API and purge rule |
| 12 | 2026-11-30T17:48:45Z | agent:claude-code | implementing | task.start | info | T1.1 |  |
| 13 | 2026-11-30T17:50:25Z | agent:claude-code | implementing | task.verify | started | T1.1 |  |
| 14 | 2026-11-30T17:50:25Z | agent:claude-code | implementing | task.verify | completed (#13) | T1.1, FR-001, FR-006, AC-001, AC-004 | checkpoint daaa0b0188 |
| 15 | 2026-11-30T17:50:25Z | agent:claude-code | implementing | task.start | info | T1.2 |  |
| 16 | 2026-11-30T17:50:37Z | agent:claude-code | implementing | task.verify | started | T1.2 |  |
| 17 | 2026-11-30T17:50:38Z | agent:claude-code | implementing | task.verify | completed (#16) | T1.2, FR-008 | checkpoint 1f7f5bbe0a |
| 18 | 2026-11-30T17:50:39Z | agent:claude-code | implementing | group.verify | started | G1 |  |
| 19 | 2026-11-30T17:50:47Z | agent:claude-code | implementing | group.verify | completed (#18) | G1, FR-001, FR-006, FR-008, AC-001, AC-004 | passed |
| 20 | 2026-11-30T17:50:47Z | agent:claude-code | implementing | group.committed | info | G1, T1.1, T1.2 | bfa6a30117 feat(embedded-storage): G1 Snapshot API and purge rule |
| 21 | 2026-11-30T18:08:16Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.revise | info | G1 | snapshot.go:121: drop the TTL range check from checkSnapshotState and let build report an out-of-range TTL as a *ValidationError (cap unlimited.MaxTTLSeconds at the largest representable TTL). snapshot_test.go: make the above-limits test exceed every limit (delay, TTL, body size, criteria count, response header count). snapshot.go:30: build the unlimited Limits in a function instead of a package-level var. Rename the Purgeable test to TestMock_Purgeable_... |
| 22 | 2026-11-30T18:10:16Z | agent:claude-code | implementing | group.verify | started | G1 |  |
| 23 | 2026-11-30T18:10:24Z | agent:claude-code | implementing | group.verify | completed (#22) | G1, FR-001, FR-006, FR-008, AC-001, AC-004 | passed |
| 24 | 2026-11-30T18:10:24Z | agent:claude-code | implementing | group.committed | info | G1, T1.1, T1.2 | c0993b28f0 feat(embedded-storage): G1 Snapshot API and purge rule |
| 25 | 2026-11-30T18:11:30Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.approved | info | G1 | c0993b28f0 approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 26 | 2026-11-30T18:12:58Z | agent:claude-code | implementing | group.start | info | G2 | Port additions and their in-memory implementations |
| 27 | 2026-11-30T18:12:58Z | agent:claude-code | implementing | task.start | info | T2.1 |  |
| 28 | 2026-11-30T18:13:24Z | agent:claude-code | implementing | task.verify | started | T2.1 |  |
| 29 | 2026-11-30T18:13:24Z | agent:claude-code | implementing | task.verify | completed (#28) | T2.1, FR-008 | checkpoint c52f79c24e |
| 30 | 2026-11-30T18:13:24Z | agent:claude-code | implementing | task.start | info | T2.2 |  |
| 31 | 2026-11-30T18:13:49Z | agent:claude-code | implementing | task.verify | started | T2.2 |  |
| 32 | 2026-11-30T18:13:49Z | agent:claude-code | implementing | task.verify | completed (#31) | T2.2, FR-008, AC-021, AC-022 | checkpoint 38ffcd2b1f |
| 33 | 2026-11-30T18:13:49Z | agent:claude-code | implementing | task.start | info | T2.3 |  |
| 34 | 2026-11-30T18:14:19Z | agent:claude-code | implementing | task.verify | started | T2.3 |  |
| 35 | 2026-11-30T18:14:20Z | agent:claude-code | implementing | task.verify | completed (#34) | T2.3, FR-008, NFR-003 | checkpoint b92313bc9e |
| 36 | 2026-11-30T18:14:20Z | agent:claude-code | implementing | task.start | info | T2.4 |  |
| 37 | 2026-11-30T18:14:52Z | agent:claude-code | implementing | task.verify | started | T2.4 |  |
| 38 | 2026-11-30T18:14:52Z | agent:claude-code | implementing | task.verify | completed (#37) | T2.4, FR-008 | checkpoint e4e595795b |
| 39 | 2026-11-30T18:14:52Z | agent:claude-code | implementing | group.verify | started | G2 |  |
| 40 | 2026-11-30T18:14:58Z | agent:claude-code | implementing | group.verify | completed (#39) | G2, FR-008, NFR-003, AC-021, AC-022 | passed |
| 41 | 2026-11-30T18:14:58Z | agent:claude-code | implementing | group.committed | info | G2, T2.1, T2.2, T2.3, T2.4 | 346f34d826 feat(embedded-storage): G2 Port additions and their in-memory implementations |
| 42 | 2026-11-30T18:21:12Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.revise | info | G2 | admin/fakes_test.go: make fakeRepo.Purge reject limit <= 0 like the port contract, and reuse one position comparator for List and Purge. ports/index.go:9: fix the doc comment grammar (never blocks). |
| 43 | 2026-11-30T20:09:33Z | agent:claude-code | implementing | group.verify | started | G2 |  |
| 44 | 2026-11-30T20:09:34Z | agent:claude-code | implementing | group.verify | completed (#43) | G2, FR-008, NFR-003, AC-021, AC-022 | passed |
| 45 | 2026-11-30T20:09:34Z | agent:claude-code | implementing | group.committed | info | G2, T2.1, T2.2, T2.3, T2.4 | 9232c428ed feat(embedded-storage): G2 Port additions and their in-memory implementations |
| 46 | 2026-11-30T20:13:35Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.approved | info | G2 | 9232c428ed approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 47 | 2026-11-30T20:22:17Z | agent:claude-code | implementing | group.start | info | G3 | Purge use case |
| 48 | 2026-11-30T20:22:17Z | agent:claude-code | implementing | task.start | info | T3.1 |  |
| 49 | 2026-11-30T20:23:42Z | agent:claude-code | implementing | task.verify | started | T3.1 |  |
| 50 | 2026-11-30T20:23:42Z | agent:claude-code | implementing | task.verify | completed (#49) | T3.1, FR-008, AC-021, AC-022, NFR-003 | checkpoint c3105f79bc |
| 51 | 2026-11-30T20:23:42Z | agent:claude-code | implementing | task.start | info | T3.2 |  |
| 52 | 2026-11-30T20:23:56Z | agent:claude-code | implementing | task.verify | started | T3.2 |  |
| 53 | 2026-11-30T20:23:57Z | agent:claude-code | implementing | task.verify | completed (#52) | T3.2, FR-002, AC-009 | checkpoint a35d55acbd |
| 54 | 2026-11-30T20:23:57Z | agent:claude-code | implementing | group.verify | started | G3 |  |
| 55 | 2026-11-30T20:24:04Z | agent:claude-code | implementing | group.verify | completed (#54) | G3, FR-002, FR-008, NFR-003, AC-009, AC-021, AC-022 | passed |
| 56 | 2026-11-30T20:24:04Z | agent:claude-code | implementing | group.committed | info | G3, T3.1, T3.2 | 5185c0cd0c feat(embedded-storage): G3 Purge use case |
| 57 | 2026-11-30T20:26:34Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.revise | info | G3 | purge_test.go: make the concurrent restore/purge test prove serialization: wrap the fake repository so Purge asserts s.mu.TryLock() fails while a batch runs, and make the cancellation test use a repository that ignores ctx so it shows Service.Purge checks ctx.Err() itself. |
| 58 | 2026-11-30T20:28:37Z | agent:claude-code | implementing | group.verify | started | G3 |  |
| 59 | 2026-11-30T20:28:39Z | agent:claude-code | implementing | group.verify | completed (#58) | G3, FR-002, FR-008, NFR-003, AC-009, AC-021, AC-022 | passed |
| 60 | 2026-11-30T20:28:39Z | agent:claude-code | implementing | group.committed | info | G3, T3.1, T3.2 | 620f198bec feat(embedded-storage): G3 Purge use case |
| 61 | 2026-11-30T20:30:27Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.approved | info | G3 | 620f198bec approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 62 | 2026-11-30T20:31:28Z | agent:claude-code | implementing | group.start | info | G4 | Embedded repository |
| 63 | 2026-11-30T20:31:28Z | agent:claude-code | implementing | task.start | info | T4.1 |  |
| 64 | 2026-11-30T20:33:14Z | agent:claude-code | implementing | task.verify | started | T4.1 |  |
| 65 | 2026-11-30T20:33:14Z | agent:claude-code | implementing | task.verify | completed (#64) | T4.1, FR-001, FR-006, AC-001, AC-002, AC-004 | checkpoint a99909365e |
| 66 | 2026-11-30T20:33:14Z | agent:claude-code | implementing | task.start | info | T4.2 |  |
| 67 | 2026-11-30T20:35:19Z | agent:claude-code | implementing | task.verify | started | T4.2 |  |
| 68 | 2026-11-30T20:35:20Z | agent:claude-code | implementing | task.verify | completed (#67) | T4.2, FR-003, FR-005, FR-006, AC-011, AC-014, AC-016, AC-017 | checkpoint f5829ba618; undeclared files: go.mod, go.sum |
| 69 | 2026-11-30T20:35:20Z | agent:claude-code | implementing | task.start | info | T4.3 |  |
| 70 | 2026-11-30T20:36:57Z | agent:claude-code | implementing | task.verify | started | T4.3 |  |
| 71 | 2026-11-30T20:36:58Z | agent:claude-code | implementing | task.verify | completed (#70) | T4.3, FR-001, FR-002, AC-001, AC-002, AC-003, AC-004, AC-005, AC-008, AC-009, NFR-001 | checkpoint 77b5b6e75d; undeclared files: internal/adapters/outbound/storage/embedded/open.go |
| 72 | 2026-11-30T20:36:58Z | agent:claude-code | implementing | task.start | info | T4.4 |  |
| 73 | 2026-11-30T20:38:23Z | agent:claude-code | implementing | task.verify | started | T4.4 |  |
| 74 | 2026-11-30T20:38:23Z | agent:claude-code | implementing | task.verify | completed (#73) | T4.4, FR-008, AC-021, NFR-004 | checkpoint 58602484f0 |
| 75 | 2026-11-30T20:38:24Z | agent:claude-code | implementing | group.verify | started | G4 |  |
| 76 | 2026-11-30T20:38:33Z | agent:claude-code | implementing | group.verify | completed (#75) | G4, FR-001, FR-002, FR-003, FR-005, FR-006, FR-008, NFR-001, NFR-004, AC-001, AC-002, AC-003, AC-004, AC-005, AC-008, AC-009, AC-011, AC-014, AC-016, AC-017, AC-021 | passed |
| 77 | 2026-11-30T20:38:33Z | agent:claude-code | implementing | group.committed | info | G4, T4.1, T4.2, T4.3, T4.4 | 5762d5b4e4 feat(embedded-storage): G4 Embedded repository |
| 78 | 2026-11-30T20:45:53Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.revise | info | G4 | repository.go: make Purge remove from the cache exactly the IDs it deleted from the file (add an unexported-use Delete(ids) to memory.Repository if needed) instead of letting the cache reselect and comparing counts; drop the duplicated selection/sort where possible. purge_test.go: keep the NFR-004 test but make it cheaper under -race. When a bbolt file does not have bucket use it as new |
| 79 | 2026-11-30T20:48:22Z | agent:claude-code | implementing | group.verify | started | G4 |  |
| 80 | 2026-11-30T20:48:28Z | agent:claude-code | implementing | group.verify | completed (#79) | G4, FR-001, FR-002, FR-003, FR-005, FR-006, FR-008, NFR-001, NFR-004, AC-001, AC-002, AC-003, AC-004, AC-005, AC-008, AC-009, AC-011, AC-014, AC-016, AC-017, AC-021 | passed |
| 81 | 2026-11-30T20:48:28Z | agent:claude-code | implementing | group.committed | info | G4, T4.1, T4.2, T4.3, T4.4 | 1905f2a79b feat(embedded-storage): G4 Embedded repository |
| 82 | 2026-11-30T20:50:00Z | user:1944688+darkcarard@users.noreply.github.com | implementing | group.approved | info | G4 | 1905f2a79b approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 83 | 2026-11-30T20:52:03Z | user:1944688+darkcarard@users.noreply.github.com | technical-drafting | spec.approve | started | technical |  |
| 84 | 2026-11-30T20:52:03Z | user:1944688+darkcarard@users.noreply.github.com | plan-drafting | spec.approve | completed (#83) | technical, ADR-001, ADR-002, ADR-003, ADR-004, ADR-005, ADR-006, ADR-007, ADR-008, ADR-009 | technical.md approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
| 85 | 2026-11-30T20:52:35Z | user:1944688+darkcarard@users.noreply.github.com | plan-drafting | plan.approve | started | plan |  |
| 86 | 2026-11-30T20:52:35Z | user:1944688+darkcarard@users.noreply.github.com | implementing | plan.approve | completed (#85) | plan | plan.md approved by darkcarard <1944688+darkcarard@users.noreply.github.com> |
