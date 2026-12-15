# Event Processing

## Overview

The voting service implements NATS KV bucket event processing to automatically sync vote (poll) and vote response data from the v1 system to the v2 system. This enables real-time data synchronization, search indexing, and access control updates without manual intervention.

Processing state, invitation intents and dispatch guards now live in voting-owned
Postgres tables. Legacy `v1-mappings` key names below describe compatibility
encoding, not runtime bucket access. Source `v1-objects` and canonical helper
RPCs remain unchanged. See [Postgres state and cutover](event-state-postgres.md).

## Architecture

### Components

```
┌─────────────────┐
│  v1 DynamoDB    │
│   (via KV)      │
└────────┬────────┘
         │
         ├─ itx-poll.*
         └─ itx-poll-vote.*
         │
         v
┌─────────────────────────────────┐
│   NATS KV Bucket: v1-objects    │
└────────┬────────────────────────┘
         │
         v
┌─────────────────────────────────┐
│     Event Processor             │
│  (JetStream Consumer)           │
└────────┬────────────────────────┘
         │
         ├─ Transform v1 → v2
         ├─ Map IDs (v1 SFID → v2 UUID)
         │
         v
┌────────────────┬────────────────┐
│                │                │
│   Indexer      │   FGA-Sync     │
│   Service      │   Service      │
│                │                │
│ (Search Index) │ (Access Control)
└────────────────┴────────────────┘
```

### Event Flow

1. **Watch**: Event processor watches the `v1-objects` KV bucket, filtered server-side to only receive keys matching:
   - `itx-poll.*` - Vote (poll) data (`$KV.v1-objects.itx-poll.>`)
   - `itx-poll-vote.*` - Vote response data (`$KV.v1-objects.itx-poll-vote.>`)

   > **Note on encoding**: KV entries from v1 may be encoded as either JSON or msgpack. The sync module (`eventsync.DecodeRecord`) attempts JSON deserialization first; if that fails, it falls back to msgpack. Both formats are supported transparently.

2. **Transform**: Converts v1 format to v2 format:
   - String fields → proper types (strings to ints)
   - v1 SFIDs → v2 UUIDs (committees, projects)
   - `poll_id` → `vote_uid` (terminology translation)
   - `vote_id` → `vote_response_uid`
   - Ranked choice answers: string `choice_rank` → int

3. **Publish**: Sends transformed data to two downstream services:
   - **Indexer Service** (`lfx.index.vote`, `lfx.index.vote_response`)
     - Enables search functionality
     - Includes parent references (committee, project)
     - Provides access control metadata

   - **FGA-Sync Service** (`lfx.fga-sync.update_access`, `lfx.fga-sync.delete_access`)
     - Updates Fine-Grained Authorization (FGA) tuples
     - Manages viewer/writer/auditor permissions
     - Links votes to committees and projects

4. **Track**: Records processed/deleted state in voting-owned Postgres tables.

## Configuration

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `EVENT_PROCESSING_ENABLED` | `true` | Enable/disable event processing |
| `EVENT_CONSUMER_NAME` | `voting-service-kv-consumer` | JetStream consumer name |
| `EVENT_STREAM_NAME` | `KV_v1-objects` | JetStream stream name |
| `NATS_URL` | `nats://nats:4222` | NATS server URL |
| `VOTING_STATE_DATABASE_URL` | Required with event processing | Secret-loaded voting-owned PG DSN with a verified offline cutover checkpoint |
| `INVITES_ENABLED` | `false` | Enable LFID invite sending (vote-response handler) and `invite_accepted` enrichment |
| `LFX_SELF_SERVE_BASE_URL` | derived from `LFX_ENVIRONMENT` | Base URL embedded in invite emails as `return_url` |

### LFID Invite Flow

When `INVITES_ENABLED=true`, the voting service participates in the platform LFID invite flow in two independent paths:

#### Outbound invites (requires event processing)

During vote-response create processing (`itx-poll-vote.*`), after the vote response is indexed:

1. Resolve terminal intent when the participant already has a username (LFID); suppress another dispatch when `voting_invitation_guards` contains a guard for the response ID.
2. Look up the email via `lfx.auth-service.email_to_username` — skip if an LFID already exists.
3. Resolve the vote name from the `v1-objects` KV bucket (`itx-poll.{poll_id}`); skip if unavailable.
4. Send `lfx.invite-service.send_invite` with `resource.type=vote` and role `Voter`.
5. Complete the create-only pending PG guard with the invite UID and claimed revision (best-effort).

