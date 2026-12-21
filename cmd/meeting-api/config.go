// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"flag"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"time"

	apieventing "github.com/linuxfoundation/lfx-v2-meeting-service/cmd/meeting-api/eventing"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/logging"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
)

// flags are the command line flags for the meeting service.
type flags struct {
	Debug bool
	Port  string
	Bind  string
}

// environment are the environment variables for the meeting service.
type environment struct {
	Port               string
	LFXEnvironment     string
	ProjectLogoBaseURL string
	LFXAppOrigin       string
	ITXConfig          itxConfig
	UserServiceConfig  userServiceConfig
	IDMappingDisabled  bool
	// NATSRespondersEnabled starts the service's NATS request/reply responders
	// (today the preferred-email responder). A local run that shares a NATS
	// server with a deployed instance sets NATS_RESPONDERS_ENABLED=false so the
	// local process does not join the responders' queue groups and answer the
	// cluster's requests, while still using NATS for KV reads and publishing.
	NATSRespondersEnabled bool
	EventConfig           eventConfig
	InviteConfig          apieventing.InviteFeatureConfig
	AttachmentTextConfig  attachmentTextConfig
}

// attachmentTextConfig holds the settings of the attachment text routes' extraction
// child processes (the text cache and the service's reserve are shared with the
// transcript route: TEXT_CACHE_MAX_MB, TEXT_SERVICE_RESERVE_MB). Each has a default in
// pkg/constants; the memory budget they add is laid out in
// docs/api-contracts/itx-attachment-text-api.md.
type attachmentTextConfig struct {
	ExtractConcurrency int           // ATTACHMENT_TEXT_EXTRACT_CONCURRENCY
	ExtractMemoryBytes int64         // ATTACHMENT_TEXT_EXTRACT_MEMORY_MB
	ExtractBudget      time.Duration // ATTACHMENT_TEXT_EXTRACT_BUDGET
	ExtractSlotWait    time.Duration // ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT
	TempDir            string        // ATTACHMENT_TEXT_TMP_DIR
	MinCPUMillicores   int64         // ATTACHMENT_TEXT_MIN_CPU_MILLICORES
}

// itxConfig holds ITX proxy configuration
type itxConfig struct {
	BaseURL     string
	ClientID    string
	PrivateKey  string
	Auth0Domain string
	Audience    string
}

// userServiceConfig holds v1 user-service (API-gateway) client configuration for
// the preferred meeting-invite email RPC. The RPC calls user-service AS the user via a
// bearer token forwarded by self-serve, so only the gateway base URL is needed.
type userServiceConfig struct {
	BaseURL string
}

// eventConfig holds event processing configuration
type eventConfig struct {
	Enabled          bool
	ConsumerName     string
	StreamName       string
	FilterSubjects   []string
	MaxDeliver       int
	AckWait          time.Duration
	MaxAckPending    int
	StateDatabaseURL string
}

// parseFlags parses command line flags for the meeting service
func parseFlags(defaultPort string) flags {
	var debug = flag.Bool("d", false, "enable debug logging")
	var port = flag.String("p", defaultPort, "listen port")
	var bind = flag.String("bind", "*", "interface to bind on")

	flag.Usage = func() {
		flag.PrintDefaults()
		os.Exit(2)
	}
	flag.Parse()

	// Based on the debug flag, set the log level environment variable used by [log.InitStructureLogConfig]
	if *debug {
		err := os.Setenv("LOG_LEVEL", "debug")
		if err != nil {
			slog.With(logging.ErrKey, err).Error("error setting log level")
			os.Exit(1)
		}
	}

	return flags{
		Debug: *debug,
		Port:  *port,
		Bind:  *bind,
	}
}

