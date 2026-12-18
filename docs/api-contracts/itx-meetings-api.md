# ITX Meetings API Contracts

This document details the API contracts for ITX Zoom meeting proxy endpoints, showing both the proxy API (LFX Meeting Service) and the underlying ITX API schemas.

## Overview

The LFX Meeting Service proxies requests to the ITX Zoom API service with the following flow:

```
Client → LFX Meeting Service (Proxy) → ITX Service → Zoom API
```

**Proxy API (LFX Meeting Service)**:

- Base Path: `/itx`
- Authorization: Bearer token (JWT via Heimdall/OpenFGA)
- Version: Query parameter `v` (e.g., `?v=1`)

**ITX API (Underlying Service)**:

- Base Path: `/v2/zoom`
- Authorization: OAuth2 M2M (added automatically by proxy)
- Header: `x-scope: manage:zoom`

## Audit stamping

The LFX Meeting Service proxy adds identity-attribution fields to ITX write requests so ITX records who made each change. These fields are populated by the proxy from the authenticated JWT principal — clients do not send them in their proxy request; if provided, they are overwritten.

- `created_by` — stamped on `POST` (create) requests.
- `updated_by` — stamped on `PUT` (update) requests, including per-occurrence updates, and on a meeting delete that carries a `note`.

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

Unlike the stamped audit fields, `owner` is **client-suppliable**: clients may send it on create and update requests (same shape as above), and the proxy forwards it to ITX as-is. `owner` designates the single user responsible for the meeting. When omitted, ITX defaults it to the creator on create and preserves the stored owner on update — so existing callers that never send the field cannot accidentally clear it.

---

## Create Meeting

### Proxy API Endpoint

**Method**: `POST /itx/meetings?v=1`

**Authorization**: Requires `meetings_creator` permission on the project, or `writer` permission on a committee in the request. The following additional constraints apply when the request body includes committees:

- **At most 50 committees**: requests with more than 50 entries in `committees` are rejected with `400 Bad Request`.
- **Every committee requires `writer` permission**: the caller must have `writer` permission on each committee in the request. Requests that fail this check return `403 Forbidden`.
- **Committees must belong to the project unless the caller is a project meetings creator**: a caller without `meetings_creator` permission on the project may only create the meeting under the project that owns each requested committee. Requests that fail this check return `403 Forbidden`.
- **Incomplete permission checks return `503 Service Unavailable`**: if a committee or project permission check cannot be completed (e.g. the fga-sync service is temporarily unreachable), the request is rejected with `503 Service Unavailable`. Clients should treat `503` on this endpoint as a transient error and retry.

**Request Headers**:

```
Authorization: Bearer <jwt_token>
X-Sync: true|false (optional)
Content-Type: application/json
```

**Request Body**:

```json
{
  "project_uid": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "title": "Weekly Team Sync",
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "timezone": "America/New_York",
  "visibility": "public",
  "description": "Weekly team synchronization meeting",
  "restricted": false,
  "committees": [
    {
      "uid": "committee-uuid",
      "allowed_voting_statuses": ["active", "pending"]
    }
  ],
  "meeting_type": "Technical",
  "early_join_time_minutes": 15,
  "recording_enabled": true,
  "transcript_enabled": true,
  "youtube_upload_enabled": false,
  "artifact_visibility": "meeting_participants",
  "auto_email_reminder_enabled": true,
  "auto_email_reminder_time": 1440,
  "show_meeting_attendees": false,
  "owner": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  },
  "recurrence": {
    "type": 2,
    "repeat_interval": 1,
    "weekly_days": "1,3,5",
    "monthly_day": 15,
    "monthly_week": 2,
    "monthly_week_day": 3,
    "end_times": 10,
    "end_date_time": "2024-12-31T23:59:59Z"
  }
}
```

