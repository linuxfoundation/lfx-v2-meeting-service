# Meeting-owned Postgres event state

The meeting API still proxies ITX business entities and preserves their IDs.
Project/committee translations still use the helper RPC. Only meeting event
processing state moves from the shared `v1-mappings` KV bucket into these tables:

| Table | Owned state |
| --- | --- |
| `meeting_resource_sync_state` | Processed, empty, deleted and legacy state; source UID, parent meeting ID, prior username and whether the principal is authoritative |
| `meeting_committee_associations` | Active/past meeting committee associations, keyed by source association IDs, with committee IDs and voting filters |
| `meeting_summary_associations` | Past meeting → summary source IDs, updated under CAS |
| `meeting_participant_lookup` | Invitee/attendee + past meeting + username → source participant ID, including deletion guards |
| `meeting_participant_aliases` | Historical invitee/attendee aliases and reverse lookup targets, preserved without allocating new IDs |
| `meeting_invitation_guards` | Registrant dispatch claim and returned invite ID |
| `meeting_event_state_cutover` | Verified offline migration checkpoint; required before runtime or repair starts |

This is not the helper's `v1_mappings` table. The adapter reconstructs the old
entry encoding at the event-handler boundary, but persists named domain columns
and structured association fields, not arbitrary KV keys and values. Historical
principal usernames are required by the existing FGA removal contract; no emails,
names, invite payloads, meeting passwords or business documents are copied.

## Configuration

`MEETING_STATE_DATABASE_URL` is required whenever meeting event processing is
enabled, for historical participant alias API reads, and for the participant repair/reindex tools. Load the DSN from an
approved Secret, with TLS verification for deployed databases. The Helm values
`eventStateDatabase.secretName` and `secretKey` wire an existing Secret's single
DSN key; alternatively use `app.environment.MEETING_STATE_DATABASE_URL.valueFrom`.
Do not use both sources or commit credentials. Database provisioning and live
environment values are separate operational work.

Each database operation has a five-second cap; each pool has at most ten
connections. Event processing and lazily opened participant API lookups use
separate pools; size database capacity for both pools across all replicas. The migration
schema transaction has a thirty-second cap and an advisory lock. Runtime does
not create an empty schema or fall back to KV when configuration, connectivity,
or cutover verification is missing. Source data still comes from `v1-objects`.

## Offline migration and deployment ordering

1. Provision a meeting-owned database/schema and Secret. Table names are
   unqualified and no `search_path` is set by the service, so **both the
   migration and runtime connection strings must select the provisioned schema**
   (for example `search_path=meeting_state` in the DSN, or a role-level default).
   Give the migration role schema/sequence permissions; the runtime role needs
   `USAGE` on the schema (without it the checkpoint cannot be resolved and startup
   reports that cutover is not verified), table DML, sequence usage and read
   access to the cutover checkpoint. Restrict checkpoint writes and DDL to the
   migration role.
