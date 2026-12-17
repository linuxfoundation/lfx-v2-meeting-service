# Attachment Text API Contract

This document details the contract of the attachment text endpoints of the LFX v2 Meeting Service. They return the text of a meeting's or a past meeting's uploaded file (a PDF, a plain text, Markdown or CSV file, a Word `.docx` or a PowerPoint `.pptx`), extracted on request and paged in characters. Unlike the other `itx-*` contracts, the text is **not** proxied from the ITX Zoom API: the service reads the attachment's record from ITX, fetches the file server side through the same presigned link the download route returns, and extracts its text in a memory-limited child process. The text is kept in memory for a short time; nothing is written to disk, stored or indexed.

## Why the service reads the file

An attachment's file can only be downloaded through a short-lived presigned link (the [download routes](itx-meeting-attachments-api.md)). A client that cannot open such a link cannot read the file at all. These routes read the file on the client's behalf and return text only. By contract **the response carries no link, storage key or uploader identity**, and the service never logs, traces or returns the presigned link.

## Endpoints

### Get Meeting Attachment Text

**Endpoint**: `GET /itx/meetings/{meeting_id}/attachments/{attachment_id}/text`

### Get Past Meeting Attachment Text

**Endpoint**: `GET /itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/text`

Both routes run one implementation; only the parent differs.

**Path Parameters**:
- `meeting_id` / `meeting_and_occurrence_id` (string, required): the parent meeting or past meeting, as on the sibling attachment routes. Accepted characters: `[0-9A-Za-z:_-]`, at most 128 characters; anything else is `400`.
- `attachment_id` (string, required): the attachment's UUID.

**Query Parameters**:
- `offset` (integer, optional): character offset of the first character returned. Default `0`, minimum `0`.
- `limit` (integer, optional): maximum number of characters returned. Default `30000`, minimum `1000`, maximum `36000`.

Characters are Unicode code points of the extracted text, not bytes.

**Authorization**: the routes require a signed-in caller. Heimdall authenticates with `oidc` only (these rules have no `anonymous_authenticator` fallback, unlike the download routes) and then runs `openfga_check` on relation `viewer`, object `v1_meeting:{meeting_id}` or `v1_past_meeting:{meeting_and_occurrence_id}`: the relation the download route of the same parent checks (`charts/lfx-v2-meeting-service/templates/ruleset.yaml`, rules `rule:lfx:lfx-v2-meeting-service:itx:meeting_attachments:get_text` and `...:past_meeting_attachments:get_text`). There is no second check in the service.

---

## Response Schema

**200 OK**

```json
{
  "attachment_id": "7cad5a8d-19d0-41a4-81a6-043453daf9ee",
  "name": "Board deck Q4.pdf",
  "file_content_type": "application/pdf",
  "page_count": 24,
  "total_chars": 61234,
  "offset": 0,
  "next_offset": 29871,
  "truncated": false,
  "text": "[page 1]\nAgenda\n..."
}
```

| Field | Type | Description |
|---|---|---|
| `attachment_id` | string | The requested attachment ID, echoed |
| `name` | string | The attachment's name, as recorded |
| `file_content_type` | string | The file's media type, as recorded (may be empty) |
| `page_count` | int, optional | PDF pages or PowerPoint slides; omitted for other formats |
| `total_chars` | int | Characters of the whole extracted text, so a client can page |
| `offset` | int | The request's `offset` |
| `next_offset` | int, optional | Offset of the first character not returned; omitted when this page reaches the end |
| `truncated` | bool | `true` when the extracted text was cut at the 2,000,000-character cap, or a `.docx` or `.pptx` at its decompressed-size cap |
| `text` | string | The page. Always present; `""` past the end |

**Fields deliberately absent**: the presigned link, the storage key (`file_url`), the file name as stored, `created_by`, `updated_by`, `file_uploaded_by` and any other identity. Unit tests build a response from a record that has all of them set and assert none appears (`internal/service/itx/attachment_text_service_test.go`, `cmd/meeting-api/api_itx_attachment_text_test.go`).

