# ITX Past Meetings API Contracts

This document details the API contracts for past meeting endpoints between the LFX v2 Meeting Service proxy API and the underlying ITX Zoom API.

## Audit stamping

The LFX Meeting Service proxy adds identity-attribution fields to ITX past-meeting write requests so ITX records who made each change. These fields are populated by the proxy from the authenticated JWT principal — clients do not send them in their proxy request; if provided, they are overwritten.

- `created_by` — stamped on `POST` (create) requests.
- `updated_by` — stamped on `PUT` (update) requests.

Shape:

```json
{
  "username": "jdoe",
  "name": "Jane Doe",
  "email": "jane.doe@example.com",
  "profile_picture": "https://avatars.example.com/jdoe.jpg"
}
```

The name / email / avatar are resolved from the auth service (via a NATS lookup) using the JWT's `username` claim. If the lookup fails or NATS is unavailable, the proxy degrades gracefully to `{ username, email }` (email from the JWT claim) and never blocks the write.

## Endpoints

### Get Past Meeting

Retrieves a single past meeting by its ID.

**Proxy Endpoint**: `GET /itx/past_meetings/{past_meeting_id}`

**ITX Endpoint**: `GET /v2/zoom/past_meetings/{past_meeting}`

**Path Parameters**:

- `past_meeting_id` (string, required): The hyphenated meeting and occurrence ID (e.g., "12343245463-1630560600000")

**Query Parameters**:

- `basic` (boolean, optional): If true, returns basic info without invitees/attendees lists

**Authorization**: Requires `viewer` permission on the meeting's project

**Response Headers**:

```
ETag: 7
```

The `ETag` response header carries the past meeting's revision, a plain number such as `7`. Send it back as `If-Match` on an update to apply the update only if the past meeting has not changed since. It identifies the stored record, not this representation: the body also holds values that change without a new revision (the invitees, attendees, counts, summary and recording details embedded in the response have their own records), so the `ETag` is not a cache validator and should not be used for conditional `GET`s.

---

### Create Past Meeting

Manually adds a past meeting record.

**Proxy Endpoint**: `POST /itx/past_meetings`

**ITX Endpoint**: `POST /v2/zoom/past_meetings`

**Authorization**: Requires `organizer` permission on the specified project

**Ownership checks**: In addition to the Heimdall authorization check, the proxy verifies:

- The meeting referenced by `meeting_id` must belong to the authorized project (`project_uid`). A mismatch returns `403 Forbidden`.
- Every committee in the `committees` array must be associated with that meeting. Any committee not found on the meeting returns `403 Forbidden`. This prevents committee-path callers from attaching a past meeting to a meeting they do not own.

---

### Update Past Meeting

Updates a past meeting record, including the invitees lists.

**Proxy Endpoint**: `PUT /itx/past_meetings/{past_meeting_id}`

**ITX Endpoint**: `PUT /v2/zoom/past_meetings/{past_meeting}`

**Path Parameters**:

