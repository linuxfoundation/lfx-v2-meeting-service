# ITX Occurrences API Contracts

This document details the API contracts for ITX Zoom meeting occurrence proxy endpoints, showing both the proxy API (LFX Meeting Service) and the underlying ITX API schemas.

## Overview

The LFX Meeting Service proxies occurrence requests to the ITX Zoom API service:

```
Client → LFX Meeting Service (Proxy) → ITX Service → Zoom API
```

**Proxy API (LFX Meeting Service)**:

- Base Path: `/itx/meetings/{meeting_id}/occurrences`
- Authorization: Bearer token (JWT via Heimdall/OpenFGA)
- Version: Query parameter `v` (e.g., `?v=1`)

**ITX API (Underlying Service)**:

- Base Path: `/v2/zoom/meetings/{meeting_id}/occurrences`
- Authorization: OAuth2 M2M (added automatically by proxy)
- Header: `x-scope: manage:zoom`

## Audit stamping

The LFX Meeting Service proxy adds an `updated_by` field to occurrence `PUT` requests so ITX records who made each change. This field is populated by the proxy from the authenticated JWT principal — clients do not send it in their proxy request; if provided, it is overwritten.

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

---

## Update Occurrence

Updates a specific occurrence of a recurring meeting.

### Proxy API Endpoint

**Method**: `PUT /itx/meetings/{meeting_id}/occurrences/{occurrence_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
If-Match: 7 (optional)
Content-Type: application/json
```

**`If-Match` (optional)**: the `ETag` from a `GET` of the meeting. When sent, the update is rejected with `412 Precondition Failed` if the meeting changed since that `ETag` was read, and with `400 Bad Request` if the value is not a plain revision (`*`, weak and signed values are rejected; a quoted number is accepted). Without it, or with an empty value, the update is unconditional. A successful update returns no `ETag`: read the meeting again before updating it a second time. Occurrences have no `GET` of their own: the `ETag` is the one returned by `GET /itx/meetings/{meeting_id}`.

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID
- `occurrence_id` (string, required) - The occurrence ID (Unix timestamp)

**Request Body**:

```json
{
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "topic": "Updated Weekly Team Sync",
  "agenda": "Updated agenda for this specific occurrence",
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

**Request Fields**:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `start_time` | string | No | Meeting start time (RFC3339 format) |
| `duration` | integer | No | Meeting duration in minutes (minimum 1) |
| `topic` | string | No | Meeting topic/title |
| `agenda` | string | No | Meeting agenda/description |
| `recurrence` | object | No | Recurrence settings (see Recurrence object) |

**Recurrence Object**:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `type` | integer | Yes | Recurrence type: 1=daily, 2=weekly, 3=monthly |
| `repeat_interval` | integer | Yes | Interval between occurrences |
| `weekly_days` | string | No | Days of week (1-7, comma-separated) |
| `monthly_day` | integer | No | Day of month (1-31) |
| `monthly_week` | integer | No | Week of month (-1=last, 1-4) |
| `monthly_week_day` | integer | No | Day of week (1=Sunday to 7=Saturday) |
| `end_times` | integer | No | Number of occurrences before ending |
| `end_date_time` | string | No | End date/time (RFC3339 format) |

**Response**: `204 No Content`

No response body on success.

**Error Responses**:

- `400 Bad Request` - Invalid request parameters
- `401 Unauthorized` - Missing or invalid authentication
- `403 Forbidden` - Insufficient permissions
- `404 Not Found` - Meeting or occurrence not found
- `409 Conflict` - Conflict reported by ITX, such as a concurrent change to the meeting
- `412 Precondition Failed` - `If-Match` is stale: the meeting changed since it was read
- `500 Internal Server Error` - Server error
- `503 Service Unavailable` - Service temporarily unavailable

### ITX API Endpoint

**Method**: `PUT /v2/zoom/meetings/{meeting_id}/occurrences/{occurrence_id}`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
If-Match: 7 (only when the proxy request sent one)
Content-Type: application/json
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID
- `occurrence_id` (string, required) - The occurrence ID (Unix timestamp)

**Request Body**: Identical to Proxy API, plus a proxy-added `updated_by` field:

```json
{
  "start_time": "2024-01-15T10:00:00Z",
  "duration": 60,
  "topic": "Updated Weekly Team Sync",
  "agenda": "Updated agenda for this specific occurrence",
  "recurrence": {
    "type": 2,
    "repeat_interval": 1,
    "weekly_days": "1,3,5"
  },
  "updated_by": {
    "username": "jdoe",
    "name": "Jane Doe",
    "email": "jane.doe@example.com",
    "profile_picture": "https://avatars.example.com/jdoe.jpg"
  }
}
```

> **Proxy-added field**: `updated_by` is stamped by the proxy from the requesting user's authenticated JWT principal. See [Audit stamping](#audit-stamping).

**Response**: `204 No Content`

### Field Mapping

All fields are identical between Proxy and ITX API for occurrence updates. The proxy additionally stamps `updated_by` on `PUT` requests before forwarding to ITX; see [Audit stamping](#audit-stamping).

---

## Delete Occurrence

Deletes a specific occurrence of a recurring meeting.

### Proxy API Endpoint

**Method**: `DELETE /itx/meetings/{meeting_id}/occurrences/{occurrence_id}?v=1`

**Authorization**: Requires `organizer` permission on the meeting

**Request Headers**:

```
Authorization: Bearer <jwt_token>
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID
- `occurrence_id` (string, required) - The occurrence ID (Unix timestamp)