### Paging

The page starts at `offset` and holds at most `limit` characters. A page that stops short of the end ends after the last line break in its final 2,000 characters, else after the last whitespace there, else at `limit` exactly. `next_offset` is where the next page starts; the pages chained by `next_offset` rebuild the text exactly. Extraction is deterministic, so offsets are stable between requests for the same file. An `offset` at or past `total_chars` returns `text: ""` and no `next_offset`.

### Formats

The format comes from the recorded `file_content_type`; when that is generic (`application/octet-stream`, `binary/octet-stream` or empty), from the file name's extension. A specific media type that is not in this table is `415`, whatever the extension says.

| Format | Media types | Extensions (generic type only) | Text |
|---|---|---|---|
| PDF | `application/pdf` | `.pdf` | each page's text in order, each page preceded by a line `[page N]` |
| Plain text, Markdown, CSV | `text/plain`, `text/markdown`, `text/x-markdown`, `text/csv` | `.txt`, `.text`, `.md`, `.markdown`, `.csv` | as written; invalid UTF-8 replaced by U+FFFD |
| Word | `application/vnd.openxmlformats-officedocument.wordprocessingml.document` | `.docx` | the body's paragraphs in order; a table row as one line of its cells joined by ` \| `. A text box is read once (the compatibility copy Word writes beside it is skipped). Deleted text and the source of a move in tracked changes, and field codes, are not text; headers, footers, comments and notes are not read |
| PowerPoint | `application/vnd.openxmlformats-officedocument.presentationml.presentation` | `.pptx` | each slide in presentation order, preceded by a line `[slide N]`: its text in shape order, then its speaker notes after `Notes: `. Slide numbers, dates, headers and footers are left out |

The legacy binary formats (`.doc`, `.ppt`), spreadsheets and images are not read. A scanned PDF has no text layer and answers `422`.

### Text is data

The text is returned as the file holds it: never executed, templated, summarised or otherwise interpreted. The only changes are line ends turned into `\n`, trailing whitespace removed from each line, runs of three or more blank lines reduced to one, and blank lines removed at the start and the end. Clients render it as text.

---

## Errors

All errors use the service's standard `{ "code": "<status>", "message": "<text>" }` body. Messages never name a link, a host or a storage key.

| Status | When | Message |
|---|---|---|
| `400 Bad Request` | A parent ID outside `[0-9A-Za-z:_-]{1,128}`, an `attachment_id` that is not a UUID, `limit` outside `1000..36000`, `offset` below `0` (Goa validates the query and the UUID first and may answer with its own validation body) | `invalid meeting ID`, `invalid past meeting ID`, `limit must be between 1000 and 36000`, `offset must be 0 or greater` |
| `401 Unauthorized` / `403 Forbidden` | Heimdall: no valid token / no `viewer` relation | Heimdall's |
| `404 Not Found` | No such attachment on this parent (ITX answers 404), a link attachment, or a file whose upload is not `completed` | `no readable file for this attachment` |
| `415 Unsupported Media Type` | A format not in the table above | `this file type cannot be read as text` |
| `422 Unprocessable Entity` | The recorded size, or the downloaded size, is over 25 MiB | `this file is too large to read as text` |
| `422 Unprocessable Entity` | No text extracted: a scanned PDF, an encrypted or damaged file, an empty document, or an extraction stopped at its time or memory limit | `no text could be extracted from this file` |
| `503 Service Unavailable` | ITX or the file host unavailable, a timeout of the ITX request or the file fetch (an extraction past its 20-second budget answers `422` instead), a 5xx, no extraction slot free within 5 seconds, or an extraction child that cannot start or run in the deployment (logged as an error) | `file could not be retrieved; please retry` |

## How a file is read

