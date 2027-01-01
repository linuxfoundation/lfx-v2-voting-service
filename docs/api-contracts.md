# API Contracts: LFXv2 Proxy vs ITX Voting Service

This document outlines the differences between the LFXv2 Voting Service proxy API and the underlying ITX Voting Service API.

## Key Differences

### Terminology

| LFXv2 Proxy | ITX Service | Description |
|-------------|-------------|-------------|
| `vote` | `poll` | Main resource name |
| `vote_uid` | `poll_id` | Resource identifier |
| `project_uid` | `project_id` | Project identifier |
| `committee_uid` | `committee_id` | Committee identifier |
| `committee_uids` | `committee_ids` | Multiple committee identifiers |

### ID Schema Translation (v1 ↔ v2)

The proxy service acts as a translation layer between LFX v2 (UUID-based) and v1 (Salesforce ID-based) identifier schemas:

| Identifier Type | LFX v2 (Client) | LFX v1 (ITX) | Mapping Service |
| --------------- | --------------- | ------------ | --------------- |
| Project ID | UUID format | Salesforce ID (SFID) | NATS-based bidirectional lookup |
| Committee ID | UUID format | Salesforce ID (SFID) | NATS-based bidirectional lookup |
| Poll/Vote ID | UUID format | UUID format | No mapping needed |

**NATS Message Subject**: `lfx.lookup_v1_mapping`

**Mapping Request Formats**:

- Project v2→v1: `project.uid.{v2_uuid}` → `{v1_sfid}`
- Project v1→v2: `project.sfid.{v1_sfid}` → `{v2_uuid}`
- Committee v2→v1: `committee.uid.{v2_uuid}` → `{project_sfid}:{committee_sfid}`
- Committee v1→v2: `committee.sfid.{v1_sfid}` → `{v2_uuid}`

**Bidirectional Mapping**:

- **Requests (Client → ITX)**: v2 UIDs are mapped to v1 SFIDs before sending to ITX
- **Responses (ITX → Client)**: v1 SFIDs are mapped back to v2 UIDs before returning to client
- **Error Handling**: If reverse mapping (v1→v2) fails, the field is returned empty and an error is logged

This allows the LFXv2 API to maintain a consistent UUID-based schema while transparently communicating with the legacy v1-based ITX service.

### Authentication

| Aspect | LFXv2 Proxy | ITX Service |
|--------|-------------|-------------|
| User Auth | JWT Bearer token (Heimdall) | Not required (proxy handles) |
| Service Auth | Not exposed to client | OAuth2 M2M (Auth0) |
| Header | `Authorization: Bearer <jwt>` | `Authorization: Bearer <m2m-token>` |

---

## Project name visibility

`project_name` on vote responses from `/votes` (create, get, update, extend, end) and `project_slug` on `/vote_links/ballot` are returned only when the caller has `viewer` on the project. Both hold the project slug. The service asks fga-sync over the `lfx.access_check.request` NATS subject; if the check fails, the field is omitted and the request still succeeds.

- `/votes`: the caller is the authenticated principal.
- `/vote_links/ballot`: the route is anonymous. A public project is named to anyone with a valid link; otherwise the ballot recipient's email is resolved to a username (`lfx.auth-service.email_to_username`) and that user is checked.

The indexed `vote` document still carries `project_name` for everyone who can view the vote.

---

## POST /votes (Create Vote)

### LFXv2 Proxy API

**Endpoint**: `POST /votes`

**Required permission**: `writer_guard` on `project:{project_uid}`, or `writer` on
`committee:{committee_uid}` when `committee_uid` is supplied (IDs from the request body).

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
Content-Type: application/json
```

**Request Body**:

```json
{
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "end_time": "2026-02-15T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "committee_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_uids": [
    "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
    "b03cebcg-64c2-5e58-cd15-ee8f560ee419"
  ],
  "committee_filters": ["Voting Rep", "Alternate Voting Rep"],
  "poll_questions": [
    {
      "prompt": "Select up to 5 TSC members",
      "type": "multiple_choice",
      "choices": [
        {"choice_text": "Alice Johnson"},
        {"choice_text": "Bob Smith"},
        {"choice_text": "Carol White"}
      ]
    }
  ],
  "poll_comment_prompts": [
    {"prompt": "Any additional comments?"}
  ],
  "pseudo_anonymity": false,
  "poll_type": "majority",
  "allow_abstain": false,
  "allow_vote_change": true,
  "quorum_percentage": 50,
  "winning_threshold_percentage": 50
}
```

`end_time_timezone` is required: an IANA timezone name (e.g., `America/New_York`) that ITX uses to interpret `end_time` exactly as sent. Omitting it fails contract validation with a 400 before ITX is called. The proxy passes the value through untouched and performs no validation of its own; ITX rejects invalid timezone names with a 400, which the proxy surfaces as a 400.

**Create defaults:** `POST /votes` defaults an omitted `poll_type` to `generic`. An omitted `num_winners` defaults to two only for `meek_stv` creates; other poll types forward a winner count only when explicitly provided ([#2922](https://github.com/linuxfoundation/lfx-self-serve/issues/2922)). Explicit values retain the enum and count range (2–50) constraints. ITX [PR #285](https://github.com/linuxfoundation-it/itx-service-voting/pull/285) additionally validates Meek STV winner counts on creation: the count must not exceed the choices in any question, so a 50-winner vote needs at least 50 choices in every question; an incompatible count returns 400, not a silently reduced count.

**Vote change setting:** `allow_vote_change` is optional and has no V2 default. When omitted, the proxy leaves it out of the ITX request and ITX creates the vote with changes allowed (`true`). The public OpenAPI contract permits omission, not JSON `null`; callers must omit the field to use the create default. The current decoder also treats `null` as omission, but spec-validating clients or gateways may reject it. An explicit `false` locks submitted ballots: voters cannot change their choices, comments or abstention afterwards. Every vote read returns a resolved boolean; votes created before this setting existed report `true`.

**Response** (201 Created):

```json
{
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "creation_time": "2026-01-23T10:00:00Z",
  "last_modified_time": "2026-01-23T10:00:00Z",
  "end_time": "2026-02-15T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "status": "disabled",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "committee_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_name": "Technical Steering Committee",
  "committee_type": "TSC",
  "committee_voting_status": true,
  "pseudo_anonymity": false,
  "total_voting_request_invitations": 0,
  "num_response_received": 0,
  "allow_abstain": false,
  "allow_vote_change": true,
  "poll_type": "majority",
  "quorum_percentage": 50,
  "winning_threshold_percentage": 50,
  "poll_questions": [
    {
      "question_id": "q1-uuid",
      "prompt": "Select up to 5 TSC members",
      "type": "multiple_choice",
      "choices": [
        {
          "choice_id": "c1-uuid",
          "choice_text": "Alice Johnson"
        },
        {
          "choice_id": "c2-uuid",
          "choice_text": "Bob Smith"
        },
        {
          "choice_id": "c3-uuid",
          "choice_text": "Carol White"
        }
      ]
    }
  ]
}
```

---

### ITX Service API (Underlying)

**Endpoint**: `POST /v2/voting/poll`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
Content-Type: application/json
x-scope: manage:voting
```

**Request Body** (Note the field name differences):

