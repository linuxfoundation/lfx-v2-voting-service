# Voting-owned Postgres event state

ITX remains the business-data source of truth and vote/response/result IDs stay
unchanged. Canonical project/committee translations still use the helper RPC.
Only owned event bookkeeping leaves the shared `v1-mappings` bucket:

- `voting_processed_resources`: source kind/ID with empty, processed, deleted or
  legacy-ID state. Application deletion guards are retained.
- `voting_invitation_guards`: response ID, dispatch status, returned invite ID,
  and a store-local revision for create-only claims and CAS completion.
- `voting_invitation_intents`: new responses eligible for invitation, recorded
  before processed state; historical imported responses acquire no intent.
  Terminal decisions set `resolved=true` without deleting/recreating eligibility.
- `voting_parent_waits`: when a vote response or result first found its parent
  vote missing or deleted, used only to bound the parent wait described below.
  It is runtime bookkeeping, not migrated state.
- `voting_state_cutover`: offline semantic-verification checkpoint.

These are service-owned tables, not the helper's `v1_mappings` table. No ballot
answers, usernames, recipient emails, names or invite payloads are persisted.
The domain interfaces have no external imports. The narrow compatibility reader
for reindex tooling reconstructs old entries from named PG columns, not KV.
Source `v1-objects` replication and business entities are unchanged.

## Configuration and offline cutover

Set `VOTING_STATE_DATABASE_URL` from an approved Secret, using verified TLS in
deployed environments. Helm `eventStateDatabase.secretName`/`secretKey` wire an
existing single-key DSN Secret. Alternatively use
`app.environment.VOTING_STATE_DATABASE_URL.valueFrom`, never both. Operations
have five-second caps and pools have at most ten connections per process.
Runtime and reindex tooling require a verified checkpoint; they do not create
empty state or fall back to legacy KV. Proxy-only local development uses the
existing `EVENT_PROCESSING_ENABLED=false` switch and needs no state database.

1. Provision a voting-owned database/schema and Secret. A migration role owns
   DDL/checkpoint writes; runtime receives table DML, sequence usage and checkpoint
   read access only. Size capacity for all replicas.
2. Stop/drain all legacy mappings writers and voting consumers/repair jobs. Keep
   the approved writer fence through import and deployment. Leave source
   replication and the durable stream intact; verify retention headroom.
3. Run `go run ./scripts/migrate_event_state` with `NATS_URL` and the Secret-loaded
   DSN. Dry-run validates owned source state without creating schema or writing.
   The scan reads the latest entry of each owned key family through a short-lived,
   in-memory, ack-less pull consumer (`DeliverLastPerSubject`), so its cost follows the
   number of live keys, not the size or sparseness of the stream. The tool creates one
   such consumer per family and deletes it afterwards; it expires on its own if the
   tool dies, and no stream or existing consumer is changed. Memory holds only owned
   current entries; size the job from measured state volume.
4. Reconcile source/history gaps and deliberate differences from historical
   wrapper rows copied into the helper's Postgres table. Those copies are not
   implicitly authoritative and are not overwritten or deleted by this tool.
5. Run the same command with `-apply`. Create-only imports preserve agreeing
   partial rows, compare every entry semantically, and reject conflicts/unmatched
   target rows. Native DEL/PURGE removes source entries; application `!del` stays.
   Source first/last sequence and message count must remain unchanged. Empty or
   unusable source snapshots abort; incomplete imports cannot enable runtime.
6. Deploy with the verified PG Secret while fenced, then restore other still-
   legacy writers. Verify dev first, then production: vote/response/result events,
   parent dependencies, pseudo-anonymous ballot redaction, participant grants,
   deletion/replay/restore and invitations. These are operational rollout steps;
   the PR does not execute them or change the participant-grants flag.

