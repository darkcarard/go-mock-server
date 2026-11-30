# CLAUDE.md

Mandatory rules for AI agents working in this repository. Project vision, scope and roadmap live in `docs/BRIEF.md`; read it before proposing a new feature.

## Project

- **Go Mock Server:** an extensible mock server. HTTP/REST first, GraphQL and gRPC later. It has a secure Admin API, latency injection, response templating, and document storage behind an in-memory routing index.
- **Language:** idiomatic Go, using the version pinned in `go.mod`.
- **Methodology:** Quipu SDD (<https://github.com/darkcarard/quipu-sdd>), driven by the `sdd` CLI and the `/sdd-*` skills.

## Commands

```sh
gofmt -l .                      # must print nothing
go vet ./...
go test -race ./...
go test -race -tags=integration ./...   # integration tests
go build ./...
sdd status                      # current feature, phase and next step
```

Run `gofmt`, `go vet` and `go test -race` after every code change, and before declaring any task done.

## Workflow (Quipu SDD)

- **Spec first.** Do not write or change production code in `cmd/` or `internal/` unless an approved spec for it exists in `specs/<feature>/` (`functional.md`, `technical.md`, `plan.md`). If the user asks for a feature with no spec, draft the spec first with `/sdd-spec`.
- **Backlog.** Before drafting any spec, read `docs/BACKLOG.md` and raise with the user the items listed for that feature. Record newly deferred follow-ups there, not in agent memory, and remove an item once it is specified or dropped.
- **Approvals belong to the user.** Never run `sdd spec approve`, `sdd plan approve`, `sdd approve` or `sdd merge`. Tell the user which command to run.
- **Work one task at a time** inside the feature's worktree (`.sdd/worktrees/<feature>`). Stay within the files the plan lists for that task.
- **Traceability.** Every use case and test maps to an `FR-###`/`AC-###` of the active spec. Reference the IDs in test names or comments where helpful.
- **Spec drift.** If the implementation needs something the spec does not cover, or the spec contradicts it, stop and tell the user. Do not silently diverge.

## Architecture

Hexagonal (Ports & Adapters), with a strict split between the **Control Plane** (Admin API) and the **Data Plane** (mock resolution).

```text
cmd/mockserver/              # entrypoint: config, dependency wiring, starts both listeners
internal/
  domain/                    # entities, value objects, domain errors, business rules
    mock/                    # MockDefinition, MatchRules, ResponseSpec, Signature, lock policy
    auth/                    # Identity, Role, ownership rules
    template/                # response templates: compile at registration, render per request (no port; response-templating ADR-001)
  application/               # use cases (driving ports) and orchestration
    admin/                   # Admin use cases: create, get, update, delete, lock, restore, list, bulk delete
    engine/                  # Data Plane use cases: Resolve, Render, DelayFor, Wait, RebuildIndex
  ports/                     # driven ports: MockRepository, MockIndex, Clock, Sleeper, Random
  config/                    # environment configuration: API keys, listener, limits, retention
  adapters/
    inbound/
      httpadmin/             # Admin REST handlers, auth middleware, DTOs
      httpmock/              # Data Plane HTTP handler
      graphql/               # Phase 3
      grpc/                  # Phase 3
    outbound/
      storage/memory/        # volatile repository (MOCKSERVER_STORAGE=memory) and the embedded store's cache
      storage/embedded/      # bbolt repository in MOCKSERVER_DATA_DIR (default mode; embedded-storage ADR-001)
      storage/mongo/         # MongoDB repository (shared / CI mode)
      clock/                 # system Clock, Sleeper (timer + ctx) and Random
      index/                 # in-memory routing index: copy-on-write segment tries (mock-engine ADR-002)
specs/                       # Quipu specs (managed by sdd)
.sdd/                        # Quipu state, templates, profiles
deployments/                 # Dockerfile, docker-compose.yml (Phase 2)
docs/BRIEF.md
docs/BACKLOG.md              # deferred follow-ups, read before drafting a spec
CLAUDE.md
```

**Dependency rule:** `adapters` → `application` → `domain`. `ports` may depend on `domain` only. Nothing in `domain`, `application` or `ports` imports an adapter, a transport package (`net/http`, gRPC, GraphQL) or a database driver. These three packages use the standard library only.

## Go rules

- **Errors:** define typed domain errors (`ErrMockNotFound`, `ErrMockAlreadyExists`, `ErrMockLocked`, `ErrForbidden`, `ErrUnauthenticated`, `ErrInvalidMock`). Map them to HTTP status codes only in inbound adapters. Wrap with `%w`, inspect with `errors.Is`/`errors.As`.
- **Context:** every use case and port method takes `context.Context` as its first argument and honors cancellation.
- **Concurrency:** the routing index is read by many concurrent requests while the Control Plane writes to it. Prefer an immutable tree swapped atomically (`atomic.Pointer[T]`) so reads are lock-free. Fall back to `sync.RWMutex` only if a spec ADR justifies it.
- **Time and randomness:** inject them (via `Clock` and a random source) so delays and random ranges are testable without real sleeps.
- **Dependencies:** prefer the standard library. Adding a third-party module requires an ADR in the feature's `technical.md`.
- **Logging:** use `log/slog` with structured fields. Never log tokens, `Authorization` headers or full request bodies.

## Security rules (non-negotiable)

- **Every Admin API endpoint is authenticated**, reads included. Compare tokens with `crypto/subtle.ConstantTimeCompare`.
- **Ownership:** `owner_id` comes from the authenticated identity, never from the request body. Only the owner or an `admin` can update or delete a mock.
- **Duplicates:** a `POST` whose signature (namespace + method + normalized path + match criteria) already exists returns `409 Conflict`. Updates go only through the explicit update endpoint.
- **Locking:** a mock with `locked: true` cannot be updated or deleted until its owner or an `admin` explicitly unlocks it.
- **DoS limits:** enforce configurable maximums on `delay_ms`, Admin request body size (`http.MaxBytesReader`) and template size. Implement delays with `select` on `ctx.Done()` and a timer, never with a bare `time.Sleep`.
- **Templating:** use plain placeholder substitution only. Never use `text/template` or `html/template` for user templates, and never evaluate expressions. Interpolated values are strings unless an explicit type filter (`| int`, `| float`, `| bool`) is applied. A failed conversion is an error, not a guess.
- **Listeners:** Admin and Data Plane run on separate listeners (defaults `127.0.0.1:8081` / `127.0.0.1:8080`, set with `MOCKSERVER_ADMIN_ADDR` / `MOCKSERVER_DATA_ADDR`). Both bind to loopback by default in local mode; the two addresses must differ.

## Persistence and index

- A write is acknowledged (`201`/`200`) only after it is persisted **and** the in-memory index reflects it. If persisting fails, the index must not change.
- The Data Plane never hits storage on the request path.
- On startup, rebuild the index from the repository before reporting ready (`/readyz`).
- Store response bodies already serialized so the hot path does not re-marshal them.

## Testing

- **Unit:** required for `internal/domain` and `internal/application`, using hand-written fakes of the ports. No mocking frameworks unless an ADR approves one. Use table-driven tests where cases vary only by data.
- **Integration** (`//go:build integration`): run against each storage adapter and cover the full flow: register mock → ownership/lock checks → call the mocked endpoint → assert status code, interpolated body and delay.
- **Naming:** `Test<Unit>_<Scenario>_<Expected>`, e.g. `TestCreateMock_DuplicateSignature_ReturnsConflict`.
- Every `AC-###` in an approved spec has at least one test.

## Working with the user

- **Language:** talk with the user in Spanish. Write everything in the repository in English: code, comments, specs, docs and commit messages.
- **Push back:** if a request breaks the Control/Data Plane separation, the dependency rule or a security rule, say so and propose an alternative that complies.
- **Complete code:** deliver code that compiles, with its tests. Do not leave `TODO`s on critical paths. If something is deliberately deferred, say so explicitly and link it to a spec item.
