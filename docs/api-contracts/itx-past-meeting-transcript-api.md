# Past Meeting Transcript API Contract

This document details the contract of the past meeting transcript endpoint of the LFX v2 Meeting Service. Like the [saved-chat route](itx-past-meeting-chat-api.md), and unlike the other `itx-*` contracts, this route is **not** proxied to the ITX Zoom API: the service reads the past meeting's recording record, fetches the transcript file(s) from the recording provider server side for the authorized caller, and returns the transcript compacted into speaker turns, one page at a time. The parsed turns are kept in memory for a short time (see Cache); nothing is stored or indexed.

The route is for **on-demand reads**: a person, or an agent acting for one, asking to read this meeting's transcript now (an LFX MCP tool is the first consumer). It is not meant for bulk export or background polling: a request the cache does not answer fetches the files from the provider again, and the bounds below (a few fetches per caller per minute, a few at once per replica) are sized for reads on request, not for a crawler.

## Why the service fetches the transcript

The recording record lists a `TRANSCRIPT` file (WebVTT) for each recording session with a transcript, as a `download_url`. That link is a bearer link: anyone holding it can download the file. The LFX platform does not hand provider links to clients, and some clients cannot download them at all, so this route reads the file on the client's behalf and returns text only. By contract **the response carries no provider link and no credential in its fields** (no download, play or share URL, no password or passcode), and the service never logs, traces or returns the link. The transcript text itself is returned as written and is not redacted: whatever the speakers said, a URL included, is in it.

## Endpoint

### Get Past Meeting Transcript

**Proxy Endpoint**: `GET /itx/past_meetings/{past_meeting_id}/transcript`

The path is shared with `DELETE /itx/past_meetings/{past_meeting_id}/transcript` and sits beside `POST /itx/past_meetings/{past_meeting_id}/transcript/restore`; each method has its own Heimdall rule.