The importer changes no NATS data or deployment settings. Fixed failure categories
identify `already_verified`, `import_busy`, `empty_source`, `invalid_source_state`,
`target_conflict`, `target_extra_rows`, `source_changed`, `scan_incomplete` or
`infrastructure_failure`; raw driver/source data is not logged. `scan_incomplete` means
the legacy-bucket scan did not deliver every entry the server announced, so cutover was
not verified and no checkpoint was written; check NATS availability and that the writer
fence still holds, then rerun the dry run. Verify checkpoint state before retrying
after an ambiguous result. A completed checkpoint refuses reimport because PG
may contain newer state; never erase it to force a retry.

### Deployment ordering (opentofu and ArgoCD)

The database, its Secret and the Helm wiring live in other repositories. Complete
the steps in this order for each environment, dev before prod:

1. **Provision the database** with `lfx-v2-opentofu` (`voting` entry in
   `postgres-database-definitions.yaml`, linuxfoundation/lfx-v2-opentofu#309).
   Apply it first. It creates a `voting` database with one owner role, used for
   both the migration and runtime rather than the separate roles described in
   cutover step 1, and the Secrets Manager secret
   `/cloudops/rds-managed/lfx-v2/lfx-v2-voting-service`, rotated every 30 days.
   The secret is tagged `service: voting`, which the service's existing External
   Secrets role (`eso_service_tag: voting`) already reads. No tables are created;
   `scripts/migrate_event_state -apply` creates the schema. The service sets no
   `search_path`, so tables go in the database's default schema and no schema
   needs to be selected in the DSN.
2. **Add the DSN Secret** with `lfx-v2-argocd` (a `database-url` key in the
   `lfx-v2-voting-service` ExternalSecret in the `voting-service` namespace and
   `eventStateDatabase` values, linuxfoundation/lfx-v2-argocd#2371). It builds `database-url` from the
   secret's fields with `sslmode=require` (encrypted, server certificate not
   verified) and refreshes every 10 minutes. The global values set
   `eventStateDatabase`, so any chart version that predates it ignores the
   setting. Staging and prod pin the chart and only pick it up when their pin
   moves; dev tracks `HEAD`.
3. **Run the offline migration** (cutover steps 2-5 above) while the writer fence
   is in place. Load the DSN from the cluster Secret into
   `VOTING_STATE_DATABASE_URL`, for example
   `kubectl -n voting-service get secret lfx-v2-voting-service -o jsonpath='{.data.database-url}' | base64 -d`,
   into an environment variable rather than a file or shell history. Run
   `go run ./scripts/migrate_event_state` (dry-run) before adding `-apply`. The
   job needs network access to NATS and to the RDS endpoint, so run it from an
   approved in-cluster or bastion environment.
4. **Release the new chart and image.** Event processing fails closed until the
   cutover checkpoint exists, so an environment that receives the new image before
   step 3 does not start processing. Rotations restart pods through Reloader, and
   new pool connections pick up the rotated password.
5. **Verify**, then restore any other still-legacy writers (cutover step 6 above).

Rollback before new PG writes means redeploying the previous image against the
unchanged KV bucket. Do not remove the `eventStateDatabase` values or the
database until the owner cutover is verified and cleanup is approved.

## Concurrency and rollback

State read failures return `MappingUnavailable` and retry before publishing,
never a guessed absence/create. Processed/deletion persistence failures retry.
New-response invitation intents allow an updated redelivery to recover from
pre-dispatch guard read/claim failures without inviting historical responses.
Only one create-only claim wins; completion uses that claim's PG revision.
Pending/sent guards suppress another dispatch. Ambiguous send/completion outcomes
retain pending state for manual reconciliation, never automatic expiry/resend.
PG revisions stay monotonic across delete/recreate cycles.

A vote response or result whose parent vote is confirmed missing (or, for a result,
deleted) stops retrying once `maxParentWait` (10 minutes) has passed since the parent
was first confirmed missing, measured by the database clock in `voting_parent_waits`,
and is ACKed with a warning. The clock does not count earlier deliveries, so a database
outage does not shorten the wait, and a state read failure never starts it. Orphans
therefore cannot fill `MaxAckPending` and stall the shared consumer. A dropped child is
recovered once its parent exists by re-putting its current retained `v1-objects`
record as a compare-and-swap on the revision read (an upstream update does this too).
`scripts/reindex-vote-responses` cannot do it: it only replays documents already in
OpenSearch that have a processing marker, so it misses a dropped new response and a
dropped vote result. A failed read of the parent vote record before an invitation is
dispatched is retried; only a missing vote is terminal.

Other recoverable deliveries have no finite attempt ceiling. Backoff is capped at
2s/10s/20s, warnings explain state/intent failures, and active callbacks extend
their acknowledgment deadline. Permanent invalid payloads still ACK. Monitor
backlog and retained-source headroom; expired/purged source messages cannot be
recovered by retry configuration.

A restore of a deleted vote, response or result clears its deletion tombstone before
publishing, so a newer delete is still processed if the post-publish state write is
rejected by the source fence. A restored result is therefore redelivered as an update,
not a create, if its publish has to be retried.

Same-source handlers use PG session advisory locks across replicas, reusing the
locked connection for state operations to avoid starving a fully locked pool.
Runtime carries the source stream revision and checks current source through the
leader API before publication, dispatch and PG writes. Busy locks retry. NATS
publications are flushed before releasing the lock. Runtime needs leader
`STREAM.MSG.GET` permissions on the configured source stream as well as its
existing consumer/KV permissions.

This is not a distributed transaction or strict downstream version enforcement:
a source change or lost lock connection can race an already-started external
write, and independent index/FGA subjects/consumers can reorder effects. Strict
end-to-end ordering requires companion downstream version/outbox work. Subsequent
current-source deliveries reconcile handler state; this PR does not claim atomic
index/FGA effects.

Pending claims are retained even if a source change prevents dispatch after claim
creation. Inventory without recipient data:

```sql
SELECT response_id, version, updated_at
FROM voting_invitation_guards WHERE state = 'pending'
ORDER BY updated_at, response_id;
```

Check invite-service evidence and current source for each claim. Retain ambiguous
or confirmed-dispatched guards; complete a confirmed result using the observed
revision and returned invite ID. Reset only under an explicit operator approval,
with proof no dispatch occurred and consumers fenced. Never bulk purge or use
elapsed age as proof that resending is safe.

Before upgraded PG writes, rollback may resume the old image against unchanged
KV. After PG writes, KV is stale: fence/drain processing and explicitly reconcile
an approved rollback target before using the old image. No dual-write or stale-
read fallback is provided. Remove obsolete shared KV/PG copies only after verified
owner cutovers and explicit cleanup approval. Bucket retirement remains gated by
other services and read-only tooling in ops #1649.

`scripts/reindex-vote-responses` now reads PG processing state and re-puts only
source `v1-objects` records. Historical imported response markers have no invite
intent; replay alone does not generate an invitation. `migrate_event_state` is
the sole explicit offline legacy mappings reader in production tooling.

## Tests

Set `VOTING_STATE_TEST_DATABASE_URL` to a disposable local PG database and run
`make ci`. Tests create/drop only unique test schemas. Without the variable,
database tests skip. Real PG tests cover state transitions, failure-vs-absence,
concurrent invitation claims, CAS, and delete/recreate revision safety. Migration
tests reject changed source, extra target rows, empty/invalid source, conflicts
and repeat imports without enabling runtime. They use an in-process NATS server for all four owned families, interleaved
unrelated keys, multiple revisions and native delete/purge/recreation. Domain
sync tests cover pre-dispatch retry recovery, parent ordering and privacy. CI
provides disposable PG so database tests do not silently skip there.
Production-wiring tests use public `NewEventProcessor`, a local verified PG
fixture and NATS without the legacy mappings bucket; they cover persistence,
invitation guards and graceful in-flight dispatch completion.