```json
{
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "end_time": "2026-02-15T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "project_id": "a09P000000DsCBuIRT",
  "committee_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_ids": [
    "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
    "b03cebcg-64c2-5e58-cd15-ee8f560ee419"
  ],
  "committee_filters": ["Voting Rep", "Alternate Voting Rep"],
  "poll_questions": [
    {
      "prompt": "Select up to 5 TSC members",
      "type": "multiple_choice",
      "choices": ["Alice Johnson", "Bob Smith", "Carol White"]
    }
  ],
  "poll_comment_prompts": [
    {"prompt": "Any additional comments?"}
  ],
  "pseudo_anonymity": false,
  "poll_type": "majority",
  "allow_abstain": false,
  "allow_vote_change": true,
  "quorum_percentage": 50,
  "winning_threshold_percentage": 50
}
```

**Poll origin and email routing**: The proxy automatically adds `source: "self_serve"`
to the ITX create request; clients do not supply it through the V2 API. ITX stores
this origin and uses it only for the creator's poll-ended results link: `self_serve`
links to Self Serve, and other stored origins (`pcc`, `unknown`, or an empty legacy
value) link to PCC. Voter emails do not depend on origin. For every poll, invitation,
extension, resend, and reminder emails open `/votes/{poll_id}` on the environment's
Self Serve app. The poll ID is the same identifier exposed as the V2 vote UID; no ID
translation is required.

**Response** (200 OK):

```json
{
  "poll_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "creation_time": "2026-01-23T10:00:00Z",
  "last_modified_time": "2026-01-23T10:00:00Z",
  "end_time": "2026-02-15T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "status": "disabled",
  "project_id": "a09P000000DsCBuIRT",
  "committee_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_name": "Technical Steering Committee",
  "committee_type": "TSC",
  "committee_voting_status": true,
  "pseudo_anonymity": false,
  "total_voting_request_invitations": 0,
  "num_response_received": 0,
  "allow_abstain": false,
  "allow_vote_change": true,
  "poll_questions": [
    {
      "question_id": "q1-uuid",
      "prompt": "Select up to 5 TSC members",
      "type": "multiple_choice",
      "choices": [
        {
          "choice_id": "c1-uuid",
          "choice_text": "Alice Johnson"
        },
        {
          "choice_id": "c2-uuid",
          "choice_text": "Bob Smith"
        },
        {
          "choice_id": "c3-uuid",
          "choice_text": "Carol White"
        }
      ]
    }
  ]
}
```

---

## GET /votes/{vote_uid} (Get Vote)

### LFXv2 Proxy API

**Endpoint**: `GET /votes/{vote_uid}`

**Required permission**: `viewer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Response** (200 OK):

```json
{
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "creation_time": "2026-01-23T10:00:00Z",
  "last_modified_time": "2026-01-23T10:00:00Z",
  "end_time": "2026-02-15T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "status": "active",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "committee_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_name": "Technical Steering Committee",
  "committee_type": "TSC",
  "committee_voting_status": true,
  "pseudo_anonymity": false,
  "total_voting_request_invitations": 25,
  "num_response_received": 10,
  "allow_abstain": false,
  "allow_vote_change": true,
  "poll_type": "majority",
  "quorum_percentage": 50,
  "winning_threshold_percentage": 50,
  "created_by": {
    "username": "jdoe",
    "name": "Jane Doe"
  },
  "poll_questions": [...]
}
```

`quorum_percentage` and `winning_threshold_percentage` are read-only on the response and pass through exactly as ITX stores them for a `majority` vote; the proxy applies no defaults. Both are omitted when none is stored, so a Majority vote without rules and every other poll type read as before. Create, update, extend and end responses carry the same fields. Both are also indexed on the `vote` search document under the same keys and omitted there when not stored (see `indexer-contract.md` § Vote (Poll)).

**Creator:** `created_by` identifies who created the vote, as the creator's LFID `username` and display `name` only; the proxy never returns the creator's email, id or profile picture. It is omitted when no creator is recorded, including legacy polls whose creator ITX stored as a bare string or a machine client (`<id>@clients`). A creator with a name but no username is returned with `name` only. Every endpoint that returns the vote (create, get, update, extend and end) carries it; the vote-link ballot does not.

When a poll ends early, either manually or automatically because all eligible voters respond (by voting or being removed) before its scheduled `end_time`, ITX stamps `early_end_time` with the actual close time and preserves the original `end_time`. Extending an ended poll reactivates it and clears `early_end_time`. The proxy forwards `early_end_time` as a read-only field, present for both manual and automatic early endings, and normalizes zero-value timestamps to absent (mirroring ITX, since the NATS KV ingress reads raw DynamoDB attributes):

```jsonc
{
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "status": "ended",
  "end_time": "2026-02-15T23:59:59Z",
  "early_end_time": "2026-02-10T14:32:11Z"  // Present for manual or automatic endings before end_time
}
```

---

### ITX Service API (Underlying)

**Endpoint**: `GET /v2/voting/poll/{poll_id}`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Path Parameters**:

- `poll_id` (string, UUID): The poll identifier

**Response** (200 OK):

```json
{
  "poll_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "creation_time": "2026-01-23T10:00:00Z",
  "last_modified_time": "2026-01-23T10:00:00Z",
  "end_time": "2026-02-15T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "status": "active",
  "project_id": "a09P000000DsCBuIRT",
  "committee_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_name": "Technical Steering Committee",
  "committee_type": "TSC",
  "committee_voting_status": true,
  "pseudo_anonymity": false,
  "total_voting_request_invitations": 25,
  "num_response_received": 10,
  "allow_abstain": false,
  "allow_vote_change": true,
  "created_by": {
    "id": "auth0|jdoe",
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane@example.com",
    "profile_picture": "https://example.com/jdoe.png"
  },
  "poll_questions": [...]
}
```

ITX returns the full `created_by` object (legacy polls may hold a bare string instead). The proxy keeps only `username` and `name`; see the Response Fields table.

---

## PUT /votes/{vote_uid} (Update Vote)

### LFXv2 Proxy API

**Endpoint**: `PUT /votes/{vote_uid}`

**Required permission**: `writer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
Content-Type: application/json
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Request Body**:

```json
{
  "name": "Q1 2026 TSC Election - Updated",
  "description": "Updated description",
  "end_time": "2026-02-20T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "committee_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_uids": ["a02bdbaf-53b1-4d47-bc04-dd7e459dd308"],
  "committee_filters": ["Voting Rep"],
  "poll_questions": [
    {
      "prompt": "Updated prompt",
      "type": "single_choice",
      "choices": [
        {"choice_text": "Option A"},
        {"choice_text": "Option B"}
      ]
    }
  ],
  "poll_comment_prompts": [
    {"prompt": "Comments?"}
  ],
  "pseudo_anonymity": true,
  "allow_abstain": true,
  "allow_vote_change": true,
  "quorum_percentage": 60,
  "winning_threshold_percentage": 60
}
```

`end_time_timezone` is required, as on create. Omitting it fails contract validation with a 400 before ITX is called, so ITX always receives an explicit timezone on every update. As on create, ITX rejects invalid timezone names with a 400, surfaced as a 400.