1. The attachment's record is read from ITX on **every** request. Its type, upload status, media type and size decide the `404`, `415` and the size `422` before anything else, and before the cache.
2. The text is looked up in the in-memory cache (below).
3. On a miss, the request takes an extraction slot (at most 2 per pod; a request that waits more than 5 seconds for one answers `503`). Under the slot, the service asks ITX for the presigned link and fetches the file: `https` only, at most 5 redirects, each `https`, with the `Referer` header removed, 30 seconds for the whole exchange, and the body counted on the stream against the 25 MiB cap. The fetch client is a plain `net/http` client, deliberately not instrumented with `otelhttp`, whose spans would carry the full link.
4. Still under the slot, the service starts its own binary again in a hidden extraction mode, with an empty environment, writes the file to the child's standard input and reads the text from its standard output. Before it reads the file, the child limits itself to one CPU, lowers the CPU priority of its threads and sets a hard limit on how far its data segment may grow (`RLIMIT_DATA` at its starting size plus 128 MiB). A Go binary starts with tens of MiB of writable mappings that are mostly reserved, not resident; pages of those mappings that become resident during the extraction do not grow the segment, so the limit does not bound them. The parent kills the child at 20 seconds; past its memory limit the child dies by itself. Either way the request answers `422 no text could be extracted from this file`, and the slot is released once the process has been reaped. A child that cannot start, or refuses to read the file because its limit could not be set, is a fault of the deployment, not of the file: the request answers `503` and the service logs an error.

A slot is held at most for the ITX link request, the 30-second fetch, the 20-second extraction and the reaping of the child: a fixed time, whatever the file. Concurrent requests for the same file while it is being read wait for that one read. A failed read is not cached, so a file that cannot be read is tried again by the next request, under the same bounds.

## Cache

One in-memory cache per pod, built to be shared with the past meeting transcript route. It holds extracted text, never a file's bytes, and nothing is written to disk, KV or the index.

- An entry lives 15 minutes from its read; reading it does not renew it.
- The total is bounded at 32 MiB, the least recently used entry going first. A text over 10 MiB is served but not kept.
- It is consulted only after Heimdall has authorized the request and after the attachment's record has been read, so a deleted, link or not-uploaded attachment is answered without it.
- The key is the parent, the attachment ID, the file's identity in the record (`updated_at`, `file_uploaded_at`, `file_size`) and the format read from the record: a replaced or restored file, or one whose recorded type changes, is a new key and is read again.

## Bounds

| Bound | Default | Setting |
|---|---|---|
| File size, recorded and streamed | 25 MiB (26 214 400 bytes) | `constants.AttachmentTextMaxFileBytes` |
| Fetch timeout, body included | 30 s | `constants.AttachmentTextFetchTimeout` |
| Extraction time budget | 20 s | `ATTACHMENT_TEXT_EXTRACT_BUDGET` |
| Memory a child may add beyond its start | 128 MiB | `ATTACHMENT_TEXT_EXTRACT_MEMORY_MB` |
| Extraction slots per pod | 2 | `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY` |
| Wait for a slot | 5 s | `ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT` |
| Extracted text | 2,000,000 characters | `constants.AttachmentTextMaxChars` |
| `.docx` / `.pptx` archive | 5,000 entries; 100 MiB decompressed over all parts read | `constants.AttachmentTextMaxZipEntries`, `constants.AttachmentTextMaxZipBytes` |
| Cache total / largest entry / lifetime | 32 MiB / 10 MiB / 15 min | `TEXT_CACHE_MAX_MB`, `constants.TextCacheMaxEntryBytes`, `constants.TextCacheTTL` |
| `limit` | default 30,000, 1,000 to 36,000 characters | `constants.AttachmentTextDefaultLimit`, `...MinLimit`, `...MaxLimit` |

### Memory budget

