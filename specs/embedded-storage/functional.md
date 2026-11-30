---
id: embedded-storage
title: Embedded Storage
status: draft
version: 1
depends_on: [mock-domain, admin-api, mock-engine]
---

# Embedded Storage: Functional Specification

<!--
Describe WHAT the system must do and WHY. Do not describe HOW.
Guardrails: docs/SPEC_GUIDELINES.md. Run `sdd spec lint` before approving.
-->

## Summary

This feature makes mocks durable on a local machine with no external services: every acknowledged Admin write survives a restart, a crash or a power cut, and the server reloads its mocks before it reports ready. It also adds the background purge that `admin-api`, `mock-domain` and `mock-engine` deferred, which removes expired mocks and deleted mocks whose retention period has ended. The volatile in-memory mode stays available as an option for tests and short-lived CI runs.

## Problem & Goals

Today every mock lives only in the server's memory. A developer who restarts the server, or whose machine reboots, loses every mock and has to register them again; a mock deleted by mistake cannot be restored after a restart; and a long-running server keeps every expired and deleted mock in memory forever, because nothing purges them.

Goals:

- A mock acknowledged by the Admin API is still there, unchanged, after the server restarts, even after the process was killed or the machine lost power.
- Deleted mocks keep their deletion details across restarts and stay restorable until their retention period ends.
- Expired mocks and deleted mocks past their retention period are removed in the background, so storage and memory do not grow without bound.
- The server never reports ready, and never serves a mock or an Admin request, until every stored mock has been loaded.
- The server starts with no external service and no setup: the default configuration persists into a local directory.

## Non-Goals

- Shared or networked storage for several server instances: feature `mongo-storage`, Phase 2.
- Several server processes on the same data: one process per data directory (brief §3.3).
- Backup, export, import or migration tools, including moving mocks between memory mode and embedded mode.
- Repairing a damaged store: the server refuses to start and leaves the files untouched.
- Encryption of the stored data.
- Keeping expired or retention-ended mocks for audit after they are purged.
- Listing cursors that survive a restart: a cursor issued before a restart is rejected afterwards.
- A declarative seed file loaded at startup (Phase 2).

## Users & Scenarios

- **Developer on a local machine:** registers mocks for an API that does not exist yet, stops the server at the end of the day or reboots the machine, and finds every mock in place the next morning, including the ones deleted by mistake, which can still be restored within their retention period.
- **CI suite with a long-running server:** creates and deletes mocks with TTLs in every run; expired and deleted mocks are purged in the background, so the server's memory and disk use stay bounded over weeks of runs.
- **CI suite with a throwaway server:** runs the server in memory mode, so nothing is written to disk and every run starts empty.
- **Orchestrator (a container runtime, a CI step, a test harness):** starts the server and polls `/_mockserver/readyz` until it answers `200` before sending traffic, while the server loads its stored mocks.

## Functional Requirements

### FR-001: Mocks survive a restart
The system must, in embedded mode, keep every mock acknowledged by the Admin API across a restart of the server, with its definition, owner, lock state, creation, update and expiry times, and deletion details unchanged.

- **AC-001:** Given a mock created by `bob` and then locked, when the server is stopped and started again, then a get of that ID returns the same representation as before the restart, and the Data Plane answers a request it matches.
- **AC-002:** Given a mock deleted by `alice` at `2026-11-25T10:00:00Z` with a retention of 24 hours, when the server restarts at `2026-11-25T12:00:00Z`, then listing with `deleted=true` returns it with the same `deleted_at`, `deleted_by` and `purge_at`, and its owner can restore it.
- **AC-003:** Given a mock deleted with `purge_at` `2026-11-26T10:00:00Z`, when the server restarts with a different retention setting, then its `purge_at` is still `2026-11-26T10:00:00Z`.
- **AC-004:** Given a mock with `ttl_seconds: 3600` created at `10:00:00Z`, when the server restarts at `10:30:00Z`, then the mock is active and its `expires_at` is still `11:00:00Z`.
- **AC-005:** Given a mock updated after a restart, when the server restarts again, then a get returns the updated definition.
- **AC-006:** Given a listing cursor issued before a restart, when it is used after the restart, then the response has status `400` with error code `invalid_query`.

### FR-002: Durable, all-or-nothing writes
The system must, in embedded mode, acknowledge an Admin write only once it would survive the loss of the process or of power, and must keep each write, single or bulk, either entirely or not at all.

- **AC-007:** Given a create that was answered `201`, when the server process is killed without a chance to shut down and then started again, then the mock exists.
- **AC-008:** Given a bulk delete of 50 mocks during which the server process is killed, when the server starts again, then either all 50 mocks are deleted or none is.
- **AC-009:** Given a data directory that can no longer be written, when a mock is created, then the response has status `500` with error code `internal`, the mock is not listed and does not answer on the Data Plane, and the same create succeeds once the directory is writable again.

### FR-003: Data directory
The system must, in embedded mode, store its data in the directory named by `MOCKSERVER_DATA_DIR`, `./data` relative to the working directory by default, create it when it does not exist, and refuse to start when it cannot be created, read or written.

- **AC-010:** Given no `MOCKSERVER_DATA_DIR` and no `./data` directory, when the server starts, then it creates `./data` and the mocks registered afterwards are stored there.
- **AC-011:** Given `MOCKSERVER_DATA_DIR` naming a directory that cannot be created or written, when the server starts, then the process exits with a non-zero status and an error that names `MOCKSERVER_DATA_DIR` and the directory.

### FR-004: Storage mode
The system must select its storage with `MOCKSERVER_STORAGE`: `embedded` by default, or `memory` for volatile storage that keeps mocks only while the process runs and writes nothing to disk, and must refuse to start with any other value.

