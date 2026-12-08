# ITX Past Meeting Recording and Transcript Deletion API Contracts

This document details the endpoints that delete a past meeting's recording or transcript between the LFX v2 Meeting Service proxy API and the underlying ITX Zoom API. Recordings and transcripts are otherwise created only by Zoom events; there is no proxy endpoint to create or read them (they are read through the query service, and the saved chat through the [chat endpoint](itx-past-meeting-chat-api.md)).

## Endpoints

### Delete Past Meeting Recording

Deletes the recording of a past meeting: every file that is not a transcript (video, audio, chat and so on). ITX moves the files to Zoom's trash (recoverable there for 30 days) and removes them from the record along with the recording's share URLs. The record is deleted once it lists no files, so it stays while a transcript remains. As with deleted attendees, a replayed Zoom `recording.completed` event adds the files again.

**Proxy Endpoint**: `DELETE /itx/past_meetings/{past_meeting_id}/recording`

**ITX Endpoint**: `DELETE /v2/zoom/past_meetings/{past_meeting}/recording`

### Delete Past Meeting Transcript

Deletes the transcript of a past meeting. ITX moves the transcript files to Zoom's trash (recoverable there for 30 days) and removes them from the record, which is deleted once it lists no files. Deleting the transcript does not touch the recording, and the other way round.

**Proxy Endpoint**: `DELETE /itx/past_meetings/{past_meeting_id}/transcript`

**ITX Endpoint**: `DELETE /v2/zoom/past_meetings/{past_meeting}/transcript`

## Shared behavior

**Path Parameters**:
- `past_meeting_id` (string, required): The hyphenated meeting and occurrence ID

**Authorization**: Requires `organizer` on `v1_past_meeting:{past_meeting_id}` (checked by Heimdall), the same as deleting the past meeting. The past meeting in the path is also the key ITX deletes under, so the service has nothing further to bind.

**Request Body**: none. The proxy sends ITX `{"deleted_by": {...}}` itself, taken from the authenticated principal (username, name and email; the V2 API has no user ID to send). It is never read from the client. A request without an authenticated user is refused with `403` before ITX is called.

**Response**: `204 No Content`. Deleting an artifact that is already deleted also returns `204`.

**Error Responses**: none for a past meeting that has no recording record or no files of that artifact: the delete is idempotent and returns `204`, as for an artifact already deleted. A failure to delete from Zoom is a `5xx` and can be retried: ITX deletes the Zoom files first and only then updates the record, and a file Zoom no longer has counts as deleted.

## Search index

A deleted artifact is removed from the search index: the recording document goes when the record lists no recording files, and the transcript document when it lists no transcript files. See the [indexer contract](../indexer-contract.md#v1-past-meeting-recording).
