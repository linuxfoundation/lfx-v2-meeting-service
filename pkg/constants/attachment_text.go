// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package constants

import "time"

// Bounds of the attachment text routes
// (GET /itx/meetings/{meeting_id}/attachments/{attachment_id}/text and its past-meeting
// twin) and of the in-memory text cache they share with the transcript route. The
// settings marked "environment" can be changed per deployment (see cmd/meeting-api
// config.go); the values here are their defaults.
const (
	// AttachmentTextFetchTimeout bounds the fetch of one attachment file, body included.
	AttachmentTextFetchTimeout = 30 * time.Second

	// AttachmentTextMaxFileBytes caps the bytes of one attachment file: a file whose
	// recorded size is larger is refused before the download, and a download that
	// streams past it is refused too.
	AttachmentTextMaxFileBytes int64 = 25 * 1024 * 1024

	// AttachmentTextDefaultLimit, AttachmentTextMinLimit and AttachmentTextMaxLimit
	// bound the page size in characters.
	AttachmentTextDefaultLimit = 30000
	AttachmentTextMinLimit     = 1000
	AttachmentTextMaxLimit     = 36000

	// AttachmentTextBreakWindow is the tail of a page, in characters, where the page
	// ends at the last line break, else the last whitespace.
	AttachmentTextBreakWindow = 2000

	// AttachmentTextMaxChars caps the characters of one file's extracted text.
	AttachmentTextMaxChars = 2_000_000

	// AttachmentTextMaxZipEntries and AttachmentTextMaxZipBytes bound a .docx or
	// .pptx archive: its entry count and the bytes decompressed from it.
	AttachmentTextMaxZipEntries       = 5000
	AttachmentTextMaxZipBytes   int64 = 100 * 1024 * 1024

	// AttachmentTextExtractBudget is the time an extraction child process may run
	// before it is killed (environment: ATTACHMENT_TEXT_EXTRACT_BUDGET).
	AttachmentTextExtractBudget = 20 * time.Second

	// AttachmentTextExtractConcurrency is the number of extraction child processes a
	// pod runs at once (environment: ATTACHMENT_TEXT_EXTRACT_CONCURRENCY).
	AttachmentTextExtractConcurrency = 2

	// AttachmentTextExtractSlotWait is how long a request waits for a free extraction
	// slot before it answers 503 (environment: ATTACHMENT_TEXT_EXTRACT_SLOT_WAIT).
	AttachmentTextExtractSlotWait = 5 * time.Second

	// AttachmentTextExtractMemoryBytes is the memory one extraction child process
	// may add beyond its starting data segment, a hard limit (environment:
	// ATTACHMENT_TEXT_EXTRACT_MEMORY_MB, in MiB).
	AttachmentTextExtractMemoryBytes int64 = 128 * 1024 * 1024

	// AttachmentTextChildStartBytes is what one extraction child holds resident when it
	// starts, before it reads the file (measured: about 3 MiB of anonymous memory).
	AttachmentTextChildStartBytes int64 = 4 * 1024 * 1024

	// AttachmentTextServiceSlotBytes is what the service holds for one running
	// extraction: the child's output being decoded (up to MaxChars*6 bytes of JSON)
	// and the decoded text (up to MaxChars*4 bytes). The fetched file is on disk.
	AttachmentTextServiceSlotBytes int64 = 20 * 1024 * 1024

	// AttachmentTextServiceReserveBytes is the memory kept for everything else the
	// service does when the slots that fit under the container's limit are counted
	// (environment: ATTACHMENT_TEXT_SERVICE_RESERVE_MB, in MiB).
	AttachmentTextServiceReserveBytes int64 = 128 * 1024 * 1024

	// AttachmentTextMinCPUMillicores is the CPU limit below which the routes are off:
	// at 250m a 20-second budget is 5 seconds of CPU time (environment:
	// ATTACHMENT_TEXT_MIN_CPU_MILLICORES).
	AttachmentTextMinCPUMillicores int64 = 250

	// AttachmentTextTempDir is where each fetched file is written for the length of
	// its request (environment: ATTACHMENT_TEXT_TMP_DIR). The chart mounts an emptyDir
	// there, sized for the slots.
	AttachmentTextTempDir = "/tmp/attachment-text"

	// TextCacheTTL is how long a cached text lives from its load; reads do not renew it.
	TextCacheTTL = 15 * time.Minute

	// TextCacheMaxBytes bounds the cache's total size (environment:
	// TEXT_CACHE_MAX_MB, in MiB).
	TextCacheMaxBytes int64 = 32 * 1024 * 1024

	// TextCacheMaxEntryBytes is the largest entry the cache keeps; a larger text is
	// served but not kept.
	TextCacheMaxEntryBytes int64 = 10 * 1024 * 1024
)