- **AC-012:** Given `MOCKSERVER_STORAGE=memory`, when mocks are registered and the server restarts, then no mock is listed and no file is created in the data directory.
- **AC-013:** Given `MOCKSERVER_STORAGE=disk`, when the server starts, then the process exits with a non-zero status and an error that names `MOCKSERVER_STORAGE` and the accepted values.

### FR-005: One process per data directory
The system must refuse to start in embedded mode when another running server process uses the same data directory.

- **AC-014:** Given a running server on a data directory, when a second server is started on the same directory, then the second process exits with a non-zero status and an error that names the directory as in use, and the first server keeps serving.
- **AC-015:** Given a server on a data directory that was killed without a chance to shut down, when a new server is started on that directory, then it starts and loads the stored mocks.

### FR-006: Unreadable stores are left untouched
The system must refuse to start when the data directory holds data it cannot read, whether damaged or written in a storage format version it does not support, and must not modify that data.

- **AC-016:** Given a data directory whose files are damaged, when the server starts, then the process exits with a non-zero status and an error that names the directory and says its data cannot be read, and every file in the directory is unchanged.
- **AC-017:** Given a data directory written in a storage format version newer than the server supports, when the server starts, then the process exits with a non-zero status and an error that names the version found and the versions supported, and every file in the directory is unchanged.

### FR-007: Not ready while loading
The system must, from the moment its listeners accept connections until every stored mock is loaded, answer `GET /_mockserver/healthz` with `200`, `GET /_mockserver/readyz` with `503`, and every other Admin API and Data Plane request with `503`, and must serve normally once loading ends.

- **AC-018:** Given a server loading its stored mocks, when `GET /_mockserver/readyz` is requested, then the response has status `503` and the body `{"status":"not_ready"}`, and `GET /_mockserver/healthz` answers `200` with `{"status":"ok"}`.
- **AC-019:** Given a server loading its stored mocks, when a Data Plane request or an Admin API request, authenticated or not, is received, then the response has status `503` with error code `not_ready` and nothing is created, changed or served from a mock.
- **AC-020:** Given 100 stored mocks, when loading ends, then `GET /_mockserver/readyz` answers `200` and each of the 100 active mocks answers the requests it matches.

### FR-008: Background purge
The system must, in both storage modes, periodically remove expired mocks and deleted mocks whose `purge_at` has passed, every `MOCKSERVER_PURGE_INTERVAL_SECONDS` seconds (60 by default), and must never remove an active mock or a deleted mock still within its retention period.

- **AC-021:** Given 3 expired mocks, 2 deleted mocks past their `purge_at`, 1 deleted mock within its retention period and 1 active mock, when a purge pass runs, then it logs that it removed 3 expired and 2 deleted mocks, and after a restart only the active mock and the restorable deleted mock are stored.
- **AC-022:** Given a deleted mock that its owner restores before its `purge_at`, when a purge pass runs after that original `purge_at`, then the mock is still active.
- **AC-023:** Given `MOCKSERVER_PURGE_INTERVAL_SECONDS` of `0`, a negative value or `abc`, when the server starts, then the process exits with a non-zero status and an error that names `MOCKSERVER_PURGE_INTERVAL_SECONDS`.
- **AC-024:** Given a purge pass that finds nothing to remove, when it runs, then it logs nothing.

### FR-009: Startup report
The system must log, once loading ends, the storage mode, the data directory in embedded mode, and the number of mocks loaded.

- **AC-025:** Given 100 stored mocks of which 10 are deleted within their retention period, when the server finishes loading, then one log record states the mode `embedded`, the data directory and 100 mocks loaded.

## Non-Functional Requirements

- **NFR-001:** In embedded mode, with 10,000 stored mocks, creating a mock through the Admin API takes p99 < 20 ms on the CI reference machine.
- **NFR-002:** In embedded mode, with 10,000 stored mocks, `GET /_mockserver/readyz` answers `200` within 2 s of the process starting on the CI reference machine.
- **NFR-003:** While a purge pass removes 10,000 mocks, Data Plane resolution latency for the workload of mock-engine/NFR-001 stays at p99 < 1 ms on the CI reference machine.
- **NFR-004:** After 10 cycles of creating 10,000 mocks with a TTL and purging them, the data directory is no larger than twice its size after the first cycle.

## Constraints

- Embedded mode must need no external service, process or network access: a single binary and a local directory (brief §2).
- The MVP runs one server process per data directory (brief §3.3).
- Every rule of `mock-domain`, `admin-auth`, `admin-api` and `mock-engine` applies unchanged in both modes; in memory mode, admin-api/NFR-001 still applies.
- The stored data carries a storage format version, so later versions of the server can recognize, and refuse or upgrade, data they did not write.
- The Data Plane never reads storage on the request path (CLAUDE.md); loading and purging must not change which mock answers a request, beyond removing mocks that already could not answer.

## Open Questions

## Glossary

- **Embedded mode:** storage of mocks in a local data directory, with no external service; the default.
- **Memory mode:** volatile storage that keeps mocks only while the process runs and writes nothing to disk.
- **Data directory:** the directory that holds the stored mocks in embedded mode, named by `MOCKSERVER_DATA_DIR`.
- **Loading:** the startup phase in which the server reads every stored mock before it reports ready.
- **Purge pass:** one run of the background purge, which removes expired mocks and deleted mocks past their `purge_at`.
- **Storage format version:** the version of the layout of the stored data, written with it.
- **Active mock**, **deleted mock**, **retention period:** as defined in `admin-api`.
