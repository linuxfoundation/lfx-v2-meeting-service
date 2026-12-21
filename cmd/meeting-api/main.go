// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	_ "expvar"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // embed the IANA tzdata set: our runtime image (chainguard/static) ships no
	// /usr/share/zoneinfo, so time.LoadLocation would otherwise fail for every IANA zone name
	// (e.g. "unknown time zone America/Toronto") and silently empty out recurring meetings'
	// calculated occurrences (see lfx-self-serve-ops#2386).

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	apieventing "github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/eventing"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/cgrouplimits"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/extractproc"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/chatfile"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/eventing"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/idmapper"
	itxclient "github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/itx"
	natsinfra "github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/nats"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/userservice"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/logging"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/ratelimit"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/service"
	itxservice "github.com/linuxfoundation/lfx-v2-meeting-service/internal/service/itx"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textcache"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/textextract"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/utils"
)

// Build-time variables set via ldflags
var (
	Version   = "dev"
	BuildTime = "unknown"
	GitCommit = "unknown"
)

func main() {
	// The attachment text routes run each extraction in a child process of this
	// binary (internal/extractproc). That mode is checked first: it reads one file from
	// stdin, writes its text to stdout and exits, and starts nothing else.
	if extractproc.IsChild(os.Args) {
		os.Exit(extractproc.ChildMain(os.Args[2:], os.Stdout))
	}
	os.Exit(run())
}