**Request Body** (optional):

```json
{
  "note": "Moved to next week for the holiday"
}
```

- `note` (string, optional) - Note ITX includes in the cancellation emails sent to registrants. Trimmed; at most 4000 characters.

The body may be omitted entirely; a request without one behaves as before. An empty or whitespace-only
body, JSON `null`, `{}`, `{"note": null}`, and a note that is blank after trimming are all treated as no
note. The service reads the body by hand
(`SkipRequestBodyEncodeDecode`) because Goa would otherwise treat a declared body as required, so the
generated OpenAPI spec does not show this schema.

**Response**: `204 No Content`

No response body on success.

**Error Responses**:

- `400 Bad Request` - Invalid request parameters, a non-empty body that isn't a JSON object or `null`, malformed JSON, a `note` that is neither a string nor `null`, a `note` over 4000 characters, or a body over 64 KiB
- `401 Unauthorized` - Missing or invalid authentication
- `403 Forbidden` - Insufficient permissions
- `404 Not Found` - Meeting or occurrence not found
- `409 Conflict` - Conflict reported by ITX, such as a concurrent change to the meeting
- `500 Internal Server Error` - Server error
- `503 Service Unavailable` - Service temporarily unavailable

### ITX API Endpoint

**Method**: `DELETE /v2/zoom/meetings/{meeting_id}/occurrences/{occurrence_id}`

**Request Headers**:

```
Authorization: Bearer <oauth2_m2m_token>
x-scope: manage:zoom
```

**Path Parameters**:

- `meeting_id` (string, required) - The Zoom meeting ID
- `occurrence_id` (string, required) - The occurrence ID (Unix timestamp)

**Request Body**:

```json
{
  "note": "Moved to next week for the holiday",
  "updated_by": { "username": "...", "name": "...", "email": "..." }
}
```

`note` is sent only when present. `updated_by` is stamped from the authenticated principal, as on an
occurrence update.

**Response**: `204 No Content`

---

## Common Data Types

### Recurrence Object

The recurrence object structure is identical in both Proxy and ITX APIs:

```json
{
  "type": 2,
  "repeat_interval": 1,
  "weekly_days": "1,3,5",
  "monthly_day": 15,
  "monthly_week": 2,
  "monthly_week_day": 3,
  "end_times": 10,
  "end_date_time": "2024-12-31T23:59:59Z"
}
```

**Recurrence Types**:

- `1` - Daily recurrence
- `2` - Weekly recurrence
- `3` - Monthly recurrence

**Weekly Days** (comma-separated string):

- `1` - Sunday
- `2` - Monday
- `3` - Tuesday
- `4` - Wednesday
- `5` - Thursday
- `6` - Friday
- `7` - Saturday

**Monthly Week**:

- `-1` - Last week of the month
- `1` - First week
- `2` - Second week
- `3` - Third week
- `4` - Fourth week

**Monthly Week Day** (1-7, where 1=Sunday, 7=Saturday)

---

## Occurrence IDs

Occurrence IDs are Unix timestamps representing the start time of the occurrence:

**Example**:

```
occurrence_id: "1640995200"
```

This corresponds to `2022-01-01T00:00:00Z` in Unix time (UTC).

**How to get occurrence IDs**:

1. Create or retrieve a recurring meeting
2. The response includes an `occurrences` array
3. Each occurrence has an `occurrence_id` field

**Example from meeting response**:

```json
{
  "occurrences": [
    {
      "occurrence_id": "1640995200",
      "start_time": "2022-01-01T00:00:00Z",
      "duration": 60,
      "status": "available",
      "registrant_count": 0
    },
    {
      "occurrence_id": "1641600000",
      "start_time": "2022-01-08T00:00:00Z",
      "duration": 60,
      "status": "available",
      "registrant_count": 0,
      "title": "Planning session",
      "description": "Q3 roadmap"
    }
  ]
}
```

`title` and `description` carry the occurrence's own ITX `topic` and `agenda` (for example after an
occurrence update) and are omitted when ITX returns them empty; clients fall back to the series values.

