---
id: embedded-storage
title: Embedded Storage
status: draft
version: 1
language: go
functional_hash: "sha256:ce8710885a1e6fd8497211dbfbe66d8712ab5c9193e1b3623459e1498631047e"
commands:
  build: go build ./...
  lint: go vet ./...
  test: go test -race ./...
  integration: go test -race -tags=integration ./...
---

# Embedded Storage: Technical Specification

## Overview

A new outbound adapter, `internal/adapters/outbound/storage/embedded`, implements `ports.MockRepository` on a single bbolt file in the data directory (ADR-001). It is a write-through cache: on load it fills an in-memory `memory.Repository` with every stored mock, every `Save` commits one bbolt transaction (fsynced) before it updates that cache, and every read is served from the cache (ADR-002). Mocks are stored as versioned JSON records and rebuilt through a new domain snapshot API that revalidates their structure but not the current limits (ADR-003, ADR-004).

The background purge becomes a use case of `admin.Service`, run under its write mutex in batches, through a new `MockRepository.Purge` and a new `MockIndex.Remove` (ADR-006). The entrypoint opens the store before it binds the listeners, loads it after they are bound, and keeps both Admin API and Data Plane behind a "loaded" gate until then (ADR-007). Configuration gains `MOCKSERVER_STORAGE`, `MOCKSERVER_DATA_DIR` and `MOCKSERVER_PURGE_INTERVAL_SECONDS` (ADR-008).

bbolt is the only new module; everything else uses the standard library.

## Architecture

Layers, each depending only on the ones before it:

`domain → ports → application → outbound adapter → inbound adapter → config → entrypoint`

- **domain:** `internal/domain/mock` gains the snapshot API (`Snapshot`, `(*Mock).Snapshot`, `FromSnapshot`) and the purge rule `(*Mock).Purgeable`. Standard library only.
- **ports:** `MockRepository` gains `Purge`; `MockIndex` gains `Remove`. Domain imports only.
- **application:** `admin.Service` gains `Purge`. No adapter, transport or driver import.
- **outbound adapter:** new `storage/embedded` (bbolt); `storage/memory` and `index` implement the new port methods.
- **inbound adapter:** `httpadmin` and `httpmock` answer `503 not_ready` until the store is loaded.
- **config:** storage mode, data directory and purge interval in `config.LoadServer`.
- **entrypoint:** `cmd/mockserver` opens the store, binds, loads, gates readiness, runs the purge loop and closes the store on shutdown.

The Data Plane still never reads storage: it reads the routing index, which is rebuilt from the loaded cache (CLAUDE.md).

## Components

| Component | Package / file | Responsibility | Depends on |
|---|---|---|---|
| Snapshot API | `internal/domain/mock` (`snapshot.go`) | `Snapshot` value, `(*Mock).Snapshot()`, `FromSnapshot`, which rebuilds and revalidates a mock without the configured limits. | domain |
| Purge rule | `internal/domain/mock` (`deletion.go`) | `(*Mock).Purgeable(now)`: expired, or deleted with `purge_at` reached. | domain |
| Port additions | `internal/ports` | `MockRepository.Purge`, `MockIndex.Remove`. | domain |
| Purge use case | `internal/application/admin` (`purge.go`) | `Service.Purge`: batches of purgeable mocks removed from storage and index under the write mutex; counts expired and deleted. | ports |
| Memory purge | `internal/adapters/outbound/storage/memory` | `Purge` on the map; also used as the embedded cache. | ports, domain |
| Index removal | `internal/adapters/outbound/index` | `Remove` drops IDs and rebuilds the affected tries, like `Apply`. | ports |
| Embedded repository | `internal/adapters/outbound/storage/embedded` | `Open`, `Load`, `Close`, and `ports.MockRepository` over bbolt plus the memory cache. | ports, domain, memory, bbolt |
| Record codec | `internal/adapters/outbound/storage/embedded` (`record.go`) | JSON record of a `mock.Snapshot`, with the storage format version. | domain |
| Loading gate | `httpadmin`, `httpmock` | `Options.Loaded func() bool`; `503 not_ready` while it reports false. | — |
| Config additions | `internal/config` (`server.go`) | `Storage`, `DataDir`, `PurgeInterval` and their validation. | — |
| Wiring | `cmd/mockserver` | Open before bind, load after bind, purge loop, startup report, close on shutdown. | everything above |