// parseEnv parses environment variables for the meeting service
func parseEnv() environment {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	lfxEnvironment := normalizeLFXEnvironment(os.Getenv("LFX_ENVIRONMENT"))

	projectLogoBaseURL := os.Getenv("PROJECT_LOGO_BASE_URL")
	if projectLogoBaseURL != "" {
		// Validate that the provided URL is valid
		if _, err := url.Parse(projectLogoBaseURL); err != nil {
			slog.With(logging.ErrKey, err, "url", projectLogoBaseURL).Error("invalid PROJECT_LOGO_BASE_URL provided, using default")
			projectLogoBaseURL = ""
		}
	}

	if projectLogoBaseURL == "" {
		// Default to the existing S3 bucket pattern
		projectLogoBaseURL = "https://lfx-one-project-logos-png-" + lfxEnvironment + ".s3.us-west-2.amazonaws.com"
	}

	lfxAppOrigin := os.Getenv("LFX_APP_ORIGIN")

	idMappingDisabled := os.Getenv("ID_MAPPING_DISABLED") == "true"

	return environment{
		Port:                  port,
		LFXEnvironment:        lfxEnvironment,
		ProjectLogoBaseURL:    projectLogoBaseURL,
		LFXAppOrigin:          lfxAppOrigin,
		ITXConfig:             parseITXConfig(),
		UserServiceConfig:     parseUserServiceConfig(lfxEnvironment),
		IDMappingDisabled:     idMappingDisabled,
		NATSRespondersEnabled: parseNATSRespondersEnabled(),
		EventConfig:           parseEventConfig(),
		AttachmentTextConfig:  parseAttachmentTextConfig(),
		InviteConfig:          parseInviteConfig(lfxEnvironment),
	}
}

// parseNATSRespondersEnabled parses NATS_RESPONDERS_ENABLED with the same rule
// as EVENT_PROCESSING_ENABLED: only the exact value "false" disables, anything
// else (unset, "FALSE", "0") keeps the default of true.
func parseNATSRespondersEnabled() bool {
	return os.Getenv("NATS_RESPONDERS_ENABLED") != "false" // Default: true
}

// parseTextFetchRateLimit parses TEXT_FETCH_RATE_LIMIT, the fetching requests a
// caller may make per minute on the transcript and attachment text routes. Unset
// gives the default; 0 turns the limit off; a negative or unparsable value is
// logged and gives the default.
func parseTextFetchRateLimit() int {
	return parseNonNegativeInt("TEXT_FETCH_RATE_LIMIT", constants.TextFetchRateLimit)
}

// parseTextFetchMaxConcurrent parses TEXT_FETCH_MAX_CONCURRENT, the requests that
// may fetch and parse files at once on one replica, across all callers. Unset
// gives the default; 0 sets no bound; a negative or unparsable value is logged
// and gives the default.
func parseTextFetchMaxConcurrent() int {
	return parseNonNegativeInt("TEXT_FETCH_MAX_CONCURRENT", constants.TextFetchMaxConcurrent)
}

// parseTextCacheMaxBytes parses TEXT_CACHE_MAX_MB, the total size of the shared
// text cache in MiB. Unset gives the default; 0 caches nothing; a negative or
// unparsable value is logged and gives the default.
func parseTextCacheMaxBytes() int64 {
	const mib = 1 << 20
	return int64(parseNonNegativeInt("TEXT_CACHE_MAX_MB", int(constants.TextCacheMaxBytes/mib))) * mib
}

// parseTextServiceReserveBytes parses TEXT_SERVICE_RESERVE_MB, the memory kept for
// the rest of the service when the text routes' bounds are sized from the
// container's memory limit, in MiB. Unset, negative or unparsable gives the
// default (logged when invalid).
func parseTextServiceReserveBytes() int64 {
	const mib = 1 << 20
	return int64(parseNonNegativeInt("TEXT_SERVICE_RESERVE_MB", int(constants.TextServiceReserveBytes/mib))) * mib
}

// parseNonNegativeInt reads the environment variable name as an integer of 0 or
// more. Unset gives def; a negative or unparsable value is logged and gives def.
func parseNonNegativeInt(name string, def int) int {
	raw := os.Getenv(name)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		slog.Warn("invalid "+name+", using the default", "value", raw, "default", def)
		return def
	}
	return n
}

// normalizeLFXEnvironment maps raw LFX_ENVIRONMENT values to dev|staging|prod.
func normalizeLFXEnvironment(raw string) string {
	switch raw {
	case "dev", "development":
		return "dev"
	case "staging", "stg", "stage":
		return "staging"
	case "prod", "production":
		return "prod"
	default:
		return "prod"
	}
}

