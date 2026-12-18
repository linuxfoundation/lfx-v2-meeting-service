# Attachment Text API Contract

This document details the contract of the attachment text endpoints of the LFX v2 Meeting Service. They return the text of a meeting's or a past meeting's uploaded file (a PDF, a plain text, Markdown or CSV file, a Word `.docx` or a PowerPoint `.pptx`), extracted on request and paged in characters. Unlike the other `itx-*` contracts, the text is **not** proxied from the ITX Zoom API: the service reads the attachment's record from ITX, fetches the file server side through the same presigned link the download route returns, and extracts its text in a memory-limited child process. The fetched file is written to temporary disk for the request only, then deleted; the text is kept in memory for a short time; nothing is stored or indexed.

The routes are for **on-demand reads**: a person, or an agent acting for one, asking to read this meeting's material now (an LFX MCP tool is the first consumer). They are not meant for bulk export or background polling: a request the cache does not answer fetches and extracts the file again, and the bounds below (a few fetches per caller per minute, two extractions and a few fetches at once per pod) are sized for reads on request, not for a crawler.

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
| `404 Not Found` | No such attachment on this parent (ITX answers 404) | `no readable file for this attachment` |
| `404 Not Found` | A file attachment whose upload is not `completed` | `this file was never fully uploaded` |
| `410 Gone` | The record says the file was uploaded, but the storage answers its link with 403, 404 or 410 | `this file is no longer stored` |
| `415 Unsupported Media Type` | A format not in the table above | `this file type cannot be read as text` |
| `422 Unprocessable Entity` | A link attachment: the document lives at its link, which these routes never fetch; a client that can open the link reads it there | `this attachment is a link, not a stored file; its text is not read here` |
| `422 Unprocessable Entity` | The recorded size, or the downloaded size, is over 25 MiB | `this file is too large to read as text` |
| `422 Unprocessable Entity` | The file parsed but holds no text: a scanned or image-only PDF, an empty document | `no text could be extracted from this file` |
| `422 Unprocessable Entity` | A password-protected file: an encrypted PDF, or an encrypted Word or PowerPoint file (stored as an OLE compound file, not a zip) | `this file is password-protected` |
| `422 Unprocessable Entity` | The file does not parse as its format: damaged, truncated, or of another type than its record claims (a missing or malformed main part, a parser panic) | `this file is damaged or is not the type it claims` |
| `422 Unprocessable Entity` | The extraction spent its limits: the `.docx`/`.pptx` entry cap, or the 20-second budget or the child's memory limit | `this file is too complex to read within the service's limits` |
| `429 Too Many Requests` | The caller is over its fetch limit (below), on a request the cache does not answer. A `Retry-After` header gives the seconds until the caller's next request is allowed | `too many requests; please try again shortly` |
| `503 Service Unavailable` | ITX or the file host unavailable, a timeout of the ITX request or the file fetch (an extraction past its 20-second budget answers `422` instead), another non-2xx, no extraction slot free within 5 seconds, the replica already running as many fetching requests as it allows at once (`TEXT_FETCH_MAX_CONCURRENT`, shared with the transcript route; checked before the caller's limit, so it spends none of it), the temporary file that cannot be written, or an extraction child that cannot start or run in the deployment (logged as an error) . Only the two that waiting resolves, no slot free in time and no fetch place free within 2 seconds (or too many already waiting for one), carry a `Retry-After` header (5 seconds) | `file could not be retrieved; please retry` |
| `503 Service Unavailable` | The container's limits cannot hold one extraction, so the routes are off in this environment (below) | `attachment text is not available in this environment` |

## How a file is read

1. The attachment's record is read from ITX on **every** request. Its type, upload status, media type and size decide the `404`, `415` and the size `422` before anything else, and before the cache.
2. The text is looked up in the in-memory cache (below). A request the cache does not answer counts against the caller's fetch limit, and over it answers `429` before anything is fetched.
3. On a miss, the request takes an extraction slot (at most 2 per pod; a request that waits more than 5 seconds for one answers `503`). Under the slot, the service asks ITX for the presigned link and fetches the file: `https` only, at most 5 redirects, each `https`, with the `Referer` header removed, 30 seconds for the whole exchange, and the body counted on the stream against the 25 MiB cap. The body is written as it arrives to a new file in the temporary directory (below), never held in memory. A 403, 404 or 410 from the storage is `410`. The fetch client is a plain `net/http` client, deliberately not instrumented with `otelhttp`, whose spans would carry the full link.
4. Still under the slot, the service starts its own binary again in a hidden extraction mode, with an empty environment, passes it the temporary file's path and reads the text from its standard output; the child opens the file itself. Before it reads the file, the child limits itself to one CPU, lowers the CPU priority of its threads and sets a hard limit on how far its data segment may grow (`RLIMIT_DATA` at its starting size plus 128 MiB). A Go binary starts with tens of MiB of writable mappings that are mostly reserved, not resident; pages of those mappings that become resident during the extraction do not grow the segment, so the limit does not bound them. The parent kills the child at 20 seconds; past its memory limit the child dies by itself. Either way the request answers `422 this file is too complex to read within the service's limits`, and the slot is released once the process has been reaped. The child names what it found otherwise (no text, password-protected, damaged, too complex), and each has its own `422` message. A child that cannot start, or refuses to read the file because its limit could not be set, is a fault of the deployment, not of the file: the request answers `503` and the service logs an error.