## Data Model

### Snapshot (domain)

```go
// Snapshot is everything needed to rebuild a mock: its definition as
// normalized at registration, and the server-side state.
type Snapshot struct {
    ID         ID
    Owner      OwnerID
    Locked     bool
    CreatedAt  time.Time
    UpdatedAt  time.Time
    Definition Definition // rebuilt from the accessors; TTLSeconds included
    Deletion   *Deletion  // nil when not deleted
}
```

The expiry time is not stored: it is `UpdatedAt + TTLSeconds`, exactly as `build` computes it.

### Record (adapter)

One JSON object per mock, encoded with `encoding/json/v2`, keyed by mock ID in bucket `mocks`:

```json
{
  "id": "…", "owner": "bob", "locked": false,
  "created_at": "2026-11-25T10:00:00Z", "updated_at": "2026-11-25T10:00:00Z",
  "definition": {
    "namespace": "default", "method": "GET", "path": "/users/{id}",
    "headers": [{"name": "x-a", "value": "1"}], "query": [],
    "status_code": 200, "response_headers": [{"name": "Content-Type", "value": "application/json"}],
    "body_kind": "json", "body": "<base64 of the stored bytes>",
    "delay_ms": null, "min_delay_ms": null, "max_delay_ms": null, "ttl_seconds": 3600
  },
  "deletion": {"at": "…", "by": "alice", "purge_at": "…"}
}
```

Times are RFC 3339 with nanoseconds, in UTC. Unknown members are an error, so a record from a newer server is not half-read.

### bbolt file

`<data dir>/mocks.db`, mode `0600`, in a directory created with mode `0700` (mocks may carry sensitive test data). Buckets:

- `meta`: key `format_version`, value the decimal storage format version (`1`).
- `mocks`: mock ID → record.

A new file is initialized with both buckets and version `1` in one transaction. A file that holds no data is treated as new and initialized the same way: an empty file, or a bbolt file without any bucket (left by a first start that stopped before it wrote its buckets). A file with any bucket but no `meta`, or whose `format_version` is not `1`, is not read further (ADR-004, ADR-005).

### Configuration

| Variable | Field | Default | Rule |
|---|---|---|---|
| `MOCKSERVER_STORAGE` | `Server.Storage` | `embedded` | `embedded` or `memory`. |
| `MOCKSERVER_DATA_DIR` | `Server.DataDir` | `./data` | Any non-empty path; resolved against the working directory. Ignored in memory mode. |
| `MOCKSERVER_PURGE_INTERVAL_SECONDS` | `Server.PurgeInterval` | `60` | Positive base-10 integer, as the other numeric settings. |

Errors name the variable; the storage mode error lists `embedded` and `memory`. The data directory is quoted in errors (it is not secret).

## Interfaces / APIs

### Domain (`internal/domain/mock`)

```go
// Snapshot returns everything needed to rebuild m with FromSnapshot.
func (m *Mock) Snapshot() Snapshot

// FromSnapshot rebuilds a mock. It revalidates the definition with the same
// parsers as New, but against no maximums, so a mock accepted under earlier
// limits still loads (ADR-003). It fails with a *ValidationError when the
// definition is not valid, and with ErrInvalidSnapshot when the server-side
// state is inconsistent (empty ID or owner, zero times, UpdatedAt before
// CreatedAt, a deletion with a zero time or an empty By).
func FromSnapshot(s Snapshot) (*Mock, error)

var ErrInvalidSnapshot = errors.New("invalid mock snapshot")

// Purgeable reports whether the background purge may remove m at now: it is
// expired, or it is deleted and its purge_at has been reached.
func (m *Mock) Purgeable(now time.Time) bool
```

`FromSnapshot(m.Snapshot())` returns a mock equal to `m` in every accessor, including `Signature`, `ExpiresAt` and the compiled template, for every mock `New`, `Replace`, `WithLocked`, `MarkDeleted` and `Restored` can produce.

### Ports (`internal/ports`)