Pre-dispatch state/intent/guard failures request retry. Send/completion ambiguity
retains the dispatch claim without automatically resending. Terminal no-invite
decisions resolve intent so later email edits cannot reactivate eligibility.
See [LFID invites](lfid-invites.md) and [state recovery](event-state-postgres.md).

#### Invite acceptance enrichment (independent of event processing)

When `INVITES_ENABLED=true` and `NATS_URL` is set, `main.go` starts a NATS queue subscriber on `lfx.invite-service.invite_accepted` (queue group: `voting-service-invite-accepted`). On acceptance it calls the ITX endpoint `POST /v2/voting/vote/invite_accepted` to enrich all vote-response DynamoDB records for the acceptor's email, regardless of the invite's `resource_type`.

### Consumer Configuration

- **Delivery Policy**: `DeliverLastPerSubjectPolicy` - Processes the latest version of each key
- **Ack Policy**: `AckExplicitPolicy` - Requires explicit acknowledgment
- **Max Deliver**: `-1` - Unlimited recoverable deliveries with capped backoff
- **Ack Wait**: `30s` - Timeout before message redelivery
- **Max Ack Pending**: `1000` - Maximum unacknowledged messages

## Data Transformation

### Vote (Poll) Data

**v1 Format (DynamoDB/KV)**:

- All numeric fields stored as strings (e.g., `"total_voting_request_invitations": "42"`)
- v1 SFIDs for committees and projects
- Key: `itx-poll.{poll_id}`

**v2 Format (Transformed)**:

- Proper types (integers, booleans)
- v2 UUIDs for committees and projects
- Mapped via IDMapper service
- `poll_id` → `vote_uid` (terminology translation)

**Example Transformation**:

```json
// v1 Input
{
  "poll_id": "poll-123",
  "name": "Board Election 2024",
  "project_id": "a094V00000A1XyzQAF",        // v1 SFID
  "committee_id": "a094V00000A1BcdQAF",      // v1 SFID
  "total_voting_request_invitations": "100", // String
  "num_response_received": "42",             // String
  "num_winners": "3",                        // String
  "status": "active"
}

// v2 Output
{
  "vote_uid": "poll-123",
  "poll_id": "poll-123",
  "name": "Board Election 2024",
  "project_uid": "6ba7b810-9dad-11d1-80b4-00c04fd430c8",  // v2 UUID
  "committee_uid": "550e8400-e29b-41d4-a716-446655440000", // v2 UUID
  "total_voting_request_invitations": 100,                // Integer
  "num_response_received": 42,                            // Integer
  "num_winners": 3,                                       // Integer
  "status": "active"
}
```

### Vote Response Data

**v1 Format**:

- Key: `itx-poll-vote.{vote_id}`
- String-based ranked choice ranks
- v1 references (`poll_id`, `project_id`)

**v2 Format**:

- `vote_id` → `uid` (primary key)
- `poll_id` → `vote_uid` (parent reference)
- Integer ranked choice ranks
- Mapped project UIDs
- User-specific permissions (owner)

**Example Ranked Choice Transformation**:

```json
// v1 Input
{
  "vote_id": "vote-response-123",
  "poll_id": "poll-456",
  "project_id": "a094V00000A1XyzQAF",
  "poll_answers": [{
    "question_id": "q1",
    "type": "ranked_choice",
    "ranked_user_choice": [
      {
        "choice_id": "c1",
        "choice_text": "Candidate A",
        "choice_rank": "1"  // String in v1
      },
      {
        "choice_id": "c2",
        "choice_text": "Candidate B",
        "choice_rank": "2"  // String in v1
      }
    ]
  }]
}

// v2 Output
{
  "uid": "vote-response-123",
  "vote_uid": "poll-456",
  "project_uid": "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
  "poll_answers": [{
    "question_id": "q1",
    "type": "ranked_choice",
    "ranked_user_choice": [
      {
        "choice_id": "c1",
        "choice_text": "Candidate A",
        "choice_rank": 1  // Integer in v2
      },
      {
        "choice_id": "c2",
        "choice_text": "Candidate B",
        "choice_rank": 2  // Integer in v2
      }
    ]
  }]
}
```

## Error Handling

### Transient Errors (Retry)

These errors trigger NAK (negative acknowledgment) for automatic retry:

- NATS connection timeouts
- IDMapper service unavailable
- Network failures
- Temporary downstream service outages
- Postgres state read/write or invitation intent/guard failures before dispatch
- Unavailable source-revision reads or busy same-source processing locks