func run() int {
	env := parseEnv()
	flags := parseFlags(env.Port)

	logging.InitStructureLogConfig()

	// Set up OpenTelemetry SDK.
	// Command-line/environment OTEL_SERVICE_VERSION takes precedence over
	// the build-time Version variable.
	otelConfig := utils.OTelConfigFromEnv()
	if otelConfig.ServiceVersion == "" {
		otelConfig.ServiceVersion = Version
	}
	otelShutdown, err := utils.SetupOTelSDKWithConfig(context.Background(), otelConfig)
	if err != nil {
		slog.With(logging.ErrKey, err).Error("error setting up OpenTelemetry SDK")
		return 1
	}
	// Handle shutdown properly so nothing leaks.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if shutdownErr := otelShutdown(ctx); shutdownErr != nil {
			slog.With(logging.ErrKey, shutdownErr).Error("error shutting down OpenTelemetry SDK")
		}
	}()

	jwtAuth, err := setupJWTAuth()
	if err != nil {
		slog.With(logging.ErrKey, err).Error("error setting up JWT authentication")
		return 1
	}

	// Setup graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)
	gracefulCloseWG := sync.WaitGroup{}

	// Initialize ID mapper for v1/v2 ID conversions
	var idMapper domain.IDMapper
	if env.IDMappingDisabled {
		slog.WarnContext(ctx, "ID mapping is DISABLED - using no-op mapper (IDs will pass through unchanged)")
		idMapper = idmapper.NewNoOpMapper()
	} else {
		// For ITX proxy, we still need ID mapping if NATS is available
		// Check if NATS_URL is set for ID mapping
		natsURL := os.Getenv("NATS_URL")
		if natsURL != "" {
			natsMapper, err := idmapper.NewNATSMapper(idmapper.Config{
				URL:              natsURL,
				Timeout:          5 * time.Second,
				StateDatabaseURL: env.EventConfig.StateDatabaseURL,
			})
			if err != nil {
				slog.With(logging.ErrKey, err).Warn("Failed to initialize NATS ID mapper, falling back to no-op mapper")
				idMapper = idmapper.NewNoOpMapper()
			} else {
				defer natsMapper.Close()
				idMapper = natsMapper
				slog.InfoContext(ctx, "ID mapping enabled - using NATS mapper for v1/v2 ID conversions")
			}
		} else {
			slog.WarnContext(ctx, "NATS_URL not set, using no-op ID mapper")
			idMapper = idmapper.NewNoOpMapper()
		}
	}

	natsURL := os.Getenv("NATS_URL")

	// User metadata reader (LFXV2-2809 / LFXV2-2821): resolves the requesting principal's
	// display profile (name/email/avatar) via the auth service, token-free, so ITX writes
	// (meetings, registrants, past meetings, invitees, attendees, summaries, attachments)
	// can stamp created_by / updated_by / modified_by. Shares its NATS connection with
	// userReader below, which resolves the LFX username self-registration needs from the
	// verified email (linuxfoundation/lfx-self-serve#3134) — the principal alone can be an
	// Auth0 "sub" rather than a real LFX username. Uses its own NATS connection since
	// it's needed regardless of whether ID mapping or event processing are enabled; nil
	// (and a warning) when NATS isn't configured or the connection fails, so writes still
	// work, just with audit fields limited to the JWT-derived username/email (profile
	// enrichment such as name/avatar is unavailable).
	var userMetadataReader domain.UserMetadataReader
	var userReader domain.UserReader
	var userMetadataNatsConn *natsgo.Conn
	if natsURL == "" {
		slog.WarnContext(ctx, "NATS_URL not set; ITX audit-stamp profile enrichment unavailable (created_by/updated_by/modified_by limited to JWT username/email)")
	} else {
		nc, err := natsgo.Connect(natsURL)
		if err != nil {
			slog.With(logging.ErrKey, err).WarnContext(ctx,
				"failed to connect to NATS for user metadata reader; ITX audit-stamp profile enrichment unavailable")
		} else {
			userMetadataNatsConn = nc
			userMetadataReader = natsinfra.NewUserMetadataReader(nc, slog.Default())
			userReader = natsinfra.NewUserReader(nc, slog.Default())
		}
	}
	if userMetadataNatsConn != nil {
		defer userMetadataNatsConn.Close()
	}

	// Initialize ITX proxy client and services
	itxProxyConfig := itxclient.Config{
		BaseURL:     env.ITXConfig.BaseURL,
		ClientID:    env.ITXConfig.ClientID,
		PrivateKey:  env.ITXConfig.PrivateKey,
		Auth0Domain: env.ITXConfig.Auth0Domain,
		Audience:    env.ITXConfig.Audience,
		Timeout:     30 * time.Second,
	}
	itxClient := itxclient.NewClient(itxProxyConfig)
	// Committee authorizer: checks FGA write access on newly added committees
	// during UpdateMeeting, and on every committee plus project meetings_creator
	// access during CreateMeeting. Uses its own NATS connection. When nil (NATS_URL not
	// configured), the per-committee check is skipped on UpdateMeeting and
	// CreateMeeting rejects requests that carry committees. When non-nil,
	// fga-sync RPC errors fail closed (503) rather than open.
	// If NATS_URL is set but the connection fails, the service refuses to start —
	// a degraded pod that skips committee checks would reopen the authorization bypass.
	// The same connection backs the past meeting authorizer, which gates reads of
	// AI summaries awaiting approval to organizers. When it is nil, those reads
	// are denied rather than allowed.
	var committeeAuthz domain.CommitteeAuthorizer
	var pastMeetingAuthz domain.PastMeetingAuthorizer
	var committeeAuthzNatsConn *natsgo.Conn
	if natsURL != "" {
		nc, err := natsgo.Connect(natsURL)
		if err != nil {
			slog.With(logging.ErrKey, err).ErrorContext(ctx,
				"failed to connect to NATS for committee authorizer; refusing to start with committee write-access checks disabled")
			return 1
		}
		committeeAuthzNatsConn = nc
		committeeAuthz = natsinfra.NewNATSCommitteeAuthorizer(nc)
		pastMeetingAuthz = natsinfra.NewNATSPastMeetingAuthorizer(nc)
	}
	if committeeAuthzNatsConn != nil {
		defer committeeAuthzNatsConn.Close()
	}

	// Recording record reader: the past-meeting chat route reads the recording record
	// from the v1-objects KV bucket on demand (the bucket the event pipeline watches),
	// over the same NATS connection as the authorizers. The bucket is bound lazily on
	// the first read, so a bucket that is unreachable at startup does not leave the
	// route unavailable until a restart. nil only when NATS is not configured; the
	// route then answers 503.
	var recordingRecords domain.RecordingRecordReader
	if committeeAuthzNatsConn != nil {
		recordingRecords = natsinfra.NewLazyRecordingRecordReader(v1ObjectsBucketBinder(committeeAuthzNatsConn), slog.Default())
	} else {
		slog.WarnContext(ctx, "NATS_URL not set; past meeting chat and transcript retrieval unavailable")
	}
	chatFileFetcher := chatfile.NewFetcher(constants.PastMeetingChatFetchTimeout, nil)

	itxMeetingService := itxservice.NewMeetingService(itxClient.Meetings(), itxClient.Registrants(), idMapper, userMetadataReader, committeeAuthz)
	itxRegistrantService := itxservice.NewRegistrantService(itxClient.Registrants(), itxClient.Meetings(), idMapper, userMetadataReader, userReader)
	itxPastMeetingService := itxservice.NewPastMeetingService(itxClient.PastMeetings(), itxClient.Meetings(), idMapper, userMetadataReader)
	itxPastMeetingSummaryService := itxservice.NewPastMeetingSummaryService(itxClient.PastMeetingSummaries(), userMetadataReader, pastMeetingAuthz)
	itxPastMeetingChatService := itxservice.NewPastMeetingChatService(recordingRecords, chatFileFetcher, constants.PastMeetingChatMaxBytes)
	// The transcript route reads the same record and fetches with the same fetcher and bounds.
	// One per-caller budget, one bound on fetches at once, and one text cache, for
	// every route that fetches a file to read as text: the transcript route and the
	// attachment text routes. The cache and the bound on fetches at once are sized from the container's
	// memory limit, read from its cgroup; the configured values are ceilings.
	containerLimits := readContainerLimits(ctx)
	configuredCacheBytes := parseTextCacheMaxBytes()
	textCacheBytes := textCacheBytesFor(configuredCacheBytes, containerLimits.MemoryBytes)
	if textCacheBytes < configuredCacheBytes {
		slog.WarnContext(ctx, "text cache bound lowered to fit the container's memory limit", "cache_bytes", textCacheBytes)
	}
	textCache := textcache.New(textCacheBytes, constants.TextCacheMaxEntryBytes, constants.TextCacheTTL)
	textServiceReserve := parseTextServiceReserveBytes()
	configuredPlaces := parseTextFetchMaxConcurrent()
	fetchBounds := textFetchBounds{
		limiter: ratelimit.New(parseTextFetchRateLimit(), constants.TextFetchRateWindow),
		places: textFetchPlacesFor(configuredPlaces, containerLimits.MemoryBytes, textServiceReserve,
			textCacheBytes, constants.TextFetchServiceBytes),
	}
	fetchBounds.gate = ratelimit.NewWaitingGate(fetchBounds.places, constants.TextFetchGateWait,
		constants.TextFetchWaitersPerPlace*fetchBounds.places)
	if fetchBounds.places != configuredPlaces {
		slog.WarnContext(ctx, "text fetch bound sized to the container's memory limit",
			"places", fetchBounds.places, "configured", configuredPlaces)
	}
	itxPastMeetingTranscriptService := itxservice.NewPastMeetingTranscriptService(recordingRecords, chatFileFetcher,
		constants.PastMeetingTranscriptMaxBytes, constants.PastMeetingTranscriptMaxPageChars).
		WithRecordLimit(constants.PastMeetingTranscriptMaxRecordBytes).
		WithFetchLimit(fetchBounds.limiter).WithFetchGate(fetchBounds.gate).WithCache(textCache)
	itxPastMeetingParticipantService := itxservice.NewPastMeetingParticipantService(itxClient.Participants(), idMapper, userMetadataReader)
	itxMeetingAttachmentService := itxservice.NewMeetingAttachmentService(itxClient.MeetingAttachments(), userMetadataReader)
	itxPastMeetingAttachmentService := itxservice.NewPastMeetingAttachmentService(itxClient.PastMeetingAttachments(), userMetadataReader)
	itxAttachmentTextService, extractionChildBytes := newAttachmentTextService(ctx, env.AttachmentTextConfig, containerLimits, itxClient,
		textCache, textCacheBytes, textServiceReserve, fetchBounds)
	// Go's limit leaves out what the extraction children may use of the container's.
	setGoMemoryLimit(ctx, containerLimits.MemoryBytes, extractionChildBytes)
	authService := service.NewAuthService(jwtAuth)
	slog.InfoContext(ctx, "ITX proxy client initialized")

	// Start invite_accepted subscriber independently of KV event processing.
	var inviteAcceptedSub *apieventing.InviteAcceptedSubscriber
	var inviteNatsConn *natsgo.Conn
	if env.InviteConfig.Enabled {
		if natsURL == "" {
			slog.WarnContext(ctx, "INVITES_ENABLED but NATS_URL not set; invite_accepted subscriber will not start")
		} else {
			nc, err := natsgo.Connect(natsURL)
			if err != nil {
				slog.With(logging.ErrKey, err).WarnContext(ctx,
					"failed to connect to NATS for invite_accepted subscriber; continuing without enrichment")
			} else {
				// The subscriber re-reads every invite from the invite service before it
				// asks ITX to bind an LFID to an email's Zoom records. That is defense in
				// depth, not a guarantee the event is genuine: the lookup reply travels
				// the same unauthenticated bus as the event. See the subscriber's doc
				// comment and docs/event-processing.md for the boundary.
				inviteLookup := natsinfra.NewInviteLookup(nc, slog.Default())
				sub := apieventing.NewInviteAcceptedSubscriber(nc, itxClient, inviteLookup, slog.Default())
				if err := sub.Start(ctx); err != nil {
					nc.Close()
					slog.With(logging.ErrKey, err).WarnContext(ctx,
						"failed to start invite_accepted subscriber; continuing without enrichment")
				} else {
					inviteNatsConn = nc
					inviteAcceptedSub = sub
				}
			}
		}
	}

	// Start preferred-email RPC responder (LFXV2-2599) independently of KV event processing.
	// It proxies get/set of a user's preferred meeting-invite email to the v1 user-service.
	preferredEmailResponder, preferredEmailNatsConn := startPreferredEmailResponder(ctx, env, natsURL)

	// Initialize event processor if enabled
	var eventProcessor *apieventing.EventProcessor
	var eventProcessorCancel context.CancelFunc

	if env.EventConfig.Enabled {
		slog.InfoContext(ctx, "initializing event processor")

		if natsURL == "" {
			slog.WarnContext(ctx, "EVENT_PROCESSING_ENABLED but NATS_URL not set, event processing will not start")
		} else {
			eventConfig := eventing.Config{
				NATSURL:          natsURL,
				ConsumerName:     env.EventConfig.ConsumerName,
				StreamName:       env.EventConfig.StreamName,
				FilterSubjects:   env.EventConfig.FilterSubjects,
				MaxDeliver:       env.EventConfig.MaxDeliver,
				AckWait:          env.EventConfig.AckWait,
				MaxAckPending:    env.EventConfig.MaxAckPending,
				StateDatabaseURL: env.EventConfig.StateDatabaseURL,
			}

			ep, err := apieventing.NewEventProcessor(eventConfig, idMapper, slog.Default().With("component", "event-processor"), env.InviteConfig)
			if err != nil {
				slog.With(logging.ErrKey, err).Error("failed to create event processor")
				return 1
			}
			eventProcessor = ep

			// Start event processor in background
			eventProcessorCtx, cancelFunc := context.WithCancel(ctx)
			eventProcessorCancel = cancelFunc

			go func() {
				if err := eventProcessor.Start(eventProcessorCtx); err != nil {
					slog.With(logging.ErrKey, err).Error("event processor stopped with error")
				}
			}()

			slog.InfoContext(ctx, "event processor started")
		}
	} else {
		slog.InfoContext(ctx, "event processing is disabled")
	}

	svc := NewMeetingsAPI(
		authService,
		itxMeetingService,
		itxRegistrantService,
		itxPastMeetingService,
		itxPastMeetingSummaryService,
		itxPastMeetingChatService,
		itxPastMeetingTranscriptService,
		itxPastMeetingParticipantService,
		itxMeetingAttachmentService,
		itxPastMeetingAttachmentService,
		itxAttachmentTextService,
	)

	httpServer := setupHTTPServer(flags, svc, &gracefulCloseWG)

	slog.InfoContext(ctx, "ITX meeting proxy service started",
		"version", Version,
		"build_time", BuildTime,
		"git_commit", GitCommit,
		"port", flags.Port,
	)

	// This next line blocks until SIGINT or SIGTERM is received.
	<-done

	gracefulShutdown(httpServer, &gracefulCloseWG, cancel, eventProcessor, eventProcessorCancel, inviteAcceptedSub, inviteNatsConn, preferredEmailResponder, preferredEmailNatsConn)

	return 0
}