```go
type MockRepository interface {
    // ... Get, FindByShape, List, Save as today ...

    // Purge removes up to limit mocks for which Purgeable(now) holds and
    // returns them. It removes all of them or none. limit must be positive.
    Purge(ctx context.Context, now time.Time, limit int) ([]*mock.Mock, error)
}

type MockIndex interface {
    // ... Apply, Candidates as today ...

    // Remove drops the mocks with the given IDs; unknown IDs are ignored.
    // Readers see all of one call's removals or none.
    Remove(ids ...mock.ID)
}
```

### Application (`internal/application/admin`)

```go
// PurgeResult counts the mocks one purge pass removed.
type PurgeResult struct {
    Expired int // expired, whether or not they were also deleted
    Deleted int // deleted and past purge_at, not expired
}

// Purge removes every purgeable mock at Clock.Now, in batches of
// purgeBatch (1,000). Each batch takes the write mutex, calls
// MockRepository.Purge and MockIndex.Remove with the removed IDs, and
// releases the mutex, so Admin writes interleave with a long pass. It stops
// at the first error and returns the counts so far with it.
func (s *Service) Purge(ctx context.Context) (PurgeResult, error)
```

### Embedded repository (`internal/adapters/outbound/storage/embedded`)

```go
// Open prepares the store in dir: it creates dir (0700) when missing,
// creates and initializes mocks.db when missing, empty or without any
// bucket (none of these holds data), and otherwise checks that the file is
// readable and of a supported format version without changing it. It holds
// the file's exclusive lock until Close.
func Open(dir string) (*Repository, error)

// Load reads every record into the cache. It never writes. It fails with an
// *UnreadableError naming the record when a record cannot be decoded or
// rebuilt. It returns the number of mocks loaded.
func (r *Repository) Load(ctx context.Context) (int, error)

// Close releases the file and its lock.
func (r *Repository) Close() error

var (
    ErrInUse       = errors.New("data directory is in use by another mockserver process")
    ErrUnreadable  = errors.New("stored data cannot be read")
)

// UnsupportedVersionError reports a format version this server cannot read.
type UnsupportedVersionError struct{ Found string; Supported []int }
```

`Get`, `FindByShape` and `List` read the cache. `Save` and `Purge` run one `bbolt.Update` transaction (`Put` or `Delete` of every record) and, once it commits, apply the same change to the cache; on a transaction error the cache is unchanged and the error is returned as a storage failure. Calls before `Load` succeeds are a caller bug and fail.

### Inbound adapters

`httpadmin.Options` and `httpmock.Options` gain `Loaded func() bool` (nil means always loaded). While it reports false:

- `httpmock`: reserved paths (`healthz`, `readyz`) are served as today; every other request gets `503` with `{"error":{"code":"not_ready","message":"the server is loading its mocks"}}`, `Content-Type: application/json` and `Cache-Control: no-store`.
- `httpadmin`: every request gets `503` with the Admin error body and code `not_ready` (new `CodeNotReady`), before authentication, so no token is read and nothing is logged about it.

### Entrypoint (`cmd/mockserver`)

1. Load keys and `config.LoadServer` (now with `Storage`, `DataDir`, `PurgeInterval`).
2. Open the store: `embedded.Open(cfg.DataDir)` or `memory.New()`. An open error exits `1` before any listener is bound.
3. Create the index, services and handlers with a `loaded atomic.Bool` passed to both handlers as `Loaded`. Bind both listeners and start serving; readiness stays false.
4. Load: `Load` (embedded only), then `engine.RebuildIndex`. On success: `loaded.Store(true)`, `Readiness.Set(true)`, log `"storage loaded"` with `mode`, `data_dir` (embedded only) and `mocks`, and start the purge loop. On failure: log the error, shut both servers down and exit `1`.
5. The purge loop ticks every `PurgeInterval` and calls `Service.Purge`; it logs `"purge pass"` with `expired` and `deleted` when it removed anything, and an error record when a pass fails (the next tick retries).
6. On the signal: stop the purge loop, then shut down as today, then `Close` the store.

## Requirement Traceability