**Action**: Retry with 2s/10s/20s capped backoff and warning diagnostics. Active
handlers extend the acknowledgment deadline. Work survives dependency recovery
and restarts while source messages remain retained; unlimited deliveries do not
protect against source expiry or administrative purge. Monitor consumer backlog
and retention headroom. Superseded deliveries ACK without replaying side effects.

### Permanent Errors (Skip)

These errors trigger ACK to skip and move on:

- Invalid JSON structure
- Missing required fields (e.g., empty `poll_id` or `vote_id`)
- No parent references (vote/response orphaned)
- Malformed data
- JSON unmarshaling errors

**Action**: Log warning and continue processing other messages

### ID Mapping Failures

When v1→v2 ID mapping fails:

- Log warning with v1 SFID
- Skip setting v2 UID for that reference
- Continue processing with remaining valid data
- Vote/response may be skipped if critical references (project_uid) are missing

## Operations

### Starting the Service

Event processing starts automatically when the service starts:

```bash
# Default (event processing enabled)
./voting-api

# Explicitly enable
EVENT_PROCESSING_ENABLED=true ./voting-api

# Disable event processing
EVENT_PROCESSING_ENABLED=false ./voting-api
```

### Monitoring

**Log Messages**:

```
INFO  Event processing is ENABLED - initializing event processor
INFO  Event processor started in background
INFO  processing vote update key=itx-poll.poll-123
INFO  successfully sent vote indexer and access messages vote_id=poll-123
INFO  processing vote response update key=itx-poll-vote.vote-response-123
INFO  successfully sent vote response indexer and access messages vote_response_id=vote-response-123
```

**Consumer Status**:

```bash
# Check consumer status
nats consumer info KV_v1-objects voting-service-kv-consumer

# View consumer metrics
nats consumer report KV_v1-objects voting-service-kv-consumer
```

### Lifecycle

1. **Startup**: Event processor initializes after IDMapper
2. **Running**: Processes events in background goroutine
3. **Shutdown**: Graceful shutdown sequence:
   - Stop callback admission and SDK consumption
   - Preserve active processing contexts/resources during a 30-second grace window
   - Wait for SDK completion and callbacks; cancel overdue work and wait for its completion
   - Close NATS/publisher/Postgres only after active callbacks finish
   - HTTP server shutdown

### Troubleshooting

**No events processing**:

- Check `EVENT_PROCESSING_ENABLED=true`
- Verify NATS connection: `NATS_URL`
- Check consumer exists: `nats consumer ls KV_v1-objects`
- Verify the PG Secret/database and `voting_state_cutover` checkpoint; do not bootstrap empty state or erase a checkpoint to force startup

**Events failing repeatedly**:

- Check logs for permanent errors
- Verify IDMapper service is running
- Confirm indexer and FGA-sync services are available
- Check NATS JetStream is healthy

**Duplicate processing**:

- Inspect `voting_processed_resources` by resource kind/source ID, and `voting_invitation_guards` by response ID
- Use the shared durable consumer name across replicas, not per-instance replay consumers
- Ensure `DeliverLastPerSubjectPolicy` is configured

**ID mapping failures**:

- Ensure IDMapper service has v1↔v2 mappings populated
- Check project/committee references exist in v1 system
- Verify NATS request-reply timeout settings

## Deduplication

The service uses `voting_processed_resources` in its own Postgres schema.
Legacy key/value names below are compatibility encoding, not runtime KV storage:

**Key Pattern**:

- Votes: `vote.<poll_id>`
- Vote Responses: `vote_response.<vote_id>`
- Vote Results: `vote_result.<poll_id>`

`internal/infrastructure/eventstate.Store` implements `domain.MappingStore`.
It stores named state columns and preserves the compatibility `!del` encoding.
**Value**:

- `1` — resource has been synced at least once (live mapping)
- `!del` — resource was deleted (tombstone marker)

**Logic**:

- Votes and vote responses: if the mapping is missing → **CREATE**; if it exists, live **or tombstoned** → **UPDATE**
- Vote results: if the mapping is missing **or tombstoned** → **CREATE**; if it is live → **UPDATE**
- After successful sync → store/update mapping with value `1`
- After successful delete → overwrite mapping with `!del` (tombstone)

**Tombstone deduplication**:

When a delete event is processed, the mapping key is set to `!del` rather than being removed. On any redelivery of the same delete message, the tombstone is detected and the event is safely skipped without re-publishing a delete to downstream services.