// gracefulShutdown handles graceful shutdown of the application
func gracefulShutdown(
	httpServer *http.Server,
	gracefulCloseWG *sync.WaitGroup,
	cancel context.CancelFunc,
	eventProcessor *apieventing.EventProcessor,
	eventProcessorCancel context.CancelFunc,
	inviteAcceptedSub *apieventing.InviteAcceptedSubscriber,
	inviteNatsConn *natsgo.Conn,
	preferredEmailResponder *natsinfra.PreferredEmailResponder,
	preferredEmailNatsConn *natsgo.Conn,
) {
	if inviteAcceptedSub != nil {
		slog.Info("shutting down invite_accepted subscriber")
		inviteAcceptedSub.Stop()
	}
	if inviteNatsConn != nil && !inviteNatsConn.IsClosed() {
		if err := inviteNatsConn.Drain(); err != nil {
			slog.With(logging.ErrKey, err).Error("error draining invite NATS connection")
		}
	}

	if preferredEmailResponder != nil {
		slog.Info("shutting down preferred_email responder")
		preferredEmailResponder.Stop()
	}
	if preferredEmailNatsConn != nil && !preferredEmailNatsConn.IsClosed() {
		if err := preferredEmailNatsConn.Drain(); err != nil {
			slog.With(logging.ErrKey, err).Error("error draining preferred_email NATS connection")
		}
	}

	// Shutdown event processor first if it exists
	if eventProcessor != nil {
		slog.Info("shutting down event processor")
		if eventProcessorCancel != nil {
			eventProcessorCancel()
		}
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer shutdownCancel()
		if err := eventProcessor.Stop(shutdownCtx); err != nil {
			slog.With(logging.ErrKey, err).Error("error during event processor shutdown")
		}
	}

	// Cancel the background context.
	cancel()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		slog.With("addr", httpServer.Addr).Info("shutting down http server")
		if err := httpServer.Shutdown(ctx); err != nil {
			slog.With(logging.ErrKey, err).Error("http shutdown error")
		}
		// Decrement the wait group.
		gracefulCloseWG.Done()
	}()

	// Wait for the HTTP graceful shutdown
	gracefulCloseWG.Wait()
}