// parseITXConfig parses ITX proxy configuration from environment variables
func parseITXConfig() itxConfig {
	clientID := os.Getenv("ITX_CLIENT_ID")
	if clientID == "" {
		slog.Error("ITX_CLIENT_ID environment variable is required but not set")
		os.Exit(1)
	}

	privateKey := os.Getenv("ITX_CLIENT_PRIVATE_KEY")
	if privateKey == "" {
		slog.Error("ITX_CLIENT_PRIVATE_KEY environment variable is required but not set")
		os.Exit(1)
	}

	baseURL := os.Getenv("ITX_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.dev.itx.linuxfoundation.org"
	}

	auth0Domain := os.Getenv("ITX_AUTH0_DOMAIN")
	if auth0Domain == "" {
		auth0Domain = "linuxfoundation-dev.auth0.com"
	}

	audience := os.Getenv("ITX_AUDIENCE")
	if audience == "" {
		audience = "https://api.dev.itx.linuxfoundation.org/"
	}

	return itxConfig{
		BaseURL:     baseURL,
		ClientID:    clientID,
		PrivateKey:  privateKey,
		Auth0Domain: auth0Domain,
		Audience:    audience,
	}
}

// parseUserServiceConfig parses v1 user-service (API-gateway) configuration for the
// preferred meeting-invite email RPC. lfxEnvironment must be the normalized value from
// normalizeLFXEnvironment.
func parseUserServiceConfig(lfxEnvironment string) userServiceConfig {
	baseURL := os.Getenv("USER_SERVICE_BASE_URL")
	if baseURL == "" {
		switch lfxEnvironment {
		case "prod":
			baseURL = "https://api-gw.platform.linuxfoundation.org"
		case "staging":
			baseURL = "https://api-gw.staging.platform.linuxfoundation.org"
		default:
			baseURL = "https://api-gw.dev.platform.linuxfoundation.org"
		}
	}

	return userServiceConfig{BaseURL: baseURL}
}

// parseEventConfig parses event processing configuration from environment variables
func parseEventConfig() eventConfig {
	enabled := os.Getenv("EVENT_PROCESSING_ENABLED") != "false" // Default: true

	consumerName := os.Getenv("EVENT_CONSUMER_NAME")
	if consumerName == "" {
		consumerName = "meeting-service-kv-consumer"
	}

	streamName := os.Getenv("EVENT_STREAM_NAME")
	if streamName == "" {
		streamName = "KV_v1-objects"
	}

	// Filter to only the KV subjects this service handles
	filterSubjects := []string{
		"$KV.v1-objects.itx-zoom-meetings-v2.>",
		"$KV.v1-objects.itx-zoom-meetings-mappings-v2.>",
		"$KV.v1-objects.itx-zoom-meetings-registrants-v2.>",
		"$KV.v1-objects.itx-zoom-meetings-invite-responses-v2.>",
		"$KV.v1-objects.itx-zoom-meetings-attachments-v2.>",
		"$KV.v1-objects.itx-zoom-past-meetings.>",
		"$KV.v1-objects.itx-zoom-past-meetings-mappings.>",
		"$KV.v1-objects.itx-zoom-past-meetings-invitees.>",
		"$KV.v1-objects.itx-zoom-past-meetings-attendees.>",
		"$KV.v1-objects.itx-zoom-past-meetings-recordings.>",
		"$KV.v1-objects.itx-zoom-past-meetings-summaries.>",
		"$KV.v1-objects.itx-zoom-past-meetings-attachments.>",
	}

	maxDeliver := 8
	if maxDeliverStr := os.Getenv("EVENT_MAX_DELIVER"); maxDeliverStr != "" {
		if val, err := strconv.Atoi(maxDeliverStr); err == nil {
			maxDeliver = val
		}
	}

	ackWait := 30 * time.Second
	if ackWaitStr := os.Getenv("EVENT_ACK_WAIT"); ackWaitStr != "" {
		if val, err := time.ParseDuration(ackWaitStr); err == nil {
			ackWait = val
		}
	}

	maxAckPending := 1000
	if maxAckPendingStr := os.Getenv("EVENT_MAX_ACK_PENDING"); maxAckPendingStr != "" {
		if val, err := strconv.Atoi(maxAckPendingStr); err == nil {
			maxAckPending = val
		}
	}

	return eventConfig{
		Enabled:          enabled,
		ConsumerName:     consumerName,
		StreamName:       streamName,
		FilterSubjects:   filterSubjects,
		MaxDeliver:       maxDeliver,
		AckWait:          ackWait,
		MaxAckPending:    maxAckPending,
		StateDatabaseURL: os.Getenv("MEETING_STATE_DATABASE_URL"),
	}
}

