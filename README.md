# ITX Meeting Proxy Service

The ITX Meeting Proxy Service is a lightweight stateless proxy that forwards meeting-related requests to the ITX Zoom API service. It provides a thin authentication and authorization layer for the Linux Foundation's LFX platform.

## 🤖 AI Agent Development

If you are an AI agent (Claude, Cursor, Copilot, etc.) working on this codebase, read **[CLAUDE.md](CLAUDE.md)** in full before making any changes. It contains the authoritative architecture overview, coding conventions (audit stamping, PII redaction, pointer helpers, license headers), all environment variables, and the complete API endpoint inventory.

`AGENTS.md` at the repo root also points here for agent-oriented runtimes.

## 🚀 Quick Start

### For Local Development

1. **Prerequisites**
   - Go 1.27.5+ installed
   - Make installed

2. **Clone and Setup**

   ```bash
   git clone https://github.com/linuxfoundation/lfx-v2-meeting-service.git
   cd lfx-v2-meeting-service

   # Install dependencies and git hooks
   make deps
   ```

3. **Configure Environment**

   ```bash
   # Copy the example environment file and fill in your ITX credentials
   cp .env.example .env
   # Edit .env — at minimum set ITX_CLIENT_ID and ITX_CLIENT_PRIVATE_KEY
   ```

   Minimum required environment variables:

   ```bash
   ITX_CLIENT_ID=your-client-id
   ITX_CLIENT_PRIVATE_KEY="$(cat path/to/private.key)"
   ```

   For local JWT bypass (skips Heimdall validation):

   ```bash
   JWT_AUTH_DISABLED_MOCK_LOCAL_PRINCIPAL=testuser
   ```

4. **Run the Service**

   ```bash
   # Run with default settings
   make run

   # Or run with debug logging
   make debug
   ```

### For Deployment (Helm)