// v1ObjectsBucketBinder returns the binder the lazy recording record reader uses to
// open the v1-objects KV bucket over nc. The route is read-only and the rest of the
// service does not depend on the bucket, so a failed bind is retried on a later
// request rather than preventing startup.
func v1ObjectsBucketBinder(nc *natsgo.Conn) natsinfra.KeyValueBinder {
	return func(ctx context.Context) (natsinfra.KeyValueGetter, error) {
		js, err := jetstream.New(nc)
		if err != nil {
			return nil, err
		}
		return js.KeyValue(ctx, constants.V1ObjectsBucket)
	}
}

// startPreferredEmailResponder builds the user-service client and starts the preferred-email
// NATS responder (LFXV2-2599). It is best-effort: any missing config or startup failure is
// logged and the service continues without the responder (returns nil, nil).
func startPreferredEmailResponder(ctx context.Context, env environment, natsURL string) (*natsinfra.PreferredEmailResponder, *natsgo.Conn) {
	// Developer tooling: a local run sharing a NATS server with a deployed
	// instance keeps the responder off, so it does not join the queue group and
	// answer the cluster's requests with local code. Checked before any client
	// is built or any connection dialled.
	if !env.NATSRespondersEnabled {
		slog.InfoContext(ctx, "NATS_RESPONDERS_ENABLED=false; preferred_email RPC responder will not start")
		return nil, nil
	}
	if natsURL == "" {
		slog.InfoContext(ctx, "NATS_URL not set; preferred_email RPC responder will not start")
		return nil, nil
	}

	userServiceClient, err := userservice.NewClient(userservice.Config{
		BaseURL: env.UserServiceConfig.BaseURL,
		Timeout: 30 * time.Second,
	})
	if err != nil {
		slog.With(logging.ErrKey, err).WarnContext(ctx, "failed to create user-service client; preferred_email RPC responder will not start")
		return nil, nil
	}

	nc, err := natsgo.Connect(natsURL)
	if err != nil {
		slog.With(logging.ErrKey, err).WarnContext(ctx, "failed to connect to NATS for preferred_email responder; continuing without it")
		return nil, nil
	}

	preferredEmailService := service.NewPreferredEmailService(userServiceClient, slog.Default())
	responder := natsinfra.NewPreferredEmailResponder(nc, preferredEmailService, slog.Default())
	if err := responder.Start(ctx); err != nil {
		nc.Close()
		slog.With(logging.ErrKey, err).WarnContext(ctx, "failed to start preferred_email responder; continuing without it")
		return nil, nil
	}

	slog.InfoContext(ctx, "preferred_email RPC responder initialized")
	return responder, nc
}