| Requirement | Component(s) | Notes |
|---|---|---|
| FR-001 | Snapshot API, Record codec, Embedded repository | Deletion fields and `purge_at` are stored, never recomputed. |
| FR-002 | Embedded repository | One fsynced bbolt transaction per `Save` (ADR-009). |
| FR-003 | Config additions, Embedded repository, Wiring | `MkdirAll(dir, 0700)`. |
| FR-004 | Config additions, Wiring | Memory mode uses `memory.Repository` and never touches the data directory. |
| FR-005 | Embedded repository | bbolt file lock with a short timeout (ADR-005). |
| FR-006 | Embedded repository, Record codec, Snapshot API | Read-only validation before the writable open (ADR-005). |
| FR-007 | Loading gate, Wiring | Separate `loaded` flag (ADR-007). |
| FR-008 | Purge rule, Port additions, Purge use case, Memory purge, Index removal, Embedded repository, Wiring | Under the write mutex, in batches (ADR-006). |
| FR-009 | Wiring | `"storage loaded"` record. |
| NFR-001 | Embedded repository | One transaction and one fsync per create. |
| NFR-002 | Embedded repository, Snapshot API, Wiring | One read transaction; template compilation dominates. |
| NFR-003 | Purge use case, Index removal | Batches of 1,000; readers of the index never wait. |
| NFR-004 | Embedded repository | bbolt reuses freed pages. |

## Error Handling

| Situation | Where | Outcome |
|---|---|---|
| Invalid `MOCKSERVER_STORAGE`, `MOCKSERVER_DATA_DIR` empty, invalid `MOCKSERVER_PURGE_INTERVAL_SECONDS` | `config.LoadServer` | Exit `1`, error names the variable; reported with every other configuration problem. |
| Data directory cannot be created, read or written | `embedded.Open` | Exit `1` before binding: `MOCKSERVER_DATA_DIR <dir>: <cause>`. |
| File locked by another process | `embedded.Open` | Exit `1` before binding: `data directory <dir> is in use by another mockserver process` (`ErrInUse`). |
| File not a bbolt database, damaged meta, buckets present but `meta` missing | `embedded.Open` | Exit `1` before binding: `data directory <dir>: stored data cannot be read: <cause>` (`ErrUnreadable`); nothing written. |
| Format version other than `1` | `embedded.Open` | Exit `1` before binding: `data directory <dir>: storage format version <v> is not supported (supported: 1)`. |
| A record cannot be decoded or rebuilt | `embedded.Load` | Listeners shut down, exit `1`: `ErrUnreadable` naming the mock ID; nothing written. |
| A `Save` transaction fails | `embedded.Save` → `admin.Service` | Storage failure: `500 internal`, cause logged at error level by `httpadmin`; cache and index unchanged (AC-009). |
| A purge batch fails | `admin.Service.Purge` → purge loop | Error record with the counts so far; the next tick retries; nothing half-removed. |
| `Close` fails at shutdown | Wiring | Logged at error level; exit stays `0`. |

Records and errors never contain response bodies or header values beyond the mock ID and the data directory.

## Testing Strategy

Unit tests use `t.TempDir()` for real bbolt files and hand-written fakes for the ports, with an injected clock. A fault-injecting wrapper around the bbolt transaction function covers write failures. Integration tests (`//go:build integration`) run the built binary against a temporary data directory, killing it with `SIGKILL` where a crash is needed. NFR-001 to NFR-004 are integration load tests that log their distributions and assert the thresholds only with `MOCKSERVER_CI_REFERENCE=1` and without `-race`, as in `mock-engine`.

