// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/constants"
)

func TestNormalizeLFXEnvironment(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"production", "prod"},
		{"prod", "prod"},
		{"", "prod"},
		{"stage", "staging"},
		{"stg", "staging"},
		{"staging", "staging"},
		{"development", "dev"},
		{"dev", "dev"},
		{"unknown", "prod"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			assert.Equal(t, tt.want, normalizeLFXEnvironment(tt.raw))
		})
	}
}

func TestParseUserServiceConfig_DefaultBaseURLPerEnvironment(t *testing.T) {
	tests := []struct {
		env  string
		want string
	}{
		{"prod", "https://api-gw.platform.linuxfoundation.org"},
		{"staging", "https://api-gw.staging.platform.linuxfoundation.org"},
		{"dev", "https://api-gw.dev.platform.linuxfoundation.org"},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			t.Setenv("USER_SERVICE_BASE_URL", "")
			got := parseUserServiceConfig(tt.env)
			assert.Equal(t, tt.want, got.BaseURL)
		})
	}
}

func TestParseUserServiceConfig_EnvOverridesDefault(t *testing.T) {
	t.Setenv("USER_SERVICE_BASE_URL", "https://api-gw.custom.example.org")
	got := parseUserServiceConfig("prod")
	assert.Equal(t, "https://api-gw.custom.example.org", got.BaseURL)
}

func TestParseInviteConfig_DefaultURLUsesNormalizedEnvironment(t *testing.T) {
	t.Setenv("INVITES_ENABLED", "true")
	t.Setenv("LFX_SELF_SERVE_BASE_URL", "")

	got := parseInviteConfig("prod")
	assert.Equal(t, "https://app.lfx.dev", got.SelfServeBaseURL)
	assert.True(t, got.Enabled)
}

func TestParseInviteConfig_InvalidURLDisablesOutboundOnly(t *testing.T) {
	t.Setenv("INVITES_ENABLED", "true")
	t.Setenv("LFX_SELF_SERVE_BASE_URL", "not-a-valid-url")

	got := parseInviteConfig("prod")
	assert.True(t, got.Enabled, "invite_accepted subscriber should remain enabled")
	assert.Empty(t, got.SelfServeBaseURL, "outbound invites disabled via empty return URL")
}

// TestParseNATSRespondersEnabled_SameRuleAsEventProcessingEnabled pins the
// switch's semantics to EVENT_PROCESSING_ENABLED's: only the exact value
// "false" disables; unset, "FALSE" and "0" keep the default of true.
func TestParseNATSRespondersEnabled_SameRuleAsEventProcessingEnabled(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value *string
		want  bool
	}{
		{name: "unset defaults to true", value: nil, want: true},
		{name: `"false" disables`, value: strPtr("false"), want: false},
		{name: `"FALSE" is not the switch`, value: strPtr("FALSE"), want: true},
		{name: `"0" is not the switch`, value: strPtr("0"), want: true},
		{name: `"true" enables`, value: strPtr("true"), want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.value == nil {
				t.Setenv("NATS_RESPONDERS_ENABLED", "")
				_ = os.Unsetenv("NATS_RESPONDERS_ENABLED")
			} else {
				t.Setenv("NATS_RESPONDERS_ENABLED", *tc.value)
			}
			assert.Equal(t, tc.want, parseNATSRespondersEnabled())
			// The same input gives the same answer for the switch this one mirrors.
			if tc.value == nil {
				t.Setenv("EVENT_PROCESSING_ENABLED", "")
				_ = os.Unsetenv("EVENT_PROCESSING_ENABLED")
			} else {
				t.Setenv("EVENT_PROCESSING_ENABLED", *tc.value)
			}
			assert.Equal(t, tc.want, parseEventConfig().Enabled)
		})
	}
}

func strPtr(s string) *string { return &s }

func TestParseTextFetchRateLimit(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        int
	}{
		{"unset gives the default", "", constants.TextFetchRateLimit},
		{"a positive value is the limit", "25", 25},
		{"zero turns the limit off", "0", 0},
		{"a negative value gives the default", "-3", constants.TextFetchRateLimit},
		{"an unparsable value gives the default", "ten", constants.TextFetchRateLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEXT_FETCH_RATE_LIMIT", tc.value)
			assert.Equal(t, tc.want, parseTextFetchRateLimit())
		})
	}
}

func TestParseAttachmentTextConfig(t *testing.T) {
	t.Run("unset gives the defaults", func(t *testing.T) {
		for _, name := range []string{"ATTACHMENT_TEXT_TMP_DIR", "ATTACHMENT_TEXT_MIN_CPU_MILLICORES"} {
			t.Setenv(name, "")
		}
		cfg := parseAttachmentTextConfig()
		assert.Equal(t, constants.AttachmentTextTempDir, cfg.TempDir)
		assert.Equal(t, constants.AttachmentTextMinCPUMillicores, cfg.MinCPUMillicores)
	})

	t.Run("set values are read; an invalid one gives the default", func(t *testing.T) {
		t.Setenv("ATTACHMENT_TEXT_TMP_DIR", "/scratch/text")
		t.Setenv("ATTACHMENT_TEXT_MIN_CPU_MILLICORES", "lots")
		cfg := parseAttachmentTextConfig()
		assert.Equal(t, "/scratch/text", cfg.TempDir)
		assert.Equal(t, constants.AttachmentTextMinCPUMillicores, cfg.MinCPUMillicores)
	})

	t.Run("zero turns the CPU check off", func(t *testing.T) {
		t.Setenv("ATTACHMENT_TEXT_MIN_CPU_MILLICORES", "0")
		assert.Zero(t, parseAttachmentTextConfig().MinCPUMillicores)
	})
}