- `past_meeting_id` (string, required): The hyphenated meeting and occurrence ID

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
If-Match: 7 (optional)
```

**`If-Match` (optional)**: the `ETag` from a `GET` of the past meeting. When sent, the update is rejected with `412 Precondition Failed` if the past meeting changed since that `ETag` was read, and with `400 Bad Request` if the value is not a plain revision (`*`, weak and signed values are rejected; a quoted number is accepted). Without it, or with an empty value, the update is unconditional. A successful update returns no `ETag`: read the past meeting again before updating it a second time.

**Immutable fields**: `meeting_id` and `project_uid` cannot be changed after a past meeting is created. If either field is supplied in the request body, it must match the stored value; a mismatched value returns `403 Forbidden`. Callers that send the full object unchanged (echoing the stored values) are not blocked. `project_uid` is compared in v1 SFID space after the v2→v1 mapping is applied, so a v2 UID that resolves to the same stored SFID is accepted.

---

### Delete Past Meeting

Deletes a past meeting record.

**Proxy Endpoint**: `DELETE /itx/past_meetings/{past_meeting_id}`

**ITX Endpoint**: `DELETE /v2/zoom/past_meetings/{past_meeting}`

**Path Parameters**:

- `past_meeting_id` (string, required): The hyphenated meeting and occurrence ID

**Authorization**: Requires `organizer` permission on the meeting

---

## Request Schemas

### Create/Update Past Meeting Request

On create, `meeting_id` and `occurrence_id` must contain digits only; any other value returns `400 Bad Request`.

**Proxy API**:

```json
{
  "project_uid": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "meeting_id": "12343245463",
  "occurrence_id": "1630560600000",
  "title": "Team Standup",
  "description": "Daily sync on team progress",
  "start_time": "2021-06-27T05:30:00Z",
  "duration": 60,
  "timezone": "America/Los_Angeles",
  "visibility": "public",
  "recording_enabled": true,
  "recording_access": "meeting_participants",
  "transcript_enabled": true,
  "transcript_access": "meeting_participants",
  "ai_summary_access": "public",
  "require_ai_summary_approval": false,
  "restricted": false,
  "committees": [
    {
      "uid": "committee-uuid-123",
      "allowed_voting_statuses": ["voting_rep", "observer"]
    }
  ]
}
```

**ITX API**:

```json
{
  "project_id": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "meeting_id": "12343245463",
  "occurrence_id": "1630560600000",
  "topic": "Team Standup",
  "agenda": "Daily sync on team progress",
  "start_time": "2021-06-27T05:30:00Z",
  "duration": 60,
  "timezone": "America/Los_Angeles",
  "visibility": "public",
  "recording_enabled": true,
  "recording_access": "meeting_participants",
  "transcript_enabled": true,
  "transcript_access": "meeting_participants",
  "ai_summary_access": "public",
  "require_ai_summary_approval": false,
  "restricted": false,
  "committees": [
    {
      "id": "committee-uuid-123",
      "filters": ["voting_rep", "observer"]
    }
  ],
  "created_by": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  }
}
```

> **Proxy-added field**: `created_by` (on `POST`) or `updated_by` (on `PUT`, same shape) is stamped by the proxy from the requesting user's authenticated JWT principal. See [Audit stamping](#audit-stamping).

---

## Response Schemas

### Past Meeting Response

**Proxy API**:

```json
{
  "project_uid": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "past_meeting_id": "12343245463-1630560600000",
  "meeting_id": "12343245463",
  "occurrence_id": "1630560600000",
  "is_manually_created": false,
  "title": "Team Standup",
  "description": "Daily sync on team progress",
  "start_time": "2021-06-27T05:30:00Z",
  "duration": 60,
  "timezone": "America/Los_Angeles",
  "visibility": "public",
  "meeting_type": 2,
  "recording_enabled": true,
  "recording_access": "meeting_participants",
  "transcript_enabled": true,
  "transcript_access": "meeting_participants",
  "ai_summary_access": "public",
  "require_ai_summary_approval": false,
  "restricted": false,
  "share_url": "https://zoom.us/rec/play/abc123",
  "password": "EsECRa5",
  "ai_summary_url": "https://zoom-lfx.dev.platform.linuxfoundation.org/meeting/1234567890/summaries?password=111",
  "youtube_link": "https://www.youtube.com/watch?v=1234567890",
  "committees": [...],
  "invitees": [...],
  "invitee_count": 25,
  "attendees": [...],
  "attendee_count": 20,
  "unverified_attendee_count": 2
}
```

**ITX API**:

```json
{
  "project_id": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "past_meeting_id": "12343245463-1630560600000",
  "meeting_id": "12343245463",
  "occurrence_id": "1630560600000",
  "is_manually_created": false,
  "topic": "Team Standup",
  "agenda": "Daily sync on team progress",
  "start_time": "2021-06-27T05:30:00Z",
  "duration": 60,
  "timezone": "America/Los_Angeles",
  "visibility": "public",
  "meeting_type": 2,
  "recording_enabled": true,
  "recording_access": "meeting_participants",
  "transcript_enabled": true,
  "transcript_access": "meeting_participants",
  "ai_summary_access": "public",
  "require_ai_summary_approval": false,
  "restricted": false,
  "share_url": "https://zoom.us/rec/play/abc123",
  "password": "EsECRa5",
  "ai_summary_url": "https://zoom-lfx.dev.platform.linuxfoundation.org/meeting/1234567890/summaries?password=111",
  "youtube_link": "https://www.youtube.com/watch?v=1234567890",
  "committees": [...],
  "invitees": [...],
  "invitee_count": 25,
  "attendees": [...],
  "attendee_count": 20,
  "unverified_attendee_count": 2
}
```

---

## Field Mapping

| Proxy API Field | ITX API Field | Notes |
|----------------|---------------|-------|
| `project_uid` | `project_id` | LFX project identifier |
| `title` | `topic` | Meeting title/subject |
| `description` | `agenda` | Meeting description/agenda |
| `committees[].uid` | `committees[].id` | Committee identifier |
| `committees[].allowed_voting_statuses` | `committees[].filters` | Committee member filters |

All other fields use identical naming between the proxy and ITX APIs.

---

## Important Notes

1. **Past Meeting ID Format**: The `past_meeting_id` is a hyphenated combination of `meeting_id` and `occurrence_id` (e.g., "12343245463-1630560600000")

2. **Basic vs Full Response**: Use the `basic=true` query parameter to get lightweight responses without invitees/attendees lists

3. **Manual vs Webhook**: The `is_manually_created` field indicates whether the past meeting was created manually via the API (true) or came from a Zoom webhook event (false)

4. **Read-only Fields**: Fields like `share_url`, `password`, `ai_summary_url`, and `youtube_link` are read-only and returned only in responses

5. **Invitees vs Attendees**:
   - **Invitees**: Users who were registered/invited to the meeting
   - **Attendees**: Users who actually joined and attended the meeting

---

## Error Responses

**HTTP Status Codes**:

- `400 Bad Request` - Invalid request parameters
- `401 Unauthorized` - Missing or invalid authentication
- `403 Forbidden` - Insufficient permissions
- `404 Not Found` - Resource not found
- `409 Conflict` - Resource conflict
- `412 Precondition Failed` - `If-Match` is stale: the past meeting changed since it was read (Update Past Meeting only)
- `413 Request Entity Too Large` - Request body exceeds the 1 MiB middleware limit on `POST /itx/past_meetings`. This is a transport-level guard enforced before the Goa handler runs; it is not declared in the Goa design and generated clients receive it as an untyped transport error.
- `500 Internal Server Error` - Server error
- `503 Service Unavailable` - Service temporarily unavailable

**Error Response Body** (handler-level errors):

```json
{
  "code": "400",
  "message": "Error message describing what went wrong"
}
```

**413 Body** (middleware-level, same shape for consistency):

```json
{
  "code": "413",
  "message": "request body too large"
}
```
