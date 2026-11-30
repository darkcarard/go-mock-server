# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For the next `mock-engine` technical erratum

1. **Reserved prefix in the listing filter.** `ParsePath` now rejects `/_mockserver` paths (mock-engine FR-012, ADR-009), and the Admin listing `path` filter also goes through `ParsePath` (`internal/application/admin/list.go`). So `GET /admin/v1/mocks?path=/_mockserver/...` answers `400 invalid_query` ("is reserved for server endpoints") instead of an empty list. Accepted as is in the G1 review: no mock can have such a path, and the error is more informative. Record it in ADR-009 and add a test for it.
2. **Aborted responses and the `server_shutdown` outcome.** Since the G6 revision, when `Resolve` or `Wait` fails the handler logs the request and then aborts it with `panic(http.ErrAbortHandler)`, so a client that is still connected never gets an implicit empty `200` when the server cancels pending delays (AC-006, AC-038). The log tells the cause apart: `server_shutdown` when the request context was cancelled with the cause `httpmock.ErrServerShutdown`, `client_gone` otherwise (AC-056). The technical spec still says the outcome is always `client_gone` (Error Handling) and ADR-007 does not mention the abort or the cause. Record both there. Also record that `cmd/mockserver` must cancel the servers' `BaseContext` with `context.WithCancelCause(..., httpmock.ErrServerShutdown)`. G8 does not do this, so until the erratum a shutdown is logged as `client_gone`, though the connection is still aborted. Make that wiring change and add an integration test asserting the `server_shutdown` outcome.
3. **`RenderHeaders` and `ErrNotStatic` in the domain.** G6 added `mock.Response.RenderHeaders` (renders only the headers of a static-body response, within the same size budget as `Render`) and `mock.ErrNotStatic` (returned when it is called on a templated body), so static bodies are served without a copy (FR-007, NFR-001). Step 9 of the technical spec mentions only `StaticBody()`. Record the method and the error there.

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