5. The temporary file is deleted once the child has been reaped, on every path: success, a failed or cancelled fetch, an error, a kill at the budget or the memory limit.

A slot is held at most for the ITX link request, the 30-second fetch, the 20-second extraction and the reaping of the child: a fixed time, whatever the file. Concurrent requests for the same file while it is being read wait for that one read. A failed read is not cached, so a file that cannot be read is tried again by the next request, under the same bounds.

## Temporary disk

Each fetched file is written to temporary disk for the request only, then deleted (step 5 above). The directory is `ATTACHMENT_TEXT_TMP_DIR` (default `/tmp/attachment-text`); the service creates it if it is missing and, at startup, deletes any file it left there (a process killed mid-request cannot delete its own). The chart mounts an `emptyDir` volume there on the node's disk (`attachmentText.tempDir`, `sizeLimit` 64 MiB by default), so the files do not count against the container's memory limit. At most one file per slot is there at once, each under the 25 MiB cap: 50 MiB with the defaults. A deployment that raises `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY` raises the `sizeLimit` with it.

## Cache

One in-memory cache per pod, shared with the past meeting transcript route. It holds extracted text, never a file's bytes, and nothing of it is written to disk, KV or the index.

- An entry lives 15 minutes from its read; reading it does not renew it.
- The total is bounded at 32 MiB (`TEXT_CACHE_MAX_MB`), or at an eighth of the container's memory limit when that is lower (logged at startup), the least recently used entry going first. A text over 10 MiB is served but not kept.
- It is consulted only after Heimdall has authorized the request and after the attachment's record has been read, so a deleted, link or not-uploaded attachment is answered without it.
- The key is the parent, the attachment ID, the file's identity in the record (`updated_at`, `file_uploaded_at`, `file_size`) and the format read from the record: a replaced or restored file, or one whose recorded type changes, is a new key and is read again.

## Rate limit

A request that fetches a file counts against its caller's limit: 10 per minute by default (`TEXT_FETCH_RATE_LIMIT`, `0` turns it off), in a sliding window keyed on the caller's principal. One budget covers these two routes and the past meeting transcript route. A request answered from the cache, or before it (`400`, `404`, `415`, the size `422`), is not counted; nor is one refused with `429`, which carries a `Retry-After` header. The count is kept in memory per replica: the chart runs one replica by default, and a deployment with several gives each caller that budget on each replica its requests reach.

## Container limits

At startup the service reads its container's memory and CPU limits from its cgroup (v2, else v1) and runs only the extraction slots that fit:

