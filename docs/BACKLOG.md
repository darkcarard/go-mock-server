# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For the CI pipeline (Phase 2, `deployments/`)

1. **Fuzz targets run only their seed corpus.** `go test` runs a fuzz target on its seeds alone, so the input counts that response-templating NFR-003 and template-defaults NFR-002 state (10,000 generated inputs) are only checked when someone runs `-fuzz` by hand. The targets are `FuzzAppendJSONString`, `FuzzRenderJSON` and `FuzzRenderDefault` in `internal/domain/template`. Add a CI step that runs each target with `-fuzztime 10000x`, one target per invocation, as `go test -fuzz` requires, and decide whether new interesting inputs it finds are committed to `testdata/fuzz`.

## For `mongo-storage`

1. **Write lock ignores cancellation.** `admin.Service` serializes writes with a `sync.Mutex` held from the first read to the save (admin-api ADR-003). A request whose client has gone still waits for the lock. This is harmless with the in-memory repository, but under a networked repository a slow save would queue abandoned requests. Decide on a context-aware lock (for example a one-slot channel with `select` on `ctx.Done()`), together with storage-level uniqueness for several instances.
