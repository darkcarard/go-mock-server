# Backlog

Deferred decisions and follow-ups found while building features. They are not requirements yet: each one becomes an `FR`/`AC` only when it is written into an approved spec. When you draft the spec named under **Raise in**, review these items with the user first. Once an item is specified or dropped, remove it from this file.

## For a future `data-plane-auth` feature

1. **Optional authentication on mocked endpoints.** The brief (§3.2) lists optional, configurable authentication on the Data Plane to simulate protected APIs. `mock-engine` leaves it out (mock-engine Non-Goals). Decide whether it is set per mock or per namespace, which credentials it checks, and which response it sends when they are missing or wrong. Until then, a header criterion on `Authorization` plus a `401` mock without criteria covers simple cases.

## For a `response-templating` revision

1. **Default values for missing placeholders.** A `query` or `header` placeholder whose value the request does not carry fails the response with `500 render_failed` (response-templating FR-007, mock-engine AC-033). Default values are an explicit Non-Goal of response-templating. As a result, a mock that echoes an optional value, such as `{{header.X-Request-Id}}`, forces the client under test to always send it, even when production clients do not. Decide on a literal default, for example `{{header.X-Request-Id | default:"none"}}`, that keeps plain substitution (no expressions), how it combines with the type filters (`| int`, `| float`, `| bool`), and whether the default is validated at registration. This lifts a Non-Goal, so it needs a revision of the approved spec.

## For a future namespace-selection feature

1. **Select a namespace without a request header.** The Data Plane picks the namespace only from `X-Mock-Namespace` (mock-engine FR-003). A suite that needs its own namespace must change its client to send that header, which production clients do not, so the mock is not transparent to the code under test. Options that only change the client's base URL: one Data Plane listener per namespace, or a path prefix such as `/ns/<namespace>/...` stripped before matching. Decide which one, how it combines with the header, and how it interacts with the reserved `/_mockserver` prefix and the no-match response.

## For `mongo-storage`

1. **Write lock ignores cancellation.** `admin.Service` serializes writes with a `sync.Mutex` held from the first read to the save (admin-api ADR-003). A request whose client has gone still waits for the lock. This is harmless with the in-memory repository, but under a networked repository a slow save would queue abandoned requests. Decide on a context-aware lock (for example a one-slot channel with `select` on `ctx.Done()`), together with storage-level uniqueness for several instances.

## For any spec that touches path validation

1. **Dot segments.** A mock path such as `/a/../b` is accepted as static text. Decide whether `.` and `..` segments should be rejected. This needs a new FR/AC, either in a `mock-domain` revision or in a later feature.
2. **Single path error.** `ParsePath` reports only the first path error. Other fields still accumulate, so mock-domain FR-013 holds. Revisit only if users want every path problem listed at once.
