// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import "time"

// PastMeetingTranscriptResponse is the proxy's own response for
// GET /itx/past_meetings/{past_meeting_id}/transcript. Like the saved-chat response
// it is not an ITX wire shape: the transcript is fetched from the recording provider
// and parsed by this service.
//
// By contract the response carries no link and no credential: no download_url,
// play_url, share_url, password or passcode, no file id or size, no session uuid and
// no host identifier. Keep it that way; a test marshals it from a record that has all
// of those set and asserts none appears.
type PastMeetingTranscriptResponse struct {
	MeetingAndOccurrenceID string `json:"meeting_and_occurrence_id"`
	// TotalTurns is the number of turns over all sessions, before the window.
	TotalTurns int `json:"total_turns"`
	// Offset echoes the requested offset.
	Offset int `json:"offset"`
	// NextOffset is the offset of the first turn not returned; nil when the window
	// reached the end.
	NextOffset *int `json:"next_offset,omitempty"`
	// Truncated is true when any TRANSCRIPT file exceeded the byte cap.
	Truncated bool `json:"truncated"`
	// Speakers are the distinct non-empty speakers of the whole transcript, in order
	// of first appearance.
	Speakers []string `json:"speakers"`
	// Sessions has one entry per TRANSCRIPT file, ordered by RecordingStart.
	Sessions []PastMeetingTranscriptSession `json:"sessions"`
	// Turns is the window of turns over all sessions. Never nil.
	Turns []PastMeetingTranscriptTurn `json:"turns"`
}

// PastMeetingTranscriptSession is one recording session (one TRANSCRIPT file).
type PastMeetingTranscriptSession struct {
	// RecordingStart and RecordingEnd come from the TRANSCRIPT file entry of the
	// recording record; a zero value means the record did not carry a parsable timestamp.
	RecordingStart time.Time `json:"recording_start"`
	RecordingEnd   time.Time `json:"recording_end"`
	// TurnCount is the number of turns parsed from the file.
	TurnCount int `json:"turn_count"`
}

// PastMeetingTranscriptTurn is a run of consecutive cues by one speaker within one
// session, split before it would reach the page's character bound. Text is data:
// returned as the provider wrote it, never interpreted.
type PastMeetingTranscriptTurn struct {
	// Session is the index of the turn's session in Sessions.
	Session int `json:"session"`
	// Offset is the first cue's start time (HH:MM:SS, elapsed in the session).
	Offset  string `json:"offset"`
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}