Source stream revisions and leader-served current-source checks reject stale
deliveries before effects/state mutations. PG advisory locks serialize same-source
handlers across replicas. External index/FGA effects are not an atomic transaction;
see [ordering limitations](event-state-postgres.md#concurrency-and-rollback).

**Soft delete support**:

KV PUT operations that include a non-empty `_sdc_deleted_at` field are treated as soft deletes and follow the same delete path as hard KV DEL/PURGE operations.

**Orphan prevention**:

Child records wait for their parent vote to be synced, and the rule differs by resource:

- **Vote response**: NAKed for retry while the parent vote has no mapping. A tombstoned parent counts as present.
- **Vote result**: NAKed for retry unless the parent vote mapping exists and is not tombstoned.

The wait is bounded: once a parent has been confirmed missing (or, for a result, deleted) for `maxParentWait` (10 minutes), the child is ACKed with a warning so orphans cannot fill `MaxAckPending`. See [Concurrency and rollback](event-state-postgres.md#concurrency-and-rollback) for the clock and for recovering a dropped child.

These per-resource rules (and the create/update rule above) are explicit policy in `internal/service/eventsync` (`resource` specs), each pinned by a `policy:` test.

## Performance Considerations

**Concurrency**:

- Single consumer per service instance
- Messages processed sequentially per consumer
- Multiple service instances = parallel processing (shared consumer group)

**Throughput**:

- `MaxAckPending=1000` allows up to 1000 in-flight messages
- Adjust based on processing speed and resource availability
- Average processing time: <100ms per message

**Backpressure**:

- Consumer automatically pauses when `MaxAckPending` reached
- Resumes when pending count drops below threshold
- NATS handles queuing automatically

**Resource Usage**:

- Event processor runs in background goroutine (low overhead)
- NATS connection shared with IDMapper
- Memory footprint minimal (streaming model)
- CPU usage scales with event volume

## Related Services

### IDMapper Service

- Maps v1 SFIDs ↔ v2 UUIDs
- Required for event processing
- Queries via NATS request-reply pattern
- Caches mappings for performance

### Indexer Service

- Receives transformed vote/response data
- Indexes in OpenSearch for search functionality
- Handles `ActionCreated`, `ActionUpdated`, `ActionDeleted`
- Subjects: `lfx.index.vote`, `lfx.index.vote_response`

### FGA-Sync Service

- Receives access control updates
- Manages OpenFGA authorization tuples
- Links resources to parent entities (committees, projects)
- Subjects: `lfx.fga-sync.update_access`, `lfx.fga-sync.delete_access`

## Development

### Testing Event Processing

1. **Disable in local development**:

   ```bash
   export EVENT_PROCESSING_ENABLED=false
   ```

2. **Watch consumer activity**:

   ```bash
   nats consumer next KV_v1-objects voting-service-kv-consumer --count 10
   ```

3. **Trigger test event**:

   ```bash
   # Put test vote in v1-objects KV
   nats kv put v1-objects itx-poll.test-123 '{
     "poll_id": "test-123",
     "name": "Test Vote",
     "project_id": "a094V00000TestSFID",
     "status": "active",
     "total_voting_request_invitations": "10",
     "poll_questions": []
   }'

   # Put test vote response
   nats kv put v1-objects itx-poll-vote.vote-response-123 '{
     "vote_id": "vote-response-123",
     "poll_id": "test-123",
     "project_id": "a094V00000TestSFID",
     "user_id": "user-123",
     "poll_answers": []
   }'
   ```

4. **Check processing logs**:

   ```bash
   # Look for processing messages
   grep "processing vote update" logs/voting-api.log
   grep "successfully sent vote" logs/voting-api.log
   ```

5. **Verify PG processing state** (load the DSN from the local test Secret/environment):

   ```sql
   SELECT resource_kind, source_id, state
   FROM voting_processed_resources
   WHERE (resource_kind = 'vote' AND source_id = 'test-123')
      OR (resource_kind = 'vote_response' AND source_id = 'vote-response-123');
   SELECT source_last_sequence, verified_at FROM voting_state_cutover;
   ```

### Unit Tests

The event processing code includes comprehensive unit tests:

```bash
# Run all tests
make test

# Run only event processing tests
go test ./cmd/voting-api/eventing/... ./internal/service/eventsync/... -v

# Run with coverage
go test ./cmd/voting-api/eventing/... ./internal/service/eventsync/... -coverprofile=coverage.out
go tool cover -html=coverage.out
```

**Test Coverage**:

- Event processor lifecycle (Start/Stop)
- KV message handling and routing
- Vote, vote response and vote result sync (create/update/delete) through `eventsync.Syncer.Sync`
- Per-resource policy (tombstones, parent ordering, retry rules)
- Data transformations (v1 to v2)
- Error handling (transient vs permanent)

### Code Structure

```
cmd/voting-api/eventing/               # NATS adapter
├── event_processor.go                 # Lifecycle management
├── kv_handler.go                      # JetStream message -> Entry; ACK/NAK with backoff
├── vote_response_privacy.go           # Poll-privacy adapter (reads v1-objects)
└── vote_response_invite.go            # Invite adapter

internal/service/eventsync/            # v1 -> v2 sync module
├── syncer.go                          # Syncer.Sync: decode, soft delete, routing
├── resource.go                        # Shared update/delete flow, error classification
├── vote.go                            # Vote spec + converter
├── vote_response.go                   # Vote response spec + converter
└── vote_result.go                     # Vote result spec + converter

internal/infrastructure/mappings/
└── kv_store.go                        # MappingStore: NATS KV adapter

internal/domain/
├── event_models.go                    # v1 and v2 data models
└── event_publisher.go                 # Publisher interface

internal/infrastructure/eventing/
├── event_config.go                    # Configuration structs
└── nats_publisher.go                  # NATS publishing implementation
```

### Adding New Event Types

To add processing for new entity types:

1. Define v2 model in `internal/domain/event_models.go`
2. Add publisher method in `internal/infrastructure/eventing/nats_publisher.go`
3. Add a `MappingKind` in `internal/domain/mapping_store.go`
4. Add a resource spec and converter in `internal/service/eventsync/{entity}.go`, and register its prefix in `eventsync.New`
5. Test through `Syncer.Sync` in `internal/service/eventsync/`
6. Update documentation

## Message Formats

### Indexer Message (Create/Update)

```json
{
  "action": "created",
  "headers": {
    "authorization": "Bearer voting-service"
  },
  "data": {
    "vote_uid": "poll-123",
    "name": "Board Election 2024",
    "project_uid": "6ba7b810-9dad-11d1-80b4-00c04fd430c8",
    "committee_uid": "550e8400-e29b-41d4-a716-446655440000",
    "status": "active"
  },
  "indexing_config": {
    "object_id": "poll-123",
    "access_check_object": "vote:poll-123",
    "access_check_relation": "viewer",
    "history_check_object": "vote:poll-123",
    "history_check_relation": "auditor",
    "sort_name": "Board Election 2024",
    "name_and_aliases": ["Board Election 2024"],
    "parent_refs": ["project:6ba7b810-9dad-11d1-80b4-00c04fd430c8", "committee:550e8400-e29b-41d4-a716-446655440000"],
    "fulltext": "Board Election 2024 ...",
    "public": false
  }
}
```

### Indexer Message (Delete)

```json
{
  "action": "deleted",
  "headers": {
    "authorization": "Bearer voting-service"
  },
  "data": "poll-123",
  "indexing_config": {
    "object_id": "poll-123",
    "access_check_object": "vote:poll-123",
    "access_check_relation": "viewer"
  }
}
```

### FGA Update Access Message

```json
{
  "object_type": "vote",
  "operation": "update_access",
  "data": {
    "uid": "poll-123",
    "public": false,
    "references": {
      "project": ["6ba7b810-9dad-11d1-80b4-00c04fd430c8"],
      "committee": ["550e8400-e29b-41d4-a716-446655440000"]
    }
  }
}
```

### FGA Delete Access Message

```json
{
  "object_type": "vote",
  "operation": "delete_access",
  "data": {
    "uid": "poll-123"
  }
}
```

## References

- [Indexer Contract](indexer-contract.md) - Authoritative schema reference for all data sent to the indexer
- [NATS JetStream Documentation](https://docs.nats.io/nats-concepts/jetstream)
- [NATS KV Store Guide](https://docs.nats.io/nats-concepts/jetstream/key-value-store)
- [OpenFGA Authorization](https://openfga.dev/)
- [Survey Service Event Processing](https://github.com/linuxfoundation/lfx-v2-survey-service/blob/main/docs/event-processing.md) - Similar implementation
- [Voting Service PR #8](https://github.com/linuxfoundation/lfx-v2-voting-service/pull/8) - Initial implementation