The extraction children run in the service's container, so their memory counts against the pod's limit. With the defaults, this is an estimate of what these routes add to a pod at their peak, not a guaranteed maximum. A child's limit (`RLIMIT_DATA`) caps how far its data segment grows after it starts, which is where new Go heap and stacks are mapped. It does not cover pages of its starting writable mappings that become resident later, the binary's code pages, which the child shares with the service's own, or the kernel's memory for the process.

| Part | Estimate |
|---|---|
| 2 extraction children: 128 MiB each that the data segment may grow, plus what is resident at start | 262 MiB |
| In the service, per slot: the fetched file (25 MiB), the child's output being decoded (up to 12 MiB) and the decoded text (up to 8 MiB); 2 slots | 90 MiB |
| The cache | 32 MiB |
| **Total** | **about 384 MiB** |

The total does not count starting writable mappings of a child that become resident during an extraction.

The chart's default limit is 512 MiB. The difference between that limit and the estimate is about 128 MiB; it is not guaranteed headroom for the rest of the service, since the estimate leaves out the resident pages above. The pod's limit has to stay above the service's own peak use plus what the children and the cache use at their peak; below that, the container can be killed under load. A deployment with a lower limit lowers `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY`, `ATTACHMENT_TEXT_EXTRACT_MEMORY_MB` or `TEXT_CACHE_MAX_MB`, or raises its limit.

### What remains after these bounds

- The hard memory limit applies on Linux, where the service runs. A build for another system extracts under the Go runtime's soft limit only.
- A file that is slow to fetch or to parse holds its slot for up to the fetch timeout plus the 20-second budget, and a request after that work has failed starts it again (failures are not cached: a kill at the budget can come from a busy node rather than the file, and a failure kept would hide a fixed deployment or a recovered host until it expired). Repeated requests for such files (one file, or several different ones, which do not share a read) can keep both slots of a pod busy; other text requests then wait up to 5 seconds and answer `503` until a slot frees. The slots bound how many extractions run, the child's memory limit how far each one grows, and its lower priority its claim on the CPU; the children still share the service's container, so if their memory and the service's together pass the pod's limit, the container is killed with every route in it (see Memory budget). There is no per-caller limit.
- A request whose client disconnects does not stop the work it started: the fetch and the extraction finish, and a text read is cached. A retry while that work runs joins it rather than starting another.
- The PDF library decompresses a page's content in memory without a byte cap of its own; the child's memory limit is what bounds it.

The decompression-bomb, never-ending-parse and busy-slot cases are pinned by `internal/extractproc/extractproc_test.go`; the child running in the service binary under the production memory limit by `cmd/meeting-api/api_itx_attachment_text_test.go`.

## Libraries

- PDF: [`github.com/ledongthuc/pdf`](https://github.com/ledongthuc/pdf), BSD-3-Clause, pure Go, pinned to `v0.0.0-20261209143936-5d80f2d4399e`. It panics on some malformed input; the panic is recovered in the child and answered `422`.
- `.docx` and `.pptx`: the standard library's `archive/zip` and `encoding/xml`, reading only the named parts, each through the shared decompressed-size budget. `encoding/xml` expands no external entity and reads no DTD.
- Concurrent loads of one key: `golang.org/x/sync/singleflight` (BSD-3-Clause).

## Provider assumptions

- The presigned link from ITX's download endpoint serves the uploaded bytes over `https` without further credentials, as it does for the download route's clients. The service fetches the link ITX returns for an attachment its record shows as an uploaded file; an attachment's type cannot change after it is created (an update must repeat the stored type), so a link attachment's URL is never fetched.
- `file_content_type`, `file_size`, `updated_at` and `file_uploaded_at` in the record describe the uploaded file; a re-upload changes at least one of them.

## What these routes do not change

The existing attachment routes, their responses and their access rules are unchanged; the download routes keep their anonymous fallback. Nothing indexed or published changes: the attachment index documents, the FGA messages and the KV mappings are untouched. [`docs/indexer-contract.md`](../indexer-contract.md) and [`docs/fga-contract.md`](../fga-contract.md) are unchanged by these routes.
