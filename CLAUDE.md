# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

> **Central LFX skills:**
> - `/lfx-skills:lfx` — cross-repo routing, "where does X live", owner/peer repos, missing checkouts.
> - `/lfx-skills:lfx-platform-architecture` — platform composition, V2 service classes, write/read/access-check flows, NATS/KV ownership, Heimdall, OpenFGA, Helm, ArgoCD.
> - `/lfx-skills:lfx-itx-integration` — ITX OAuth2 M2M, v1/v2 ID mapping, KV event sync.

## Developer Standards

These rules apply to all contributors and AI agents working in this repo. Read this section first — it governs commit signing, message format, PR shape, and data hygiene across all work.

### Commit Signing

Every commit must carry both a GPG signature and a DCO sign-off:

```bash
git commit -s -S
# -s  adds: Signed-off-by: Your Name <your@email.com>
# -S  attaches a GPG signature
```

**One-time git config setup:**

```bash
# List your keys to find the key ID
gpg --list-secret-keys --keyid-format LONG

# Tell git which key to use
git config --global user.signingkey <YOUR_KEY_ID>
git config --global commit.gpgsign true
```

For GPG key generation and uploading your public key to GitHub, see the [GitHub GPG documentation](https://docs.github.com/en/authentication/managing-commit-signature-verification).

If you forget the sign-off on the last commit, fix it with:

```bash
git commit --amend -s
```

### Commit Message Format

Follow Angular conventional commits. Jira tickets are optional — include one when the work has a known ticket.

```text
type(scope): summary [LFXV2-NNNN]
```

| Part | Rule |
|---|---|
| `type` | Required: `feat` \| `fix` \| `docs` \| `test` \| `refactor` \| `chore` \| `build` \| `ci` \| `perf` \| `style` \| `revert` |
| `(scope)` | Optional but recommended; lowercase, e.g. `(meetings)`, `(registrants)`, `(eventing)` |
| `!` | Optional breaking-change marker after scope: `feat(api)!:` |
| `summary` | Lowercase first letter, imperative mood, no trailing period; max 72 chars total on first line |
| `[LFXV2-NNNN]` | Optional; include when a Jira ticket exists — omit entirely if there is none |

**Examples:**

```text
feat(registrants): add self-registration endpoint [LFXV2-1234]
fix(eventing): handle nil attachment in past-meeting handler [LFXV2-5678]
refactor(audit): extract buildRequestingCreatedUpdatedBy helper
docs: update NATS subject table in CLAUDE.md
chore: bump golangci-lint to v2.6.0
feat(api)!: rename registrant_uid to registrant_id [LFXV2-9999]
```

### Pull Request Standards

**Title** — same pattern as the commit message:

```text
type(scope): summary [LFXV2-NNNN]
```

**Required description sections:**

```markdown
## Summary
What changed and why (2–4 bullet points).

## Ticket
[LFXV2-NNNN](https://linuxfoundation.atlassian.net/browse/LFXV2-NNNN)
*(Omit this section entirely if there is no associated Jira ticket.)*

## Changes
- Bullet describing each meaningful change made in this PR.

## API Changes
*(Required when the PR touches `design/` or any Goa-generated file. Omit otherwise.)*

| Endpoint | Method | Change Type | Before | After | Breaking? |
|---|---|---|---|---|---|
| `/itx/meetings` | POST | New field | — | `recurrence` | No |
```

### No PII in Source

**No customer or user PII may appear anywhere in committed files** — code, tests, comments, or documentation. This covers real user names, email addresses, user IDs, and customer organization names. Public LFX infrastructure hostnames and endpoints (ITX URLs, Auth0 domains, API gateway URLs, etc.) are service configuration, not PII, and are not subject to this rule.

Approved fake-data conventions for tests and mocks:

| Data type | Approved pattern |
|---|---|
| Names | `Test User`, `Alice Example`, `Bob Fixture` |
| Emails | `*@example.com` — e.g. `alice@example.com` |
| UUIDs | Sequential: `00000000-0000-0000-0000-000000000001` |
| Orgs | `Test Org`, `Example Foundation` |
| Domains | `example.com`, `test.invalid` |

Real-looking names, corporate domains, or UUIDs that appear to come from production data must not appear even if slightly modified or "anonymized."

### Pre-commit Hook

The hook at `scripts/hooks/pre-commit` (installed by `make deps`) runs two checks on every staged commit:

1. **gofmt** — auto-detects unformatted `.go` files and blocks the commit with a fix command.
2. **License header check** — verifies that every staged `.go`, `.yaml`, `.yml`, and `.sh` file (excluding `gen/` and `cmd/meeting-api/kodata/`) carries the LFX copyright header. Mirrors the CI `license-header-check` workflow.

If the hook blocks your commit, fix the issue and re-run `git commit`. To amend a missing sign-off on the last commit: `git commit --amend -s`.

## Architecture Overview

The ITX Meeting Proxy Service is a lightweight stateless proxy built with Go and the Goa framework. It provides a thin authentication and authorization layer between LFX clients and the ITX Zoom API service.

The service follows a clean architecture pattern with:

- **API Layer**: Goa-generated HTTP handlers and OpenAPI specifications
- **Service Layer**: Request validation and ITX client orchestration
- **Domain Layer**: Core request/response models and interfaces
- **Infrastructure Layer**: ITX HTTP client with OAuth2 authentication

### Key Features

- **Stateless Proxy**: No data persistence, all state managed by ITX service
- **ITX Meeting Operations**: Full CRUD operations for meetings via ITX API
- **ITX Registrant Operations**: Complete registrant management via ITX API
- **ITX Past Meeting Operations**: Full CRUD operations for past meeting records via ITX API
- **ITX Past Meeting Summary Operations**: Retrieve and update AI-generated meeting summaries
- **ITX Past Meeting Artifact Deletion**: Delete a past meeting's recording, transcript or AI summary (`organizer` on the past meeting). ITX deletes the asset from Zoom and keeps a tombstone (`deleted_at` / `deleted_by`); the service stamps `deleted_by` from the principal and the event pipeline indexes the tombstone with no files, URLs or content (see [Recording and Transcript Deletion](docs/api-contracts/itx-past-meeting-recordings-api.md), [Summary Deletion](docs/api-contracts/itx-past-meeting-summaries-api.md))
- **Past Meeting Chat**: Returns the chat saved with a past meeting's recording as parsed text. Not an ITX proxy: the service reads the recording record from the `v1-objects` KV bucket, fetches the `CHAT` file(s) from the provider server side (15 s, 5 MB, `text/*` or `application/octet-stream`, HTML refused by label and by content), returns only messages sent to everyone, and never returns or logs the provider link (see [Past Meeting Chat API contract](docs/api-contracts/itx-past-meeting-chat-api.md))
- **Past Meeting Transcript**: Returns the transcript saved with a past meeting's recording, compacted into speaker turns and paged (`offset`/`limit` in turns, under 40,000 characters per page). Not an ITX proxy: the service reads the recording record from the `v1-objects` KV bucket and fetches the WebVTT `TRANSCRIPT` file(s) with the saved-chat route's fetcher and bounds; a transcript tombstone is `404`, a link the provider no longer serves (403, 404, 410, or an HTML page such as an expired link's) is `410`; a caller over the per-caller fetch limit (`internal/ratelimit`, 10 per minute, `TEXT_FETCH_RATE_LIMIT`, shared with the attachment text routes) is `429` with a `Retry-After`, and a request past the replica's bound on fetches at once (at most 5, `TEXT_FETCH_MAX_CONCURRENT`, shared with the attachment text routes, sized at startup from the container's memory limit) waits up to 2 s for a place, then is `503` with a `Retry-After`; each file is read line by line as it arrives (`internal/webvtt.ReadTurns`), and a record's files together are capped at 8 MiB (`503` over it, never a partial transcript); the parsed turns are kept in the shared text cache (`internal/textcache`), keyed by the record's transcript files, after the record read on each request; nothing is stored, and the provider link is never returned or logged (see [Past Meeting Transcript API contract](docs/api-contracts/itx-past-meeting-transcript-api.md))
- **ITX Attachment Operations**: Create, read, update, delete, presign, and download attachments on both active meetings and past meetings, and list the attachments of an active meeting. A meeting attachment applies to all occurrences or, through an optional `occurrence_id`, to one single occurrence
- **Attachment Text**: Returns the text of a meeting or past meeting attachment's file (PDF, plain text, Markdown, CSV, .docx, .pptx), paged in characters. Not an ITX proxy for the text: the service reads the attachment record from ITX on every request, fetches the file through the download route's presigned link (30 s, 25 MiB), writes it to temporary disk for the request only (`ATTACHMENT_TEXT_TMP_DIR`, an `emptyDir` in the chart, cleared at startup), and extracts it in a child process of its own binary (`internal/extractproc`: hidden `__extract-text` mode, empty environment, one CPU at lower priority, `RLIMIT_DATA` at its start plus 128 MiB, killed at 20 s, 2 slots per pod, fewer when the container's limits read from its cgroup (`internal/cgrouplimits`) hold fewer, none below 376 MiB or 250m: `503`). Failures answer by kind: `404` never fully uploaded, `410` no longer stored, `422` a link attachment (the document lives at its link) / no text / password-protected / damaged / too complex; `429` over the shared per-caller fetch limit, cached answers not counted, with `Retry-After`; `503` when no place on the shared bound on fetches at once (`TEXT_FETCH_MAX_CONCURRENT`, whose free places the startup check counts) frees within 2 s, or no slot frees in time, both with `Retry-After`. The text is kept 15 minutes in the in-memory cache (`internal/textcache`, 32 MiB, shared with the transcript route), keyed by the file's identity; no file link is returned or logged (see [Attachment Text API contract](docs/api-contracts/itx-attachment-text-api.md))
- **Event Processing**: NATS JetStream KV bucket watching for v1→v2 data sync (see [Event Processing Documentation](docs/event-processing.md))
- **LFID Invite Feature**: Outbound LFID invites for unregistered registrants, plus `invite_accepted` subscriber to enrich records when invites are accepted. Every acceptance is re-verified against the invite service before any ITX write — this is defense in depth, not a complete origin control: it only becomes one once NATS subject authorization (or a signed acceptance) is in place. See [Event verification](docs/event-processing.md#event-verification-defense-in-depth-not-a-complete-origin-control).
- **JWT Authentication**: Secure API access via Heimdall integration
- **ID Mapping**: Optional v1/v2 ID translation via NATS (can be disabled)
- **OpenAPI Documentation**: Auto-generated API specifications served at `/_meetings/openapi.*`
- **OAuth2 M2M**: Machine-to-machine authentication with ITX service
- **Audit Stamping**: Resolves requesting principal into `created_by`/`updated_by` user objects on ITX write requests
- **PII Redaction**: Strips name/email from debug log output for all audit user fields

### Key Architectural Components

**API Layer (Goa-generated)**

- Design specifications in `design/` directory define API contracts
- Generated code in `gen/` directory (HTTP handlers, client, OpenAPI specs)
- Main API types: ITX meetings, registrants, past meetings, past meeting summaries, past meeting participants, and attachments

**Domain Layer** (`internal/domain/`)

- Core domain request/response models in `models/` (`CreateITXMeetingRequest`, `Committee`, `UpdatePastMeetingParticipant`)
- ITX wire types (enums, meeting types, recurrence) in `pkg/models/itx/`
- Domain interfaces: `ITXProxyClient`, `IDMapper`, `UserMetadataReader`, `UserServiceClient`, `InviteAcceptanceClient`, `InviteEmailSender`, `InviteLookup`, `ProjectLookup`, `V1UserLookup`, `RecordingRecordReader`, `RecordingFileFetcher`, `RecordingFileStreamer`, `FileFetcher`

**Service Layer** (`internal/service/`)

- Auth service for JWT validation
- ITX services in `itx/` subdirectory: `meeting_service.go`, `registrant_service.go`, `past_meeting_service.go`, `past_meeting_summary_service.go`, `past_meeting_chat_service.go` (not a proxy: reads the recording record, fetches and parses the CHAT files), `past_meeting_transcript_service.go` (not a proxy: same record and fetcher, parses the TRANSCRIPT files into speaker turns and pages them), `past_meeting_participant_service.go`, `meeting_attachment_service.go`, `past_meeting_attachment_service.go`, `attachment_text_service.go` (not a proxy for the text: reads the record, fetches the file and extracts it, both attachment text routes)
- `audit.go` — `auditStamper` embedded by each ITX service; resolves requesting principal to `*itx.User` for `created_by`/`updated_by` stamps
- `id_mapping.go` — shared v1↔v2 project/committee mapping helpers (`mapProjectFieldV2ToV1`, `mapCommitteeFieldV1ToV2Graceful`, `mapMeetingCommitteesV1ToV2Graceful`, etc.) used by meeting, registrant, and past-meeting services
- `preferred_email_service.go` — NATS RPC handler for preferred meeting-invite email

**Infrastructure Layer** (`internal/infrastructure/`)

- ITX HTTP client (`itx/`) — layered, resource-oriented adapter to the ITX Zoom API. Split into `auth.go` (Auth0 M2M), `transport.go` (shared HTTP helpers), `client.go` (config, `NewClient`), `accessors.go` (typed sub-client accessors: `Meetings()`, `Registrants()`, `PastMeetings()`, `PastMeetingSummaries()`, `Participants()`, `MeetingAttachments()`, `PastMeetingAttachments()`), and one file per resource domain (`meetings.go`, `registrants.go`, `past_meetings.go`, `participants.go`, `meeting_attachments.go`, `past_meeting_attachments.go`, `invite_acceptance.go`). PII-redacted debug logging via `logredact.go` in the sibling `proxy/` sub-package.
- JWT authentication (`auth/`)
- Optional NATS-based ID mapping (`idmapper/`)
- Event publishing infrastructure (`eventing/`) for indexer and FGA-sync, with OpenTelemetry tracing
- NATS subsystem (`nats/`): preferred-email responder, user-metadata reader, invite sender, invite lookup, recording record reader (on-demand read of the `v1-objects` KV bucket, bound lazily on first use), interfaces
- Recording file fetcher (`chatfile/`) — bounded https fetch of a text recording file (saved chat, transcript) from the provider link in the recording record; the link is never logged, traced or returned; a non-2xx answer is a `*StatusError` carrying the status alone, and an HTML page matches `domain.ErrRecordingFileHTML`; `StreamText` hands the body to the caller as it arrives, cut at the cap, after checking its first bytes for HTML (the transcript route reads it this way); and of a whole attachment file from its presigned link (`FetchFile`)
- Shared v1 record shapes (`v1objects/`) — raw `v1-objects` recording record types and numeric/timestamp coercions, used by both the event pipeline and the recording record reader
- User service HTTP client (`userservice/`) — calls v1 API gateway AS the user for preferred-email reads/writes

**Event Processing Layer** (`cmd/meeting-api/eventing/`)

- Event processor lifecycle management
- KV handler routing by key prefix
- 12 routing cases handled by specialized handlers: meetings, meeting-committee mappings, registrants, RSVPs, past meetings, past-meeting mappings, past meeting invitees, past meeting attendees, recordings and transcripts (shared handler), AI summaries, meeting attachments, past meeting attachments
- `invite_accepted_subscriber.go` — separate NATS queue subscriber (not KV-based); enriches DynamoDB records when an LFID invite is accepted
- RRULE occurrence calculation
- v1 user lookup and enrichment

**Text extraction** (`internal/textextract/`, `internal/extractproc/`)

- `textextract` — format detection and text extraction for PDF (`github.com/ledongthuc/pdf`), plain text, Markdown, CSV, `.docx` and `.pptx` (stdlib `archive/zip` + `encoding/xml`), under `Limits` (characters, zip entries, decompressed bytes); `textextracttest` builds fixtures in memory for tests
- `extractproc` — runs `textextract` in a child process of the service binary (`main` checks `extractproc.IsChild` first): hard memory limit, time budget, a bounded number of slots covering fetch and extraction

**Text reads** (`internal/textcache/`, `internal/cgrouplimits/`, `internal/ratelimit/`)

- `textcache` — the bounded, expiring in-memory text cache with single-flight loads, shared by the transcript and attachment text routes, consulted only after the gateway and the recording record (or attachment metadata) read
- `cgrouplimits` — reads the container's memory and CPU limits (cgroup v2, else v1), from which `main` sizes the text cache, the bound on fetches at once, the extraction slots and Go's memory limit (unless `GOMEMLIMIT` is set; it leaves out the extraction children's memory)
- `ratelimit` — the per-caller sliding-window fetch limit and the gate on fetches at once, shared by the transcript and attachment text routes

**Middleware** (`internal/middleware/`)

- Request logging, authorization, and request ID handling

**Shared Packages** (`pkg/`)

- `pkg/constants/` — NATS subjects (`nats.go`), meeting role constants (`meeting.go`), HTTP context keys (`http.go`), past-meeting chat bounds and the `v1-objects` bucket name (`past_meeting_chat.go`), past-meeting transcript bounds and file type (`past_meeting_transcript.go`), the per-caller text fetch limit, the bound on fetches at once and the text cache bounds (`text_fetch.go`), attachment text bounds (`attachment_text.go`)
- `pkg/models/itx/` — ITX wire types: `meetings.go`, `meeting_registrants.go`, `past_meetings.go`, `past_meeting_summaries.go`, `past_meeting_participants.go`, `attachments.go`, `common.go`; plus the proxy's own saved-chat, transcript and attachment text response shapes, `past_meeting_chat.go`, `past_meeting_transcript.go` and `attachment_text.go`. The `itx.User` and `itx.CreatedUpdatedBy` types implement `slog.LogValuer` for automatic PII redaction when logged as slog attributes.
- `pkg/utils/` — pointer helpers (`ptr.go`), coalesce, map utilities, meeting utils, OTel span helpers
- `pkg/redaction/` — `Redact(s string)` and `RedactEmail(email string)` for safe log output
- `pkg/summaryformat/` — the one markdown format of a past meeting summary's parts (`Format`/`Parse`, inverses of each other), used by the index writer for `content`/`edited_content` and by the summary proxy converters for the response and for parsing `edited_content`

## Development Commands

### Core Development Workflow

- `make all` - Complete build pipeline: clean, deps, apigen, fmt, lint, test, build
- `make deps` - Install dependencies including goa CLI and golangci-lint (also installs git hooks)
- `make apigen` - Generate API code from Goa design files (required after design changes)
- `make build` - Build the meeting-api binary to bin/meeting-api
- `make run` - Run the service locally
- `make debug` - Run the service with debug logging enabled
- `make help` - Print all available make targets

### Testing

- `make test` - Run unit tests with race detection and coverage
- `make test-verbose` - Run tests with verbose output
- `make test-coverage` - Generate HTML coverage report in coverage/coverage.html

### Code Quality

- `make lint` - Run golangci-lint (automatically installed via deps)
- `make fmt` - Format Go code using gofmt
- `make check` - Verify formatting, linting, and license headers without modifying files
- `make license-check` - Check all non-generated Go, HTML, and TXT files for LFX copyright and MIT SPDX headers (excludes `gen/` and `vendor/`)
- `make verify` - Ensure generated code is up to date

### Git Hooks

- `make install-hooks` - Install git hooks from `scripts/hooks/` into `.git/hooks/` (also called by `make deps`)
- The pre-commit hook runs gofmt and a license-header check before each commit

### Docker & Deployment

- `make docker-build` - Build Docker image
- `make helm-install` - Install Helm chart to lfx namespace (uses `values.yaml`, pulls from ghcr)
- `make helm-install-local` - Install Helm chart using `values.local.yaml` override (uses local Docker image)
- `make helm-templates` - Print Helm templates
- `make helm-templates-local` - Print Helm templates with local values override
- `make helm-uninstall` - Uninstall Helm chart

### Helm Image Workflows

- **Default**: `values.yaml` pulls the service image from `ghcr.io`. Use `make helm-install` when not making changes to service code.
- **Local development**: When making code changes, build the image with `make docker-build` and install with `make helm-install-local`. This uses `values.local.yaml` which points to the local Docker image (`linuxfoundation/lfx-v2-meeting-service`, `pullPolicy: Never`).
- Before using `make helm-install-local` for the first time, copy the example: `cp charts/lfx-v2-meeting-service/values.local.example.yaml charts/lfx-v2-meeting-service/values.local.yaml`. This file is gitignored.

### Go version

This repo targets Go 1.27.x (currently 1.27.5). This supersedes the Go
version policy in the `lfx-megalinter` skill, which targets the latest stable
minor minus one: don't move `go.mod` back to Go 1.26. Take every 1.27.x patch
release, and update `go.mod`, the "Dependencies" list in this file and the
Go prerequisites in `README.md` together. CI and release builds read the Go
version from `go.mod` (`go-version-file: go.mod`), so the `go` directive is
the Go a release is built with.

MegaLinter (v10.2.0) runs Go 1.26.10 in its image, so
`.github/workflows/mega-linter.yaml` sets `GOTOOLCHAIN: auto` to let its Go
linters download the `go.mod` toolchain. Its bundled golangci-lint 2.15.0 is
built with Go 1.27.0 and lints this module. For local runs, `make deps`
builds the same `GOLANGCI_LINT_VERSION` with the `go.mod` Go into
`$(go env GOPATH)/bin/golangci-lint-<version>-go<minor>/`, and `make lint`
runs that binary rather than whatever `golangci-lint` is on `PATH`, since a
golangci-lint built with an older Go minor refuses to lint this module.
osv-scanner's govulncheck call analysis is built with Go 1.26 and cannot load
a Go 1.27 module, so `.mega-linter.yml` turns it off with
`--no-call-analysis=go`. osv-scanner matches vulnerabilities by version: any
known vulnerability in a dependency version fails the check, reachable or not.
The `govulncheck` step in `meeting-api-build.yaml` still checks reachability.

There's no built-in `go` subcommand to look up the latest patch release for
a given minor version -- query the official `go.dev/dl` JSON feed instead:

```bash
# Find the latest patch release for the minor version pinned in go.mod.
set -euo pipefail
MINOR=$(grep '^go ' go.mod | awk '{print $2}' | cut -d. -f1,2)
result=$(curl -fsS "https://go.dev/dl/?mode=json&include=all" \
  | jq -r --arg m "go${MINOR}." '.[].version | select(startswith($m))' \
  | sort -V | tail -1)
test -n "$result" || { echo "lookup failed" >&2; exit 1; }
echo "$result"
```

## Pre-PR review

> **IMPORTANT — follow this exactly.** When the implementation is complete
> and committed and you are about to open a PR:
>
> 1. **Review once.** Load `/lfx-skills:lfx-pre-pr-review` with the Skill
>    tool and follow it: it tells you how to launch the reviewers. You run
>    **one** review round of the whole branch and land **all accepted
>    findings in exactly one fix commit** (none if there is nothing to fix).
>    Do not work from memory: **load the skill before launching the
>    reviewers**.
> 2. **Preflight.** Run the `Preflight` value below and make it pass. It is
>    deterministic checks, not a review: fix what it reports in its own
>    commit(s), as many as it takes, and rerun it — never the reviewers.
> 3. **Open the PR.** From then on there are **no local reviews of any
>    kind** — iterate only on the PR's bot and human feedback, still running
>    tests and checks. Where a `PR driver` is named below, load that skill and
>    follow it for that iteration instead of `/lfx-skills:lfx-pr-resolve`.

- KB review skill: `/meeting-service-learnings-reviewer`
- Preflight: `make check && make test`

## Development Guidelines

### Code Generation

- Always run `make apigen` after modifying files in `design/` directory
- The `gen/` directory contains generated code - do not edit manually
- Use `make verify` to ensure generated code is current before commits

### Update semantics (PUT, PATCH, ETag)

The platform policy for `PUT`, `PATCH` and ETag/`If-Match` is in
[update-semantics-policy.md](https://github.com/linuxfoundation/lfx-skills/blob/main/skills/lfx-platform-architecture/references/update-semantics-policy.md).

A new or changed `PUT` or `PATCH` must state in its Goa description whether it is a full replace, a merge, or a targeted action (and describe a targeted action's actual effects), and must declare its `If-Match` behavior. New endpoints on v2-owned resources use 412 for a stale value and 428 for a missing one; an existing endpoint states the status codes it returns today (ITX-proxied PUTs here take an optional `If-Match`).

meeting-service proxies ITX, where `If-Match` is optional (V2 forwards it; absent means an unconditional write, so 428 does not apply) and the ITX revision is the ETag. `IfMatchOptionalNote` in `design/types.go` holds that sentence for the ITX-proxied `PUT`s.

### License Headers

Every non-generated Go source file (outside `gen/` and `vendor/`) must carry these two lines at the top (before the `package` declaration):

```go
// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT
```

`make check` (which calls `make license-check`) will fail if headers are missing on any checked file. Generated files in `gen/` and files in `vendor/` are excluded; the target also checks `.html` and `.txt` files in addition to `.go` files.

### Testing Strategy

- Unit tests for service logic and converters
- Mock interfaces provided for external dependencies (ITX client, ID mapper)
- Test files follow `*_test.go` naming convention
- Review bar for test findings (2026-09-29): a generic "add tests for this" is
  not a review finding in this repo. A test finding is legitimate only when it
  is narrowly tied to a named contract or security consequence — a converter
  mapping an unset value, an occurrence calculation, a KV routing decision, a
  retry classification — and names that consequence. Background:
  `docs/reviews/knowledge-base/known-false-positives.md` § Generic *add tests
  for this*.

### Testing Patterns

Use `t.Run` subtests for comprehensive coverage. Fakes are defined inline in `_test.go` files — the codebase does not use a generated mock library:

```go
func TestRegistrantService_CreateRegistrant(t *testing.T) {
    t.Run("stamps created_by from context", func(t *testing.T) {
        client := &fakeRegistrantClient{}
        reader := &fakeUserMetadataReader{profile: &domain.UserProfile{
            Username: "alice", Name: "Alice", Email: "alice@example.com",
        }}
        svc := NewRegistrantService(client, &fakeRegistrantMeetingClient{}, noOpIDMapper{}, reader)

        _, err := svc.CreateRegistrant(ctxWithPrincipal("alice", ""), "mtg-1",
            &itx.ZoomMeetingRegistrant{Email: "invitee@example.com"})
        require.NoError(t, err)
        require.NotNil(t, client.lastCreateReq.CreatedBy)
        assert.Equal(t, "alice", client.lastCreateReq.CreatedBy.Username)
    })

    t.Run("omits created_by without principal", func(t *testing.T) {
        client := &fakeRegistrantClient{}
        svc := NewRegistrantService(client, &fakeRegistrantMeetingClient{}, noOpIDMapper{}, nil)

        _, err := svc.CreateRegistrant(context.Background(), "mtg-1", &itx.ZoomMeetingRegistrant{})
        require.NoError(t, err)
        assert.Nil(t, client.lastCreateReq.CreatedBy)
    })
}
```

**Key rules:**
- For new code, prefer grouping test cases for a production function into **one** test function with `t.Run` subtests (e.g. `TestRegistrantService_CreateRegistrant`). Separate per-operation test functions are also acceptable when clarity benefits from the split.
- When adding cases to an already-tested function, prefer adding a new `t.Run` subtest rather than a new top-level function for the same operation.
- Mock all external dependencies; never call real ITX, NATS, or auth services from unit tests.

### Error Handling

- Uses domain-specific error types in `internal/domain/errors.go`
- Standard HTTP error responses defined in Goa design
- Structured logging with slog throughout the application

### Authentication & Authorization

- JWT-based authentication via Heimdall
- Bearer token required for all API endpoints except health checks
- Authorization middleware handles token validation

### Audit Stamping

Every ITX write request that supports `created_by`/`updated_by` must carry a stamped `*itx.User`. The `auditStamper` in `internal/service/itx/audit.go` is embedded by all ITX services. Call `buildRequestingUser(ctx)` to resolve the principal from context. It degrades gracefully: full profile on happy path (via UserMetadataReader NATS round-trip), `{username, email}` only when NATS is unavailable or returns an error, and `nil` when there is no principal on ctx. Never fail the caller's request due to audit resolution errors. The one exception is `buildDeletedBy` (deletion tombstones), which refuses with `403` when ctx has no principal, because a deletion nobody can be held to must not happen.

### PII Redaction in Logs

User-identity fields (`created_by`, `updated_by`, `modified_by`, `deleted_by`, `file_uploaded_by`) must never appear in plaintext in debug logs:

- `itx.User` and `itx.CreatedUpdatedBy` implement `slog.LogValuer` and emit only `username` when logged as a slog attribute value
- `requestJSONForLog(req)` and `responseJSONForLog(respBody)` in `internal/infrastructure/proxy/logredact.go` handle the harder case of audit fields nested inside a JSON-encoded body — use these when passing bodies to `slog.DebugContext`
- For other sensitive strings, use `pkg/redaction.Redact(s)` or `pkg/redaction.RedactEmail(email)`

### Pointer Conversion Helpers

Use the canonical helpers from `pkg/utils/ptr.go` for optional fields:

- `utils.StringPtrOmitEmpty(s string) *string` — returns `nil` when `s` is empty
- `utils.IntPtrOmitZero(i int) *int` — returns `nil` when `i` is zero
- `utils.BoolPtrOmitFalse(b bool) *bool` — returns `nil` when `b` is false
- `utils.StringValue(s *string) string` — safely dereferences; returns `""` on nil
- `utils.IntValue(i *int) int`, `utils.BoolValue(b *bool) bool` — safe dereferences

### Dependencies

- Built with Go 1.27
- Primary framework: Goa v3 for API generation
- Optional: NATS for ID mapping, preferred-email, user-metadata, and invite features (can be disabled)
- Standard testing with testify

### Operational Scripts

`scripts/` contains standalone programs for one-off data operations:

- `scripts/backfill_meeting_host_credentials/` — backfills missing `MeetingHostCredentials` documents in OpenSearch for meetings indexed before the host_key separation
- `scripts/backfill_participant_mappings/` — migrates legacy participant mapping records to the new JSON format
- `scripts/reindex_meetings/` — re-triggers the full event processing pipeline by re-putting NATS KV entries; `-missing-only` finds and re-puts the records the event handler never indexed (no success marker in the meeting-owned Postgres state)
- `scripts/reconcile_meeting_registrants/` — reconciles registrant records

`tmp/` was used for temporary one-off migration scripts (fix_*_access_check, cleanup_orphaned_meetings, reindex_past_meeting_participants). These files are **not tracked in git** — they are created locally and run ad-hoc against a live environment.

## Environment Variables

### Service Configuration

- `PORT`: HTTP listen port (default: `8080`)
- `LFX_ENVIRONMENT`: Deployment environment; normalizes to `dev`, `staging`, or `prod` (default: `prod`). Affects default URLs for ITX, user-service, and self-serve.

### Attachment Text Configuration (Optional)

The attachment text routes' extraction children run in the service's container and count against its memory limit; with the defaults these routes add an estimated 384 MiB at their peak, with a transcript read in each of the 3 fetch places the extractions leave free; at startup the service runs only the slots that fit under the container's memory and CPU limits, beside a transcript read in each fetch place they leave free (none below 376 MiB or 250m: the routes then answer `503`); each child's `RLIMIT_DATA` caps the private writable memory it adds beyond its start (see the contract's Memory budget).

- `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY`: Extraction child processes a pod runs at once (default: `2`)
- `ATTACHMENT_TEXT_EXTRACT_MEMORY_MB`: Memory one extraction child may add beyond its start (hard limit), in MiB (default: `128`)
- `ATTACHMENT_TEXT_EXTRACT_BUDGET`: Time an extraction child may run before it is killed (default: `20s`)
- `ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT`: Time a request waits for a free extraction slot before it answers `503` (default: `5s`)
- `ATTACHMENT_TEXT_TMP_DIR`: Directory each fetched file is written to for its request only, then deleted; cleared at startup (default: `/tmp/attachment-text`; the chart mounts an `emptyDir` there)
- `ATTACHMENT_TEXT_MIN_CPU_MILLICORES`: CPU limit below which the routes are off; `0` skips the check (default: `250`)

### ITX Configuration (Required)

For ITX proxy functionality, configure these environment variables:

- `ITX_BASE_URL`: Base URL for ITX service (default: `https://api.dev.itx.linuxfoundation.org`)
- `ITX_CLIENT_ID`: OAuth2 client ID for ITX authentication (**required**)
- `ITX_CLIENT_PRIVATE_KEY`: RSA private key in PEM format for ITX OAuth2 M2M authentication (**required**; load from file: `export ITX_CLIENT_PRIVATE_KEY="$(cat path/to/private.key)"`)
- `ITX_AUTH0_DOMAIN`: Auth0 domain for OAuth2 (default: `linuxfoundation-dev.auth0.com`)
- `ITX_AUDIENCE`: OAuth2 audience for ITX service (default: `https://api.dev.itx.linuxfoundation.org/`)

### User Service Configuration (Optional)

Backs the preferred meeting-invite email NATS RPC (LFXV2-2599). The RPC calls the v1 user-service preferences API **as the user**, using the bearer token forwarded in the request payload by self-serve (`{"token": "..."}`) — so no service credentials are configured here. The responder starts whenever `NATS_URL` is configured.

- `USER_SERVICE_BASE_URL`: v1 API-gateway base URL (defaults per `LFX_ENVIRONMENT`, e.g. `https://api-gw.dev.platform.linuxfoundation.org`)

### ID Mapping Configuration (Optional)

The service supports optional ID mapping between v1 and v2 systems:

- `ID_MAPPING_DISABLED`: Set to `true` to disable ID mapping (default: `false`)
- `NATS_URL`: NATS server URL. Required when ID mapping is enabled. Also enables the preferred-email responder (unless `NATS_RESPONDERS_ENABLED=false`), user-metadata resolution, and (when `INVITES_ENABLED=true`) the invite feature.
- `NATS_RESPONDERS_ENABLED`: Start the service's NATS request/reply responders, today the preferred-email responder (default: `true`). Set `false` for a local run that shares a NATS server with a deployed instance, so the local process does not answer the cluster's requests.

**Note**: If ID mapping is disabled, IDs are passed through unchanged. If enabled and NATS is unavailable, the service falls back to no-op mapping with a warning.

### Authentication Configuration

- `JWKS_URL`: JWKS URL for JWT verification
- `JWT_AUDIENCE`: JWT token audience (default: `lfx-v2-meeting-service`)
- `JWT_AUTH_DISABLED_MOCK_LOCAL_PRINCIPAL`: Mock principal for local dev (dev only)

### Logging Configuration

- `LOG_LEVEL`: Log level (debug, info, warn, error) - default: `info`
- `LOG_ADD_SOURCE`: Add source location to logs - default: `true`

### Event Processing Configuration (Optional)

The service includes event processing for v1→v2 data synchronization. See [Event Processing Documentation](docs/event-processing.md) for details.

- `EVENT_PROCESSING_ENABLED`: Enable event processing (default: `true`)
- `EVENT_CONSUMER_NAME`: JetStream consumer name (default: `meeting-service-kv-consumer`)
- `EVENT_STREAM_NAME`: KV bucket stream name (default: `KV_v1-objects`)
- `MEETING_STATE_DATABASE_URL`: Secret-loaded URL for meeting-owned Postgres event-state tables. Required for event processing, enabled historical participant alias reads even with processing disabled, and state-backed repair tools. A verified cutover is required before use (see `docs/event-state-postgres.md`).
- `EVENT_MAX_DELIVER`: Max delivery attempts (default: `8`). Failed events are redelivered with an escalating delay (2s up to 15m, about 30 minutes in total); an event that still fails is logged at error level as `event dropped after max deliveries` and terminated. A redelivery whose key has a newer revision, or has since been deleted, is acknowledged without processing and logged as `skipping redelivery of a superseded revision`
- `EVENT_ACK_WAIT`: Ack timeout (default: `30s`)
- `EVENT_MAX_ACK_PENDING`: Max pending acks (default: `1000`). A message waiting on a delayed retry keeps its slot, so more than this many failing events at once pause delivery of all events until the retry delays elapse

**Note**: The KV filter subjects are hardcoded to 12 key-prefix patterns within the single `v1-objects` KV bucket/stream (meetings, meeting-committee mappings, registrants, invite-responses, meeting attachments, past-meetings, past-meeting mappings, past-meeting invitees/attendees/recordings/summaries/attachments). There is no `EVENT_FILTER_SUBJECT` env var.

**Event Types Processed:**

- Active meetings with RRULE occurrence calculation
- Meeting-committee mappings
- Meeting attachments
- Registrants with user enrichment
- Invite responses (RSVPs)
- Past meetings
- Past meeting participants (invitees and attendees)
- Recordings and transcripts
- AI-generated summaries
- Past meeting attachments

### Text Fetch Rate Limit (Optional)

- `TEXT_FETCH_RATE_LIMIT`: Requests that fetch a file to read as text (the transcript and attachment text routes, one budget; cached answers do not count) a caller may make per minute, counted per replica in memory (default: `10`; `0` turns it off). Over the limit the route answers `429 too many requests; please try again shortly` with a `Retry-After`
- `TEXT_FETCH_MAX_CONCURRENT`: Those requests that may fetch and parse files at once on one replica, across all callers and both routes: a ceiling, lowered at startup to the reads of 16 MiB that fit in the container's memory limit beside the reserve and the cache, never below 1; a request finding every place taken waits up to 2 s, two per place at most (default: `5`; `0` sets no ceiling). A request past it answers `503` with `Retry-After: 5`, without spending the caller's limit. It bounds the memory those requests hold together (see the transcript contract's "Fetches at once")
- `TEXT_CACHE_MAX_MB`: Total size of the in-memory text cache, in MiB, lowered to an eighth of the container's memory limit when that is smaller; `0` keeps nothing (default: `32`)
- `TEXT_SERVICE_RESERVE_MB`: Memory kept for the rest of the service when the bound on fetches at once and the extraction slots are sized from the container's memory limit, in MiB (default: `128`)
- `GOMEMLIMIT`: When unset, the service sets Go's memory limit to nine tenths of the container's memory limit at startup

### LFID Invite Configuration (Optional)

Controls outbound LFID invites for registrants who do not yet have an LFX account.

- `INVITES_ENABLED`: Set to `true` to enable outbound invite sending and the `invite_accepted` subscriber (default: `false`)
- `LFX_SELF_SERVE_BASE_URL`: LFX self-serve app URL embedded in invite emails as `return_url` (defaults per `LFX_ENVIRONMENT` when unset; outbound invite sending is disabled when the resolved URL fails validation, even if `INVITES_ENABLED=true`)

### Additional Configuration

- `PROJECT_LOGO_BASE_URL`: Base URL for project logo images (defaults to `https://lfx-one-project-logos-png-<env>.s3.us-west-2.amazonaws.com`)
- `LFX_APP_ORIGIN`: LFX app origin URL — parsed but currently not consumed by any HTTP handler; reserved for future use

## ITX API Integration

The service acts as a proxy to the ITX Zoom API service. All meeting and registrant operations are forwarded to ITX. See [ITX Proxy Implementation](docs/itx-proxy-implementation.md) for detailed integration notes.

### ITX Request Flow

1. Client sends authenticated request to proxy service
2. Proxy validates JWT token via Heimdall
3. Proxy converts Goa payload to ITX request format
4. Proxy authenticates with ITX using OAuth2 M2M flow
5. Proxy forwards request to ITX service
6. ITX processes request and returns response
7. Proxy converts ITX response to Goa format
8. Proxy returns response to client

### ITX Data Models

Key models in `pkg/models/itx/`:

- `ZoomMeetingRequest`: Request to create/update meetings
- `ZoomMeetingResponse`: Response with meeting details
- `Recurrence`: Meeting recurrence settings (Type is integer: 1=Daily, 2=Weekly, 3=Monthly)
- `Committee`: Committee associated with meeting
- `GetJoinLinkRequest`: Request for user-specific join link
- `ZoomMeetingJoinLink`: Join link response
- `User`: Full audit-user shape with username, name, email, profile_picture
- `CreatedUpdatedBy`: Audit-user shape for attachments (username, email, name; no profile_picture)

### Converter Functions

Converters in `cmd/meeting-api/service/`:

- `itx_meeting_converters.go`: Converts between Goa payloads and ITX meeting requests/responses
- `itx_registrant_converters.go`: Converts between Goa payloads and ITX registrant requests/responses
- `itx_past_meeting_converters.go`: Converts between Goa payloads and ITX past meeting requests/responses
- `itx_past_meeting_participant_converters.go`: Converts between Goa payloads and ITX participant requests/responses
- `itx_past_meeting_summary_converters.go`: Converts between Goa payloads and ITX summary requests/responses
- `itx_past_meeting_chat_converters.go`: Converts the service's saved-chat response to the Goa type
- `itx_past_meeting_transcript_converters.go`: Converts the service's transcript page to the Goa type
- `itx_attachment_converters.go`: Converts between Goa payloads and ITX attachment requests/responses (both meeting and past-meeting)
- `itx_attachment_text_converters.go`: Converts the service's attachment text page to the Goa type

**Important**: Pick the pointer conversion per field from the proxy response contract in `docs/api-contracts/itx-*.md`: an always-present pointer (`utils.BoolPtr`, or `&resp.Field` for a string or int) when the contract promises the field, an omit-zero helper from `pkg/utils/ptr.go` (`StringPtrOmitEmpty`, `IntPtrOmitZero`, `BoolPtrOmitFalse`) when zero/empty/false must be omitted — see `.claude/rules/itx-converters.md`. Always stamp `created_by`/`updated_by` on write requests using `auditStamper.buildRequestingUser(ctx)` or `buildRequestingCreatedUpdatedBy(ctx)`.

### Adding New Endpoints

1. **Add the method to `design/meeting-svc.go`** — define the Goa method, payload, result, and HTTP mapping.
2. **Run `make apigen`** to regenerate `gen/`. Commit the generated files alongside the design change.
3. **Implement the Goa adapter** in the appropriate `cmd/meeting-api/api_itx_*.go` file — translation only; no business logic here.
4. **Add or extend the service** in `internal/service/itx/` — embed `auditStamper` if the endpoint is a write that needs `created_by`/`updated_by`.
5. **Add converters** in `cmd/meeting-api/service/itx_*_converters.go` — choose always-present vs omit-zero pointer conversion per field from the contract (`.claude/rules/itx-converters.md`).
6. **Update the Heimdall ruleset** in `charts/lfx-v2-meeting-service/templates/ruleset.yaml` if the endpoint needs a new auth rule.
7. **Write tests** for the new converter and service method.
8. **Update CLAUDE.md API Endpoints section** and `README.md` endpoint tables.
9. **Run `make verify`** to confirm generated code is current before committing.

## Common Pitfalls

### 1. Forgetting to regenerate after design changes

**Problem**: Changes to `design/` files are not reflected in the HTTP handlers or OpenAPI specs.  
**Solution**: Always run `make apigen` after modifying any file in `design/`. Run `make verify` before committing to confirm the generated files are current.

### 2. Editing the `gen/` directory directly

**Problem**: Hand-edits to `gen/` are overwritten by the next `make apigen` run.  
**Solution**: `gen/` is generated code — never edit it manually. All changes start in `design/`.

### 3. Missing audit stamp on a write request

**Problem**: An ITX write request goes out without `created_by` or `updated_by`, so audit fields in ITX are empty.  
**Solution**: Every write service method must embed `auditStamper` and call `buildRequestingUser(ctx)` (for full User shape) or `buildRequestingCreatedUpdatedBy(ctx)` (for attachment endpoints that use `CreatedUpdatedBy`). The stamper degrades gracefully — it never fails the request (except `buildDeletedBy`, which returns `403` when there is no principal).

### 4. PII leaking into debug logs

**Problem**: A `slog.DebugContext` call logs a request body that contains `created_by.name` or `created_by.email` in plaintext.  
**Solution**: Always pass request bodies through `requestJSONForLog(req)` and response bodies through `responseJSONForLog(respBody)` from `internal/infrastructure/proxy/logredact.go`. For other sensitive strings, use `pkg/redaction.Redact(s)` or `pkg/redaction.RedactEmail(email)`.

### 5. Choosing the wrong pointer conversion for a field

**Problem**: A response field the contract wants omitted at zero/empty/false is built with `&someString` / `&someInt` / `utils.BoolPtr`, so the client receives an explicit empty value; or a field the contract promises always-present is built with an omit-zero helper, so it disappears at zero. Outbound to ITX, a deliberate `false`/zero is lost because an ITX or domain model field is a non-pointer with `omitempty`.  
**Solution**: Judge each field against `docs/api-contracts/itx-*.md`: omit-zero helpers (`utils.StringPtrOmitEmpty`, `utils.IntPtrOmitZero`, `utils.BoolPtrOmitFalse`) return `nil` at the zero value; always-present pointers (`utils.BoolPtr`, `&resp.Field`) never do. For Goa → ITX no helper applies — make the ITX (and any intermediate domain) field a pointer and carry the payload pointer through unchanged. Full rule: `.claude/rules/itx-converters.md`.

### 6. Wrong audit type on attachment endpoints

**Problem**: Using `buildRequestingUser(ctx)` on an attachment endpoint that expects `CreatedUpdatedBy` (not `User`), causing a type mismatch.  
**Solution**: Meeting and past-meeting attachment endpoints use `*itx.CreatedUpdatedBy` (no `profile_picture`). Call `buildRequestingCreatedUpdatedBy(ctx)` on those — it wraps `buildRequestingUser` and strips the profile picture field.

## Debugging Tips

1. **Enable debug logging**: Run with `make debug` or set `LOG_LEVEL=debug` in `.env`. Debug logs include PII-redacted request and response bodies for all ITX proxy calls.
2. **Bypass JWT for local dev**: Set `JWT_AUTH_DISABLED_MOCK_LOCAL_PRINCIPAL=testuser` to skip Heimdall validation and inject a mock principal.
3. **Check context keys**: The principal username is stored under `constants.PrincipalContextID` and the JWT email under `constants.EmailContextID` (defined in `pkg/constants/http.go`).
4. **Inspect NATS events**: Use `nats sub "$KV.v1-objects.>"` to monitor all KV events the event processor consumes.
5. **Trace ITX calls**: Set `OTEL_TRACES_EXPORTER=otlp` and point `OTEL_EXPORTER_OTLP_ENDPOINT` at a local Jaeger instance to see the full proxy call trace.
6. **Verify generated code**: Run `make verify` to confirm `gen/` matches the current `design/` — a dirty `gen/` directory means `make apigen` was not run after the last design change.
7. **Event processing off by default locally**: If KV events aren't being processed, check that `NATS_URL` is set and `EVENT_PROCESSING_ENABLED` is not `false`.

## Project Structure Notes

### What Was Removed

This service was originally a comprehensive V2 meeting service with:
- NATS JetStream storage (6 KV buckets)
- Direct Zoom API integration
- Email notification service
- Past meeting tracking
- Webhook processing
- NATS messaging for indexing

All V2 functionality has been removed. The service is now a lightweight stateless proxy similar to lfx-v2-voting-service.

### What Remains

- ITX proxy functionality (meetings, registrants, past meetings, summaries, participants, attachments)
- JWT authentication via Heimdall
- Optional ID mapping via NATS
- Event processing system for v1→v2 data sync (see [Event Processing Documentation](docs/event-processing.md))
- LFID invite feature (outbound invites + invite_accepted subscriber)
- Goa-based API design and code generation
- Middleware (logging, authorization, request ID)
- OpenTelemetry tracing support (see [Tracing Documentation](docs/tracing.md))

## API Endpoints

### Health Checks

- `GET /livez` - Liveness check
- `GET /readyz` - Readiness check

### OpenAPI Documentation

- `GET /_meetings/openapi.json` - OpenAPI 2 spec (JSON)
- `GET /_meetings/openapi.yaml` - OpenAPI 2 spec (YAML)
- `GET /_meetings/openapi3.json` - OpenAPI 3 spec (JSON)
- `GET /_meetings/openapi3.yaml` - OpenAPI 3 spec (YAML)

### ITX Meeting Operations

- `POST /itx/meetings` - Create meeting
- `GET /itx/meetings/{meeting_id}` - Get meeting details (returns an `ETag`)
- `PUT /itx/meetings/{meeting_id}` - Update meeting (optional `If-Match`, `412` if stale)
- `DELETE /itx/meetings/{meeting_id}` - Delete meeting
- `GET /itx/meetings/{meeting_id}/join_link` - Get join link
- `PUT /itx/meetings/{meeting_id}/occurrences/{occurrence_id}` - Update occurrence (optional `If-Match` with the meeting's ETag, `412` if stale)
- `DELETE /itx/meetings/{meeting_id}/occurrences/{occurrence_id}` - Delete occurrence
- `GET /itx/meeting_count` - Get meeting count
- `POST /itx/meetings/{meeting_id}/register_committee_members` - Register all committee members
- `POST /itx/meetings/{meeting_id}/resend` - Resend invites to all registrants
- `POST /itx/meetings/{meeting_id}/responses` - Submit RSVP / meeting response

### ITX Registrant Operations

- `POST /itx/meetings/{meeting_id}/registrants` - Add registrant
- `POST /itx/meetings/{meeting_id}/registrants/self` - Self-register (caller registers themselves)
- `DELETE /itx/meetings/{meeting_id}/registrants/self` - Self-unregister (caller removes their own registration)
- `GET /itx/meetings/{meeting_id}/registrants/{registrant_id}` - Get registrant (returns an `ETag`)
- `PUT /itx/meetings/{meeting_id}/registrants/{registrant_id}` - Update registrant (optional `If-Match`, `412` if stale)
- `DELETE /itx/meetings/{meeting_id}/registrants/{registrant_id}` - Delete registrant
- `GET /itx/meetings/{meeting_id}/registrants/{registrant_id}/ics` - Download ICS calendar file
- `POST /itx/meetings/{meeting_id}/registrants/{registrant_id}/resend` - Resend invite to one registrant
- `POST /itx/meetings/{meeting_id}/registrants/{registrant_id}/self_resend` - Self-resend (caller resends the invite to their own registrant record)

### ITX Past Meeting Operations

- `POST /itx/past_meetings` - Create past meeting
- `GET /itx/past_meetings/{past_meeting_id}` - Get past meeting (returns an `ETag`)
- `PUT /itx/past_meetings/{past_meeting_id}` - Update past meeting (optional `If-Match`, `412` if stale)
- `DELETE /itx/past_meetings/{past_meeting_id}` - Delete past meeting
- `DELETE /itx/past_meetings/{past_meeting_id}/recording` - Delete the recording (`organizer`); ITX keeps a tombstone
- `DELETE /itx/past_meetings/{past_meeting_id}/transcript` - Delete the transcript (`organizer`); ITX keeps a tombstone
- `POST /itx/past_meetings/{past_meeting_id}/recording/restore` - Restore a deleted recording (`organizer`) while it is in Zoom's trash (30 days)
- `POST /itx/past_meetings/{past_meeting_id}/transcript/restore` - Restore a deleted transcript (`organizer`) while it is in Zoom's trash (30 days)

### ITX Past Meeting Summary Operations

- `GET /itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}` - Get past meeting summary (returns an `ETag`)
- `PUT /itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}` - Update past meeting summary (optional `If-Match`, `412` if stale)
- `DELETE /itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}` - Delete past meeting summary (`organizer`); ITX keeps a tombstone

### Past Meeting Chat Operations

- `GET /itx/past_meetings/{meeting_and_occurrence_id}/chat` - Get the chat saved with the recording, parsed into messages per session (`limit`, `offset` per session; no provider links in the response). Authorized by Heimdall on `recording_viewer`; served from the recording record and the provider's CHAT file, not from ITX

### Past Meeting Transcript Operations

- `GET /itx/past_meetings/{past_meeting_id}/transcript` - Get the transcript saved with the recording, compacted into speaker turns over all sessions and paged (`limit`, `offset` in turns, under 40,000 characters per page; no provider links in the response). Authorized by Heimdall on `transcript_viewer`; served from the recording record and the provider's TRANSCRIPT file, not from ITX; `410` when the provider no longer serves the file; `429` over the caller's fetch limit

### ITX Past Meeting Participant Operations

- `POST /itx/past_meetings/{past_meeting_id}/participants` - Add participant
- `GET /itx/past_meetings/{past_meeting_id}/participants/{participant_id}` - Get participant (returns an `ETag`)
- `PUT /itx/past_meetings/{past_meeting_id}/participants/{participant_id}` - Update participant (optional `If-Match`; `412` if a changed record is stale; creates and deletes are unconditional)
- `DELETE /itx/past_meetings/{past_meeting_id}/participants/{participant_id}` - Delete participant

### ITX Meeting Attachment Operations

An attachment applies to all occurrences of a meeting or, through the optional `occurrence_id` body field, to one single occurrence (see [Occurrence scope](docs/api-contracts/itx-meeting-attachments-api.md#occurrence-scope)). A PUT replaces the scope, so omitting `occurrence_id` on update makes the attachment apply to all occurrences again.

- `GET /itx/meetings/{meeting_id}/attachments` - List attachments (optional `occurrence_id` query returns that occurrence's attachments plus the series-wide ones)
- `POST /itx/meetings/{meeting_id}/attachments` - Create attachment
- `GET /itx/meetings/{meeting_id}/attachments/{attachment_id}` - Get attachment (returns an `ETag`)
- `PUT /itx/meetings/{meeting_id}/attachments/{attachment_id}` - Update attachment (optional `If-Match`, `412` if stale)
- `DELETE /itx/meetings/{meeting_id}/attachments/{attachment_id}` - Delete attachment
- `POST /itx/meetings/{meeting_id}/attachments/presign` - Get presigned upload URL
- `GET /itx/meetings/{meeting_id}/attachments/{attachment_id}/download` - Get download URL
- `GET /itx/meetings/{meeting_id}/attachments/{attachment_id}/text` - Get the file's text, paged in characters (`offset`, `limit`; no file link). Authorized by Heimdall on `viewer` with `oidc` only (no anonymous fallback); see [Attachment Text API contract](docs/api-contracts/itx-attachment-text-api.md)

### ITX Past Meeting Attachment Operations

- `POST /itx/past_meetings/{meeting_and_occurrence_id}/attachments` - Create past meeting attachment
- `GET /itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}` - Get past meeting attachment (returns an `ETag`)
- `PUT /itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}` - Update past meeting attachment (optional `If-Match`, `412` if stale)
- `DELETE /itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}` - Delete past meeting attachment
- `POST /itx/past_meetings/{meeting_and_occurrence_id}/attachments/presign` - Get presigned upload URL
- `GET /itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/download` - Get download URL
- `GET /itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/text` - Get the file's text, paged in characters (as the meeting route)

### NATS RPC (preferred meeting-invite email — LFXV2-2599)

Request/reply subjects served by the preferred-email responder (see User Service Configuration). The caller forwards the user's bearer token; meeting-service resolves the user (SFID + emails) from it via `GET /v1/me` and proxies to the user-service preferences API **as the user** (Phase 1 storage).

- `lfx.meeting-service.preferred_email.get` — request `{"token":"<user bearer token>"}` → reply `{"email_id":string|null,"email":string|null}` (`null` ⇒ use primary) or the error envelope below.
- `lfx.meeting-service.preferred_email.set` — request `{"token":"<user bearer token>","email":"<verified-address>"}` (or `{"token":"...","email_id":<sfid>}`; `email` wins, `null`/`"primary"` clears) → reply `{"email_id","email"}` or the error envelope below. A verified `email` is resolved to its (auth0→SFDC synced) email-record ID; a not-yet-synced address returns a retryable error.

**Error envelope** (both subjects): `{"error":string,"type":"validation"|"forbidden"|"not_found"|"conflict"|"internal"|"unavailable","code"?:"email_not_synced"}`. `type` is the stable string form of `domain.ErrorType` (`domain.GetErrorType(err).String()`) — use it instead of matching on `error`. `code` is present only when a selected address matched a known email on the profile but hasn't synced from Auth0 to SFDC yet (`domain.ErrEmailNotSynced`); a generic upstream 5xx also reports `type: "unavailable"` but omits `code`.

`preferred_email.set`'s address-resolution outcomes map onto that envelope as follows:

| Selected address | `type` | `code` |
|---|---|---|
| Not on the user's profile | `validation` | — |
| Matches a record with no SFDC ID yet (`Active`/`Verified` can still be unsynced false/false at this point too) | `unavailable` | `email_not_synced` |
| Matches a record with a synced SFDC ID that is inactive or unverified | `validation` | — |
| Matches a record with a synced SFDC ID that is active and verified | *(success — no error envelope)* | — |