// readContainerLimits reads the container's memory and CPU limits from its cgroup.
// Unknown limits are no limits: the text routes then run as configured, and that is
// logged.
func readContainerLimits(ctx context.Context) cgrouplimits.Limits {
	limits, err := cgrouplimits.Read(cgrouplimits.DefaultRoot)
	if err != nil {
		slog.With(logging.ErrKey, err).WarnContext(ctx, "container limits could not be read; the text routes run as configured")
		return cgrouplimits.Limits{}
	}
	return limits
}

// textCacheBytesFor bounds the shared text cache to an eighth of the container's
// memory limit, when one is set, so a small pod keeps a small cache.
func textCacheBytesFor(configured, memoryLimitBytes int64) int64 {
	if memoryLimitBytes > 0 && configured > memoryLimitBytes/8 {
		return memoryLimitBytes / 8
	}
	return configured
}

// textFetchPlacesFor sizes the bound on fetches at once from the container's
// memory limit, as many reads of perPlace bytes as fit beside the service's
// reserve and the text cache, never fewer than one (the route needs one to work
// at all) and never more than configured. configured 0 sets no ceiling. With no
// known limit, the configured value stands.
func textFetchPlacesFor(configured int, memoryLimitBytes, reserveBytes, cacheBytes, perPlaceBytes int64) int {
	if memoryLimitBytes <= 0 || perPlaceBytes <= 0 {
		return configured
	}
	fit := max(1, int((memoryLimitBytes-reserveBytes-cacheBytes)/perPlaceBytes))
	if configured > 0 && configured < fit {
		return configured
	}
	return fit
}

