# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For the next `mock-engine` technical erratum

1. **Reserved prefix in the listing filter.** `ParsePath` now rejects `/_mockserver` paths (mock-engine FR-012, ADR-009), and the Admin listing `path` filter also goes through `ParsePath` (`internal/application/admin/list.go`). So `GET /admin/v1/mocks?path=/_mockserver/...` answers `400 invalid_query` ("is reserved for server endpoints") instead of an empty list. Accepted as is in the G1 review: no mock can have such a path, and the error is more informative. Record it in ADR-009 and add a test for it.

## For a future `data-plane-auth` feature

1. **Optional authentication on mocked endpoints.** The brief (§3.2) lists optional, configurable authentication on the Data Plane to simulate protected APIs. `mock-engine` leaves it out (mock-engine Non-Goals). Decide whether it is set per mock or per namespace, which credentials it checks, and which response it sends when they are missing or wrong. Until then, a header criterion on `Authorization` plus a `401` mock without criteria covers simple cases.

## For `embedded-storage`

1. **Persist logical deletion.** Store `deleted_at`, `deleted_by` and `purge_at` with each mock, so that deleted mocks survive a restart and stay restorable until `purge_at` (admin-api FR-010, FR-018, FR-020).
2. **Physical purge.** The background purge removes expired mocks and deleted mocks whose `purge_at` has passed. Until then, `admin-api` keeps both in memory and only hides them.
3. **Purge must reach the routing index.** `ports.MockIndex.Apply` removes only mocks marked deleted; an expired mock that is purged without being deleted stays indexed (mock-engine Risks). The purge needs a way to drop purged IDs from the index, for example a new `Remove` method on the port.
4. **Rebuild before readiness.** Call `engine.RebuildIndex` after opening the store and before `httpmock.Readiness.Set(true)` (mock-engine ADR-004, ADR-007), so `/_mockserver/readyz` answers `503` until the index is loaded.

## For `mongo-storage`

1. **Write lock ignores cancellation.** `admin.Service` serializes writes with a `sync.Mutex` held from the first read to the save (admin-api ADR-003). A request whose client has gone still waits for the lock. This is harmless with the in-memory repository, but under a networked repository a slow save would queue abandoned requests. Decide on a context-aware lock (for example a one-slot channel with `select` on `ctx.Done()`), together with storage-level uniqueness for several instances.

## For any spec that touches path validation

1. **Dot segments.** A mock path such as `/a/../b` is accepted as static text. Decide whether `.` and `..` segments should be rejected. This needs a new FR/AC, either in a `mock-domain` revision or in a later feature.
2. **Single path error.** `ParsePath` reports only the first path error. Other fields still accumulate, so mock-domain FR-013 holds. Revisit only if users want every path problem listed at once.
