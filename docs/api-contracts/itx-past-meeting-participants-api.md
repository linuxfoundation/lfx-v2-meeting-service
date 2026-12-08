# ITX Past Meeting Participants API Contracts

This document details the API contracts for past meeting participants endpoints. The V2 proxy API provides unified participant endpoints that abstract over the underlying ITX invitee and attendee endpoints.

## Overview

The LFX v2 Meeting Service provides a unified participant model that combines both invitee (registered/invited) and attendee (actually attended) concepts into a single participant entity. This simplifies client interactions by providing a single set of CRUD operations.

**Architecture Flow**:
```
Client → V2 Proxy API (Unified Participants) → ITX API (Separate Invitees & Attendees)
```

**V2 Proxy API**:
- Base Path: `/itx/past_meetings/{past_meeting_id}/participants`
- Authorization: Bearer token (JWT via Heimdall/OpenFGA)
- Unified participant model with `is_invited` and `is_attended` flags

**ITX API**:
- Base Paths:
  - `/v2/zoom/past-meetings/{past_meeting}/invitees`
  - `/v2/zoom/past-meetings/{past_meeting}/attendees`
- Authorization: OAuth2 M2M (added automatically by proxy)
- Separate invitee and attendee resources

## Audit stamping

The LFX Meeting Service proxy adds identity-attribution fields to ITX invitee and attendee write requests so ITX records who made each change. These fields are populated by the proxy from the authenticated JWT principal — clients do not send them in their proxy request; if provided, they are overwritten.

- `created_by` — stamped on invitee and attendee `POST` (create) requests. Also stamped when a `PUT` targets an invitee or attendee that doesn't yet exist and the proxy falls back to a create.
- `updated_by` — stamped on invitee and attendee `PUT` (update) requests against an existing record.

For a single `PUT /participants/{participant_id}` call that touches both invitee and attendee, the proxy resolves the requesting user once and reuses that value across both underlying ITX calls — the audit stamp is guaranteed to be identical on both records.

Shape (identical for `created_by` and `updated_by`):

```json
{
  "username": "jdoe",
  "name": "Jane Doe",
  "email": "jane.doe@example.com",
  "profile_picture": "https://avatars.example.com/jdoe.jpg"
}
```

The name / email / avatar are resolved from the auth service (via a NATS lookup) using the JWT's `username` claim. If the lookup fails or NATS is unavailable, the proxy degrades gracefully to `{ username, email }` (email from the JWT claim) and never blocks the write.

---

## Create Past Meeting Participant

### Proxy API Endpoint