> **Optional field**: `owner` is the single user responsible for the meeting. When omitted, ITX defaults it to the creator. See [Audit stamping](#audit-stamping).

**Response**: `201 Created`

```json
{
  "project_uid": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "title": "Weekly Team Sync",
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "timezone": "America/New_York",
  "visibility": "public",
  "description": "Weekly team synchronization meeting",
  "restricted": false,
  "committees": [
    {
      "uid": "committee-uuid",
      "allowed_voting_statuses": ["active", "pending"]
    }
  ],
  "meeting_type": "Technical",
  "early_join_time_minutes": 15,
  "recording_enabled": true,
  "transcript_enabled": true,
  "youtube_upload_enabled": false,
  "artifact_visibility": "meeting_participants",
  "auto_email_reminder_enabled": true,
  "auto_email_reminder_time": 1440,
  "show_meeting_attendees": true,
  "owner": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  },
  "recurrence": {
    "type": 2,
    "repeat_interval": 1,
    "weekly_days": "1,3,5",
    "end_times": 10
  },
  "id": "1234567890",
  "passcode": "abc123",
  "password": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "public_link": "https://zoom-lfx.platform.linuxfoundation.org/meeting/1234567890",
  "created_at": "2024-01-10T08:00:00Z",
  "modified_at": "2024-01-10T08:00:00Z",
  "registrant_count": 0,
  "occurrences": [
    {
      "occurrence_id": "1640995200",
      "start_time": "2024-01-15T10:00:00Z",
      "duration": 60,
      "status": "available",
      "registrant_count": 0
    }
  ]
}
```

### ITX API Endpoint

**Method**: `POST /v2/zoom/meetings`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
Content-Type: application/json
```

**Request Body**:

```json
{
  "project": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "topic": "Weekly Team Sync",
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "timezone": "America/New_York",
  "visibility": "public",
  "agenda": "Weekly team synchronization meeting",
  "restricted": false,
  "committees": [
    {
      "id": "committee-uuid",
      "filters": ["active", "pending"]
    }
  ],
  "meeting_type": "Technical",
  "early_join_time": 15,
  "recording_enabled": true,
  "transcript_enabled": true,
  "youtube_upload_enabled": false,
  "recording_access": "meeting_participants",
  "auto_email_reminder_enabled": true,
  "auto_email_reminder_time": 1440,
  "show_meeting_attendees": false,
  "recurrence": {
    "type": 2,
    "repeat_interval": 1,
    "weekly_days": "1,3,5",
    "monthly_day": 15,
    "monthly_week": 2,
    "monthly_week_day": 3,
    "end_times": 10,
    "end_date_time": "2024-12-31T23:59:59Z"
  },
  "owner": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  },
  "created_by": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  }
}
```

> **Proxy-added field**: `created_by` is stamped by the LFX Meeting Service proxy from the requesting user's authenticated JWT principal (username, enriched with name/email/avatar via the auth service). Clients do not send this field in their proxy request; if provided, it is ignored/overwritten. See [Audit stamping](#audit-stamping).
>
> **Passthrough field**: `owner` is forwarded unchanged from the proxy request when the client provides it, and omitted otherwise (ITX then defaults it to the creator). See [Audit stamping](#audit-stamping).

**Response**: `201 Created`

```json
{
  "id": "1234567890",
  "project": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "topic": "Weekly Team Sync",
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "timezone": "America/New_York",
  "visibility": "public",
  "agenda": "Weekly team synchronization meeting",
  "restricted": false,
  "committees": [
    {
      "id": "committee-uuid",
      "filters": ["active", "pending"]
    }
  ],
  "meeting_type": "Technical",
  "early_join_time": 15,
  "recording_enabled": true,
  "transcript_enabled": true,
  "youtube_upload_enabled": false,
  "recording_access": "meeting_participants",
  "auto_email_reminder_enabled": true,
  "auto_email_reminder_time": 1440,
  "show_meeting_attendees": false,
  "recurrence": {
    "type": 2,
    "repeat_interval": 1,
    "weekly_days": "1,3,5",
    "end_times": 10
  },
  "owner": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  },
  "passcode": "abc123",
  "password": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "public_link": "https://zoom-lfx.platform.linuxfoundation.org/meeting/1234567890",
  "created_at": "2024-01-10T08:00:00Z",
  "modified_at": "2024-01-10T08:00:00Z",
  "registrant_count": 0,
  "occurrences": [
    {
      "occurrence_id": "1640995200",
      "start_time": "2024-01-15T10:00:00Z",
      "duration": 60,
      "status": "available",
      "registrant_count": 0
    }
  ]
}
```

### Field Mapping

| Proxy API (LFX) | ITX API | Notes |
|-----------------|---------|-------|
| `project_uid` | `project` | Project identifier |
| `title` | `topic` | Meeting title |
| `description` | `agenda` | Meeting description |
| `artifact_visibility` | `recording_access` | Recording access level |
| `early_join_time_minutes` | `early_join_time` | Minutes users can join early |
| `auto_email_reminder_enabled` | `auto_email_reminder_enabled` | Whether a reminder email is sent to participants. Optional: when the proxy request omits it, it is also omitted from the ITX request and ITX preserves the stored reminder pair; an explicit `false` is forwarded as-is and disables the reminder (ITX resets the stored time to 0) |
| `auto_email_reminder_time` | `auto_email_reminder_time` | Minutes before start to send the reminder (120-1440, proxy-validated); omitted when zero — ITX defaults to 1440 when enabled without a time and resets to 0 on explicit disable |
| `owner` | `owner` | Single user responsible for the meeting (username/name/email/profile_picture). Optional passthrough: when the proxy request omits it, it is also omitted from the ITX request — ITX defaults it to the creator on create and preserves the stored owner on update |
| `show_meeting_attendees` | `show_meeting_attendees` | Whether other guests are visible on the LFX meeting page and as ICS `ATTENDEE` lines. Optional pointer: when the proxy request omits it, it is also omitted from the ITX request and ITX preserves the stored value on update; an explicit `false` is forwarded and disables visibility |
| `committees[].uid` | `committees[].id` | Committee identifier |
| `committees[].allowed_voting_statuses` | `committees[].filters` | Voting status filters |
| (N/A - added by proxy) | `id` | Zoom meeting ID (response only) |

---

## Get Meeting

### Proxy API Endpoint

**Method**: `GET /itx/meetings/{meeting_id}?v=1`

**Authorization**: Requires `viewer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Response**: `200 OK`

