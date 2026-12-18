// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package constants

// Bounds of the past-meeting transcript route (GET /itx/past_meetings/{id}/transcript).
// The route fetches with the saved-chat route's fetcher, so the fetch timeout is
// PastMeetingChatFetchTimeout, and it shares that route's ID and limit bounds.
const (
	// RecordingFileTypeTranscript is the provider's file_type of a WebVTT
	// transcript in a recording record.
	RecordingFileTypeTranscript = "TRANSCRIPT"

	// PastMeetingTranscriptMaxBytes caps the bytes read from one TRANSCRIPT file; a
	// longer file is cut at the last complete cue and the response is marked truncated.
	PastMeetingTranscriptMaxBytes = PastMeetingChatMaxBytes

	// PastMeetingTranscriptMaxRecordBytes caps the bytes read from all the TRANSCRIPT
	// files of one record together, so one request's memory is bounded whatever
	// the number of files. A record over it is refused whole (503), never answered
	// with some of its sessions.
	PastMeetingTranscriptMaxRecordBytes = 8 << 20

	// PastMeetingTranscriptDefaultLimit is the turn window size when limit is omitted.
	PastMeetingTranscriptDefaultLimit = 500

	// PastMeetingTranscriptMaxLimit is the largest accepted limit.
	PastMeetingTranscriptMaxLimit = 2000

	// PastMeetingTranscriptMaxPageChars bounds one page: the window stops before the
	// turn that would bring the characters of its speakers and texts to this many,
	// and always holds at least one turn when any remain.
	PastMeetingTranscriptMaxPageChars = 40000
)
