# ITX Past Meeting Recording and Transcript Deletion and Restoration API Contracts

This document details the endpoints that delete or restore a past meeting's recording or transcript between the LFX v2 Meeting Service proxy API and the underlying ITX Zoom API. Recordings and transcripts are otherwise created only by Zoom events; there is no proxy endpoint to create or read them (they are read through the query service, the saved chat through the [chat endpoint](itx-past-meeting-chat-api.md), and the transcript's content through the [transcript endpoint](itx-past-meeting-transcript-api.md)).

## Endpoints

### Delete Past Meeting Recording

Deletes the recording of a past meeting: every file that is not a transcript (video, audio, chat and so on). ITX moves the files to Zoom's trash, where Zoom keeps them recoverable for 30 days, and clears the recording's share URLs. The record is kept as a tombstone with `recording_deleted_at` and `recording_deleted_by`, so the recording shows as deleted instead of vanishing, and a late Zoom `recording.completed` or `recording.transcript_completed` event cannot bring it back.

**Proxy Endpoint**: `DELETE /itx/past_meetings/{past_meeting_id}/recording`

**ITX Endpoint**: `DELETE /v2/zoom/past_meetings/{past_meeting}/recording`

### Delete Past Meeting Transcript

Deletes the transcript of a past meeting. ITX moves the transcript files to Zoom's trash, where Zoom keeps them recoverable for 30 days. The record is kept as a tombstone with `transcript_deleted_at` and `transcript_deleted_by`, and a late Zoom event cannot bring the transcript back. Deleting the transcript does not touch the recording, and the other way round.

**Proxy Endpoint**: `DELETE /itx/past_meetings/{past_meeting_id}/transcript`

**ITX Endpoint**: `DELETE /v2/zoom/past_meetings/{past_meeting}/transcript`

### Restore Past Meeting Recording

Undoes the delete of a recording while Zoom still has its files in the trash (30 days). ITX recovers the files in Zoom, lists them in the record again, sets the share URLs again and clears `recording_deleted_at` / `recording_deleted_by`; the record says who restored it and when (`recording_restored_at` / `recording_restored_by`). Zoom recovers every file of a meeting at once, so if the transcript is still deleted ITX moves its files back to the trash: restoring the recording never restores the transcript. Late Zoom events add recording files for the past meeting again. Closed captions come back with the recording.

**Proxy Endpoint**: `POST /itx/past_meetings/{past_meeting_id}/recording/restore`

**ITX Endpoint**: `POST /v2/zoom/past_meetings/{past_meeting}/recording/restore`

### Restore Past Meeting Transcript

Undoes the delete of a transcript the same way: the files are recovered, listed again and `transcript_deleted_at` / `transcript_deleted_by` are cleared, with `transcript_restored_at` / `transcript_restored_by` saying who restored it and when. If the recording is still deleted its files are moved back to the trash. The timeline comes back with the transcript.

**Proxy Endpoint**: `POST /itx/past_meetings/{past_meeting_id}/transcript/restore`

**ITX Endpoint**: `POST /v2/zoom/past_meetings/{past_meeting}/transcript/restore`

**Restore responses**: `204` on success, and also when the artifact is not deleted. `409` when Zoom no longer has the files in its trash (after the 30 days, or if the trash was emptied), so the artifact stays deleted. `404` when the past meeting has no recording. Summaries cannot be restored: Zoom has no API to recover a deleted summary.

## Shared behavior

**Path Parameters**:
- `past_meeting_id` (string, required): The hyphenated meeting and occurrence ID

**Authorization**: Requires `organizer` on `v1_past_meeting:{past_meeting_id}` (checked by Heimdall), the same as deleting the past meeting. A restore needs the same relation as the delete. The past meeting in the path is also the key ITX deletes under, so the service has nothing further to bind.

**Request Body**: none. The proxy sends ITX `{"deleted_by": {...}}` (`{"restored_by": {...}}` for a restore) itself, taken from the authenticated principal (username and name only, because ITX copies it into the indexed `updated_by`; the V2 API has no user ID to send). It is never read from the client. A request without an authenticated user is refused with `403` before ITX is called.

**Response**: `204 No Content`. Deleting an artifact that is already deleted also returns `204`.

**Error Responses**: `404` when the past meeting never had that artifact: no recording record, or no files of it and no deletion recorded. An artifact that was already deleted is not an error, because its tombstone is still there (`204`). A failure to delete from Zoom is a `5xx` and can be retried: ITX deletes the Zoom files first and only then updates the record, and a file Zoom no longer has counts as deleted.

## Search index

The deleted artifact stays in the search index as a tombstone: its files and share URLs are empty and `deleted_at` and `deleted_by` are set, so a client can show who deleted it and when. See the [indexer contract](../indexer-contract.md#v1-past-meeting-recording).