func TestTextCacheBytesFor(t *testing.T) {
	const mib = int64(1024 * 1024)
	assert.Equal(t, 32*mib, textCacheBytesFor(32*mib, 0), "no limit: as configured")
	assert.Equal(t, 32*mib, textCacheBytesFor(32*mib, 512*mib), "the chart's default limit keeps the default")
	assert.Equal(t, 8*mib, textCacheBytesFor(32*mib, 64*mib), "a small limit lowers it to an eighth")
	assert.Equal(t, int64(0), textCacheBytesFor(0, 64*mib), "0 keeps nothing")
}

func TestParseTextFetchMaxConcurrent(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        int
	}{
		{"unset gives the default", "", constants.TextFetchMaxConcurrent},
		{"a positive value is the ceiling", "8", 8},
		{"zero sets no ceiling", "0", 0},
		{"a negative value gives the default", "-1", constants.TextFetchMaxConcurrent},
		{"an unparsable value gives the default", "many", constants.TextFetchMaxConcurrent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEXT_FETCH_MAX_CONCURRENT", tc.value)
			assert.Equal(t, tc.want, parseTextFetchMaxConcurrent())
		})
	}
}

func TestParseTextMemorySettings(t *testing.T) {
	const mib = 1 << 20
	for _, tc := range []struct {
		name, value string
		cache       int64
		reserve     int64
	}{
		{"unset gives the defaults", "", constants.TextCacheMaxBytes, constants.TextServiceReserveBytes},
		{"a value is in MiB", "48", 48 * mib, 48 * mib},
		{"zero is zero", "0", 0, 0},
		{"a negative value gives the default", "-4", constants.TextCacheMaxBytes, constants.TextServiceReserveBytes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TEXT_CACHE_MAX_MB", tc.value)
			t.Setenv("TEXT_SERVICE_RESERVE_MB", tc.value)
			assert.Equal(t, tc.cache, parseTextCacheMaxBytes())
			assert.Equal(t, tc.reserve, parseTextServiceReserveBytes())
		})
	}
}

// TestTextBoundsFromContainerMemory pins how the text routes' bounds follow the
// container's memory limit, with the figures the transcript contract states.
func TestTextBoundsFromContainerMemory(t *testing.T) {
	const mib = int64(1 << 20)
	places := func(configured int, limit int64) int {
		cache := textCacheBytesFor(constants.TextCacheMaxBytes, limit)
		return textFetchPlacesFor(configured, limit, constants.TextServiceReserveBytes, cache, constants.TextFetchServiceBytes)
	}

	t.Run("a 256 MiB pod: 32 MiB of cache, the configured 5 places, a Go limit of 230 MiB", func(t *testing.T) {
		assert.Equal(t, 32*mib, textCacheBytesFor(constants.TextCacheMaxBytes, 256*mib))
		assert.Equal(t, 5, places(constants.TextFetchMaxConcurrent, 256*mib))
		assert.Equal(t, 256*mib/10*9, goMemoryLimitFor(256*mib, 0)) // 230.4 MiB
	})
	t.Run("a smaller pod: fewer places than the configured 5", func(t *testing.T) {
		// (208 - 128 reserve - 26 cache, an eighth) / 16 per place.
		assert.Equal(t, 3, places(constants.TextFetchMaxConcurrent, 208*mib))
	})
	t.Run("no ceiling: as many places as fit", func(t *testing.T) {
		// (256 - 128 reserve - 32 cache) / 16 per place.
		assert.Equal(t, 6, places(0, 256*mib))
		assert.Equal(t, 3, places(8, 208*mib))
	})
	t.Run("a pod too small for one read still runs one", func(t *testing.T) {
		assert.Equal(t, 1, places(constants.TextFetchMaxConcurrent, 64*mib))
		assert.Equal(t, 1, places(0, 128*mib))
	})
	t.Run("no known limit: the configured value, and no Go limit", func(t *testing.T) {
		assert.Equal(t, constants.TextFetchMaxConcurrent, places(constants.TextFetchMaxConcurrent, 0))
		assert.Equal(t, 0, places(0, 0))
		assert.Equal(t, constants.TextCacheMaxBytes, textCacheBytesFor(constants.TextCacheMaxBytes, 0))
		assert.Zero(t, goMemoryLimitFor(0, 0))
	})
	t.Run("the Go limit leaves the children's memory out", func(t *testing.T) {
		assert.Equal(t, int64(368)*mib/10*9, goMemoryLimitFor(512*mib, 144*mib))
		assert.Zero(t, goMemoryLimitFor(128*mib, 256*mib))
	})
}
