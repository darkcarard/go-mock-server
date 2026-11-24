# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For `admin-api`

These are what `admin-auth` (merged 2026-11-24) hands over to `admin-api`.

1. **Process wiring and startup failure.** Create `cmd/mockserver`. It calls `config.LoadAdminKeys(os.LookupEnv, os.ReadFile)` and then `auth.NewKeyring`, and exits with a non-zero code if either returns an error. This is how admin-auth FR-002 ("refuse to start") becomes observable (admin-auth ADR-006). It needs an integration test.
2. **Layout in CLAUDE.md.** Add `internal/config` (introduced by `admin-auth`) to the architecture layout in `CLAUDE.md`.
3. **Authenticate the whole Admin mux.** Wrap the entire Admin mux with `httpadmin.RequireAuth`, including its not-found handler (admin-auth AC-014). Use cases take `auth.Identity` as an explicit parameter; handlers read it with `httpadmin.IdentityFrom` (admin-auth ADR-007).
4. **Authorize every mutation.** Every update, delete, lock and unlock endpoint calls `auth.Authorize` and has tests for `403` and `423`. Lock changes persist `m.WithLocked(...)`. Bulk delete uses `auth.PartitionDeletion` and reports the skipped mocks with their reasons.
5. **Empty lists in JSON.** `PartitionDeletion` returns nil slices when nothing is deletable or skipped. The DTOs must render them as `[]`, not `null`.
6. **Error body and headers.** Reuse `httpadmin.WriteError` and the body `{"error":{"code","message","mock_id"}}` (admin-auth ADR-005), adding mappings for the `admin-api` errors before the `500` fallback. Add the standard security headers to Admin responses (brief §3.2).

## For `mock-engine`

1. **Header adapter contract.** `RequestAttributes.FirstHeader` expects a name that is already lower-cased, and `Criteria.Satisfied` compares values verbatim, with no whitespace trimming. Write this contract into the Data Plane HTTP adapter spec.
2. **No-copy body accessor.** `Response.Body()` returns a copy on every call (mock-domain ADR-003). On the hot path that copies up to `MaxTemplateBytes` per request. Decide on a no-copy accessor, for example storing the body internally as a string.

## For any spec that touches path validation

1. **Dot segments.** A mock path such as `/a/../b` is accepted as static text. Decide whether `.` and `..` segments should be rejected. This needs a new FR/AC, either in a `mock-domain` revision or in a later feature.
2. **Single path error.** `ParsePath` reports only the first path error. Other fields still accumulate, so mock-domain FR-013 holds. Revisit only if users want every path problem listed at once.
