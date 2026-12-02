# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For a `mock-engine` spec-only amendment: stale authentication Non-Goal

1. **Authentication is no longer deferred.** mock-engine's first Non-Goal still says authentication on mocked endpoints is deferred to a later feature, but `data-plane-auth` delivers it. Reword the Non-Goal to point at `data-plane-auth`, as response-templating amendment A1 did for `template-defaults`. A feature has one open amendment at a time, so open it after mock-engine amendment A1 (namespace prefix) is merged.

## For the CI pipeline (Phase 2, `deployments/`)

1. **Fuzz targets run only their seed corpus.** `go test` runs a fuzz target on its seeds alone, so the input counts that response-templating NFR-003 and template-defaults NFR-002 state (10,000 generated inputs) are only checked when someone runs `-fuzz` by hand. The targets are `FuzzAppendJSONString`, `FuzzRenderJSON` and `FuzzRenderDefault` in `internal/domain/template`. Add a CI step that runs each target with `-fuzztime 10000x`, one target per invocation, as `go test -fuzz` requires, and decide whether new interesting inputs it finds are committed to `testdata/fuzz`.

## For `mongo-storage`

1. **Write lock ignores cancellation.** `admin.Service` serializes writes with a `sync.Mutex` held from the first read to the save (admin-api ADR-003). A request whose client has gone still waits for the lock. This is harmless with the in-memory repository, but under a networked repository a slow save would queue abandoned requests. Decide on a context-aware lock (for example a one-slot channel with `select` on `ctx.Done()`), together with storage-level uniqueness for several instances.

## For a `mock-domain` amendment: path validation

Both items change mock-domain path rules, so specify them as an amendment of `mock-domain` once Quipu supports amending a validated feature.

1. **Dot segments.** A mock path such as `/a/../b` is accepted as static text. Decide whether `.` and `..` segments should be rejected. This needs a new FR/AC, either in a `mock-domain` revision or in a later feature.
2. **Single path error.** `ParsePath` reports only the first path error. Other fields still accumulate, so mock-domain FR-013 holds. Revisit only if users want every path problem listed at once.