2. Stop and drain **all writers to the legacy mappings bucket**, including other
   wrappers, compatibility helper modes, and repair jobs. An elapsed quiet period
   is not a writer fence. Also stop the meeting consumer and maintenance tools.
   Retain source replication and its durable stream; check retention headroom.
   The meeting service's only use of the bucket is its event processor, so
   setting `EVENT_PROCESSING_ENABLED` to `"false"` and rolling the pods stops
   every read and write of it while the rest of the API keeps serving: there is no
   need to scale the service to zero. Events published meanwhile wait in the
   durable `v1-objects` consumer and are processed after processing is
   re-enabled. See [Cutover without API downtime](#cutover-without-api-downtime).
3. Run `go run ./scripts/migrate_event_state` with `NATS_URL` and a Secret-loaded
   `MEETING_STATE_DATABASE_URL` (`NATS_URL` is required and never defaults to
   localhost). If the legacy bucket is not named `v1-mappings`, set
   `EVENT_V1_MAPPINGS_BUCKET` to the same name the service was running with, so
   the importer reads the bucket that actually holds the state. Invalid owned data
   aborts with its stream sequence and table family (never the key or payload),
   so the entry can be located with `nats stream get`. Dry-run validates owned key
   families and values, without applying schema or writing data, and reports
   source validation only, not a verified cutover. It reads the latest entry of each
   owned key through a short-lived, in-memory, ack-less pull consumer per key family
   (`DeliverLastPerSubject`). Each consumer is deleted afterwards, expires on its own
   if the tool dies, and changes no stream or existing consumer. The cost is
   proportional to the number of live keys, not to the size or sparseness of the
   stream (a per-key lookup took minutes in a 42M-message stream). It retains only owned current entries in memory;
   size the job for the measured meeting state population.
4. Review counts and exceptions. Live KV is the authority while legacy writers
   are fenced. Historical meeting rows copied into the helper's Postgres table
   are **not** silently used as the source or overwritten. Reconcile any intended
   differences or missing source history explicitly before proceeding.
5. Run the same command with `-apply`. It creates the schema, uses create-only
   imports, compares every imported entry semantically, rejects unmatched target
   rows, and requires unchanged source first/last sequence and message count.
   Legacy pipe-delimited principals (`uid|username|meeting`) cannot hold a username
   that contains `|` (for example `auth0|guest`). Values with more than two
   delimiters are ambiguous: the dry run lists their stream sequence and family
   as warnings, and `-apply` refuses to run (`ambiguous_source_state`) until they
   are reconciled in the source. Current JSON-encoded principals are unaffected.
   Application `!del` markers are retained; native DEL/PURGE and subject delete
   markers (`Nats-Marker-Reason`: `MaxAge`, `Purge`, `Remove`) remove entries from
   the source snapshot. Invalid owned data aborts; unrelated helper/service keys
   are not imported. All writes, comparisons, counts and the checkpoint run in
   one transaction holding a transaction-scoped advisory lock, so a failed run
   or lost connection rolls back the imported rows and checkpoint. The tables
   and sequence created by the schema step are committed separately and remain
   after a failed run; they are empty and harmless. If the connection drops
   while the commit is in flight, the outcome is unknown: check whether the
   `meeting_event_state_cutover` row exists in the intended schema before
   retrying or discarding the target (a retry refuses to overwrite a verified
   checkpoint). Incomplete runs cannot enable runtime. Matching rows that already exist are accepted, and
   conflicts are refused rather than overwritten.
6. Keep the writer fence in place through verification and deployment. Start the
   upgraded meeting service with the verified Postgres Secret. Restore other
   still-legacy writers only after the meeting migration is complete. No source
   deletion or writer configuration change is performed by the import command.
7. Verify dev first, then production: create/update/delete and restore events,
   committee changes, participant username changes and sibling merges, summary
   access refresh, recordings/attachments, and invitation replay. Confirm search
   documents and access tuples remain consistent. The PR does not itself perform
   these environment acceptance checks.

The importer refuses to run against a completed checkpoint because Postgres may
already contain newer state. Do not remove that checkpoint to force a rerun. A
source change, malformed state, or mismatched target requires investigation; the
command logs no sensitive values. Do not interpret a partial import as parity.

## Cutover without API downtime

Event processing is the only part of the meeting service that reads or writes
the legacy `v1-mappings` bucket, and `EVENT_PROCESSING_ENABLED=false` skips it
entirely (the processor is never created). Everything else, including the ITX
proxy endpoints, keeps serving. The cutover therefore needs no API downtime:

1. Set `EVENT_PROCESSING_ENABLED` to `"false"` for the service and let the
   deployment roll. Confirm the pods log `event processing is disabled`; the
   durable `meeting-service-kv-consumer` is no longer pulled, so events published
   from now on queue in it.
2. Run the migration: dry run, then `-apply`. The API is untouched.
3. Roll out the version with Postgres-backed state while processing is still
   disabled. The cutover is already verified, and nothing reads or writes the
   bucket while processing is off.
4. Set `EVENT_PROCESSING_ENABLED` back to `"true"` (remove the override). The
   pods restart with the verified checkpoint and drain the queued events.

If the new version is deployed with processing enabled before the cutover is
verified, it refuses to start event processing (`meeting state cutover has not
been verified`) and a rolling update leaves the old pods serving.

## Idempotency and rollback

PG revisions use a shared sequence, including across delete/recreate cycles.
Create-only invitation dispatch claims select a single worker before sending.
Lost responses, failed completion writes, and errors after dispatch retain a
pending claim: manual reconciliation is required, never automatic expiry or a
second send. This closes the former post-send marker race without claiming
exactly-once delivery from the remote invite service.

Before the upgraded consumer starts, rollback can discard the unused target
under explicit approval and resume the legacy version against unchanged KV.
After PG writes begin, KV is stale: **do not deploy the old image** without
stopping/draining processing and explicitly reconciling new PG state back to an
approved rollback store. There is no automatic dual-write or stale-read fallback.

`backfill_participant_mappings` now scans PG and CAS-updates PG revisions;
`reindex_meetings` reads PG participant cross-references while re-putting only
source `v1-objects` records. `reconcile_meeting_registrants` reads verified PG
state in read-only transactions and keeps source writes in NATS. It rejects old
KV-derived plans and binds new plans to the actual PG endpoint (including `PGPORT`), database and the
schemas of the state tables, and reads only from those resolved schemas.
`migrate_event_state` is the sole explicit offline
legacy mappings reader in this repository. Remove historical KV/PG copies only
after verified owner cutovers and approved cleanup. Bucket retirement is gated
by the other services and helper/committee-tool dependencies in ops #1649.

## Local database tests

Set `MEETING_STATE_TEST_DATABASE_URL` to a **disposable local Postgres database**
and run `go test -race ./internal/infrastructure/eventstate/...`. Each database
test creates and drops only its own unique test schema. Without this variable,
database tests skip; codec tests and existing handler tests still run. The tests
exercise real SQL, CAS, delete/recreate safety, concurrent association writes and
invitation claims, plus synthetic stable/changed/conflicting migration sources.

Participant alias requests retain the mapper's configured timeout and any earlier
caller deadline. Lazy initialization is shared and bounded by that configured
timeout; waiters can cancel independently, and shutdown cancels/waits for pending
initialization before releasing its single pool. Migration message reads use the
consumer leader, so a follower cannot return stale state.
