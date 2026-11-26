# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For `mock-engine`

1. **Header adapter contract.** `RequestAttributes.FirstHeader` and `template.Values.FirstHeader` expect a name that is already lower-cased, and `Criteria.Satisfied` and template rendering use values verbatim, with no whitespace trimming. Write this contract into the Data Plane HTTP adapter spec.
2. **Deleted mocks never match.** `admin-api` deletes logically (admin-api FR-010, FR-020). The Data Plane must treat a deleted mock, within or after its retention period, exactly like an absent one (admin-api constraints).
3. **Render failures and the rendered-size limit.** Decide the HTTP status and error body for a `template.RenderError` (`errors.Is(err, template.ErrRenderFailed)`), and pass `config.Server.MaxRenderedBytes` to `mock.Response.Render` (response-templating FR-007, FR-011). Serve `mock.Response.StaticBody()` without copying when the body has no placeholders (response-templating NFR-002), and take the `Content-Type` from `Rendered.Headers`, not from `Response.ContentType()`, which keeps the declared value and may hold placeholders.
4. **First value of a repeated parameter.** response-templating AC-004 (and mock-domain AC-016) expect the first value of a repeated query parameter or header. Only the Data Plane `Values` adapter can show it: test `?tag=a&tag=b` rendering `a`, and the same for a repeated header, against the real adapter.

## For `embedded-storage`

1. **Persist logical deletion.** Store `deleted_at`, `deleted_by` and `purge_at` with each mock, so that deleted mocks survive a restart and stay restorable until `purge_at` (admin-api FR-010, FR-018, FR-020).
2. **Physical purge.** The background purge removes expired mocks and deleted mocks whose `purge_at` has passed. Until then, `admin-api` keeps both in memory and only hides them.

## For `mongo-storage`

1. **Write lock ignores cancellation.** `admin.Service` serializes writes with a `sync.Mutex` held from the first read to the save (admin-api ADR-003). A request whose client has gone still waits for the lock. This is harmless with the in-memory repository, but under a networked repository a slow save would queue abandoned requests. Decide on a context-aware lock (for example a one-slot channel with `select` on `ctx.Done()`), together with storage-level uniqueness for several instances.

## For any spec that touches path validation

1. **Dot segments.** A mock path such as `/a/../b` is accepted as static text. Decide whether `.` and `..` segments should be rejected. This needs a new FR/AC, either in a `mock-domain` revision or in a later feature.
2. **Single path error.** `ParsePath` reports only the first path error. Other fields still accumulate, so mock-domain FR-013 holds. Revisit only if users want every path problem listed at once.