// parseInviteConfig parses LFID invite feature configuration from environment variables.
// lfxEnvironment must be the normalized value from normalizeLFXEnvironment.
func parseInviteConfig(lfxEnvironment string) apieventing.InviteFeatureConfig {
	enabled := os.Getenv("INVITES_ENABLED") == "true"

	selfServeBaseURL := os.Getenv("LFX_SELF_SERVE_BASE_URL")
	if selfServeBaseURL == "" {
		switch lfxEnvironment {
		case "prod":
			selfServeBaseURL = "https://app.lfx.dev"
		case "staging":
			selfServeBaseURL = "https://app.staging.lfx.dev"
		default:
			selfServeBaseURL = "https://app.dev.lfx.dev"
		}
	}

	if enabled {
		parsed, err := url.ParseRequestURI(selfServeBaseURL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			logAttrs := []any{"url", selfServeBaseURL}
			if err != nil {
				logAttrs = append([]any{logging.ErrKey, err}, logAttrs...)
			}
			slog.With(logAttrs...).
				Warn("LFX_SELF_SERVE_BASE_URL is missing or invalid; outbound invite sending disabled (invite_accepted subscriber remains active)")
			selfServeBaseURL = ""
		}
	}

	return apieventing.InviteFeatureConfig{
		Enabled:          enabled,
		SelfServeBaseURL: selfServeBaseURL,
	}
}

// parseAttachmentTextConfig reads the attachment text settings. A value that is not a
// positive number (or, for the cache, zero or more) is logged and replaced by the
// default.
func parseAttachmentTextConfig() attachmentTextConfig {
	const mib = 1024 * 1024
	cfg := attachmentTextConfig{
		ExtractConcurrency: constants.AttachmentTextExtractConcurrency,
		ExtractMemoryBytes: constants.AttachmentTextExtractMemoryBytes,
		ExtractBudget:      constants.AttachmentTextExtractBudget,
		ExtractSlotWait:    constants.AttachmentTextExtractSlotWait,
		TempDir:            constants.AttachmentTextTempDir,
		MinCPUMillicores:   constants.AttachmentTextMinCPUMillicores,
	}
	if n, ok := envInt("ATTACHMENT_TEXT_EXTRACT_CONCURRENCY", 1); ok {
		cfg.ExtractConcurrency = n
	}
	if n, ok := envInt("ATTACHMENT_TEXT_EXTRACT_MEMORY_MB", 1); ok {
		cfg.ExtractMemoryBytes = int64(n) * mib
	}
	if d, ok := envDuration("ATTACHMENT_TEXT_EXTRACT_BUDGET"); ok {
		cfg.ExtractBudget = d
	}
	if d, ok := envDuration("ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT"); ok {
		cfg.ExtractSlotWait = d
	}
	if dir := os.Getenv("ATTACHMENT_TEXT_TMP_DIR"); dir != "" {
		cfg.TempDir = dir
	}
	if n, ok := envInt("ATTACHMENT_TEXT_MIN_CPU_MILLICORES", 0); ok {
		cfg.MinCPUMillicores = int64(n)
	}
	return cfg
}

// envInt reads an integer of at least minimum from the environment; ok is false
// when the variable is unset or invalid (logged).
func envInt(name string, minimum int) (int, bool) {
	raw := os.Getenv(name)
	if raw == "" {
		return 0, false
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minimum {
		slog.Warn("invalid setting, using the default", "name", name, "value", raw)
		return 0, false
	}
	return n, true
}

// envDuration reads a positive duration ("20s") from the environment; ok is false
// when the variable is unset or invalid (logged).
func envDuration(name string) (time.Duration, bool) {
	raw := os.Getenv(name)
	if raw == "" {
		return 0, false
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("invalid setting, using the default", "name", name, "value", raw)
		return 0, false
	}
	return d, true
}