| Acceptance criterion | Level (unit / integration / e2e) | Test location |
|---|---|---|
| AC-001 | unit, integration | `internal/domain/mock/snapshot_test.go`, `storage/embedded/repository_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-002 | unit, integration | `storage/embedded/repository_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-003 | unit | `storage/embedded/repository_test.go` |
| AC-004 | unit | `internal/domain/mock/snapshot_test.go`, `storage/embedded/repository_test.go` |
| AC-005 | unit | `storage/embedded/repository_test.go` |
| AC-006 | integration | `cmd/mockserver/storage_integration_test.go` |
| AC-007 | integration | `cmd/mockserver/storage_integration_test.go` |
| AC-008 | unit, integration | `storage/embedded/repository_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-009 | unit | `storage/embedded/repository_test.go`, `internal/application/admin/service_test.go` |
| AC-010 | integration | `cmd/mockserver/storage_integration_test.go` |
| AC-011 | unit, integration | `storage/embedded/open_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-012 | integration | `cmd/mockserver/storage_integration_test.go` |
| AC-013 | unit | `internal/config/server_test.go` |
| AC-014 | unit, integration | `storage/embedded/open_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-015 | integration | `cmd/mockserver/storage_integration_test.go` |
| AC-016 | unit, integration | `storage/embedded/open_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-017 | unit | `storage/embedded/open_test.go` |
| AC-018 | unit | `cmd/mockserver/main_test.go` |
| AC-019 | unit | `httpmock/handler_test.go`, `httpadmin/router_test.go` |
| AC-020 | unit, integration | `cmd/mockserver/main_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-021 | unit, integration | `internal/application/admin/purge_test.go`, `cmd/mockserver/storage_integration_test.go` |
| AC-022 | unit | `internal/application/admin/purge_test.go` |
| AC-023 | unit | `internal/config/server_test.go` |
| AC-024 | unit | `cmd/mockserver/main_test.go` |
| AC-025 | unit | `cmd/mockserver/main_test.go` |

AC-018 needs a load that has not finished yet: `runWith` takes a test hook that blocks between binding and loading.

## Decisions

### ADR-001: bbolt as the embedded store
- **Context:** CLAUDE.md prefers the standard library and requires an ADR for any third-party module. FR-002 needs atomic, fsynced multi-record writes; FR-005 a lock that a killed process releases; FR-006 detection of damaged data; NFR-004 reuse of freed space. The brief lists bbolt, BadgerDB and BuntDB as candidates.
- **Decision:** Use `go.etcd.io/bbolt` (v1.5.x): a single-file B+tree with ACID transactions, an `fsync` per committed write transaction, an `flock` on the file, checksummed meta pages, and a freelist that reuses pages. A standard-library append-only log was rejected: torn-write handling, atomic compaction and locking would be several hundred lines of delicate code. BadgerDB was rejected for its background goroutines, many transitive modules and larger disk footprint, all unnecessary at 10,000 mocks.
- **Consequences:** One small, widely used dependency with no transitive modules beyond `golang.org/x/sys`. The file never shrinks, but reuses freed pages (NFR-004). bbolt memory-maps the file, which is fine at this size.

### ADR-002: Write-through memory cache
- **Context:** Admin reads (get, list, duplicate checks) would otherwise decode records and recompile templates on every call; admin-api/NFR-002 bounds listing latency.
- **Decision:** `embedded.Repository` embeds a `memory.Repository` as its cache. `Load` fills it; `Save` and `Purge` commit to bbolt first and then apply the same change to the cache; reads go to the cache only.
- **Consequences:** Reads cost what they cost today, and the memory repository's tested listing and shape lookups are reused. Memory holds every stored mock, as today. The cache can only lag behind a failed write, never run ahead of storage.

### ADR-003: Domain snapshot, revalidated without the configured limits
- **Context:** `Mock` has unexported fields and is built only by `New`; a stored mock must come back identical, including its signature and compiled template. Limits may have been lowered since a mock was accepted (functional spec decision).
- **Decision:** Add `Snapshot`, `(*Mock).Snapshot()` and `FromSnapshot` to `internal/domain/mock`. `FromSnapshot` runs the same parsers as `New` (`build`) with maximums set to their largest values, then restores ID, owner, lock, times and deletion. The expiry is recomputed from `UpdatedAt` and the TTL, as at registration.
- **Consequences:** Stored mocks are revalidated structurally, which also catches damaged records (FR-006), and templates are compiled once at load. Limits only constrain new writes and updates. A round-trip test over every way a mock can be produced guards the snapshot against drift when `Mock` gains fields.

### ADR-004: Versioned JSON records
- **Context:** FR-006 requires refusing data written by a newer server; the Constraints require a storage format version. Records must be debuggable and independent of Go types.
- **Decision:** One JSON record per mock (`encoding/json/v2`, unknown members rejected) and a `meta` bucket holding `format_version` `1`. The server reads only version `1`; a later version of the server adds migrations behind this check.
- **Consequences:** Records are readable with standard bbolt tools. JSON costs some load time, bounded by NFR-002. A downgrade after a future format change fails loudly instead of corrupting data.

### ADR-005: Validate read-only, then open for writing
- **Context:** FR-006 forbids changing unreadable data; FR-005 forbids two processes on one directory, and a killed process must not leave a stale lock.
- **Decision:** `Open` first opens an existing `mocks.db` read-only (shared lock, 500 ms timeout) and checks the `meta` bucket and version (a file without any bucket holds no data and passes, to be initialized as new); only then does it close it and reopen it read-write (exclusive lock, 500 ms timeout). A lock timeout is `ErrInUse`. Records are decoded by `Load`, which only reads. bbolt locks with `flock`, which the kernel releases when the holding process dies.
- **Consequences:** Damaged or unsupported files are never opened for writing. A process that grabs the lock between the two opens makes the second open fail with `ErrInUse`, which is the correct outcome. Startup pays for two opens, a few milliseconds.

### ADR-006: Purge through the Admin write mutex, in batches
- **Context:** A restore that lands just before a mock's `purge_at` must not be undone by a purge that looked at the mock earlier (AC-022). Purged mocks must also leave the routing index, which today removes only mocks marked deleted (BACKLOG).
- **Decision:** `admin.Service.Purge` takes the write mutex for each batch of at most 1,000 mocks, so it is serialized with every write. `MockRepository.Purge` selects and removes purgeable mocks atomically at the given time; `MockIndex.Remove` drops their IDs. The rule lives in `(*Mock).Purgeable`. The memory repository implements the same `Purge`, so memory mode purges too.
- **Consequences:** A purge never races a restore or an update. A pass over 10,000 mocks holds the mutex ten times briefly instead of once for long, so Admin writes wait at most one batch. Data Plane readers never wait (NFR-003).

### ADR-007: Loading gate separate from readiness
- **Context:** FR-007 requires `503` for every non-health request while loading. Readiness is also cleared during shutdown, where mock-engine/FR-002 lets requests on open connections be served.
- **Decision:** A `loaded atomic.Bool` in `cmd/mockserver`, passed to both handlers as `Options.Loaded`, gates requests; `Readiness` keeps its meaning and is set only after loading. The store is opened before binding, so lock, damage and version errors exit before any listener exists; records are loaded after binding, behind the gate.
- **Consequences:** Orchestrators see the listeners and `readyz` `503` while loading, and shutdown behaves as in mock-engine. A record that fails to load is found after binding, so the server binds briefly and then exits `1`.

### ADR-008: Storage configuration
- **Context:** The functional spec chose embedded by default, memory as an option, `./data` by default and a configurable purge interval of 60 s.
- **Decision:** `config.LoadServer` reads `MOCKSERVER_STORAGE`, `MOCKSERVER_DATA_DIR` and `MOCKSERVER_PURGE_INTERVAL_SECONDS`, reports their problems with all others, and exposes `Storage` (`StorageEmbedded`, `StorageMemory`), `DataDir` and `PurgeInterval`.
- **Consequences:** Existing tests that start the binary write into `./data` unless they set a data directory or memory mode; the integration helpers set `MOCKSERVER_DATA_DIR` to `t.TempDir()`.

### ADR-009: Durability through bbolt commits
- **Context:** FR-002 acknowledges a write only once it survives a power cut; NFR-001 allows p99 < 20 ms per create.
- **Decision:** Keep bbolt's defaults (`NoSync` false, `NoFreelistSync` false): every `Update` writes and fsyncs before it returns. Each `Save` and each purge batch is one transaction.
- **Consequences:** An acknowledged write is on disk; a write interrupted by a crash is absent as a whole. Each write pays one fsync, a few milliseconds on an SSD; slow disks may miss NFR-001, which is measured on the CI reference machine only.

## Risks

- **Snapshot drift.** A new `Mock` field not added to `Snapshot` would be lost on restart. Mitigation: the round-trip test compares every accessor, and the record codec rejects unknown members both ways.
- **Template compilation at load.** 10,000 templated mocks are compiled at startup. Mitigation: NFR-002 is measured; compilation is linear and was already paid once per mock at registration.
- **Admin writes wait during purge.** Each purge batch holds the write mutex. Mitigation: batches of 1,000 and the default interval of 60 s; NFR-003 covers the Data Plane, which never waits.
- **`./data` in the working directory.** Running the binary from different directories creates different stores. Mitigation: the startup record logs the absolute data directory; `MOCKSERVER_DATA_DIR` pins it.
- **Clock jumps.** Purge uses the wall clock; a clock set forwards purges early. Mitigation: the same clock already decides expiry and retention everywhere, so behavior stays consistent.