---

## Summary of Key Differences

| Aspect | Proxy API (LFX) | ITX API |
|--------|-----------------|---------|
| **Base Path** | `/itx/meetings/{meeting_id}/occurrences` | `/v2/zoom/meetings/{meeting_id}/occurrences` |
| **Authentication** | JWT Bearer token | OAuth2 M2M token |
| **Authorization** | Heimdall/OpenFGA (organizer permission) | Handled by ITX service |
| **Field Names** | All identical | All identical |
| **Required Header** | `Authorization: Bearer <jwt>` | `Authorization: Bearer <oauth2>` + `x-scope: manage:zoom` |

**Note**: Unlike meetings and registrants, occurrence endpoints use completely identical field names between the Proxy and ITX APIs. No field name conversion is needed.

---

## Authorization Requirements

| Endpoint | Required Permission |
|----------|-------------------|
| Update Occurrence | `organizer` on meeting |
| Delete Occurrence | `organizer` on meeting |

Both occurrence operations require the `organizer` permission on the parent meeting, as modifying or deleting occurrences are administrative operations.

---

## Error Responses

Both APIs return similar error structures:

**HTTP Status Codes**:

- `400 Bad Request` - Invalid request parameters
- `401 Unauthorized` - Missing or invalid authentication
- `403 Forbidden` - Insufficient permissions
- `404 Not Found` - Meeting or occurrence not found
- `409 Conflict` - Conflict reported by ITX, such as a concurrent change to the meeting
- `412 Precondition Failed` - `If-Match` is stale (Update Occurrence only)
- `500 Internal Server Error` - Server error
- `503 Service Unavailable` - Service temporarily unavailable

**Error Response Body**:

```json
{
  "error": "Error message describing what went wrong",
  "message": "Detailed error message"
}
```

---

## Usage Examples

### Example 1: Update a Single Occurrence

Update only the start time and duration of a specific occurrence:

**Request**:

```http
PUT /itx/meetings/1234567890/occurrences/1640995200?v=1
Authorization: Bearer <jwt_token>
Content-Type: application/json

{
  "start_time": "2021-12-31T21:00:00Z",
  "duration": 90
}
```

**Response**: `204 No Content`

### Example 2: Update Occurrence with New Recurrence Pattern

Modify an occurrence and change the recurrence pattern for all future occurrences:

**Request**:

```http
PUT /itx/meetings/1234567890/occurrences/1640995200?v=1
Authorization: Bearer <jwt_token>
Content-Type: application/json

{
  "topic": "Rescheduled Team Sync",
  "recurrence": {
    "type": 2,
    "repeat_interval": 2,
    "weekly_days": "2,4",
    "end_times": 5
  }
}
```

**Response**: `204 No Content`

### Example 3: Delete a Specific Occurrence

Cancel a specific occurrence of a recurring meeting:

**Request**:

```http
DELETE /itx/meetings/1234567890/occurrences/1640995200?v=1
Authorization: Bearer <jwt_token>
```

**Response**: `204 No Content`

---

## Important Notes

### Updating vs Deleting Occurrences

- **Update**: Modifies the specified occurrence. Changes can be isolated to just that occurrence or can affect all future occurrences (when recurrence is updated).
- **Delete**: Permanently removes the specified occurrence. This cannot be undone. The occurrence will no longer appear in the meeting's occurrence list.

### Impact on Registrants

- When an occurrence is updated, all registrants for that occurrence remain registered
- When an occurrence is deleted, registrants specific to that occurrence are automatically unregistered
- If registrants are registered for "all occurrences," they remain registered for other occurrences

### Impact on Attachments

Meeting attachments can be scoped to a single occurrence through their `occurrence_id` (see [Occurrence scope](itx-meeting-attachments-api.md#occurrence-scope)). ITX keeps those attachments in step with the occurrence, the same way it handles registrants who are registered to a single occurrence. Attachments that apply to all occurrences are never affected.

- When a single occurrence is rescheduled, its attachments move to the occurrence's new ID, because an occurrence ID is its start time
- When an occurrence is deleted, the attachments scoped to it are deleted along with their uploaded files
- When a series-wide edit changes occurrence start times (all following occurrences, or the whole meeting), an attachment whose occurrence no longer exists moves to the nearest upcoming occurrence. Attachments on cancelled occurrences, or on occurrences that already started, are left as they are

### Recurrence Pattern Changes

When updating an occurrence with a new `recurrence` object:

- The change typically applies to the specified occurrence and all future occurrences
- Past occurrences remain unchanged
- This behavior depends on the Zoom API implementation

### Occurrence Status

After deletion, the occurrence status changes:

- From: `"status": "available"`
- To: `"status": "deleted"` or removed from the occurrences list

Check the parent meeting's `occurrences` array to see the current status of all occurrences.