**Method**: `POST /itx/past_meetings/{past_meeting_id}/participants?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:
```
Authorization: Bearer <jwt_token>
Content-Type: application/json
```

**Path Parameters**:
- `past_meeting_id` (string, required) - The past meeting ID

**Request Body**:

```json
{
  "is_invited": true,
  "is_attended": true,
  "first_name": "Jane",
  "last_name": "Doe",
  "email": "jane.doe@example.com",
  "username": "janedoe",
  "lf_user_id": "user-uuid",
  "org_name": "Example Corp",
  "job_title": "Software Engineer",
  "avatar_url": "https://example.com/avatar.jpg",
  "committee_id": "committee-uuid",
  "committee_role": "member",
  "committee_voting_status": "active",
  "org_is_member": true,
  "org_is_project_member": true,
  "is_verified": true,
  "is_unknown": false,
  "is_ai_reconciled": false,
  "is_auto_matched": true,
  "zoom_user_name": "Jane D. (Zoom)",
  "mapped_invitee_name": "Jane Doe",
  "sessions": [
    {
      "participant_uuid": "session-uuid",
      "join_time": "2024-01-15T10:00:00Z",
      "leave_time": "2024-01-15T11:00:00Z",
      "leave_reason": "Left meeting"
    }
  ]
}
```

**Required Fields**:
- At least one of: `email`, `lf_user_id`, or `username`
- At least one of: `is_invited` or `is_attended` must be `true`

**Optional Fields**:
- `first_name` (string) - First name of the participant
- `last_name` (string) - Last name of the participant
- `org_name` (string) - Organization name
- `job_title` (string) - Job title
- `avatar_url` (string) - URL to profile picture
- `committee_id` (string) - UUID of associated committee
- `committee_role` (string) - Role within the committee
- `committee_voting_status` (string) - Voting status in committee
- `org_is_member` (boolean) - Whether org has LF membership
- `org_is_project_member` (boolean) - Whether org has project membership
- `is_verified` (boolean) - Whether attendee has been verified (attendee-only field)
- `is_unknown` (boolean) - Whether attendee is marked as unknown (attendee-only field)
- `is_ai_reconciled` (boolean) - Whether the attendee record was last updated via AI reconciliation (attendee-only field)
- `is_auto_matched` (boolean) - Whether the attendee was automatically matched to an invitee by name (attendee-only field)
- `zoom_user_name` (string) - Zoom display name of the attendee (attendee-only field)
- `mapped_invitee_name` (string) - Full name of the invitee the attendee was matched to (attendee-only field)
- `sessions` (array) - Session objects with join/leave times (attendee-only field)

**Response**: `201 Created`

```json
{
  "id": "participant-id",
  "invitee_id": "inv_abc123",
  "attendee_id": "att_xyz789",
  "past_meeting_id": "past-meeting-uuid",
  "meeting_id": "meeting-id",
  "is_invited": true,
  "is_attended": true,
  "first_name": "Jane",
  "last_name": "Doe",
  "email": "jane.doe@example.com",
  "username": "janedoe",
  "lf_user_id": "user-uuid",
  "org_name": "Example Corp",
  "job_title": "Software Engineer",
  "avatar_url": "https://example.com/avatar.jpg",
  "committee_id": "committee-uuid",
  "committee_role": "member",
  "is_committee_member": true,
  "committee_voting_status": "active",
  "org_is_member": true,
  "org_is_project_member": true,
  "is_verified": true,
  "is_unknown": false,
  "is_ai_reconciled": false,
  "is_auto_matched": true,
  "zoom_user_name": "Jane D. (Zoom)",
  "mapped_invitee_name": "Jane Doe",
  "average_attendance": 0.85,
  "sessions": [
    {
      "participant_uuid": "session-uuid",
      "join_time": "2024-01-15T10:00:00Z",
      "leave_time": "2024-01-15T11:00:00Z",
      "leave_reason": "Left meeting"
    }
  ],
  "created_at": "2024-01-15T09:00:00Z",
  "modified_at": "2024-01-15T09:00:00Z",
  "created_by": {
    "username": "admin",
    "name": "Admin User",
    "email": "admin@example.com",
    "profile_picture": "https://example.com/admin.jpg"
  },
  "modified_by": {
    "username": "admin",
    "name": "Admin User",
    "email": "admin@example.com",
    "profile_picture": "https://example.com/admin.jpg"
  }
}
```

### ITX API Endpoints

The proxy creates invitee and/or attendee records based on the flags:

**Method (Invitee)**: `POST /v2/zoom/past-meetings/{past_meeting_id}/invitees`

Creates an invitee record when `is_invited: true`. Body includes a proxy-added `created_by` field — see [Audit stamping](#audit-stamping).

**Method (Attendee)**: `POST /v2/zoom/past-meetings/{past_meeting_id}/attendees`

Creates an attendee record when `is_attended: true`. Body includes a proxy-added `created_by` field — see [Audit stamping](#audit-stamping).

---

## Get Past Meeting Participant

### Proxy API Endpoint

**Method**: `GET /itx/past_meetings/{past_meeting_id}/participants/{participant_id}?v=1`

**Authorization**: Requires `viewer` permission on the past meeting and a signed-in caller. Anonymous access is not allowed, even for a public past meeting, because a participant carries an email, an LF user ID and attendance sessions (`401 Unauthorized` without a valid token).

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `past_meeting_id` (string, required) - The past meeting ID
- `participant_id` (string, required) - The participant ID (V2 participant ID). The ID of one of the past meeting's invitee or attendee records is also accepted when it has no participant mapping.

**Response**: `200 OK`, with the same body as Create Past Meeting Participant, and an `ETag` header:

```
ETag: i7.a3
```

The `ETag` is the participant's revision, which is the revisions of its two ITX records put together: `i7.a3` for an invitee at revision 7 and an attendee at revision 3, `i7` for a participant with only an invitee, `a3` for one with only an attendee. Treat it as opaque and send it back unchanged as `If-Match` on an update. It identifies the stored records, not this representation, so it is not a cache validator and should not be used for conditional `GET`s. The header is absent when ITX returned no revision for a record the participant has, which is the case until ITX serves revisions.

Returns `404 Not Found` if the participant has neither an invitee nor an attendee in `past_meeting_id`. A record that does not belong to `past_meeting_id` is treated as not existing.

### ITX API Endpoints

**Method (Get Past Meeting)**: `GET /v2/zoom/past_meetings/{past_meeting_id}`: used internally to load the invitee and attendee IDs of the past meeting; only the IDs are read.

**Method (Get Invitee)**: `GET /v2/zoom/past_meetings/{past_meeting_id}/invitees/{invitee_id}`

**Method (Get Attendee)**: `GET /v2/zoom/past_meetings/{past_meeting_id}/attendees/{attendee_id}`

Each returns the record's revision as its `ETag`; the proxy combines the two.

---

## Update Past Meeting Participant

### Proxy API Endpoint

**Method**: `PUT /itx/past_meetings/{past_meeting_id}/participants/{participant_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
Content-Type: application/json
If-Match: i7.a3 (optional)
```

**Path Parameters**:

- `past_meeting_id` (string, required) - The past meeting ID
- `participant_id` (string, required) - The participant ID (V2 participant ID)

**`If-Match` (optional)**: the `ETag` from a `GET` of the participant. When sent, each record the update changes is written only if it is still at the revision the `ETag` names, and the update is rejected with `412 Precondition Failed` if it is not, or if a record the `ETag` names has been removed and the update writes or keeps it (a removed attendee does not fail an invitee-only update). When the update changes both records, both revisions are checked before the first write (a record for which ITX returns no revision is not compared, and is guarded only by the `If-Match` forwarded with its write); the two writes still cannot be made atomic, so if the second fails after the first succeeded, the request fails and the first change stays. A value that is not a participant `ETag` (`*`, a weak value, an unknown part, a repeated part or a revision that is not a number) returns `400 Bad Request`. With an `If-Match`, an `invitee_id` or `attendee_id` in the body that the update uses (`is_invited`, `is_attended` or an attendee field is set) must be the record of the participant in the path, or the request returns `400 Bad Request`; one the update does not use is ignored. A body ID of a record that was removed since the `GET`, and that the update keeps, returns `412 Precondition Failed`. If the `ETag` has no part for that record (for example `If-Match: i7` with `is_attended: true`), the participant has no such record now, and the body ID is not a child of the meeting, the request returns `404 Not Found`. Any other body ID for that record returns `400 Bad Request`. Without it, or with an empty value, the update is unconditional. Only records the update changes are checked: creating a record and deleting a record (`is_invited` or `is_attended` set to `false`) take no precondition. A successful update returns no `ETag`: read the participant again before updating it a second time.

**Request Body**:

```json
{
  "invitee_id": "inv_abc123",
  "attendee_id": "att_xyz789",
  "is_invited": true,
  "is_attended": true,
  "first_name": "Jane",
  "last_name": "Smith",
  "email": "jane.smith@example.com",
  "username": "janesmith",
  "lf_user_id": "user-uuid",
  "org_name": "New Corp",
  "job_title": "Senior Engineer",
  "avatar_url": "https://example.com/new-avatar.jpg",
  "committee_role": "chair",
  "committee_voting_status": "active",
  "is_verified": true,
  "is_unknown": false,
  "is_ai_reconciled": false,
  "is_auto_matched": true,
  "zoom_user_name": "Jane D. (Zoom)",
  "mapped_invitee_name": "Jane Doe"
}
```

**Optional Fields for Performance Optimization**:

- `invitee_id` (string, optional) - If provided, the service uses this ITX invitee ID directly instead of performing a NATS ID mapping lookup from the participant_id. This optimization reduces latency when the client already has the ITX ID.
- `attendee_id` (string, optional) - If provided, the service uses this ITX attendee ID directly instead of performing a NATS ID mapping lookup from the participant_id. This optimization reduces latency when the client already has the ITX ID.

**Behavior**:

1. **Past meeting binding**: Before any invitee or attendee call, the service fetches the invitee and attendee IDs of `past_meeting_id` from ITX (`GET /v2/zoom/past_meetings/{past_meeting_id}`). Only records in those lists are read, updated or deleted. If that lookup fails, the request fails and nothing is written.

2. **With optional IDs**: If `invitee_id` or `attendee_id` are provided, the service:
   - Uses the provided ID directly
   - Skips the participant_id → invitee_id/attendee_id lookup
   - Returns `404 Not Found` if the ID is not an invitee/attendee of `past_meeting_id`

3. **Without optional IDs**: If `invitee_id` or `attendee_id` are not provided, the service:
   - Uses the `participant_id` from the path parameter
   - Performs NATS ID mapping to resolve invitee_id and/or attendee_id
   - Treats a resolved record that is not an invitee/attendee of `past_meeting_id` as not existing

4. **State transitions**:
   - Setting `is_invited: true` creates or updates the invitee record
   - Setting `is_invited: false` deletes the invitee record if it exists
   - Setting `is_attended: true` creates or updates the attendee record
   - Setting `is_attended: false` deletes the attendee record if it exists

5. **Attaching identity to an existing attendee**: `email`, `username`, `lf_user_id`, and `is_unknown` are no longer create-time-only. When `is_attended: true` targets an attendee record that already exists, these identity fields are forwarded to the attendee update as well, so an admin can attach a matched identity (or explicitly clear `is_unknown`) after the record was created. Fields omitted from the request are left unchanged on the existing record — they are not reset to empty/false. Because ITX returns `204 No Content` on a successful attendee update, the proxy refetches the attendee (`GET /v2/zoom/past-meetings/{past_meeting_id}/attendees/{attendee_id}`) to build the synchronous response, ensuring omitted fields reflect their true persisted value rather than being echoed back as zero values.

   This refetch-for-ground-truth guarantee is best-effort, not absolute: the write to ITX has already succeeded by the time it runs (the `204` confirms it), but if the refetch itself fails, the proxy falls back to a synthesized response built from a snapshot taken *before* the update plus the fields the request explicitly set. Fields omitted from the request keep the pre-update snapshot's true value in this fallback. Only in the rare case where both the post-update refetch and the pre-update snapshot fail does an omitted boolean/string field collapse to its zero value (`false`/`""`) in the synchronous response — a state that is corrected on the next successful read, since the underlying persisted record was never affected by this degraded path.

**Response**: `200 OK`

Response body is identical to Create Past Meeting Participant response.

**Error Responses** (in addition to the usual ones): `412 Precondition Failed` when `If-Match` is stale.

### ITX API Endpoints

Updates invitee and/or attendee records through the ITX API based on the provided fields. `POST` (create) bodies include a proxy-added `created_by` field; `PUT` (update) bodies include a proxy-added `updated_by` field. See [Audit stamping](#audit-stamping).

**Method (Get Past Meeting)**: `GET /v2/zoom/past_meetings/{past_meeting_id}`: used internally to load the invitee and attendee IDs of the past meeting; only the IDs are read.

**Method (Create Invitee)**: `POST /v2/zoom/past-meetings/{past_meeting_id}/invitees`

**Method (Update Invitee)**: `PUT /v2/zoom/past_meetings/{past_meeting_id}/invitees/{invitee_id}`, with `If-Match` set to the invitee's part of the participant `ETag` (`7` for `i7.a3`) when the proxy request sent one

**Method (Delete Invitee)**: `DELETE /v2/zoom/past-meetings/{past_meeting_id}/invitees/{invitee_id}`

**Method (Create Attendee)**: `POST /v2/zoom/past-meetings/{past_meeting_id}/attendees`

**Method (Get Invitee)** and **Method (Get Attendee)**: `GET /v2/zoom/past_meetings/{past_meeting_id}/invitees/{invitee_id}` and `.../attendees/{attendee_id}`: serve the participant `GET`, check the revisions of the records an update changes before the first write when it writes both records, and, for the attendee, refetch ground truth after a `204 No Content` update response.

**Method (Update Attendee)**: `PUT /v2/zoom/past_meetings/{past_meeting_id}/attendees/{attendee_id}`, with `If-Match` set to the attendee's part of the participant `ETag` (`3` for `i7.a3`) when the proxy request sent one

**Method (Delete Attendee)**: `DELETE /v2/zoom/past-meetings/{past_meeting_id}/attendees/{attendee_id}`

---

## Delete Past Meeting Participant

### Proxy API Endpoint

**Method**: `DELETE /itx/past_meetings/{past_meeting_id}/participants/{participant_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `past_meeting_id` (string, required) - The past meeting ID
- `participant_id` (string, required) - The participant ID

**Response**: `204 No Content`

### ITX API Endpoints

Resolves `participant_id` to an invitee ID and an attendee ID (through NATS ID mapping, or the `participant_id` itself when no mapping exists), then deletes each record that is an invitee/attendee of `past_meeting_id`, as reported by `GET /v2/zoom/past_meetings/{past_meeting_id}`. Returns `404 Not Found` if neither is.

**Method (Invitee)**: `DELETE /v2/zoom/past-meetings/{past_meeting_id}/invitees/{invitee_id}`

**Method (Attendee)**: `DELETE /v2/zoom/past-meetings/{past_meeting_id}/attendees/{attendee_id}`

---

## Field Mapping

### Invitee Fields

| V2 Proxy Field | ITX Invitee Field | Notes |
|----------------|-------------------|-------|
| `first_name` | `first_name` | Identical |
| `last_name` | `last_name` | Identical |
| `email` | `primary_email` | V2 uses `email`, ITX uses `primary_email` |
| `username` | `lf_sso` | V2 uses `username`, ITX uses `lf_sso` |
| `lf_user_id` | `lf_user_id` | Identical |
| `org_name` | `org` | V2 uses `org_name`, ITX uses `org` |
| `job_title` | `job_title` | Identical |
| `avatar_url` | `profile_picture` | V2 uses `avatar_url`, ITX uses `profile_picture` |
| `committee_id` | `committee_id` | Identical |
| `committee_role` | `committee_role` | Identical |
| `committee_voting_status` | `committee_voting_status` | Identical |
| `org_is_member` | `org_is_member` | Identical |
| `org_is_project_member` | `org_is_project_member` | Identical |

### Attendee Fields

| V2 Proxy Field | ITX Attendee Field | Notes |
|----------------|-------------------|-------|
| `first_name` + `last_name` | `name` | V2 splits into first/last, ITX uses full name |
| `email` | `email` | Identical |
| `username` | `lf_sso` | V2 uses `username`, ITX uses `lf_sso` |
| `lf_user_id` | `lf_user_id` | Identical |
| `org_name` | `org` | V2 uses `org_name`, ITX uses `org` |
| `job_title` | `job_title` | Identical |
| `avatar_url` | `profile_picture` | V2 uses `avatar_url`, ITX uses `profile_picture` |
| `committee_id` | `committee_id` | Identical |
| `committee_role` | `committee_role` | Identical |
| `committee_voting_status` | `committee_voting_status` | Identical |
| `org_is_member` | `org_is_member` | Identical |
| `org_is_project_member` | `org_is_project_member` | Identical |
| `is_verified` | `is_verified` | Identical |
| `is_unknown` | `is_unknown` | Identical |
| `is_ai_reconciled` | `is_ai_reconciled` | Identical (attendee only) |
| `is_auto_matched` | `is_auto_matched` | Identical (attendee only) |
| `zoom_user_name` | `zoom_user_name` | Identical (attendee only) |
| `mapped_invitee_name` | `mapped_invitee_name` | Identical (attendee only) |
| `sessions` | `sessions` | Identical |
| `average_attendance` | `average_attendance` | Identical (read-only) |

---

## Session Objects

Sessions represent individual join/leave cycles within a meeting occurrence. An attendee can have multiple sessions if they leave and rejoin.

**Session Object Structure**:

```json
{
  "participant_uuid": "zoom-participant-uuid-123",
  "join_time": "2021-06-27T05:30:37Z",
  "leave_time": "2021-06-27T05:59:12Z",
  "leave_reason": "left the meeting. Reason : Host ended the meeting."
}
```

**Fields**:
- `participant_uuid` (string) - Zoom participant UUID
- `join_time` (string, RFC3339) - When the participant joined
- `leave_time` (string, RFC3339) - When the participant left
- `leave_reason` (string) - Reason for leaving

---

## Important Notes

### Participant Model

1. **Unified Abstraction**: The V2 API provides a unified participant model that abstracts over ITX's separate invitee and attendee resources. Clients work with a single participant entity using `is_invited` and `is_attended` flags.

2. **Flag Semantics**:
   - `is_invited: true` means the participant has an invitee record (was registered/invited)
   - `is_attended: true` means the participant has an attendee record (actually attended)
   - A participant can have both flags set (invited and attended)
   - A participant can have only one flag set (invited but didn't attend, or attended without prior invitation)

3. **ID Mapping**: The V2 proxy maintains ID mappings between:
   - V2 participant_id ↔ ITX invitee_id
   - V2 participant_id ↔ ITX attendee_id
   - These mappings are stored in NATS and enable the unified participant model

### Performance Optimization

4. **Optional ITX IDs**: The `invitee_id` and `attendee_id` fields in update requests are optional performance optimizations. When provided:
   - The service skips NATS ID mapping lookups
   - Reduces latency for clients that already have ITX IDs
   - Returns `404 Not Found` if the ITX ID is not an invitee/attendee of `past_meeting_id`

### Data Quality

5. **Identity Resolution**: The API attempts to match participants to existing LF users based on `email`, `lf_user_id`, or `username`. Providing accurate identity information improves data quality and enables proper cross-referencing.

6. **Verification Status**:
   - `is_verified: true` - Attendee has been verified as a legitimate participant
   - `is_unknown: true` - Attendee has been flagged as unknown (no matching LFID found)
   - These flags are used for manual review and data quality (attendee-only)

### Committee Fields

7. **Committee Association**: Only relevant for meetings associated with a committee:
   - `committee_id` - Links the participant to a specific committee
   - `committee_role` - Their role within that committee
   - `committee_voting_status` - Their voting status (e.g., "active", "pending")
   - `is_committee_member` - Boolean flag indicating committee membership (response only)

### Organization Membership

8. **Organization Fields**:
   - `org_is_member` - Organization has general LF membership
   - `org_is_project_member` - Organization has membership specific to this project
   - If not provided in request, the API will automatically determine these values based on organization data

### Sessions and Attendance

9. **Multiple Sessions**: An attendee can have multiple session objects if they left and rejoined the meeting during the occurrence.

10. **Average Attendance**: Calculated as (number of occurrences attended / total occurrences) expressed as a percentage. This is a read-only field computed by the system (attendee-only).

### Update Semantics

11. **Partial Updates**: When updating, only provide fields you want to change. Omitted fields remain unchanged.

12. **State Transitions**: Changing `is_invited` or `is_attended` flags triggers create, update, or delete operations on the corresponding ITX resources:
    - `true → false` deletes the ITX record
    - `false → true` creates the ITX record
    - `true → true` updates the ITX record

### Audit Trail

13. **Audit Fields**: All participant records track who created and last updated them, along with timestamps for full audit capability (response only).

---

## Error Responses

**HTTP Status Codes**:

- `400 Bad Request` - Invalid request parameters
- `401 Unauthorized` - Missing or invalid authentication
- `403 Forbidden` - Insufficient permissions
- `404 Not Found` - Resource not found
- `409 Conflict` - Resource conflict
- `412 Precondition Failed` - `If-Match` is stale (update only)
- `500 Internal Server Error` - Server error
- `503 Service Unavailable` - Service temporarily unavailable

**Error Response Body**:

```json
{
  "error": "Error message describing what went wrong",
  "message": "Detailed error message"
}
```