// goMemoryLimitFor is the Go memory limit for a container of memoryLimitBytes
// whose child processes may use childBytes of it: nine tenths of the rest, so
// the collector works harder before the container's limit is reached. 0 when
// the container's limit is unknown.
func goMemoryLimitFor(memoryLimitBytes, childBytes int64) int64 {
	rest := memoryLimitBytes - childBytes
	if memoryLimitBytes <= 0 || rest <= 0 {
		return 0
	}
	return rest / 10 * 9
}

// setGoMemoryLimit sets Go's memory limit from the container's, unless GOMEMLIMIT
// is set, in which case the runtime has already applied it.
func setGoMemoryLimit(ctx context.Context, memoryLimitBytes, childBytes int64) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	if limit := goMemoryLimitFor(memoryLimitBytes, childBytes); limit > 0 {
		debug.SetMemoryLimit(limit)
		slog.InfoContext(ctx, "Go memory limit set from the container's", "limit_bytes", limit)
	}
}

// textFetchBounds are the bounds shared by every route that fetches a file to read
// as text: the per-caller limit, and the gate on fetches at once with its number
// of places (0: no bound).
type textFetchBounds struct {
	limiter *ratelimit.Limiter
	gate    *ratelimit.Gate
	places  int
}

// newAttachmentTextService wires the attachment text routes: a fetcher with the
// attachment bounds, the extraction child processes, the shared text cache and the
// shared fetch bounds. It reads the container's limits first and runs only the
// extraction slots that fit under them, beside a transcript read in each fetch
// place the slots leave free; when none fits, or the extraction cannot be set up,
// the routes are off (503 "attachment text is not available in this
// environment") and the rest of the service runs as usual. Either is logged once.
//
// It also returns what the extraction children it runs may use of the
// container's memory, which Go's memory limit leaves out (0 when the routes are
// off).
func newAttachmentTextService(ctx context.Context, cfg attachmentTextConfig, limits cgrouplimits.Limits, itxClient *itxclient.Client,
	cache *textcache.Cache, cacheBytes, reserveBytes int64, bounds textFetchBounds) (*itxservice.AttachmentTextService, int64) {
	off := func(reason string) (*itxservice.AttachmentTextService, int64) {
		slog.WarnContext(ctx, "attachment text routes are off in this environment", "reason", reason)
		return newAttachmentTextServiceWith(itxClient, nil, cache, bounds), 0
	}

	slots, reason := extractproc.SlotsFor(limits.MemoryBytes, limits.CPUMillicores, extractproc.Needs{
		ReserveBytes:     reserveBytes,
		CacheBytes:       cacheBytes,
		SlotBytes:        cfg.ExtractMemoryBytes + constants.AttachmentTextChildStartBytes + constants.AttachmentTextServiceSlotBytes,
		FetchPlaces:      bounds.places,
		FetchBytes:       constants.TextFetchServiceBytes,
		MinCPUMillicores: cfg.MinCPUMillicores,
	}, cfg.ExtractConcurrency)
	if slots == 0 {
		return off(reason)
	}
	if reason != "" {
		slog.WarnContext(ctx, "attachment text runs fewer extraction slots than configured", "slots", slots, "reason", reason)
	}

	runner, err := extractproc.New(extractproc.Config{
		Concurrency:      slots,
		SlotWait:         cfg.ExtractSlotWait,
		Budget:           cfg.ExtractBudget,
		MemoryLimitBytes: cfg.ExtractMemoryBytes,
		TempDir:          cfg.TempDir,
		Limits: textextract.Limits{
			MaxChars:      constants.AttachmentTextMaxChars,
			MaxZipEntries: constants.AttachmentTextMaxZipEntries,
			MaxZipBytes:   constants.AttachmentTextMaxZipBytes,
		},
	})
	if err != nil {
		slog.With(logging.ErrKey, err).ErrorContext(ctx, "attachment text extraction could not be set up")
		return off("the extraction could not be set up")
	}
	slog.InfoContext(ctx, "attachment text routes are on", "slots", slots)
	childBytes := int64(slots) * (cfg.ExtractMemoryBytes + constants.AttachmentTextChildStartBytes)
	return newAttachmentTextServiceWith(itxClient, runner, cache, bounds), childBytes
}

// newAttachmentTextServiceWith builds the service on extractor (nil: routes off).
func newAttachmentTextServiceWith(itxClient *itxclient.Client, extractor itxservice.TextExtractor,
	cache *textcache.Cache, bounds textFetchBounds) *itxservice.AttachmentTextService {
	return itxservice.NewAttachmentTextService(
		itxClient.MeetingAttachments(),
		itxClient.PastMeetingAttachments(),
		chatfile.NewFetcher(constants.AttachmentTextFetchTimeout, nil),
		extractor,
		cache,
		itxservice.AttachmentTextConfig{
			MaxFileBytes: constants.AttachmentTextMaxFileBytes,
			BreakWindow:  constants.AttachmentTextBreakWindow,
		},
	).WithFetchLimit(bounds.limiter).WithFetchGate(bounds.gate)
}