**Upstream**: none from ITX. Data source: the v1 recording record `itx-zoom-past-meetings-recordings.{past_meeting_id}` in the `v1-objects` JetStream KV bucket (the same record the indexer builds the [transcript document](../indexer-contract.md#v1-past-meeting-transcript) from), and the provider link of each of its `TRANSCRIPT` files.

**Path Parameters**:
- `past_meeting_id` (string, required): The past meeting identifier (`meeting_id-occurrence_id`, for example `96365872728-1630560600000`), which is the `meeting_and_occurrence_id` of the recording record and its key. Accepted characters: `[0-9A-Za-z:_-]`, at most 128 characters; anything else is `400`. An identifier that cannot be a KV key (NATS keys allow only `[-/_=.A-Za-z0-9]`, so one containing `:`) has no record and is `404`.

**Query Parameters** (count **turns** over the whole transcript, all sessions in order):
- `limit` (integer, optional): Maximum number of turns returned. Default `500`, minimum `1`, maximum `2000`.
- `offset` (integer, optional): Number of turns skipped before the page starts. Default `0`, minimum `0`. An offset at or beyond `total_turns` yields an empty `turns` array and no `next_offset`.

**Authorization**: the route requires a signed-in caller. Heimdall authenticates with `oidc` only (no `anonymous_authenticator` fallback, as on the chat rule) and then runs `openfga_check` on relation `transcript_viewer`, object `v1_past_meeting:{past_meeting_id}` (`charts/lfx-v2-meeting-service/templates/ruleset.yaml`, rule `rule:lfx:lfx-v2-meeting-service:itx:past_meeting_transcript:get`). This is the relation the transcript index document names as its access check, so a signed-in caller may read the transcript exactly when they may see it in search; for a `"public"` transcript that means any signed-in user (the FGA wildcard tuple), never an anonymous one. A later change to `transcript_viewer` applies to this route with no change here. There is no second check in the service: the route parameter is the recording record's own key, so no child object could belong to a different parent.

---

## Response Schema

**200 OK**

```json
{
  "meeting_and_occurrence_id": "96365872728-1630560600000",
  "total_turns": 412,
  "offset": 0,
  "next_offset": 180,
  "truncated": false,
  "speakers": ["A. Person", "B. Person"],
  "sessions": [
    { "recording_start": "2026-10-01T15:00:00Z", "recording_end": "2026-10-01T16:02:11Z", "turn_count": 412 }
  ],
  "turns": [
    { "session": 0, "offset": "00:12:34", "speaker": "A. Person", "text": "Let's start with the agenda." }
  ]
}
```

| Field | Type | Description |
|---|---|---|
| `meeting_and_occurrence_id` | string | The requested identifier, echoed |
| `total_turns` | int | Number of turns in the whole transcript (all sessions), before the page applies, so a client can page. When the byte cap cut a file it counts what was parsed |
| `offset` | int | The requested offset, echoed |
| `next_offset` | int, optional | Offset of the first turn not returned; pass it as `offset` for the next page. **Omitted** when the page reached the end of the transcript |
| `truncated` | bool | `true` when any transcript file exceeded the byte cap and was cut at its last complete cue |
| `speakers` | array of string | Distinct speakers of the **whole** transcript (not only of the page), in order of first appearance. Cues without a speaker add none. Always present; an empty array, never `null` |
| `sessions` | array | One entry per `TRANSCRIPT` file of the recording record, ordered by `recording_start` ascending (then `recording_end`; stable for ties). Never empty on `200`: a record without a `TRANSCRIPT` file is `404` |
| `sessions[].recording_start` | string (RFC3339, UTC), optional | From the `TRANSCRIPT` file entry of the recording record; omitted when the record carries no parsable value |
| `sessions[].recording_end` | string (RFC3339, UTC), optional | As above |
| `sessions[].turn_count` | int | Number of turns in the session |
| `turns` | array | The page of turns. Always present; an empty array, never `null` |
| `turns[].session` | int | Index of the turn's session in `sessions` |
| `turns[].offset` | string | Start of the turn's first cue, elapsed since that session's recording started (`HH:MM:SS`, milliseconds dropped). Not a clock time |
| `turns[].speaker` | string | Speaker display name as written, trimmed; empty when the cues name no speaker |
| `turns[].text` | string | The turn's text: its cues' texts joined with single spaces, trimmed, every run of whitespace collapsed to one space |

**Fields deliberately absent**: file `id`, `file_size`, `download_url`, `play_url`, session `uuid`, `share_url`, `password`, and any host identifier. A unit test marshals a response built from a record that has all of them set and asserts none appears (`internal/service/itx/past_meeting_transcript_service_test.go`), and a test through the generated HTTP handler checks the exact set of fields returned (`cmd/meeting-api/api_itx_past_meeting_transcript_test.go`).

### Pages

A page is the turns `[offset, offset+limit)`, and it also **stops early** so that the characters of its turns' `speaker` and `text` together stay under **40,000** (Unicode characters, not bytes). A page always holds at least one turn while `offset < total_turns`. Because a turn is itself kept under the same bound (see Turns), every page stays under 40,000 characters, unless a single cue alone reaches the bound: that cue is a turn of its own and is returned alone on its page. `next_offset` tells the client where the next page starts whichever bound ended this one.

### Turns

A turn is a run of consecutive cues by one speaker **within one session**: the same speaker at the end of one session and the start of the next makes two turns. Cues without a speaker form runs the same way. A run is **split at a cue boundary** before the turn's `speaker` and `text` would reach 40,000 characters: each piece is its own turn, with the speaker repeated and its own `offset` (its first cue's start). So a long stretch by one voice (a solo presenter, a room's single audio feed, a transcript without speaker names) comes back as several turns over several pages. Cue numbers and cue end times are dropped.

### Transcript text is data

The service returns the provider's transcript text as written, apart from the whitespace rules above. It is never executed, templated, summarised or otherwise interpreted. Clients render it as text.

### Parsing

The transcript file is WebVTT (`internal/webvtt`):

- The file must open with `WEBVTT` (after an optional UTF-8 byte-order mark), alone on its line or followed by a space or a tab. Anything else is not a transcript and fails the request with `503`.
- Blocks are separated by blank lines. A cue is an optional identifier line, a timing line `start --> end` (start as `HH:MM:SS.mmm`, hours of two or more digits, or `MM:SS.mmm`; cue settings after the end time are ignored), then its text lines. The header block, and `NOTE`, `STYLE` and `REGION` blocks (recognised by their first line: the keyword alone, or followed by a space or a tab), are skipped whatever follows. Any other block without a timing line in its first two lines, or whose start time does not parse, is not a cue and is skipped too.
- The cue text is `Speaker: text` (the provider's layout): the speaker is what comes before the first `": "`. A cue without that prefix (text that only ends in a colon included) keeps its whole text and has an empty speaker. A cue with no text is skipped.
- Windows line endings and lone carriage returns are tolerated. A file with only the header is a session with `turn_count: 0`.
- The body is read line by line as it arrives, never held whole: each block is parsed at the blank line that ends it, and each cue merged into the turns as it comes. A test checks this parser against the whole-body parser it replaced, on every fixture and on bodies cut at every byte.
- When the byte cap cuts a file, the block after its last blank line is dropped, so a cue is never returned with part of its text missing, and the response is `truncated: true`.

---

## Errors

All errors use the service's standard `{ "code": "<status>", "message": "<text>" }` body. Messages never name a URL, a host or a file.

| Status | When | Message |
|---|---|---|
| `400 Bad Request` | `past_meeting_id` outside `[0-9A-Za-z:_-]{1,128}`; `limit` outside `1..2000`; `offset` below `0` (Goa validates the query parameters first and may answer with its own validation body) | `invalid past meeting ID`, `limit must be between 1 and 2000`, `offset must be 0 or greater` |
| `401 Unauthorized` / `403 Forbidden` | Heimdall: no valid token / no `transcript_viewer` relation | Heimdall's |
| `404 Not Found` | No recording record for the identifier; a soft-deleted record (`_sdc_deleted_at` present, non-null and non-empty: the event pipeline's rule); a transcript tombstone (`transcript_deleted_at` set, whatever file entries remain); or a record with no `TRANSCRIPT` file (including `recording_files: null`). The route never says whether the past meeting itself exists | `no transcript for this past meeting` |
| `410 Gone` | The link of a transcript file no longer serves the file, which a retry does not fix: the provider answers `403`, `404` or `410`, or answers a `2xx` with an HTML page instead of the file (by its `text/html` label or by its content). An expired link answers `200` with an HTML error page | `transcript is no longer available from the recording provider` |
| `429 Too Many Requests` | The caller made more fetching requests in the last minute than its limit allows (see Rate limit). Checked after the record is read and a `TRANSCRIPT` file found, on a request the cache does not answer, before any fetch. A `Retry-After` header gives the seconds until the caller's next request is allowed | `too many requests; please try again shortly` |
| `500 Internal Server Error` | The recording record exists but cannot be decoded (logged at error level with the identifier only, never the record contents) | `transcript record could not be decoded` |
| `503 Service Unavailable` | NATS not configured at startup (no recording record reader); the `v1-objects` bucket not yet bound (bound lazily on first use, as for the chat route); a KV read failure; any other failure to fetch a transcript file as WebVTT: link not `https`, connection failure, timeout, any other non-2xx status (`5xx`, `401`, `429` and the rest, decided by the status whatever the body), a content type other than `text/*`, `text/html` or `application/octet-stream`, or a body without the `WEBVTT` signature; the record's transcript files together over the per-record bound (see Bounds), refused whole; the replica already running as many fetches as it allows at once (see Fetches at once), checked before the caller's limit so it spends none of it, and answered with a `Retry-After` header of 5 seconds (no other `503` carries one: waiting does not fix them). One failing file fails the whole request: never a partial transcript | `transcript could not be retrieved; please retry`, `recording record store unavailable`, `recording record could not be read` |

## Bounds

| Bound | Value | Where |
|---|---|---|
| Fetch timeout, per file, body included | 15 s | `constants.PastMeetingChatFetchTimeout` (the chat route's fetcher is reused) |
| Bytes read per file | 5 MB (5 242 880 bytes), counted on the streamed body. A longer file is cut at its last complete cue and the response is `truncated: true` | `constants.PastMeetingTranscriptMaxBytes` |
| `limit` | default 500, maximum 2000 | `constants.PastMeetingTranscriptDefaultLimit`, `constants.PastMeetingTranscriptMaxLimit` |
| Characters per page, and per turn | under 40,000 (`speaker` and `text` of each turn), at least one turn per page; only a single cue that alone reaches the bound exceeds it | `constants.PastMeetingTranscriptMaxPageChars` |
| Redirects followed per fetch | at most 5, `https` only, with the `Referer` header removed | `internal/infrastructure/chatfile` |
| Files per request | every `TRANSCRIPT` file of the record, fetched sequentially, each under its own timeout | `internal/service/itx/past_meeting_transcript_service.go` |
| Bytes read per record | 8 MiB for all its `TRANSCRIPT` files together, each counted up to its own cap. A record over it is `503`, refused whole: before any fetch when the sizes the record gives are over it, else when the fetch reaches it | `constants.PastMeetingTranscriptMaxRecordBytes` |
| Fetching requests per caller | 10 in any minute; `0` turns the limit off | `TEXT_FETCH_RATE_LIMIT`, `constants.TextFetchRateLimit` |
| Fetching requests at once, across callers and the attachment text routes, per replica | at most 5, fewer when the container's memory holds fewer, never below 1; `0` sets no ceiling | `TEXT_FETCH_MAX_CONCURRENT`, `constants.TextFetchMaxConcurrent` |
| Wait for a place when all are taken | up to 2 seconds, then `503`; at most two requests per place wait at once, and past that a request is refused at once | `constants.TextFetchGateWait`, `constants.TextFetchWaitersPerPlace` |

### Rate limit

Each caller may make 10 requests that fetch files in any rolling minute, by default. The caller is the principal the gateway passes in its token. The budget is shared with the [attachment text routes](itx-attachment-text-api.md): one count per caller across them. Only a request that goes on to fetch counts; one answered without a fetch (`400`, `404`, `500`, a cached transcript, or a refused request) does not. A request over the limit answers `429`, with a `Retry-After` header, and is not counted, so waiting that long is enough. The pages of a transcript after the first come from the cache and do not count. The bound on fetches at once (below) protects the service's memory; this limit shares the fetches between callers. At about a second per fetch a replica does a few hundred fetches a minute, so 10 a minute keeps one caller to a small share while letting an agent read a few meetings a minute.

The count is kept in each replica's memory. The chart runs one replica by default; a deployment with several lets a caller make up to the limit on each of them (with three replicas, up to 30 a minute in all).

### Cache

The parsed turns of a past meeting's transcript are kept in the service's in-memory text cache, the one the attachment text routes use: per pod, 32 MiB in all (or an eighth of the container's memory limit when that is lower, so a small pod keeps a small cache), an entry living 15 minutes from its read (reading it does not renew it), an entry over 10 MiB served but not kept. It never holds a provider link.

- The recording record is still read on **every** request, before the cache, so a tombstone, a soft-deleted record or a record with no `TRANSCRIPT` file answers `404` whatever is cached.
- The key is the `meeting_and_occurrence_id` and each `TRANSCRIPT` file's `id` and `file_size`, in session order: a record whose transcript files change is fetched again.
- A failed fetch or parse is not cached. Concurrent requests for the same transcript while it is being fetched wait for that one fetch.
- Paging is unchanged: a cached transcript pages exactly as a freshly fetched one.

### Fetches at once

The per-caller limit does not bound the memory of many callers at once, so each replica also runs a bounded number of fetching requests at a time, across all callers. The attachment text routes share this bound. A request the cache answers takes no place. A request that would fetch while the bound is reached waits up to 2 seconds for a place. It answers `503`, with a `Retry-After` of 5 seconds and without spending the caller's budget, when no place frees in time, or at once when two requests per place are already waiting, so a flood is still refused without queueing. A wait ends early when the request itself ends. A waiting request has read the recording record but fetched nothing, so it holds no file data. Its place is held from before the first file is fetched until the last one is parsed, even when the request ends first (the fetch then goes on for the cache, and still holds the place).

The bound is sized at startup from the container's memory limit, read from its cgroup: as many places of 16 MiB as fit beside a reserve of 128 MiB for the rest of the service (`TEXT_SERVICE_RESERVE_MB`) and the text cache, at most `TEXT_FETCH_MAX_CONCURRENT` (5) and never fewer than 1. With no limit to read, the configured value stands. A bound lowered from the configured one is logged.

What one place holds, for one `TRANSCRIPT` file at the 5 MB cap, read line by line (`BenchmarkParseAtCap` in `internal/webvtt`; `go test -run '^$' -bench ParseAtCap ./internal/webvtt/`):
- under 9 MiB live at the peak (8.3 to 8.9 MiB in four runs), against 17.5 to 20.7 MiB for the whole-body parser it replaced, measured the same way;
- about 4 MiB of turns, kept until the page is built and the cache holds them;
- about 31 MB allocated while it is read and parsed, most of it short-lived (49 MB before).

A place is counted at 16 MiB: the turns of a record at its 8 MiB bound, with what parsing holds beside them. The attachment text contract's memory budget counts the places its extractions leave free at 16 MiB each, and its startup check runs only the extraction slots that fit beside them. Typical transcripts are far below the cap.

### Memory

At startup the service also sets Go's memory limit to nine tenths of the container's memory limit, less what the attachment text routes' extraction children may use, unless `GOMEMLIMIT` is set, so the collector works harder before the container's limit is reached.

| Container memory limit | Text cache | Fetching requests at once | Go memory limit |
|---|---|---|---|
| 256 MiB | 32 MiB (an eighth) | 5 (96 MiB beside the reserve and the cache holds 6 places of 16 MiB; the ceiling is 5) | about 230 MiB |
| 208 MiB | 26 MiB (an eighth) | 3 (54 MiB holds 3 places) | about 187 MiB |
| 576 MiB (recommended for the attachment text routes) | 32 MiB | 5, two of them taken by the extraction slots when both run | about 281 MiB with both extraction slots running (their children's 264 MiB left out) |
| 512 MiB (the chart's default) | 32 MiB | 5, two of them taken by the extraction slots when both run | about 223 MiB with both extraction slots running (their children's 264 MiB left out) |
| 128 MiB or less | an eighth | 1 | nine tenths |

With 5 places, the fetching requests hold at most about 80 MiB together at their peak, beside the cache's 32 MiB: in a 256 MiB pod, 240 MiB with the 128 MiB reserve.

## Provider assumptions

- The `download_url` of a `TRANSCRIPT` file serves the WebVTT text without further credentials (as LFX Self Serve's transcript fetch relies on), labelled `application/octet-stream` or `text/*` other than `text/html`. The fetch client and its rules are the chat route's (`internal/infrastructure/chatfile`): HTML is refused by content as well as by label, and the client is deliberately **not** instrumented with `otelhttp`, whose spans would carry the full link.
- The link no longer serves the file when the provider answers `403`, `404` or `410`, or answers a `2xx` with an HTML page: an expired transcript link answers `200`, `text/html`, with an error page and no redirect (checked against the provider). Every other failure is treated as transient. The saved-chat route treats the same answers as `503`, unchanged.

## What this route does not change

Nothing indexed or published changes: the recording and transcript index documents, their `public` flags, the FGA messages, the KV mappings and the reindex scripts are untouched, and no transcript text is stored beyond the in-memory cache. [`docs/indexer-contract.md`](../indexer-contract.md) and [`docs/fga-contract.md`](../fga-contract.md) are unchanged by this route. The saved-chat route keeps its behaviour and messages: a provider status still answers `503` there.