- a slot needs the child's allowance (`ATTACHMENT_TEXT_EXTRACT_MEMORY_MB`) plus what a child holds at start (4 MiB) plus what the service holds for it (20 MiB): 152 MiB with the defaults;
- beside the slots, the service keeps a reserve for everything else it does (`TEXT_SERVICE_RESERVE_MB`, 128 MiB, shared with the transcript route's sizing) and the cache's bound (32 MiB, or an eighth of the memory limit when that is lower);
- each fetch place the slots leave free (`TEXT_FETCH_MAX_CONCURRENT`, at most 5, shared with the transcript route and itself sized to the container's memory) may hold a transcript read at the same time: 16 MiB each (a transcript at its 8 MiB per-record bound, read line by line; see the transcript contract's "Fetches at once"). With no bound set (`0`), nothing is counted for them;
- a CPU limit below `ATTACHMENT_TEXT_MIN_CPU_MILLICORES` (250m: at that share, the 20-second budget is 5 seconds of CPU time; `0` skips the check) runs no slot.

When fewer slots fit than `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY` asks for, it runs those (logged once at startup). When none fits, the attachment text routes are off: both answer `503 attachment text is not available in this environment`, before any read. The rest of the service, the transcript route included, runs as usual; that is logged once at startup. No limit set, or none readable, runs the slots as configured (an unreadable limit is logged).

Go's memory limit, which the service sets at startup from the container's limit unless `GOMEMLIMIT` is set, leaves out what the running slots' children may use (128 MiB plus 4 MiB each): nine tenths of the rest.

## Bounds

| Bound | Default | Setting |
|---|---|---|
| File size, recorded and streamed | 25 MiB (26 214 400 bytes) | `constants.AttachmentTextMaxFileBytes` |
| Fetch timeout, body included | 30 s | `constants.AttachmentTextFetchTimeout` |
| Extraction time budget | 20 s | `ATTACHMENT_TEXT_EXTRACT_BUDGET` |
| Memory a child may add beyond its start | 128 MiB | `ATTACHMENT_TEXT_EXTRACT_MEMORY_MB` |
| Extraction slots per pod | 2, fewer when the container's limits hold fewer | `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY` |
| Temporary directory / its volume | `/tmp/attachment-text` / 64 MiB `emptyDir` | `ATTACHMENT_TEXT_TMP_DIR`, chart `attachmentText.tempDir` |
| Service reserve / minimum CPU, for the slots that fit | 128 MiB / 250m | `TEXT_SERVICE_RESERVE_MB`, `ATTACHMENT_TEXT_MIN_CPU_MILLICORES` |
| Fetches per caller | 10 per minute, per replica | `TEXT_FETCH_RATE_LIMIT` |
| Fetching requests at once, across callers and the transcript route, per replica | at most 5, fewer when the container's memory holds fewer; a request past it waits up to 2 s for a place (two waiting per place at most, past that refused at once), then answers `503`, with `Retry-After`, without spending the caller's budget | `TEXT_FETCH_MAX_CONCURRENT` |
| Wait for a slot | 5 s | `ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT` |
| Extracted text | 2,000,000 characters | `constants.AttachmentTextMaxChars` |
| `.docx` / `.pptx` archive | 5,000 entries; 100 MiB decompressed over all parts read | `constants.AttachmentTextMaxZipEntries`, `constants.AttachmentTextMaxZipBytes` |
| Cache total / largest entry / lifetime | 32 MiB / 10 MiB / 15 min | `TEXT_CACHE_MAX_MB`, `constants.TextCacheMaxEntryBytes`, `constants.TextCacheTTL` |
| `limit` | default 30,000, 1,000 to 36,000 characters | `constants.AttachmentTextDefaultLimit`, `...MinLimit`, `...MaxLimit` |

### Memory budget

The extraction children run in the service's container, so their memory counts against the pod's limit. With the defaults, this is an estimate of what these routes add to a pod at their peak, not a guaranteed maximum. A child's limit (`RLIMIT_DATA`) caps how far its data segment grows after it starts, which is where new Go heap and stacks are mapped. It does not cover pages of its starting writable mappings that become resident later, the binary's code pages, which the child shares with the service's own, or the kernel's memory for the process.

| Part | Estimate |
|---|---|
| 2 extraction children: 128 MiB each that the data segment may grow, plus what is resident at start (4 MiB) | 264 MiB |
| In the service, per slot: the child's output being decoded (up to 12 MiB) and the decoded text (up to 8 MiB); the fetched file is on disk; 2 slots | 40 MiB |
| A transcript read in each of the 3 fetch places the 2 slots leave free (5 places) | 48 MiB |
| The cache | 32 MiB |
| **Total** | **about 384 MiB** |

The total does not count starting writable mappings of a child that become resident during an extraction.

What a deployment needs, with the defaults (the same rule the service applies at startup, under Container limits):

| | Memory limit | CPU limit |
|---|---|---|
| Below this, the routes are off | 376 MiB (reserve 128 + cache 32 + one slot 152 + four transcript reads 64) | 250m |
| Both slots | 512 MiB (reserve 128 + cache 32 + two slots 304 + three transcript reads 48) | 250m |
| Recommended where these routes run | 576 MiB (both slots and three transcript reads, with 64 MiB beside the reserve) | 500m (the chart's default) |

A deployment that overrides the chart's limits with smaller ones gets less: at 256 MiB of memory, or a CPU limit under 250m, the attachment text routes are off (`503 attachment text is not available in this environment`) while the transcript route runs, with 5 fetch places. Turning these routes on there needs the limits raised to the recommended ones first.

The temporary volume needs 64 MiB of the node's ephemeral storage. The chart's default limit, 512 MiB, holds both slots and three transcript reads with nothing beside the 128 MiB reserve; the reserve is not guaranteed headroom for the rest of the service, since the estimate leaves out the resident pages above. That is why 576 MiB is recommended where these routes run; the chart's default stays at 512 MiB, where the startup check still runs both slots. The pod's limit has to stay above the service's own peak use plus what the children and the cache use at their peak; below that, the container can be killed under load. The startup check turns the routes off rather than run slots that do not fit, and `TEXT_SERVICE_RESERVE_MB` sets how much it keeps for the rest of the service.

### What remains after these bounds

- The hard memory limit applies on Linux, where the service runs. A build for another system extracts under the Go runtime's soft limit only.
- A file that is slow to fetch or to parse holds its slot for up to the fetch timeout plus the 20-second budget, and a request after that work has failed starts it again (failures are not cached: a kill at the budget can come from a busy node rather than the file, and a failure kept would hide a fixed deployment or a recovered host until it expired). Repeated requests for such files (one file, or several different ones, which do not share a read) can keep both slots of a pod busy; other text requests then wait up to 5 seconds and answer `503` until a slot frees. The slots bound how many extractions run, the child's memory limit how far each one grows, and its lower priority its claim on the CPU; the children still share the service's container, so if their memory and the service's together pass the pod's limit, the container is killed with every route in it (see Memory budget). The per-caller fetch limit bounds how often one caller starts such work, per replica; several callers together are bounded by the slots and by the bound on fetching requests at once, which the transcript route shares: transcript reads can take its places and leave attachment requests answering `503` until one frees, and the other way round.
- A request whose client disconnects does not stop the work it started: the fetch and the extraction finish, and a text read is cached. A retry while that work runs joins it rather than starting another.
- The PDF library decompresses a page's content in memory without a byte cap of its own; the child's memory limit is what bounds it.
- The child is bounded in memory, CPU, time and environment, not in what it can reach: it runs as the service's user, in the service's filesystem and network namespaces, with the same access as the service itself. This is accepted by design: the parsers are pure Go (memory-safe, no cgo), and the child starts with an empty environment and reads one file by path. A read-only root filesystem for the container, or a separate extraction worker, would isolate it further. Both are deployment choices outside this change.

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