Response body is identical to Create Meeting response.

**Response Headers**:

```
ETag: 7
```

The `ETag` response header carries the meeting's revision, a plain number such as `7`. Send it back as `If-Match` on an update to apply the update only if the meeting has not changed since. It identifies the stored record, not this representation: the body also holds values that change without a new revision, so the `ETag` is not a cache validator and should not be used for conditional `GET`s.

### ITX API Endpoint

**Method**: `GET /v2/zoom/meetings/{meeting_id}`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Response**: `200 OK`

Response body is identical to ITX Create Meeting response.

### Field Mapping

Same as Create Meeting field mapping.

---

## Update Meeting

### Proxy API Endpoint

**Method**: `PUT /itx/meetings/{meeting_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting. The following additional constraints apply:

- **`project_uid` is immutable**: if the request body sets `project_uid` to a value that differs from the live meeting's project, the request is rejected with `403 Forbidden`. The project a meeting belongs to cannot be changed after creation.
- **New committees require `writer` permission**: if the request body includes committees that are not already associated with the meeting, the caller must have `writer` permission on each newly added committee. Requests that fail this check return `403 Forbidden`.
- **Incomplete permission checks return `503 Service Unavailable`**: if the committee write-access check cannot be completed (e.g. the fga-sync service is temporarily unreachable), the request is rejected with `503 Service Unavailable`. Clients should treat `503` on this endpoint as a transient error and retry.

**Request Headers**:

```
Authorization: Bearer <jwt_token>
X-Sync: true|false (optional)
If-Match: 7 (optional)
Content-Type: application/json
```

**`If-Match` (optional)**: the `ETag` from a `GET` of the meeting. When sent, the update is rejected with `412 Precondition Failed` if the meeting changed since that `ETag` was read, and with `400 Bad Request` if the value is not a plain revision (`*`, weak and signed values are rejected; a quoted number is accepted). Without it, or with an empty value, the update is unconditional. A successful update returns no `ETag`: read the meeting again before updating it a second time.

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Request Body**: Same as Create Meeting request body

**Response**: `204 No Content`

**Error Responses** (in addition to the usual ones): `412 Precondition Failed` when `If-Match` is stale.

### ITX API Endpoint

**Method**: `PUT /v2/zoom/meetings/{meeting_id}`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
If-Match: 7 (only when the proxy request sent one)
Content-Type: application/json
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Request Body**: Same as ITX Create Meeting request body, except `created_by` is not sent; instead, the proxy stamps `updated_by` with the requesting user (same shape as `created_by`). `owner` remains an optional client passthrough — when omitted, it is also omitted from the ITX request and ITX preserves the stored owner. `show_meeting_attendees` is the same optional pointer: omit it to leave the stored visibility unchanged; send `false` to turn it off. See [Audit stamping](#audit-stamping).

**Response**: `204 No Content`

### Field Mapping

Same as Create Meeting field mapping.

---

## Delete Meeting

### Proxy API Endpoint

**Method**: `DELETE /itx/meetings/{meeting_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Request Body** (optional):

```json
{
  "note": "This series has ended"
}
```

- `note` (string, optional) - Note forwarded to ITX with the cancellation. Trimmed; at most 4000 characters.

The body may be omitted entirely; a request without one behaves as before. An empty or whitespace-only
body, JSON `null`, `{}`, `{"note": null}`, and a note that is blank after trimming are all treated as no
note. The service reads the body by hand
(`SkipRequestBodyEncodeDecode`) because Goa would otherwise treat a declared body as required, so the
generated OpenAPI spec does not show this schema.

**Response**: `204 No Content`

**Error Responses**:

- `400 Bad Request` - A non-empty body that isn't a JSON object or `null`, malformed JSON, a `note` that is neither a string nor `null`, a `note` over 4000 characters, or a body over 64 KiB

### ITX API Endpoint

**Method**: `DELETE /v2/zoom/meetings/{meeting_id}`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Request Body** (only when the proxy request carried a non-empty `note`):

```json
{
  "note": "This series has ended",
  "updated_by": { "username": "...", "name": "...", "email": "..." }
}
```

Without a note the proxy sends no body, exactly as before. `updated_by` is stamped from the authenticated principal.

**Response**: `204 No Content`

---

## Get Meeting Count

### Proxy API Endpoint

**Method**: `GET /itx/meeting_count?v=1&project_uid={project_uid}`

**Authorization**: Requires `viewer` permission on the project

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Query Parameters**:

- `project_uid` (string, required) - The UID of the LF project
- `v` (string, required) - API version

**Response**: `200 OK`

```json
{
  "meeting_count": 42
}
```

### ITX API Endpoint

**Method**: `GET /v2/zoom/meeting_count?project={project_id}`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
```

**Query Parameters**:

- `project` (string, required) - The project identifier

**Response**: `200 OK`

```json
{
  "meeting_count": 42
}
```

### Field Mapping

| Proxy API (LFX) | ITX API | Notes |
|-----------------|---------|-------|
| `project_uid` (query param) | `project` (query param) | Project identifier |
| `meeting_count` | `meeting_count` | Identical |

---

## Get Join Link

### Proxy API Endpoint

**Method**: `GET /itx/meetings/{meeting_id}/join_link?v=1`

**Authorization**: Requires `viewer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Query Parameters**:

- `use_email` (boolean, optional) - Use email for identification
- `user_id` (string, optional) - LF user ID
- `name` (string, optional) - User's full name
- `email` (string, optional) - User's email address
- `register` (boolean, optional) - Register user as guest

**Response**: `200 OK`

```json
{
  "link": "https://zoom.us/j/1234567891?pwd=NTNubnB4bnpPTm9zT2VLZFJnQ1RkUT11"
}
```

### ITX API Endpoint

**Method**: `GET /v2/zoom/meetings/{meeting_id}/join_link`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Query Parameters**: Same as Proxy API

**Response**: `200 OK`

```json
{
  "link": "https://zoom.us/j/1234567891?pwd=NTNubnB4bnpPTm9zT2VLZFJnQ1RkUT11"
}
```

### Field Mapping

All fields are identical between Proxy and ITX API.

---

## Resend Meeting Invitations

### Proxy API Endpoint

**Method**: `POST /itx/meetings/{meeting_id}/resend?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
Content-Type: application/json
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Request Body**:

```json
{
  "exclude_registrant_ids": ["reg123", "reg456"]
}
```

**Response**: `204 No Content`

### ITX API Endpoint

**Method**: `POST /v2/zoom/meetings/{meeting_id}/resend`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
Content-Type: application/json
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Request Body**: Identical to Proxy API

**Response**: `204 No Content`

### Field Mapping

All fields are identical between Proxy and ITX API.

---

## Register Committee Members

### Proxy API Endpoint

**Method**: `POST /itx/meetings/{meeting_id}/register_committee_members?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Response**: `204 No Content`

Note: Registration happens asynchronously.

### ITX API Endpoint

**Method**: `POST /v2/zoom/meetings/{meeting_id}/register_committee_members`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID

**Response**: `204 No Content`

---

## Common Data Types

### Recurrence Object

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `type` | integer | Yes | 1=daily, 2=weekly, 3=monthly |
| `repeat_interval` | integer | Yes | Interval between occurrences |
| `weekly_days` | string | No | Days of week (1-7, comma-separated) |
| `monthly_day` | integer | No | Day of month (1-31) |
| `monthly_week` | integer | No | Week of month (-1=last, 1-4) |
| `monthly_week_day` | integer | No | Day of week (1=Sunday to 7=Saturday) |
| `end_times` | integer | No | Number of occurrences before ending |
| `end_date_time` | string | No | End date/time (RFC3339 format) |

**Note**: Recurrence object structure is identical in both Proxy and ITX APIs.

### Committee Object

**Proxy API**:

```json
{
  "uid": "committee-uuid",
  "allowed_voting_statuses": ["active", "pending"]
}
```

**ITX API**:

```json
{
  "id": "committee-uuid",
  "filters": ["active", "pending"]
}
```

### Response Reset Object

Returned in `response_resets` on the meeting response (omitted when there are none). Each entry records a schedule change that asks guests to answer again. The proxy passes the list through, omitting `single_occurrence` when it is `false` (an omitted `single_occurrence` means `false`); it is never accepted in a request.

```json
{
  "from_occurrence_id": "1640995200",
  "single_occurrence": false,
  "reset_at": "2024-01-10T12:00:00Z",
  "ics_sequence": 5
}
```

| Field | Type | Description |
|---|---|---|
| `from_occurrence_id` | string | First occurrence the reset covers (Unix timestamp) |
| `single_occurrence` | bool | `true` when only that occurrence is covered; `false` when it and every later occurrence are |
| `reset_at` | string (RFC3339) | When the reset was recorded |
| `ics_sequence` | int (optional) | SEQUENCE of the updated invite that asks guests to answer again; omitted for older resets, and when the sequence is zero (not recorded) |

When a covering reset has an `ics_sequence`, an RSVP is stale when its own `ics_sequence` (returned by the meeting responses endpoint as `ics_sequence`) is absent or lower than the reset's, whenever the RSVP arrived. When the reset has no `ics_sequence`, `reset_at` is compared with the RSVP's `modified_at`: an RSVP last modified before `reset_at` is stale.

### Occurrence Object

**Structure is identical in both APIs**:

```json
{
  "occurrence_id": "1640995200",
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "status": "available",
  "registrant_count": 0
}
```

---

## Summary of Key Differences

| Aspect | Proxy API (LFX) | ITX API |
|--------|-----------------|---------|
| **Base Path** | `/itx` | `/v2/zoom` |
| **Authentication** | JWT Bearer token | OAuth2 M2M token |
| **Authorization** | Heimdall/OpenFGA | Handled by ITX service |
| **Project Field** | `project_uid` | `project` |
| **Meeting Title** | `title` | `topic` |
| **Meeting Description** | `description` | `agenda` |
| **Recording Access** | `artifact_visibility` | `recording_access` |
| **Early Join Time** | `early_join_time_minutes` | `early_join_time` |
| **Committee ID** | `committees[].uid` | `committees[].id` |
| **Committee Filters** | `committees[].allowed_voting_statuses` | `committees[].filters` |
| **Required Header** | `Authorization: Bearer <jwt>` | `Authorization: Bearer <oauth2>` + `x-scope: manage:zoom` |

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

Creates invitee and/or attendee records through the ITX API based on the `is_invited` and `is_attended` flags.

**Method (Invitee)**: `POST /v2/zoom/past-meetings/{past_meeting_id}/invitees`

**Method (Attendee)**: `POST /v2/zoom/past-meetings/{past_meeting_id}/attendees`

---

## Update Past Meeting Participant

### Proxy API Endpoint

**Method**: `PUT /itx/past_meetings/{past_meeting_id}/participants/{participant_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
Content-Type: application/json
```

**Path Parameters**:

- `past_meeting_id` (string, required) - The past meeting ID
- `participant_id` (string, required) - The participant ID (V2 participant ID, invitee_id, or attendee_id)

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
  "is_verified": true
}
```

**Optional Fields for Performance Optimization**:

- `invitee_id` (string, optional) - If provided, the service uses this ITX invitee ID directly instead of performing a NATS ID mapping lookup from the participant_id. This is an optimization to reduce latency when the client already has the ITX ID.
- `attendee_id` (string, optional) - If provided, the service uses this ITX attendee ID directly instead of performing a NATS ID mapping lookup from the participant_id. This is an optimization to reduce latency when the client already has the ITX ID.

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

**Response**: `200 OK`

Response body is identical to Create Past Meeting Participant response.

### ITX API Endpoints

Updates invitee and/or attendee records through the ITX API based on the provided fields.

**Method (Invitee)**: `PUT /v2/zoom/past-meetings/{past_meeting_id}/invitees/{invitee_id}`

**Method (Attendee)**: `PUT /v2/zoom/past-meetings/{past_meeting_id}/attendees/{attendee_id}`

**Method (Delete Invitee)**: `DELETE /v2/zoom/past-meetings/{past_meeting_id}/invitees/{invitee_id}`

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

## Error Responses

Both APIs return similar error structures:

**HTTP Status Codes**:

- `400 Bad Request` - Invalid request parameters
- `401 Unauthorized` - Missing or invalid authentication
- `403 Forbidden` - Insufficient permissions
- `404 Not Found` - Resource not found
- `409 Conflict` - Resource conflict
- `413 Request Entity Too Large` - Request body exceeds the 1 MiB middleware limit on `POST /itx/meetings` and `POST /itx/past_meetings`. This is a transport-level guard enforced before the Goa handler runs; it is not declared in the Goa design and generated clients receive it as an untyped transport error.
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