**Update method/count contract:** `PUT /votes/{uid}` keeps `poll_type` and `num_winners` optional. Omitted values remain absent from the upstream ITX request; neither the HTTP decoder, generated client/CLI nor converter supplies create defaults. The public OpenAPI contract permits omission, not JSON `null`; callers must omit these fields to retain existing settings. The current decoder also treats `null` as omission, but spec-validating clients or gateways may reject it. Explicit valid values are intentional replacements, including an explicit `generic` type. Empty/unknown types and counts outside 2–50 fail voting-service validation with 400 before ITX is called. This is not a general PATCH/merge API: the other required replacement fields remain required.

**Update vote change setting:** `allow_vote_change` is optional on `PUT /votes/{uid}` too. Omitting it leaves it out of the ITX request, so ITX keeps the stored value; an explicit `true` or `false` replaces it. The public OpenAPI contract permits omission, not JSON `null`; callers must omit the field to retain the stored setting. The current decoder also treats `null` as omission, but spec-validating clients or gateways may reject it.

Stored-value preservation is owned by ITX [#3428](https://github.com/linuxfoundation/lfx-self-serve/issues/3428), with the following update precedence:

| Effective method/count input | ITX #3428 behavior |
|---|---|
| Type omitted | Retain the stored type |
| Explicit valid type | Replace the stored type |
| Existing Meek STV, count omitted | Retain the stored count, including four; applies when type is omitted or explicitly repeats `meek_stv` |
| Effective Meek STV, explicit count | Use the supplied valid count |
| Explicit non-STV → Meek STV transition, count omitted | Use two winners |
| Effective non-STV | Do not retain a previous STV count |

The voting service does not choose a winner default on updates based on the request's decoded type; ITX resolves the effective type against storage. The Meek STV default in #2922 applies only to creates.

Merged ITX PR #285 also validates the resolved Meek STV winner count against **every replacement question's choice count**. An edit that preserves four winners but reduces a question to three choices returns 400 before persistence; it does not reset the stored count. The same bound applies to explicit winner counts and creation. Keep enough choices or explicitly select a valid smaller count.

**Frontend compatibility and release gate:** Self Serve's draft/publish updates omit both fields; PCC's disabled type control is included by `getRawValue`, so its explicit type remains supported. Neither frontend needs changes. Implement, verify with persisted readback, and release ITX #3428 **before** voting-service [#2974](https://github.com/linuxfoundation/lfx-self-serve/issues/2974). Old ITX still defaults an omitted type to `generic`; wire-omission tests alone do not prove preservation. Until the changed ITX version is available and paired smoke passes, this voting change is not release-ready. ITX's existing read-then-replace persistence is unchanged; no atomicity guarantee is added.

**Response** (200 OK):

```json
{
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election - Updated",
  "description": "Updated description",
  "last_modified_time": "2026-01-23T15:30:00Z",
  "end_time": "2026-02-20T23:59:59Z",
  "status": "disabled",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "committee_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "poll_type": "majority",
  "quorum_percentage": 60,
  "winning_threshold_percentage": 60,
  "poll_questions": [...]
}
```

**Majority rules on update:** ITX replaces the stored poll on every update and keeps `quorum_percentage` and `winning_threshold_percentage` only when the effective type is `majority`. An update that omits them clears any stored values, and a change to another type drops them. Callers editing a Majority vote must resend both values to keep them.

**Note**: Updates are only allowed when `status == "disabled"`

---

### ITX Service API (Underlying)

**Endpoint**: `PUT /v2/voting/poll/{poll_id}`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
Content-Type: application/json
x-scope: manage:voting
```

**Path Parameters**:

- `poll_id` (string, UUID): The poll identifier

**Request Body** (Note field name differences):

```json
{
  "name": "Q1 2026 TSC Election - Updated",
  "description": "Updated description",
  "end_time": "2026-02-20T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "project_id": "a09P000000DsCBuIRT",
  "committee_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_ids": ["a02bdbaf-53b1-4d47-bc04-dd7e459dd308"],
  "committee_filters": ["Voting Rep"],
  "poll_questions": [
    {
      "prompt": "Updated prompt",
      "type": "single_choice",
      "choices": ["Option A", "Option B"]
    }
  ],
  "poll_comment_prompts": [
    {"prompt": "Comments?"}
  ],
  "pseudo_anonymity": true,
  "poll_type": "majority",
  "allow_abstain": true,
  "allow_vote_change": true,
  "quorum_percentage": 60,
  "winning_threshold_percentage": 60
}
```

**Response** (200 OK):

```json
{
  "poll_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election - Updated",
  "description": "Updated description",
  "last_modified_time": "2026-01-23T15:30:00Z",
  "end_time": "2026-02-20T23:59:59Z",
  "status": "disabled",
  "project_id": "a09P000000DsCBuIRT",
  "committee_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "poll_questions": [...]
}
```

---

## DELETE /votes/{vote_uid} (Delete or Cancel Vote)

### LFXv2 Proxy API

**Endpoint**: `DELETE /votes/{vote_uid}`

**Required permission**: `writer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Response** (204 No Content):

```
(empty body)
```

**Behavior**:

| Current vote state | Result |
|---|---|
| `disabled` (draft) | Deleted: `204 No Content`; no notices are sent |
| `active` (before `end_time`) | Cancelled: `204 No Content`; the vote and its responses are permanently removed, recipients receive a cancellation email, and ITX removes the response records asynchronously |
| `ended` (ended early manually or automatically, or past its `end_time`) | `400 Bad Request` passed through from ITX (`ended polls cannot be deleted`) |
| Unknown or already-removed vote | `403 Forbidden` from Heimdall's `writer` check when OpenFGA is enabled (the deployed default), because the vote has no relations; `404 Not Found` passed through from ITX when OpenFGA is disabled, or for a repeated delete that arrives before the vote's relations are removed |

Cancellation is irreversible. Unlike `POST /votes/{vote_uid}/end`, which preserves the vote and its results, it removes the vote. A draft past its `end_time` is still deletable, because ITX treats only non-draft votes past their `end_time` as ended. The authority is `writer` on `vote:{vote_uid}`: any user holding that relation can delete or cancel the vote, not only the user who created it, and ordinary voters cannot cancel it.

---

### ITX Service API (Underlying)

**Endpoint**: `DELETE /v2/voting/poll/{poll_id}`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Path Parameters**:

- `poll_id` (string, UUID): The poll identifier

**Response** (200 OK or 204 No Content):

```
(empty body)
```

---

## Field Mapping Reference

### Request Fields (LFXv2 → ITX)

| LFXv2 API Field | ITX API Field | Notes |
|-----------------|---------------|-------|
| `project_uid` | `project_id` | Salesforce ID format |
| `committee_uid` | `committee_id` | UUID format |
| `committee_uids` | `committee_ids` | Array of UUIDs |
| `poll_questions[].choices[].choice_text` | `choices[]` | Flattened to string array in ITX request |
| `allow_vote_change` | `allow_vote_change` | Optional; sent only when provided. Omitted → ITX defaults to `true` on create and keeps the stored value on update |

### Response Fields (ITX → LFXv2)

| ITX API Field | LFXv2 API Field | Notes |
|---------------|-----------------|-------|
| `poll_id` | `vote_uid` | UUID |
| `project_id` | `project_uid` | Salesforce ID |
| `committee_id` | `committee_uid` | UUID |
| `choices[]` | `poll_questions[].choices[]` | Expanded to objects with `choice_id` and `choice_text` |
| `allow_vote_change` | `allow_vote_change` | Always a boolean on vote, ballot and vote-link reads; absent upstream (legacy) → `true` |
| `quorum_percentage`, `winning_threshold_percentage` | `quorum_percentage`, `winning_threshold_percentage` | Majority votes only; passed through as stored on vote reads and on create, update, extend and end responses; omitted when ITX stores none; indexed on vote documents |
| `created_by` | `created_by` | Vote reads only. `username` and `name` only (`id`, `email`, `profile_picture` dropped); omitted when not recorded, a legacy bare string, or a machine client (`<id>@clients`) |
| `can_change_vote` | `can_change_vote` (ballot reads), `ballot.can_change_vote` (vote-link ballot) | Passed through; omitted when ITX omits it, never computed by the proxy |
| `num_response_received`, `total_voting_request_invitations` (poll) | `would_end_vote` (ballot reads), `ballot.would_end_vote` (vote-link ballot) | Computed by the proxy; counts never returned on vote links |

---

## Error Responses

### LFXv2 Proxy Errors

The proxy returns consistent error responses:

```json
{
  "message": "Invalid request: missing required field 'name'",
  "code": "BAD_REQUEST"
}
```

HTTP Status Codes:

- `400` - Bad Request (validation errors)
- `401` - Unauthorized (invalid/missing JWT)
- `403` - Forbidden (insufficient permissions)
- `404` - Not Found (vote does not exist)
- `409` - Conflict (business rule violation). Ballot updates (`PUT /vote_responses/{vote_response_uid}`, `PUT /vote_links/responses`) return 409 with ITX's message `this poll does not allow changing a submitted vote` when the vote's `allow_vote_change` is `false`
- `412` - Precondition Failed. The `If-Match` sent on an update no longer matches the vote or ballot's current revision (see Optimistic concurrency below)
- `500` - Internal Server Error
- `503` - Service Unavailable (ITX service down)

### Optimistic concurrency (ETag / If-Match)

`GET /votes/{uid}` and `GET /vote_responses/{vote_response_uid}` return an `ETag` response header naming the resource's current revision, as a bare number (for example `ETag: 7`, the same format as the project and committee services). Create and update responses return no `ETag`; fetch the resource again before the next update.

The `ETag` is the record's revision, for use with `If-Match`. It is not a validator for the response body: the body includes values that can change without the revision changing (for the vote, email delivery metadata and values derived from the poll; for the poll, counts). Do not use it for `If-None-Match` or caching; the service does not support conditional `GET`s.

`PUT /votes/{uid}` and `PUT /vote_responses/{vote_response_uid}` accept an optional `If-Match` request header carrying the `ETag` from the GET:

- Matching revision: the update is applied.
- Stale revision: `412 Precondition Failed` with ITX's message; fetch the resource again and retry.
- Not a non-negative number, plain (`7`) or quoted (`"7"`) (the wildcard `*`, weak `W/"7"`, signed or other values): `400`. An empty value means no precondition.
- Header omitted: the update is applied without a check. `If-Match` is optional for now so existing clients keep working; it will become required once clients send it.

Not covered: `PUT /vote_links/responses`, the other `/vote_links/*` token endpoints, and `enable_vote` take no `If-Match`, so they are never rejected as stale. They still advance the revision, so a client holding an older `ETag` gets a `412` on its next update.

A ballot's revision changes only when its ballot content or membership changes. Email delivery tracking (opens, clicks, bounces) does not change it, so a voter's email activity cannot invalidate their `ETag`. The `ETag` is meant for `If-Match` on updates; do not use it to cache or revalidate the GET response.

### ITX Service Errors

ITX returns various error formats. The proxy normalizes these into the LFXv2 error format.

Example ITX Error:

```json
{
  "error": "Poll not found",
  "status": 404
}
```

Maps to LFXv2:

```json
{
  "message": "Poll not found",
  "code": "NOT_FOUND"
}
```

---

## Authentication Flow

### LFXv2 Proxy Flow

1. Client sends request with Heimdall JWT token
2. Proxy validates JWT using Heimdall JWKS
3. Proxy extracts principal (user ID) from JWT
4. Proxy obtains OAuth2 M2M token for ITX (cached)
5. Proxy calls ITX API with M2M token
6. Proxy translates response fields
7. Client receives response

### Headers Added by Proxy

The proxy adds these headers when calling ITX:

```http
Authorization: Bearer <oauth2-m2m-token-from-auth0>
Content-Type: application/json
Accept: application/json
x-scope: manage:voting
```

---

## Business Rules

### Vote Status Lifecycle

| Status | Can Update? | Can Delete? | Can Activate? | Description |
|--------|-------------|-------------|---------------|-------------|
| `disabled` | ✅ Yes | ✅ Yes | ✅ Yes | Initial state, not yet sent |
| `active` | ❌ No | ✅ Yes (cancels) | N/A | Currently accepting votes |
| `ended` | ❌ No | ❌ No | N/A | Voting period closed |

Deleting an active vote cancels it (see [DELETE /votes/{vote_uid}](#delete-votesvote_uid-delete-or-cancel-vote)). `ended` includes votes ended early, manually or automatically, and votes past their `end_time`.

### Poll Types

| Type | Description | `num_winners` |
|------|-------------|---------------|
| `generic` | Simple poll | Not used; forwarded only if explicitly provided |
| `condorcet_irv` | Condorcet IRV voting | Not used; forwarded only if explicitly provided |
| `instant_runoff_vote` | Instant runoff voting | Not used; forwarded only if explicitly provided |
| `meek_stv` | Meek STV (Single Transferable Vote) | Optional; defaults to 2 on create when omitted, must be 2–50 when provided; omitted update counts are resolved by ITX |
| `majority` | Majority vote, with optional `quorum_percentage` and `winning_threshold_percentage` | Not used; forwarded only if explicitly provided |

`num_winners` is sent upstream only when explicitly provided in the request — the one exception is a `meek_stv` create, which defaults to 2 winners when omitted. All updates leave omitted counts absent from the ITX request, including explicit `meek_stv` updates, so ITX can preserve the stored count or resolve a method transition as described above. Responses omit `num_winners` entirely when no winner count is stored upstream.

For `majority` votes, `quorum_percentage` and `winning_threshold_percentage` are forwarded when provided. The voting service accepts 0–100; ITX rejects values outside 1–100 with a 400 and stores them only for `majority`. ITX computes no Majority winner on the results endpoint; clients judge the outcome from the vote counts and these two values.

---

## POST /votes/{vote_uid}/extend (Extend Vote)

### LFXv2 Proxy API

**Endpoint**: `POST /votes/{vote_uid}/extend`

**Required permission**: `writer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
Content-Type: application/json
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Request Body**:

```json
{
  "end_time": "2026-03-01T23:59:59Z",
  "end_time_timezone": "America/New_York"
}
```

`end_time_timezone` is required, as on create and update. Omitting it fails contract validation with a 400 before ITX is called; ITX rejects invalid timezone names with a 400, surfaced as a 400.

**Response** (200 OK):

```json
{
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "name": "Q1 2026 TSC Election",
  "description": "Technical Steering Committee Election for Q1 2026",
  "creation_time": "2026-01-23T10:00:00Z",
  "last_modified_time": "2026-02-20T09:00:00Z",
  "end_time": "2026-03-01T23:59:59Z",
  "end_time_timezone": "America/New_York",
  "status": "active",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "committee_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "committee_name": "Technical Steering Committee",
  "committee_type": "TSC",
  "committee_voting_status": true,
  "pseudo_anonymity": false,
  "total_voting_request_invitations": 25,
  "num_response_received": 10,
  "allow_abstain": false,
  "allow_vote_change": true,
  "poll_questions": [...]
}
```

---

### ITX Service API (Underlying)

**Endpoint**: `POST /v2/voting/poll/{poll_id}/extend`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
Content-Type: application/json
x-scope: manage:voting
```

**Request Body**:

```json
{
  "end_time": "2026-03-01T23:59:59Z",
  "end_time_timezone": "America/New_York"
}
```

**Response** (200 OK): Same structure as ITX `GetPoll` response (see GET above).

---

## POST /votes/{vote_uid}/end (End Vote)

### LFXv2 Proxy API

**Endpoint**: `POST /votes/{vote_uid}/end`

**Required permission**: `writer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Request Body**: None (there is no `reason` field; ITX records no reason for an early end)

**Response** (200 OK): Same structure as `GET /votes/{vote_uid}`. For an active vote the result has `status: "ended"`, `early_end_time` set to the moment the vote was ended, and the original `end_time` preserved.

**Behavior**:

| Current vote state | Result |
|---|---|
| `active` | Ended: `status: "ended"`, `early_end_time` stamped, `end_time` preserved |
| `ended` | `200 OK` with the current state (idempotent no-op) |
| `disabled` | `409 Conflict` — the service reads the vote from ITX first and never calls the ITX end endpoint |
| `active` but already past its scheduled `end_time` | `400 Bad Request` passed through from ITX (`poll is already past its scheduled end time`) |

Extending an ended vote reactivates it and clears `early_end_time` (see the `extend` section above). Status changes flow through the same NATS KV eventing path as any other status change.

Ending keeps the vote and its results; to remove an active vote instead, cancel it with `DELETE /votes/{vote_uid}`.

---

### ITX Service API (Underlying)

**Endpoint**: `POST /v2/voting/poll/{poll_id}/end`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Request Body**: None

**Response** (200 OK): Same structure as ITX `GetPoll` response (see GET above).

**Errors**: ITX returns `400` for a disabled poll (`poll has not started`) and for an active poll past its `end_time`, `409` when a concurrent extend wins the race, and `404` when the poll does not exist.

---

## PUT /votes/{vote_uid}/enable (Enable Vote)

### LFXv2 Proxy API

**Endpoint**: `PUT /votes/{vote_uid}/enable`

**Required permission**: `writer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Request Body**: None

**Response** (204 No Content):

```
(empty body)
```

**Note**: Transitions a vote from `disabled` to `active`, sending ballot emails to all recipients.

---

### ITX Service API (Underlying)

**Endpoint**: `PUT /v2/voting/poll/{poll_id}/enable`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Response** (200 OK or 204 No Content):

```
(empty body)
```

---

## POST /votes/{vote_uid}/bulk_resend (Bulk Resend Vote Emails)

### LFXv2 Proxy API

**Endpoint**: `POST /votes/{vote_uid}/bulk_resend`

**Required permission**: `writer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
Content-Type: application/json
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Request Body**:

```json
{
  "recipient_ids": [
    "cba14f40-1636-11ec-9621-0242ac130002",
    "cba14f40-1636-11ec-9621-0242ac130003"
  ],
  "personalized_links": true
}
```

- `recipient_ids` (required): **vote response (ballot) UIDs** — the ITX `vote_id` of each recipient's ballot, not user IDs. ITX rejects the whole request with a 400 if any ID is not an active ballot of this vote whose voter is still a committee member.
- `personalized_links` (optional, default `false`): when `true`, each recipient's email links to a personal HMAC-signed URL that lets them submit or update their vote response without logging in (see [Personalized Vote Links](vote-links.md)). Returns 503 if the service has no signing keys configured, and 400 if `recipient_ids` is empty.

**Response** (204 No Content):

```
(empty body)
```

---

### ITX Service API (Underlying)

**Endpoint**: `POST /v2/voting/poll/{poll_id}/bulk_resend`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
Content-Type: application/json
x-scope: manage:voting
```

**Request Body** (`personalized_links` false or omitted — unchanged):

```json
{
  "recipient_ids": ["cba14f40-1636-11ec-9621-0242ac130002"]
}
```

**Request Body** (`personalized_links: true`):

```json
{
  "recipient_ids": ["cba14f40-1636-11ec-9621-0242ac130002"],
  "recipient_links": {
    "cba14f40-1636-11ec-9621-0242ac130002": "https://app.lfx.dev/votes/8f3c2a1e-4b5d-4e6f-9a7b-1c2d3e4f5a6b#vote_token=<signed-vote-token>"
  }
}
```

**Note**: `recipient_ids` are passed through to ITX without transformation. `recipient_links` is keyed by `vote_id`; ITX uses each value as that recipient's `VotingLink` in place of the standard Self Serve link. **`recipient_links` requires ITX support** — see [Personalized Vote Links](vote-links.md#itx-dependency).

**Response** (200 OK or 204 No Content):

```
(empty body)
```

---

## GET /votes/{vote_uid}/results (Get Vote Results)

### LFXv2 Proxy API

**Endpoint**: `GET /votes/{vote_uid}/results`

**Required permission**: `results_viewer` on `vote:{vote_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_uid` (string, UUID): The vote identifier

**Response** (200 OK):

```json
{
  "num_recipients": 25,
  "num_votes_cast": 18,
  "num_abstained": 2,
  "poll_end_time": "2026-02-15T23:59:59Z",
  "poll_end_time_timezone": "America/New_York",
  "poll_results": [
    {
      "question": {
        "question_id": "q1-uuid",
        "prompt": "Select up to 5 TSC members",
        "type": "multiple_choice",
        "choices": [
          {"choice_id": "c1-uuid", "choice_text": "Alice Johnson"},
          {"choice_id": "c2-uuid", "choice_text": "Bob Smith"}
        ]
      },
      "generic_choice_votes": [
        {"choice_id": "c1-uuid", "vote_count": 14, "percentage": 77.8},
        {"choice_id": "c2-uuid", "vote_count": 10, "percentage": 55.6}
      ],
      "ranked_choice_winner_info": {"poll_choices": [], "condorcet_irv_used_for_eliminations": false}
    }
  ],
  "comment_results": [
    {
      "prompt": {"prompt_id": "p1-uuid", "prompt": "Any additional comments?"},
      "responses": [
        {
          "vote_id": "v1-uuid",
          "user_id": "example-user-id",
          "comment_text": "Great candidates this year.",
          "user_name": "Example User",
          "profile_picture": "https://example.org/avatar.png",
          "vote_creation_time": "2026-02-10T15:04:05Z",
          "abstained": false
        },
        {
          "vote_id": "v2-uuid",
          "user_id": "example-user-id-2",
          "comment_text": "No objections.",
          "user_name": "Example Voter",
          "profile_picture": "https://example.org/avatar2.png",
          "vote_creation_time": "2026-02-11T09:30:00Z",
          "abstained": false
        }
      ]
    }
  ]
}
```

#### Held and final pseudo-anonymous results

For a pseudo-anonymous vote (`pseudo_anonymity: true`), ITX withholds results until the vote ends. V2 forwards what ITX supplies and does not decide, infer or enforce the hold itself.

Held response (synthetic example) — only the flag, participation counts and deadline are returned:

```json
{
  "results_held": true,
  "num_recipients": 25,
  "num_votes_cast": 18,
  "poll_end_time": "2030-02-15T23:59:59Z",
  "poll_end_time_timezone": "America/New_York"
}
```

Final response for an ended pseudo-anonymous vote (synthetic example) — comments carry text only, in the order ITX returned them, and duplicate text is not merged:

```json
{
  "num_recipients": 25,
  "num_votes_cast": 18,
  "num_abstained": 2,
  "poll_end_time": "2030-02-15T23:59:59Z",
  "comment_results": [
    {
      "prompt": {"prompt_id": "c02bdbaf-53b1-4d47-bc04-dd7e459dd308", "prompt": "Any additional comments?"},
      "responses": [
        {"comment_text": "No objections."},
        {"comment_text": "No objections."}
      ]
    }
  ]
}
```

Field presence:

| Field | Meaning when present | Meaning when absent |
| --- | --- | --- |
| `results_held` | `true`: results are withheld. `false`: supplied explicitly by ITX and preserved as-is. | Not a held or final signal on its own. V2 never fills in `false`. Clients must not treat absence as a final state independently of the vote's own status. |
| `poll_results`, `num_abstained`, `comment_results` | Result data ITX supplied. An explicit `num_abstained: 0` is preserved. | Not available (for example while results are held). Clients must not substitute zero counts. |
| `comment_results[].responses[].vote_id`, `vote_creation_time`, `abstained` | Supplied for named votes, including `abstained: false`. | Omitted for ended pseudo-anonymous comments. Clients must not rely on them for tracking. |
| `comment_results[].responses[].user_id`, `user_name`, `profile_picture` | Supplied for named votes. | Omitted for pseudo-anonymous votes. |

Named-vote results are unchanged: ballot identifiers, legitimate zero counts and explicit `abstained` true/false values are preserved. Only comment response identifiers in `comment_results[].responses[]` are affected; ballot identifiers used for ballot submission, personal responses and manager views are not removed.

Optional top-level arrays (`poll_results`, `comment_results`) follow the standard Goa encoder, so an empty array is omitted rather than serialized as `[]`; an exact `[]` versus absent distinction is not guaranteed. The per-prompt `responses` array remains required and is always an array.

**Callers and rollout**: Direct V2 callers must honor `results_held` and the optional fields above; Self Serve normalizes its own held response arrays but that handling does not apply to other clients. Because these fields are now optional in the published schema, clients generated from an earlier schema may reject held or text-only responses until regenerated. The backend privacy restriction comes from ITX (ITX #3920, tracked with Self Serve #3913/#3916) and must be deployed there; V2 alone stays compatible with legacy full results but does not independently withhold data.

**Note**: `ranked_choice_votes`, `irv_round_summary`, and `meek_stv_round_summary` are populated only for the corresponding `poll_type` values (`condorcet_irv`, `instant_runoff_vote`, `meek_stv`). For `generic` and `majority` polls, only `generic_choice_votes` is populated, and ITX computes no winner for `majority`. Unpopulated optional keys are omitted from the response entirely (never serialized as `null` or `[]`), which is why the example above has no `ranked_choice_votes` / `irv_round_summary` / `meek_stv_round_summary` keys. `ranked_choice_winner_info` is always present (ITX emits it for every poll type), with `poll_choices: []` when no winner has been determined (the HTTP encoder normalizes nil choices to an empty array). On comment responses, `user_id`, `user_name`, and `profile_picture` are absent entirely when the poll has `pseudo_anonymity` enabled.

#### Meek STV round summary

Meek STV transfers fractions of ballots, so ITX computes the quota and most round counts as decimals and rounds them to two places before returning them. V2 passes these values through unchanged: it does not truncate them or round them again.

| Field | Type | Meaning |
| --- | --- | --- |
| `round_number` | integer | Round number |
| `total_votes` | integer | Total votes in this round |
| `threshold` | number (decimal) | Quota needed to be elected |
| `exhausted_votes` | number (decimal) | Exhausted ballots in this round |
| `votes[].vote_count` | number (decimal) | Votes held by each choice in this round |
| `elected_choices[].vote_count` | number (decimal) | Votes held by a choice elected this round |
| `elected_choices[].surplus_votes` | number (decimal) | Votes over the quota for that elected choice |
| `eliminated_choices[].vote_count` | number (decimal) | Votes held by a choice eliminated this round |
| `transferred_votes[].vote_count` | number (decimal) | Votes a choice received from an eliminated choice |
| `surplus_votes[].vote_count` | number (decimal) | Surplus votes a choice received from an elected choice |

Whole values are serialized without a decimal point (`11`, not `11.0`), so results with only whole numbers are byte-for-byte unchanged. The published schema types the decimal fields as `number` (`format: double`); clients generated from an earlier schema that typed them as integers must be regenerated before they can read decimal results.

Example Meek STV round (synthetic):

```json
{
  "round_number": 2,
  "total_votes": 10,
  "threshold": 3.33,
  "exhausted_votes": 0.67,
  "message": "",
  "votes": [
    {"choice_id": "a", "vote_count": 3.34},
    {"choice_id": "b", "vote_count": 3.33},
    {"choice_id": "c", "vote_count": 2.66}
  ],
  "elected_choices": [
    {"choice_id": "a", "vote_count": 3.34, "surplus_votes": 0.01}
  ],
  "transferred_votes": [
    {"choice_id": "b", "vote_count": 0.33}
  ]
}
```

---

### ITX Service API (Underlying)

**Endpoint**: `GET /v2/voting/poll/{poll_id}/results`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Response**: Same structure — results are passed through from ITX without field transformation. Optional fields ITX omits (`results_held`, `num_abstained`, comment `vote_id`/`vote_creation_time`/`abstained`) stay absent in the V2 response.

---

## POST /vote_responses (Submit Vote Response)

### LFXv2 Proxy API

**Endpoint**: `POST /vote_responses`

**Required permission**: `owner` on `vote_response:{vote_response_uid}` (from request body)

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
Content-Type: application/json
```

**Request Body** — standard choice (`vote_response_uid` is provided in the body, not the path):

```json
{
  "vote_response_uid": "vr-uuid-123",
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "abstain": false,
  "user_vote_content": [
    {
      "question_id": "q1-uuid",
      "choice_ids": ["c1-uuid", "c3-uuid"]
    }
  ]
}
```

**Request Body** — ranked choice:

```json
{
  "vote_response_uid": "vr-uuid-123",
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "abstain": false,
  "user_vote_content": [
    {
      "question_id": "q1-uuid",
      "ranked_choices": [
        {"choice_id": "c1-uuid", "choice_rank": 1},
        {"choice_id": "c2-uuid", "choice_rank": 2}
      ]
    }
  ]
}
```

**Request Body** — abstain:

```json
{
  "vote_response_uid": "vr-uuid-123",
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "abstain": true,
  "user_vote_content": []
}
```

**Response** (204 No Content):

```
(empty body)
```

---

### ITX Service API (Underlying)

**Endpoint**: `POST /v2/voting/vote`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
Content-Type: application/json
x-scope: manage:voting
```

**Note**: `vote_uid` is passed as `poll_id` to ITX. No ID mapping is applied to vote response identifiers — they are UUIDs in both systems.

**Request Body**:

```json
{
  "vote_id": "vote-response-uuid",
  "poll_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "abstain": false,
  "user_vote_content": [
    {
      "question_id": "q1-uuid",
      "choice_ids": ["c1-uuid", "c3-uuid"]
    }
  ]
}
```

**Response** (200 OK or 204 No Content):

```
(empty body)
```

---

## GET /vote_responses/{vote_response_uid} (Get Vote Response)

### LFXv2 Proxy API

**Endpoint**: `GET /vote_responses/{vote_response_uid}`

**Required permission**: `auditor` on `vote_response:{vote_response_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_response_uid` (string, UUID): The vote response identifier

**Response** (200 OK):

```json
{
  "vote_response_uid": "vr-uuid-123",
  "vote_uid": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
  "project_uid": "c01adbaf-53b1-4d47-bc04-dd7e459dd301",
  "vote_status": "responded",
  "abstained": false,
  "allow_abstain": false,
  "allow_vote_change": true,
  "can_change_vote": true,
  "would_end_vote": false,
  "vote_creation_time": "2026-01-25T14:30:00Z",
  "user_name": "Alice Johnson",
  "profile_picture": "https://example.com/alice.jpg",
  "user_id": "user-uuid-alice",
  "user_email": "alice@example.com",
  "user_role": "Voting Rep",
  "user_voting_status": "voted",
  "user_org_name": "Acme Corp",
  "user_org_id": "org-uuid-acme",
  "ses_message_id": "ses-msg-id-123",
  "ses_message_last_sent_time": "2026-01-24T10:00:00Z",
  "ses_delivery_successful": true,
  "ses_email_opened": true,
  "ses_email_opened_last_time": "2026-01-24T11:30:00Z",
  "ses_link_clicked": true,
  "ses_link_clicked_last_time": "2026-01-25T14:28:00Z",
  "ses_bounce_type": "",
  "ses_bounce_subtype": "",
  "ses_complaint_exists": false,
  "ses_complaint_type": "",
  "ses_complaint_date": null,
  "poll_answers": [
    {
      "question_id": "q1-uuid",
      "prompt": "Select up to 5 TSC members",
      "type": "multiple_choice",
      "user_choice": [
        {"choice_id": "c1-uuid", "choice_text": "Alice Johnson"},
        {"choice_id": "c3-uuid", "choice_text": "Carol White"}
      ],
      "ranked_user_choice": []
    }
  ]
}
```

**Note**: The `ses_*` fields reflect email delivery and engagement tracking from AWS SES. `project_uid` is mapped from the ITX v1 Salesforce ID back to a LFXv2 UUID.

**Vote change fields**: `allow_vote_change` is inherited from the vote and always present; votes created before the setting existed report `true`. `can_change_vote` is ITX's answer to whether this ballot can still be changed with `PUT /vote_responses/{vote_response_uid}`: `true` only when the ballot has been submitted, the voter has not been removed, the vote allows changes, and the vote is active and before its end time. The proxy passes it through unchanged and omits it when ITX does not report it; it never computes or defaults the value.

**Last-voter signal**: `would_end_vote` is always present. It is `true` when submitting this
pending ballot now would be the final response that ends the vote: the ballot's
`vote_status` is `awaiting_response`, the voter has not been removed, the vote is `active`,
it has at least one invitation, and `num_response_received + 1 >= total_voting_request_invitations`.
This mirrors ITX's own auto-end check, which ends the vote once every invited voter has
responded. The proxy computes it from ITX's poll counts. It is `false` for submitted ballots
(changing a response never ends the vote), removed voters, and ended or disabled votes.
When the proxy cannot read the vote's counts, it still returns the ballot, with
`would_end_vote: false`. It describes the moment of the read and can change if another voter responds or a voter
is added or removed afterwards.

**Consistency and failure limits**: This is an advisory signal, not a reservation or a
guarantee of closure. ITX's poll read recomputes `num_response_received` from non-removed
submitted ballots using strongly consistent reads, and `total_voting_request_invitations`
excludes removed voters. If ITX cannot reconcile the invitations with the vote index, the
poll read fails (HTTP 500) rather than returning a stale count, and this ballot read then
reports `would_end_vote: false` instead of failing. Auto-end uses the stored poll counter instead, and counters that drifted before the
atomic membership-update fix are not repaired by a ballot read. If ITX saves a ballot but
its separate response-count increment fails, the submission still succeeds (HTTP 201
upstream), but the stored counter may prevent auto-end; the vote can remain open until its
scheduled or manual end. Re-reading before submit picks up responses made since the last
read but cannot make the read and submission atomic. The V2 signal does not override ITX's
final submit-time checks.

---

### ITX Service API (Underlying)

**Endpoint**: `GET /v2/voting/vote/{vote_id}`

For a pending ballot (`vote_status` `awaiting_response`, voter not removed), the proxy also calls
`GET /v2/voting/poll/{poll_id}` to compute `would_end_vote`. Its advisory context deadline is
at most five seconds after the lookup starts, capped at ten seconds from service entry
(including the required ballot read and ID mapping). An earlier caller deadline shortens
it further, reserving one second for the response; an exhausted advisory budget skips the
call. If the lookup returns an error, including a context timeout, the proxy logs a warning
and returns the ballot with `would_end_vote: false`. Other ballots skip it. These deadlines
bound context-aware ITX HTTP work, not a wall-clock guarantee: existing OAuth token-renewal
waits use a background context and can still outlast the advisory deadline. Required ballot
reads and personalized vote-link reads retain their existing timeouts.

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Response**: Same structure with ITX field names — `vote_response_uid` is `vote_id`, `vote_uid` is `poll_id`, and `project_uid` is `project_id` (Salesforce ID format).

---

## PUT /vote_responses/{vote_response_uid} (Update Vote Response)

### LFXv2 Proxy API

**Endpoint**: `PUT /vote_responses/{vote_response_uid}`

**Required permission**: `owner` on `vote_response:{vote_response_uid}`

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
Content-Type: application/json
```

**Path Parameters**:

- `vote_response_uid` (string, UUID): The vote response identifier

**Request Body**:

```json
{
  "abstain": false,
  "user_vote_content": [
    {
      "question_id": "q1-uuid",
      "choice_ids": ["c2-uuid", "c3-uuid"]
    }
  ]
}
```

**Response** (204 No Content):

```
(empty body)
```

**Errors**: `409` with ITX's message when the vote's `allow_vote_change` is `false` and a ballot was already submitted:

```json
{ "code": "409", "message": "this poll does not allow changing a submitted vote" }
```

An ended vote still returns ITX's `400` first. A repeated first submission keeps ITX's existing `400`.

---

### ITX Service API (Underlying)

**Endpoint**: `PUT /v2/voting/vote/{vote_id}`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
Content-Type: application/json
x-scope: manage:voting
```

**Request Body**: Same structure as create. No ID mapping applied to vote response fields.

**Response** (200 OK or 204 No Content):

```
(empty body)
```

---

## POST /vote_responses/{vote_response_uid}/resend (Resend Vote Email)

### LFXv2 Proxy API

**Endpoint**: `POST /vote_responses/{vote_response_uid}/resend`

**Required permission**: `writer` on `vote_response:{vote_response_uid}` — the voter who owns the response, or people who can manage the vote. The relation is defined as `owner or writer from vote`: the response's `owner`, plus `writer` on the parent vote (the same permission as bulk resend). Other voters in the same vote cannot resend it.

> **Deployment order:** `vote_response#writer` is defined by lfx-platform OpenFGA model 18.3.0 ([lfx-v2-helm#194](https://github.com/linuxfoundation/lfx-v2-helm/pull/194)). Release that model before deploying this service's chart. On an older model the relation does not exist, so the check fails and every single-voter resend is refused, including for vote managers.

**Headers**:

```http
Authorization: Bearer <heimdall-jwt-token>
```

**Path Parameters**:

- `vote_response_uid` (string, UUID): The vote response identifier

**Request Body**: None

**Response** (204 No Content):

```
(empty body)
```

---

### ITX Service API (Underlying)

**Endpoint**: `POST /v2/voting/vote/{vote_id}/resend`

**Headers**:

```http
Authorization: Bearer <oauth2-m2m-token>
x-scope: manage:voting
```

**Response** (200 OK or 204 No Content):

```
(empty body)
```

---

## POST /vote_links/responses (Submit Vote Response by Link)

### LFXv2 Proxy API

**Endpoint**: `POST /vote_links/responses`

**Required permission**: none — Heimdall admits the request anonymously. The `vote_token` from a personalized vote link is the only authorization; the service verifies its HMAC signature. See [Personalized Vote Links](vote-links.md).

**Headers**:

```http
Content-Type: application/json
```

**Request Body**:

```json
{
  "vote_token": "<signed-vote-token>",
  "user_vote_content": [
    {
      "question_id": "a02bdbaf-53b1-4d47-bc04-dd7e459dd308",
      "choice_ids": ["b03cdbaf-53b1-4d47-bc04-dd7e459dd309"]
    }
  ],
  "abstain": false,
  "comment_responses": []
}
```

The ballot is identified **only** by the token. The body has no `vote_response_uid`, and any such field is ignored.

**Response** (204 No Content). Errors:

| Status | Cause |
|---|---|
| 400 | Payload validation, or ITX rejection (`poll has ended`, `vote is not awaiting response`, `vote cannot be submitted for a removed voter`, ...) |
| 404 | `invalid voting link` — malformed, tampered, or unknown-key token |
| 503 | Personalized vote links are not configured on this service |

### ITX Service API (Underlying)

`POST /v2/voting/vote` with `vote_id` set to the token's vote response UID — identical to [POST /vote_responses](#post-vote_responses-submit-vote-response).

---

## POST /vote_links/ballot (Get Ballot by Link)

### LFXv2 Proxy API

**Endpoint**: `POST /vote_links/ballot`

**Required permission**: none. Heimdall admits the request anonymously; the `vote_token` is the only authorization. See [Personalized Vote Links](vote-links.md#reading-the-ballot).

**Request Body**:

```json
{ "vote_token": "<signed-vote-token>" }
```

**Response** (200 OK):

```json
{
  "vote_uid": "8f3c2a1e-4b5d-4e6f-9a7b-1c2d3e4f5a6b",
  "project_uid": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "project_slug": "cncf",
  "name": "TSC election",
  "description": "Pick one",
  "status": "active",
  "end_time": "2026-12-01T23:59:59Z",
  "poll_type": "generic",
  "allow_abstain": true,
  "allow_vote_change": true,
  "pseudo_anonymity": false,
  "poll_questions": [
    { "question_id": "q1", "prompt": "Who?", "type": "single_choice",
      "choices": [ { "choice_id": "c-a", "choice_text": "Alice" } ] }
  ],
  "ballot": {
    "vote_status": "responded",
    "already_voted": true,
    "voter_removed": false,
    "can_change_vote": true,
    "would_end_vote": false,
    "abstained": false,
    "poll_answers": [ { "question_id": "q1", "prompt": "Who?", "type": "single_choice",
      "user_choice": [ { "choice_id": "c-a", "choice_text": "Alice" } ] } ],
    "comment_responses": []
  }
}
```

- `ballot.abstained`, `ballot.poll_answers` and `ballot.comment_responses` are present only after voting, and never on pseudo-anonymous votes. If ITX omits `pseudo_anonymity` or returns `null`, the vote is treated (and reported) as pseudo-anonymous.
- Optional vote fields (`end_time_timezone`, `early_end_time`, `num_winners`, `poll_comment_prompts`) follow the same rules as `GET /votes/{vote_uid}`.
- `project_uid` is the v2 project UID. `project_slug` is ITX's poll `project_name`, which holds the slug, and is omitted when empty or when the link's recipient cannot view the project (see [Project name visibility](#project-name-visibility)). Use the query service for other project details.
- `allow_vote_change` (from the vote; legacy votes report `true`) and `ballot.can_change_vote` (passed through from ITX, omitted when ITX omits it) are returned on regular and pseudo-anonymous votes alike. Neither reveals ballot contents.
- `ballot.would_end_vote` is always present and follows the same rule as `would_end_vote` on
  [GET /vote_responses/{vote_response_uid}](#get-vote_responsesvote_response_uid-get-vote-response):
  `true` only when submitting this pending ballot now would be the final response that
  ends the vote. It is computed by the proxy from the poll's `num_response_received` and
  `total_voting_request_invitations`, which are never returned. It is returned on
  pseudo-anonymous votes too and describes the moment of the read.

**Errors**: 404 `invalid voting link` (bad token, or the ballot isn't part of the token's vote), 404 from ITX (deleted vote or ballot), 500 (ITX could not read the vote's response counts), 503 (not configured, ITX unavailable, or the project ID can't be mapped).

### ITX Service API (Underlying)

`GET /v2/voting/vote/{vote_id}` (ballot from the token's `r`), then `GET /v2/voting/poll/{poll_id}` (vote from the token's `v`). The ITX vote response's `voter_removed` field is mapped to `ballot.voter_removed`. The poll's `project_id` (SFID) is mapped to `project_uid` via `lfx.lookup_v1_mapping`.

---

## PUT /vote_links/responses (Update Vote Response by Link)

### LFXv2 Proxy API

**Endpoint**: `PUT /vote_links/responses`

**Required permission**: none — authorized by `vote_token`, as for `POST /vote_links/responses`.

**Request Body**: same fields as `POST /vote_links/responses`. As with `PUT /vote_responses/{vote_response_uid}`, omitting `comment_responses` preserves existing comments; including it (even as `[]`) replaces them.

**Response** (204 No Content). Errors are as for `POST /vote_links/responses`; ITX returns 400 when no ballot has been submitted yet (`vote_status != responded`), and 409 `this poll does not allow changing a submitted vote` when the vote's `allow_vote_change` is `false`.

### ITX Service API (Underlying)

`PUT /v2/voting/vote/{vote_id}` with `vote_id` from the token — identical to [PUT /vote_responses/{vote_response_uid}](#put-vote_responsesvote_response_uid-update-vote-response).

---

## Notes for Developers

1. **ID Format**: LFXv2 uses `_uid` suffix for consistency, but these map to ITX `_id` fields
2. **Choice Structure**: In requests to ITX, choices are sent as string arrays. In responses, they come back as objects with IDs
3. **Authentication**: The proxy handles all Auth0 OAuth2 M2M token management internally
4. **Caching**: M2M tokens are cached and automatically refreshed
5. **Error Translation**: All ITX errors are normalized to LFXv2 error format
6. **Field Mapping**: The proxy automatically maps between `*_uid` and `*_id` fields
