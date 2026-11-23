# BRIEF — Go Mock Server

> Foundational document: the **what** and **why** of the project. Feature-level detail lives in Quipu specs under `specs/<feature>/`; this brief is the source they are derived from.

## 1. Vision

Build a **high-performance mock server in Go**, designed with **Hexagonal Architecture (Ports & Adapters)** and developed with **Spec-Driven Development (SDD)** using **Quipu** (<https://github.com/darkcarard/quipu-sdd>).

It must run smoothly on a **local developer machine** (Phase 1) and as a **Docker container** inside **CI/CD pipelines** for automated integration and resilience testing (Phase 2).

### Primary users
- **Developers** who need a stand-in for an API that is unavailable, unstable or not built yet.
- **CI/CD pipelines and test suites** that register mocks programmatically, run tests against them and tear them down.

### Non-goals (for now)
- Recording/proxying real traffic to generate mocks automatically.
- Stateful scenarios (responses that change based on previous calls).
- A web UI. The Admin API is the only management interface.
- Request verification/journal ("was endpoint X called N times?"). Candidate for a later phase.

---

## 2. Architectural & Non-Functional Goals

- **Decoupling (no monolith):** strict separation between the **Control Plane** (Admin API), the **Data Plane** (mock resolution engine) and persistence, connected only through explicit ports (interfaces).
- **Multi-protocol extensibility:** native **HTTP/REST** support first; the architecture must allow adding **GraphQL** and **gRPC** inbound adapters later without changing domain or application logic.
- **Fast reads:** mock resolution is served from an in-memory index (radix tree), never from the database on the hot path. Target: resolution overhead (excluding configured delay) of p99 < 1 ms at 10k registered mocks. *(Initial target, to be confirmed in the first NFR spec.)*
- **Security by design:** strict access control on mock management to prevent unauthorized creation, overwrite or deletion.
- **Operational simplicity:** a single binary, configured via environment variables (with an optional config file), zero external dependencies in local mode.

---

## 3. Functional Scope — Phase 1 (MVP: local HTTP/REST)

### 3.1. Mock management (Control Plane — Admin API)

All mock definitions are created and managed exclusively through the Admin API.

1. **Dynamic endpoints (path params & templating)**
   - Parameterized routes, e.g. `GET /api/v1/user/{user_id}`.
   - Interpolation of path params, query params and headers into the JSON response body.
   - Interpolated values are **strings by default**. A type filter converts them explicitly; an invalid conversion is a defined error, never a silent guess.

   *Registered template for `/api/v1/user/{user_id}`:*
   ```json
   {
     "user_id": "{{path.user_id | int}}",
     "user_ref": "{{path.user_id}}",
     "user_name": "test_user"
   }
   ```
   *Response to `GET /api/v1/user/123`:*
   ```json
   {
     "user_id": 123,
     "user_ref": "123",
     "user_name": "test_user"
   }
   ```
   Available sources: `path.<name>`, `query.<name>`, `header.<name>`. Filters (initial set): `int`, `float`, `bool`. The exact syntax is finalized in the templating spec. Reading values from the request body is out of the MVP (see §4).

   **Response bodies** are either:
   - **JSON** (templated as above, served as `application/json` unless overridden), or
   - **raw text** with an explicit `Content-Type` (plain text, XML, HTML…), where placeholders are also substituted, always as strings.

   Binary bodies are out of the MVP.

2. **HTTP status code simulation**
   - Each mock declares its response `status_code` (e.g. `200`, `201`, `204`, `400`, `401`, `403`, `404`, `422`, `500`, `503`) and response headers.
   - Several mocks may share a route, distinguished by HTTP method, headers or query parameters.
   - **Match precedence** must be deterministic: static path segments beat parameters; among candidates for the same route, the one with more match criteria wins; an exact tie is rejected at registration (`409 Conflict`).
   - A request that matches no mock returns a configurable default (`404` with a JSON error body that names the method and path).

3. **Latency / timeout injection**
   - Fixed delay (`delay_ms`) or random range (`min_delay_ms`–`max_delay_ms`) before responding, to exercise client timeouts, circuit breakers and retry policies.
   - Delays are capped by a server-wide maximum and are cancelled when the client disconnects.

4. **Namespaces & lifetime (isolation for parallel suites)**
   - Every mock belongs to a **namespace** (`default` if none is given). Namespaces are fully isolated: the same route can exist in several namespaces without conflict.
   - The Data Plane selects the namespace with the `X-Mock-Namespace` request header. If the header is absent, the `default` namespace is used.
   - A mock may declare an optional `ttl_seconds`, capped by a server-wide maximum. Once expired, it stops matching immediately and is purged from storage in the background.

5. **Querying and listing**
   - List mocks with pagination and filters (namespace, path, method, status code, owner, locked).
   - Get, update and delete a mock by ID.
   - Bulk delete by namespace (and optionally by owner), so a CI suite can clean up after itself.

### 3.2. Security & integrity

- **Admin API authentication & authorization**
  - Every Admin API endpoint (including reads) requires authentication.
  - MVP: static API keys configured per environment, each bound to an identity and a role (`admin`, `editor`). JWT support is a later option behind the same port.
  - Tokens are compared in constant time and never logged.
- **Overwrite protection (ownership & locking)**
  - Every mock stores its `owner_id` (the authenticated identity that created it).
  - A `POST` whose signature (namespace + method + normalized path + match criteria) already exists is rejected with `409 Conflict`. Changes go through the explicit update endpoint.
  - Only the owner or an `admin` can update or delete a mock.
  - A mock with `locked: true` cannot be modified or deleted until it is explicitly unlocked by its owner or an `admin`.
- **Input validation & DoS prevention**
  - Strict schema validation in the Admin API: maximum request body size, maximum template size, maximum `delay_ms`.
  - Templates are plain placeholder substitution: no expressions, loops or code execution (prevents SSTI).
- **Data Plane**
  - Optional, configurable authentication on mocked endpoints (to simulate protected APIs).
- **Network isolation**
  - Admin API and Data Plane listen on separate ports (defaults: Admin `:8081`, Mocks `:8080`).
  - In local mode the Admin API binds to `127.0.0.1` by default.
  - Standard security headers on Admin API responses.

### 3.3. Persistence & caching

- **Document storage behind a Repository port**, with two adapters:
  - **Local / lightweight:** an embedded key-value store with JSON serialization (candidates: bbolt, BadgerDB, BuntDB), so the server starts with no external services. Choice recorded as an ADR.
  - **Shared / CI-CD:** MongoDB (or compatible), for persistence shared across test suites.
- **In-memory index**
  - Active mocks are indexed in a radix tree. A write is acknowledged to the client (`201`/`200`) only after it is persisted **and** the index reflects it.
  - The Data Plane never queries disk or network to resolve a request.
  - On startup, the index is rebuilt from the repository before the Data Plane accepts traffic.
- **Multi-instance consistency (Phase 2)**
  - The MVP supports a single instance per storage backend.
  - In Phase 2, several instances may share one MongoDB. Each instance keeps its index in sync by watching **MongoDB change streams**, which requires MongoDB in replica-set mode (a single-node replica set is enough in Docker Compose).
  - If the change stream drops, the instance resumes it from its resume token. If the token can no longer be resumed, the instance rebuilds its index from storage and reports not-ready (`/readyz`) while it does.

---

## 4. Roadmap

- **Phase 1 — MVP:** core domain, secure Admin API, namespaces and TTL, HTTP/REST engine (path params, templating, JSON and text bodies, status codes, delays), embedded persistence + in-memory index, local execution, `/healthz` and `/readyz`.
- **Phase 2 — CI/CD & containers:** multi-stage Dockerfile (minimal distroless/alpine image), Docker Compose with MongoDB (single-node replica set), optional declarative seed file loaded from a volume at startup, multi-instance index sync via change streams.
- **Later (unscheduled):** request-body template sources (`body.<dotted.path>`, JSON bodies only, size-capped), binary (base64) response bodies, request journal/verification.
- **Phase 3 — Multi-protocol:** **GraphQL** inbound adapter (matching by operation name/query/variables) and **gRPC** inbound adapter (dynamic services from reflection or `.pb` descriptor sets).

---

## 5. Development Methodology (Quipu SDD)

Development follows the Quipu SDD workflow strictly:

1. **Specify** → **Plan** → **Implement** → **Validate**, with a human approval gate after each spec, the plan and every task group.
2. No feature is implemented without approved specs in `specs/<feature>/` (`functional.md`, `technical.md`, `plan.md`).
3. Functional specs define requirements (`FR-###`, `NFR-###`) with verifiable acceptance criteria (`AC-###`, Given/When/Then), including edge cases and security rules. Technical specs record design decisions as `ADR-###`.
4. Every acceptance criterion maps to at least one automated test.

### Suggested initial feature breakdown
Each feature small enough for a 3–8 group plan:
1. `mock-domain` — mock definition model, namespaces, TTL, signature, match precedence, validation rules.
2. `admin-auth` — API keys, roles, ownership, locking.
3. `admin-api` — CRUD, listing, filters, bulk delete by namespace.
4. `response-templating` — placeholder syntax, sources, type filters, JSON and text bodies.
5. `mock-engine` — routing index, namespace selection, matching, delays, TTL expiry, default 404.
6. `embedded-storage` — repository adapter, startup index rebuild, background purge of expired mocks.

---

## 6. Decisions Log

Product decisions taken at brief level. Technical choices go into each feature's `technical.md` as ADRs.

| Date | Topic | Decision |
|---|---|---|
| 2026-11-18 | Multi-instance consistency | MVP is single-instance. Phase 2 syncs indexes via MongoDB change streams (replica set required). |
| 2026-11-18 | Suite isolation | Namespaces (selected via `X-Mock-Namespace`, default `default`) plus optional `ttl_seconds`. |
| 2026-11-18 | Response bodies | MVP supports templated JSON and raw text with an explicit `Content-Type`. Binary bodies are deferred. |
| 2026-11-18 | Template sources | MVP supports path, query and header only. Request-body sources are deferred. |

## 7. Open Questions

None.