See the [Deployment](#-deployment) section below.

## 🏗️ Architecture

The service is a stateless HTTP proxy built using a clean architecture pattern:

- **API Layer**: Goa-generated HTTP handlers and OpenAPI specifications
- **Service Layer**: Request validation and ITX client orchestration
- **Domain Layer**: Core request/response models and interfaces
- **Infrastructure Layer**: ITX HTTP client with OAuth2 authentication

### Key Features

- **Stateless Proxy**: No data persistence, all state managed by ITX service
- **ITX Meeting Operations**: Full CRUD operations for meetings via ITX API
- **ITX Registrant Operations**: Complete registrant management via ITX API
- **ITX Past Meeting Operations**: Full CRUD operations for past meeting records via ITX API
- **ITX Past Meeting Summary Operations**: Retrieve, update and delete AI-generated meeting summaries; recordings and transcripts can be deleted too
- **Past Meeting Chat**: Read the chat saved with a past meeting's recording as parsed text, fetched server side from the recording record's CHAT file (not proxied from ITX)
- **Past Meeting Transcript**: Read the transcript saved with a past meeting's recording in speaker turns, paged, fetched server side from the recording record's TRANSCRIPT file (not proxied from ITX, nothing stored)
- **ITX Past Meeting Participant Operations**: Add, update, and delete past meeting participants
- **ITX Attachment Operations**: Create, read, update, delete, presign, and download attachments on both active meetings and past meetings, and list the attachments of an active meeting. A meeting attachment applies to all occurrences or, through an optional `occurrence_id`, to one single occurrence
- **Attachment Text**: Returns the text of an attachment's file (PDF, plain text, Markdown, CSV, .docx, .pptx), paged in characters. The service fetches the file server side and extracts its text in a memory-limited child process of its own binary, killed at a time budget; the text is kept in memory for 15 minutes and no file link is returned (see [Attachment Text API contract](docs/api-contracts/itx-attachment-text-api.md))
- **Event Processing**: NATS JetStream KV bucket watching for v1→v2 data sync (12 event families)
- **LFID Invite Feature**: Outbound LFID invites for unregistered registrants, plus `invite_accepted` subscriber to enrich records when invites are accepted (acceptances are re-verified against the invite service before any ITX write — see [Event verification](docs/event-processing.md#event-verification-defense-in-depth-not-a-complete-origin-control))
- **JWT Authentication**: Secure API access via Heimdall integration
- **ID Mapping**: Optional v1/v2 ID translation via NATS (can be disabled)
- **OpenAPI Documentation**: Auto-generated API specifications served at `/_meetings/openapi.*`
- **OAuth2 M2M**: Machine-to-machine authentication with ITX service
- **Audit Stamping**: Resolves requesting principal into `created_by`/`updated_by` user objects on ITX write requests
- **PII Redaction**: Strips name/email from debug log output for all audit user fields

## 📁 Project Structure

```text
lfx-v2-meeting-service/
├── cmd/                           # Application entry points
│   └── meeting-api/               # Main API server
│       ├── eventing/              # Event processor, KV handlers, invite_accepted subscriber
│       └── service/               # Goa-to-ITX converter functions
├── charts/                        # Helm chart for Kubernetes deployment
│   └── lfx-v2-meeting-service/
├── design/                        # Goa API design files
│   ├── meeting-svc.go             # Service definition (source of truth for endpoints)
│   └── itx_types.go               # ITX type definitions
├── docs/                          # Architecture and contract documentation
│   ├── event-processing.md        # Event processing deep-dive
│   ├── itx-proxy-implementation.md
│   ├── tracing.md
│   ├── indexer-contract.md
│   └── fga-contract.md
├── gen/                           # Generated code (DO NOT EDIT)
│   ├── http/                      # HTTP transport layer and OpenAPI specs
│   └── meeting_service/           # Service interfaces
├── internal/                      # Private application code
│   ├── domain/                    # Business domain layer
│   │   ├── models/                # Domain models (CreateITXMeetingRequest, etc.)
│   │   ├── errors.go              # Domain-specific errors
│   │   ├── itx_proxy.go           # ITX proxy interface
│   │   ├── id_mapper.go           # ID mapper interface
│   │   ├── user_metadata.go       # UserMetadataReader interface
│   │   └── user_service.go        # UserServiceClient interface (preferred email)
│   ├── infrastructure/            # Infrastructure layer
│   │   ├── auth/                  # JWT authentication
│   │   ├── proxy/                 # ITX HTTP client with PII-redacted debug logging
│   │   ├── idmapper/              # NATS-based ID mapping
│   │   ├── nats/                  # NATS subsystem (preferred-email, user-metadata, invites)
│   │   ├── userservice/           # v1 user-service HTTP client
│   │   └── eventing/              # Event publishing (indexer + FGA-sync)
│   ├── middleware/                # HTTP middleware (logging, auth, request ID)
│   └── service/                   # Service layer implementation
│       ├── auth_service.go        # Auth service
│       ├── preferred_email_service.go  # NATS RPC handler for preferred email
│       └── itx/                   # ITX services + auditStamper
├── pkg/                           # Shared packages
│   ├── constants/                 # NATS subjects, meeting roles, HTTP context keys
│   ├── models/itx/                # ITX wire types (meetings, registrants, attachments, etc.)
│   ├── redaction/                 # Redact(s) and RedactEmail(email) helpers
│   └── utils/                     # Pointer helpers, coalesce, map utils, OTel helpers
├── scripts/                       # Standalone one-off data operation scripts
│   ├── backfill_meeting_host_credentials/
│   ├── backfill_participant_mappings/
│   ├── reindex_meetings/
│   └── reconcile_meeting_registrants/
├── tmp/                           # Temporary ad-hoc migration scripts (not tracked in git)
├── Dockerfile                     # Container build configuration
├── Makefile                       # Build and development commands
├── CLAUDE.md                      # AI agent guide (architecture, conventions, env vars)
├── AGENTS.md                      # Agent runtime pointer → CLAUDE.md
└── go.mod                         # Go module definition
```

## 📡 Event Processing

The service includes a comprehensive event processing system for v1→v2 data synchronization. It watches NATS JetStream KV buckets for meeting-related data changes and publishes events to the indexer service and, for meetings, past meetings, registrants and past meeting participants, to the FGA-sync service.

**Features:**

- 12 event families: meetings, meeting-committee mappings, registrants, RSVPs, past meetings, past-meeting mappings, past meeting invitees, past meeting attendees, recordings and transcripts (shared handler), AI summaries, meeting attachments, past meeting attachments
- RRULE occurrence calculation for recurring meetings
- v1 user enrichment and Auth0 mapping
- Indexer publishing for every event type, FGA-sync publishing for meetings, past meetings, registrants and past meeting participants
- Parent-child dependency handling with retry logic
- Separate `invite_accepted` NATS queue subscriber (not KV-based); every acceptance is re-verified against the invite service before the privileged ITX enrichment call, and the subject authorization that completes that control is a platform NATS deployment concern — see [Event verification](docs/event-processing.md#event-verification-defense-in-depth-not-a-complete-origin-control)

For complete details, see **[Event Processing Documentation](docs/event-processing.md)**.

For the data schemas, tags, access control values, and parent references for all indexed resource types — see **[Indexer Contract](docs/indexer-contract.md)**.

## 🛠️ Development

### Prerequisites

- Go 1.27.5+
- Make
- Git (configured with GPG signing and DCO signoff — see [Contributing](#-contributing))

### Getting Started

1. **Install Dependencies**

   ```bash
   make deps
   ```

   This also installs the pre-commit hook that runs gofmt and a license-header check before each commit.

2. **Generate API Code**

   ```bash
   make apigen
   ```

   Generates HTTP transport, client, and OpenAPI documentation from `design/` files. Run this whenever you change `design/`.

3. **Build the Application**

   ```bash
   make build
   ```

   Creates the binary in `bin/meeting-api`.

### Development Workflow

#### Running the Service

```bash
# Run with default settings
make run

# Run with debug logging
make debug

# Build and run binary directly
make build
./bin/meeting-api
```

#### Code Quality

**Always run these before committing:**

```bash
# Format code
make fmt

# Run linter
make lint

# Check license headers on all Go files
make license-check

# Run all tests (with race detection)
make test

# Check everything (format + lint + license headers) without modifying files
make check
```

#### API Development

When modifying the API:

1. **Update Design Files** in `design/` directory
2. **Regenerate Code**:

   ```bash
   make apigen
   ```

3. **Verify Generation**:

   ```bash
   make verify
   ```

4. **Run Tests** to ensure nothing breaks:

   ```bash
   make test
   ```

### Available Make Targets

| Target | Description |
|--------|-------------|
| `make all` | Complete build pipeline (clean, deps, apigen, fmt, lint, test, build) |
| `make deps` | Install dependencies, tools, and git hooks |
| `make install-hooks` | Install git hooks from `scripts/hooks/` into `.git/hooks/` |
| `make apigen` | Generate API code from design files |
| `make build` | Build the binary to `bin/meeting-api` |
| `make run` | Run the service locally |
| `make debug` | Run with debug logging |
| `make test` | Run unit tests with race detection |
| `make test-verbose` | Run tests with verbose output |
| `make test-coverage` | Generate HTML coverage report in `coverage/` |
| `make lint` | Run golangci-lint |
| `make fmt` | Format Go code with gofmt |
| `make license-check` | Verify all non-generated Go, HTML, and TXT files carry LFX copyright and MIT SPDX headers (excludes `gen/` and `vendor/`) |
| `make check` | Verify formatting, linting, and license headers without modifying files |
| `make verify` | Ensure generated code is up to date |
| `make clean` | Remove build artifacts |
| `make docker-build` | Build Docker image |
| `make helm-install` | Install Helm chart from GHCR |
| `make helm-install-local` | Install Helm chart using local Docker image |
| `make helm-templates` | Print rendered Helm templates |
| `make helm-uninstall` | Uninstall Helm chart |
| `make help` | List all available targets |

## 🧪 Testing

```bash
# Run all tests
make test

# Run with verbose output
make test-verbose

# Generate coverage report (opens at coverage/coverage.html)
make test-coverage
```

## 🚀 Deployment

### Helm Chart

The service includes a Helm chart for Kubernetes deployment.

#### Prerequisites: Kubernetes Secret

Before installing the chart, create the `meeting-secrets` secret in the `lfx` namespace. The `auth0_client_id` and `auth0_client_private_key` values are in 1Password under the **LFX V2** vault, in the note **LFX Platform Chart Values Secrets - Local Development**.

```bash
kubectl create secret generic meeting-secrets -n lfx \
  --from-literal=auth0_client_id="<client-id-from-1password>" \
  --from-file=auth0_client_private_key=./path/to/private.key
```

#### Option 1: Install from GHCR (no local code changes)

Use this if you just want to run the service without modifying its code. The image is pulled directly from the container registry:

```bash
make helm-install

# Or using Helm directly
helm upgrade --install lfx-v2-meeting-service ./charts/lfx-v2-meeting-service \
  --namespace lfx \
  --create-namespace
```

#### Option 2: Install from a Local Build (active development)

Use this if you are making changes to the service code. First, copy the example local values file (it is gitignored):

```bash
cp charts/lfx-v2-meeting-service/values.local.example.yaml \
   charts/lfx-v2-meeting-service/values.local.yaml
```

Then, whenever you make a code change and want to apply it:

```bash
# Rebuild the local image
make docker-build

# Install/upgrade the chart using the local image
make helm-install-local
```

### Docker

```bash
# Build Docker image
make docker-build

# Run with Docker
docker run -p 8080:8080 \
  -e ITX_BASE_URL=https://api.dev.itx.linuxfoundation.org \
  -e ITX_CLIENT_ID=your-client-id \
  -e ITX_CLIENT_PRIVATE_KEY="$(cat path/to/private.key)" \
  linuxfoundation/lfx-v2-meeting-service:latest
```

## 📖 API Documentation

The service automatically generates OpenAPI documentation:

- **OpenAPI 2.0**: `gen/http/openapi.yaml` / `gen/http/openapi.json`
- **OpenAPI 3.0**: `gen/http/openapi3.yaml` / `gen/http/openapi3.json`

Access the live docs when the service is running:

- `http://localhost:8080/_meetings/openapi.json`
- `http://localhost:8080/_meetings/openapi3.yaml`

### Available Endpoints

#### Health Checks

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/livez` | GET | Liveness check |
| `/readyz` | GET | Readiness check |

#### OpenAPI Documentation

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/_meetings/openapi.json` | GET | OpenAPI 2 spec (JSON) |
| `/_meetings/openapi.yaml` | GET | OpenAPI 2 spec (YAML) |
| `/_meetings/openapi3.json` | GET | OpenAPI 3 spec (JSON) |
| `/_meetings/openapi3.yaml` | GET | OpenAPI 3 spec (YAML) |

#### ITX Meeting Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/meetings` | POST | Create meeting |
| `/itx/meetings/{meeting_id}` | GET | Get meeting details; returns an `ETag` |
| `/itx/meetings/{meeting_id}` | PUT | Update meeting; optional `If-Match` (`412` if stale) |
| `/itx/meetings/{meeting_id}` | DELETE | Delete meeting |
| `/itx/meetings/{meeting_id}/join_link` | GET | Get join link for user |
| `/itx/meetings/{meeting_id}/responses` | POST | Submit RSVP (accepted/declined/maybe) |
| `/itx/meetings/{meeting_id}/occurrences/{occurrence_id}` | PUT | Update occurrence; optional `If-Match` with the meeting's ETag (`412` if stale) |
| `/itx/meetings/{meeting_id}/occurrences/{occurrence_id}` | DELETE | Delete occurrence |
| `/itx/meeting_count` | GET | Get meeting count |
| `/itx/meetings/{meeting_id}/register_committee_members` | POST | Register all committee members |
| `/itx/meetings/{meeting_id}/resend` | POST | Resend invites to all registrants |

#### ITX Registrant Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/meetings/{meeting_id}/registrants` | POST | Add registrant |
| `/itx/meetings/{meeting_id}/registrants/self` | POST | Self-register (caller registers themselves) |
| `/itx/meetings/{meeting_id}/registrants/self` | DELETE | Self-unregister (caller removes their own registration) |
| `/itx/meetings/{meeting_id}/registrants/{registrant_id}` | GET | Get registrant; returns an `ETag` |
| `/itx/meetings/{meeting_id}/registrants/{registrant_id}` | PUT | Update registrant; optional `If-Match` (`412` if stale) |
| `/itx/meetings/{meeting_id}/registrants/{registrant_id}` | DELETE | Delete registrant |
| `/itx/meetings/{meeting_id}/registrants/{registrant_id}/ics` | GET | Download ICS calendar file |
| `/itx/meetings/{meeting_id}/registrants/{registrant_id}/resend` | POST | Resend invite to one registrant |
| `/itx/meetings/{meeting_id}/registrants/{registrant_id}/self_resend` | POST | Self-resend (caller resends the invite to their own registrant record) |

#### ITX Past Meeting Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/past_meetings` | POST | Create past meeting |
| `/itx/past_meetings/{past_meeting_id}` | GET | Get past meeting; returns an `ETag` |
| `/itx/past_meetings/{past_meeting_id}` | PUT | Update past meeting; optional `If-Match` (`412` if stale) |
| `/itx/past_meetings/{past_meeting_id}` | DELETE | Delete past meeting |
| `/itx/past_meetings/{past_meeting_id}/recording` | DELETE | Delete the recording (`organizer`); moved to Zoom's trash (the ITX record is kept as a tombstone) |
| `/itx/past_meetings/{past_meeting_id}/transcript` | DELETE | Delete the transcript (`organizer`); moved to Zoom's trash (the ITX record is kept as a tombstone) |
| `/itx/past_meetings/{past_meeting_id}/recording/restore` | POST | Restore a deleted recording (`organizer`) while Zoom still has it in the trash (30 days); `409` after that |
| `/itx/past_meetings/{past_meeting_id}/transcript/restore` | POST | Restore a deleted transcript (`organizer`) while Zoom still has it in the trash (30 days); `409` after that |

#### ITX Past Meeting Summary Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}` | GET | Get AI-generated summary; returns an `ETag` |
| `/itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}` | PUT | Update summary; optional `If-Match` (`412` if stale) |
| `/itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}` | DELETE | Delete summary (`organizer`); deleted in Zoom, kept as a tombstone |

#### ITX Past Meeting Chat Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/past_meetings/{meeting_and_occurrence_id}/chat` | GET | Get the chat saved with the recording, parsed into messages (no provider links) |

#### ITX Past Meeting Transcript Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/past_meetings/{past_meeting_id}/transcript` | GET | Get the transcript saved with the recording in speaker turns, paged by turns under 40,000 characters (no provider links; `410` when the provider no longer serves the file; `429` over the caller's fetch limit and `503` when the replica is busy, each with `Retry-After`) |

#### ITX Past Meeting Participant Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/past_meetings/{past_meeting_id}/participants` | POST | Add participant |
| `/itx/past_meetings/{past_meeting_id}/participants/{participant_id}` | GET | Get participant (returns an `ETag`) |
| `/itx/past_meetings/{past_meeting_id}/participants/{participant_id}` | PUT | Update participant (optional `If-Match`; `412` if a changed record is stale; creates and deletes are unconditional) |
| `/itx/past_meetings/{past_meeting_id}/participants/{participant_id}` | DELETE | Delete participant |

#### ITX Meeting Attachment Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/meetings/{meeting_id}/attachments` | GET | List attachments (optional `occurrence_id` filter) |
| `/itx/meetings/{meeting_id}/attachments` | POST | Create attachment (optional `occurrence_id` scope) |
| `/itx/meetings/{meeting_id}/attachments/{attachment_id}` | GET | Get attachment metadata (returns an `ETag`) |
| `/itx/meetings/{meeting_id}/attachments/{attachment_id}` | PUT | Update attachment (optional `If-Match`, `412` if stale) |
| `/itx/meetings/{meeting_id}/attachments/{attachment_id}` | DELETE | Delete attachment |
| `/itx/meetings/{meeting_id}/attachments/presign` | POST | Generate presigned upload URL |
| `/itx/meetings/{meeting_id}/attachments/{attachment_id}/download` | GET | Get download URL |
| `/itx/meetings/{meeting_id}/attachments/{attachment_id}/text` | GET | Get the file's text, extracted and paged in characters (`offset`, `limit`; PDF, text, Markdown, CSV, .docx, .pptx; no file link; `410` when the storage no longer has the file, `429` over the caller's fetch limit). See [Attachment Text API](docs/api-contracts/itx-attachment-text-api.md) |

#### ITX Past Meeting Attachment Operations

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments` | POST | Create past meeting attachment |
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}` | GET | Get attachment metadata (returns an `ETag`) |
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}` | PUT | Update attachment (optional `If-Match`, `412` if stale) |
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}` | DELETE | Delete attachment |
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments/presign` | POST | Generate presigned upload URL |
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/download` | GET | Get download URL |
| `/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/text` | GET | Get the file's text, extracted and paged in characters (as the meeting route) |

## 🔧 Configuration

Copy `.env.example` to `.env` for local development. All variables can also be exported directly.

### Service Configuration

| Variable | Description | Default |
|----------|-------------|---------|
| `PORT` | HTTP listen port | `8080` |
| `LFX_ENVIRONMENT` | Deployment environment (`dev`, `staging`, `prod`) | `prod` |
| `PROJECT_LOGO_BASE_URL` | Base URL for project logo images | `https://lfx-one-project-logos-png-<env>.s3.us-west-2.amazonaws.com` |
| `LFX_APP_ORIGIN` | LFX app origin URL — parsed but currently not consumed by any handler | `""` |

### Attachment Text Configuration (Optional)

The extraction child processes run in the service's container: their memory counts against the pod's limit. With the defaults these routes add an estimated 384 MiB at their peak, with a transcript read in each of the 3 fetch places the extractions leave free; each child's hard limit caps the private writable memory it adds beyond its start (see [Memory budget](docs/api-contracts/itx-attachment-text-api.md#memory-budget)). At startup the service reads the container's memory and CPU limits and runs only the slots that fit: below 376 MiB or 250m CPU the routes answer `503 attachment text is not available in this environment`. Each fetched file is written to `ATTACHMENT_TEXT_TMP_DIR` for its request only, then deleted (the chart mounts a 64 MiB `emptyDir` there).

| Variable | Description | Default |
|----------|-------------|---------|
| `ATTACHMENT_TEXT_EXTRACT_CONCURRENCY` | Extraction child processes a pod runs at once | `2` |
| `ATTACHMENT_TEXT_EXTRACT_MEMORY_MB` | Memory one extraction child may add beyond its start (hard limit), in MiB | `128` |
| `ATTACHMENT_TEXT_EXTRACT_BUDGET` | Time an extraction child may run before it is killed | `20s` |
| `ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT` | Time a request waits for a free extraction slot before it answers `503` | `5s` |
| `ATTACHMENT_TEXT_TMP_DIR` | Directory each fetched file is written to for its request only; cleared at startup | `/tmp/attachment-text` |
| `ATTACHMENT_TEXT_MIN_CPU_MILLICORES` | CPU limit below which the routes are off (`0` skips the check) | `250` |

### ITX Configuration (Required)

| Variable | Description | Default |
|----------|-------------|---------|
| `ITX_BASE_URL` | Base URL for ITX service | `https://api.dev.itx.linuxfoundation.org` |
| `ITX_CLIENT_ID` | OAuth2 client ID for ITX | **required** |
| `ITX_CLIENT_PRIVATE_KEY` | RSA private key in PEM format for ITX OAuth2 M2M | **required** |
| `ITX_AUTH0_DOMAIN` | Auth0 domain for ITX OAuth2 | `linuxfoundation-dev.auth0.com` |
| `ITX_AUDIENCE` | OAuth2 audience for ITX | `https://api.dev.itx.linuxfoundation.org/` |

Load the private key from file: `export ITX_CLIENT_PRIVATE_KEY="$(cat path/to/private.key)"`

### Authentication Configuration

| Variable | Description | Default |
|----------|-------------|---------|
| `JWKS_URL` | JWKS URL for JWT verification | `http://lfx-platform-heimdall.lfx.svc.cluster.local:4457/.well-known/jwks` |
| `JWT_AUDIENCE` | JWT token audience | `lfx-v2-meeting-service` |
| `JWT_AUTH_DISABLED_MOCK_LOCAL_PRINCIPAL` | Mock principal for local dev (bypasses Heimdall) | `""` |

### ID Mapping Configuration (Optional)

| Variable | Description | Default |
|----------|-------------|---------|
| `ID_MAPPING_DISABLED` | Set to `true` to disable v1/v2 ID mapping | `false` |
| `NATS_URL` | NATS server URL. Required when ID mapping is enabled. Also enables the preferred-email responder (unless `NATS_RESPONDERS_ENABLED=false`), user-metadata resolution, and (when `INVITES_ENABLED=true`) the invite feature. | `""` |
| `NATS_RESPONDERS_ENABLED` | Start the service's NATS request/reply responders (today the preferred-email responder). Set `false` for a local run that shares a NATS server with a deployed instance, so the local process does not answer the cluster's requests | `true` |

### User Service Configuration (Optional)

| Variable | Description | Default |
|----------|-------------|---------|
| `USER_SERVICE_BASE_URL` | v1 API gateway base URL for preferred-email RPC | Per `LFX_ENVIRONMENT` |

### Text Fetch Rate Limit (Optional)

| Variable | Description | Default |
|----------|-------------|---------|
| `TEXT_FETCH_RATE_LIMIT` | Requests that fetch a file to read as text (the transcript and attachment text routes, one budget; cached answers do not count) a caller may make per minute, per replica; `0` turns it off; `429` with `Retry-After` over it | `10` |
| `TEXT_FETCH_MAX_CONCURRENT` | Most of those requests that may fetch and parse files at once on one replica, across all callers, shared by both routes, lowered at startup to what the container's memory holds (never below 1); `0` sets no ceiling; past it a request waits up to 2 s for a place, then answers `503` with `Retry-After`, without spending the caller's limit | `5` |
| `TEXT_CACHE_MAX_MB` | Total size of the in-memory text cache (parsed transcripts and attachment text), in MiB, lowered to an eighth of the container's memory limit when smaller; `0` keeps nothing | `32` |
| `TEXT_SERVICE_RESERVE_MB` | Memory kept for the rest of the service when the bound on fetches at once is sized from the container's memory limit, in MiB | `128` |

### LFID Invite Configuration (Optional)

| Variable | Description | Default |
|----------|-------------|---------|
| `INVITES_ENABLED` | Enable outbound LFID invite sending and `invite_accepted` subscriber | `false` |
| `LFX_SELF_SERVE_BASE_URL` | LFX self-serve app URL embedded in invite emails as `return_url` (defaults per `LFX_ENVIRONMENT` when unset; sending disabled when resolved URL fails validation) | Per `LFX_ENVIRONMENT` |

### Event Processing Configuration (Optional)

| Variable | Description | Default |
|----------|-------------|---------|
| `EVENT_PROCESSING_ENABLED` | Enable KV-based event processing | `true` |
| `EVENT_CONSUMER_NAME` | JetStream consumer name | `meeting-service-kv-consumer` |
| `EVENT_STREAM_NAME` | KV bucket stream name | `KV_v1-objects` |
| `MEETING_STATE_DATABASE_URL` | Secret-loaded Postgres URL required for event processing, enabled historical participant alias reads, and state-backed repair tools; see [cutover guide](docs/event-state-postgres.md) | — |
| `EVENT_MAX_DELIVER` | Max delivery attempts per message; retries back off from 2s to 15m (about 30 minutes in total) before the event is dropped and logged at error level | `8` |
| `EVENT_ACK_WAIT` | Ack timeout | `30s` |
| `EVENT_MAX_ACK_PENDING` | Max pending acks | `1000` |

> The KV filter subjects are 12 key-prefix patterns within the single `v1-objects` KV bucket/stream; there is no `EVENT_FILTER_SUBJECT` env var.

### Logging Configuration

| Variable | Description | Default |
|----------|-------------|---------|
| `LOG_LEVEL` | Log level (`debug`, `info`, `warn`, `error`) | `debug` |
| `LOG_ADD_SOURCE` | Add source location to log lines | `false` |

### Tracing Configuration

| Variable | Description | Default |
|----------|-------------|---------|
| `OTEL_SERVICE_NAME` | Service name for traces | `lfx-v2-meeting-service` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP collector endpoint | `""` |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | OTLP protocol (`grpc` or `http`) | `grpc` |
| `OTEL_TRACES_EXPORTER` | Traces exporter (`otlp` or `none`) | `none` |

See **[Tracing Documentation](docs/tracing.md)** for full configuration details.

## 🤝 Contributing

This repository follows the Linux Foundation contribution conventions.

### Commit Requirements

All commits must be:
- **GPG-signed**: `git commit -S -s` (the `-s` adds DCO `Signed-off-by` trailer)
- **Conventional commit format**: `<type>(<scope>): <summary>` — e.g. `feat(registrants): add self-registration endpoint`

Types: `feat` | `fix` | `docs` | `test` | `refactor` | `chore` | `build` | `ci` | `perf` | `style` | `revert`

### Code Standards

Before opening a PR, ensure all of these pass:

```bash
make check   # gofmt + golangci-lint + license-header check
make test    # unit tests with -race -cover
```

Every non-generated Go source file (outside `gen/` and `vendor/`) must carry these two header lines before the `package` declaration:

```go
// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT
```

`make check` will fail if any checked file is missing them (generated files in `gen/` are excluded).

### Pull Request Workflow

- Work on a feature branch created from `main`.
- Pre-PR review and preflight: follow the `## Pre-PR review` section of CLAUDE.md.
- PR title must follow `<type>(<scope>): <summary>` format; append `[LFXV2-XXXX]` only when a relevant Jira ticket exists.

### API Changes

When changing the API:
1. Edit files in `design/` (never edit `gen/` directly)
2. Run `make apigen` to regenerate
3. Run `make verify` to confirm generated code is current
4. Commit both the design changes and the regenerated files

## 🔒 Dependency vulnerability scanning

MegaLinter's OSV scan is blocking. Its bundled analyzer is built with Go 1.26 and cannot load this service's Go 1.27 module, so `.mega-linter.yml` turns Go call analysis off and findings match by dependency version: any known vulnerability in a dependency version fails the check, reachable or not (see [Go version](CLAUDE.md#go-version) in `CLAUDE.md`). The `govulncheck` step in the build workflow still checks reachability. Do not disable scanning or downgrade the Go minor to work around it.

`osv-scanner.toml` holds time-limited exceptions, only for advisories whose OSV record is wrong about an installed version.

When a scanner table appears to report an installed version as already fixed, inspect the complete affected ranges in its JSON output and the source advisory:

```bash
osv-scanner scan source --format json --no-call-analysis=go \
  --experimental-exclude .git --experimental-exclude cmd/meeting-api/kodata \
  --experimental-exclude megalinter-reports --experimental-exclude templates \
  --recursive .
```

For example, the [verified GO-2026-6278 record][websocket-advisory] includes a reintroduced affected range at `gorilla/websocket` `v1.5.3`, fixed at `v1.5.4-0.20240701034025-d67f41855da4`. The [upstream fix][websocket-mask-fix] postdates the `v1.5.3` tag, so `go.mod` pins that exact fix commit for this indirect dependency instead of suppressing the advisory. A single fixed-version table cell or stale lookup response is not evidence that a package is unaffected.

[websocket-advisory]: https://raw.githubusercontent.com/golang/vulndb/0db6d52dd97bd2ece1030efae06302b118182e83/data/osv/GO-2026-6278.json
[websocket-mask-fix]: https://github.com/gorilla/websocket/commit/d67f41855da42d7bccd9ef050c49f7e54e783b95

## 📄 License

This project is licensed under the MIT License — see the [LICENSE](LICENSE) file for details.
