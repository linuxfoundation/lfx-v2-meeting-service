// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package design

import (
	. "goa.design/goa/v3/dsl" //nolint:staticcheck // ST1001: the recommended way of using the goa DSL package is with the . import
)

// Shared attribute definitions used by ITX types

func TitleAttribute() {
	Attribute("title", String, "The title of the meeting")
}

func StartTimeAttribute() {
	Attribute("start_time", String, "The start time of the meeting in RFC3339 format", func() {
		Example("2021-01-01T00:00:00Z")
		Format(FormatDateTime)
	})
}

func DurationAttribute() {
	Attribute("duration", Int, "The duration of the meeting in minutes", func() {
		Minimum(0)
		Maximum(600)
	})
}

func TimezoneAttribute() {
	Attribute("timezone", String, "The timezone of the meeting (e.g. 'America/New_York')")
}

func VisibilityAttribute() {
	Attribute("visibility", String, "The visibility of the meeting's existence to other users", func() {
		Enum("public", "private")
	})
}

func DescriptionAttribute() {
	Attribute("description", String, "The description of the meeting", func() {
		MaxLength(2000) // Zoom's Agenda max length
	})
}

func RestrictedAttribute() {
	Attribute("restricted", Boolean, "The restrictedness of joining the meeting (i.e. is the meeting restricted to only invited users or anyone?)")
}

func CommitteesAttribute() {
	Attribute("committees", ArrayOf(Committee), "The committees associated with the meeting")
}

// MaxCreateMeetingCommittees caps the committees on a create request; each one
// costs per-committee mapping and authorization lookups before ITX is called.
const MaxCreateMeetingCommittees = 50

// CreateCommitteesAttribute is CommitteesAttribute with the create-request cap.
func CreateCommitteesAttribute() {
	Attribute("committees", ArrayOf(Committee), "The committees associated with the meeting", func() {
		MaxLength(MaxCreateMeetingCommittees)
	})
}

func MeetingTypeAttribute() {
	Attribute("meeting_type", String, "The type of meeting", func() {
		Enum("Board", "Maintainers", "Marketing", "Technical", "Legal", "Other", "None")
	})
}

func EarlyJoinTimeMinutesAttribute() {
	Attribute("early_join_time_minutes", Int, "The number of minutes that users are allowed to join the meeting early", func() {
		Minimum(10)
		Maximum(60)
	})
}

func RecordingEnabledAttribute() {
	Attribute("recording_enabled", Boolean, "Whether recording is enabled for the meeting")
}

func TranscriptEnabledAttribute() {
	Attribute("transcript_enabled", Boolean, "Whether transcription is enabled for the meeting")
}

func YoutubeUploadEnabledAttribute() {
	Attribute("youtube_upload_enabled", Boolean, "Whether automatic youtube uploading is enabled for the meeting")
}

func ArtifactVisibilityAttribute() {
	Attribute("artifact_visibility", String, "The visibility of artifacts to users", func() {
		Enum("meeting_hosts", "meeting_participants", "public")
	})
}

func AISummaryEnabledAttribute() {
	Attribute("ai_summary_enabled", Boolean, "Whether Zoom AI Companion summary is enabled for the meeting")
}

func RequireAiSummaryApprovalAttribute() {
	Attribute("require_ai_summary_approval", Boolean, "Whether AI summary requires approval before being shared")
}

func NextOccurrenceStartTimeAttribute() {
	Attribute("next_occurrence_start_time", String, "RFC3339 start time of the next upcoming occurrence. Empty when no future occurrence exists.", func() {
		Example("2026-06-01T10:00:00Z")
		Format(FormatDateTime)
	})
}

func AutoEmailReminderEnabledAttribute() {
	Attribute("auto_email_reminder_enabled", Boolean, "Whether automatic email reminders are enabled for the meeting")
}

func AutoEmailReminderTimeAttribute() {
	Attribute("auto_email_reminder_time", Int, "Time in minutes before the meeting to send the automatic email reminder", func() {
		Minimum(120)
		Maximum(1440)
	})
}

func ShowMeetingAttendeesAttribute() {
	Attribute("show_meeting_attendees", Boolean, "Whether other guests are visible on the meeting page and in calendar invites")
}

func LastBulkRegistrantJobStatusAttribute() {
	Attribute("last_bulk_registrant_job_status", String, "Status of the last bulk registrant import job")
}

func LastBulkRegistrantsJobWarningCountAttribute() {
	Attribute("last_bulk_registrants_job_warning_count", Int, "Number of records with warnings in the last bulk registrant import job")
}

func EmailDeliveryErrorCountAttribute() {
	Attribute("email_delivery_error_count", Int, "Number of email delivery errors for the meeting")
}

func LastMailingListMembersSyncJobStatusAttribute() {
	Attribute("last_mailing_list_members_sync_job_status", String, "Status of the last mailing list members sync job")
}

func LastMailingListMembersSyncJobFailedCountAttribute() {
	Attribute("last_mailing_list_members_sync_job_failed_count", Int, "Number of failed records in the last mailing list members sync job")
}

func LastMailingListMembersSyncJobWarningCountAttribute() {
	Attribute("last_mailing_list_members_sync_job_warning_count", Int, "Number of records with warnings in the last mailing list members sync job")
}

func IsInviteResponsesEnabledAttribute() {
	Attribute("is_invite_responses_enabled", Boolean, "Whether invite responses (RSVP) are enabled for the meeting")
}

func ResponseCountYesAttribute() {
	Attribute("response_count_yes", Int, "Number of 'yes' RSVP responses for the meeting")
}

func ResponseCountMaybeAttribute() {
	Attribute("response_count_maybe", Int, "Number of 'maybe' RSVP responses for the meeting")
}

func ResponseCountNoAttribute() {
	Attribute("response_count_no", Int, "Number of 'no' RSVP responses for the meeting")
}

func RecurrenceAttribute() {
	Attribute("recurrence", Recurrence, "The recurrence of the meeting")
}

func OwnerAttribute() {
	Attribute("owner", ITXUser, "The single user responsible for this meeting. Defaults to the creator on creation; omitting the field on update preserves the stored owner.")
}

func UpdateNoteAttribute() {
	Attribute("update_note", String, "An optional note to include in the meeting update notification emails sent to registrants", func() {
		MaxLength(500)
	})
}

// AllowedVotingStatus is the set of valid voting status filters for committee members.
var AllowedVotingStatus = Type("AllowedVotingStatus", String, func() {
	Description("Voting status filter for committee members")
	Enum("voting_rep", "alt_voting_rep", "observer", "emeritus", "none")
})

// Committee represents a committee associated with a meeting
var Committee = Type("Committee", func() {
	Description("A committee associated with a meeting")
	Attribute("uid", String, "Committee UID", func() {
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
		Format(FormatUUID)
	})
	Attribute("allowed_voting_statuses", ArrayOf(AllowedVotingStatus), "Allowed voting statuses for committee members")
})

// Recurrence represents meeting recurrence settings
var Recurrence = Type("Recurrence", func() {
	Description("Meeting recurrence settings")
	Attribute("type", Int, "Recurrence type: 1=Daily, 2=Weekly, 3=Monthly", func() {
		Enum(1, 2, 3)
		Example(2)
	})
	Attribute("repeat_interval", Int, "Repeat interval")
	Attribute("weekly_days", String, "Days of week for weekly recurrence")
	Attribute("monthly_day", Int, "Day of month for monthly recurrence")
	Attribute("monthly_week", Int, "Week of month for monthly recurrence")
	Attribute("monthly_week_day", Int, "Day of week for monthly recurrence")
	Attribute("end_times", Int, "Number of occurrences")
	Attribute("end_date_time", String, "End date/time in RFC3339", func() {
		Format(FormatDateTime)
	})
})

// ITXProjectUIDAttribute is the DSL attribute for project UID.
func ITXProjectUIDAttribute() {
	Attribute("project_uid", String, "The UID of the LF project", func() {
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
	})
}

// ITXZoomMeetingResponse represents the response from creating a Zoom meeting via ITX proxy
var ITXZoomMeetingResponse = Type("ITXZoomMeetingResponse", func() {
	Description("Response from creating a Zoom meeting through ITX API proxy")

	// Request fields echoed back
	ITXProjectUIDAttribute()
	TitleAttribute()
	StartTimeAttribute()
	DurationAttribute()
	TimezoneAttribute()
	VisibilityAttribute()
	DescriptionAttribute()
	RestrictedAttribute()
	CommitteesAttribute()
	MeetingTypeAttribute()
	EarlyJoinTimeMinutesAttribute()
	RecordingEnabledAttribute()
	TranscriptEnabledAttribute()
	YoutubeUploadEnabledAttribute()
	AISummaryEnabledAttribute()
	RequireAiSummaryApprovalAttribute()
	ArtifactVisibilityAttribute()
	RecurrenceAttribute()
	AutoEmailReminderEnabledAttribute()
	AutoEmailReminderTimeAttribute()
	ShowMeetingAttendeesAttribute()
	LastBulkRegistrantJobStatusAttribute()
	LastBulkRegistrantsJobWarningCountAttribute()
	EmailDeliveryErrorCountAttribute()
	IsInviteResponsesEnabledAttribute()
	ResponseCountYesAttribute()
	ResponseCountMaybeAttribute()
	ResponseCountNoAttribute()
	LastMailingListMembersSyncJobStatusAttribute()
	LastMailingListMembersSyncJobFailedCountAttribute()
	LastMailingListMembersSyncJobWarningCountAttribute()

	OwnerAttribute()

	NextOccurrenceStartTimeAttribute()

	// Read-only response fields from ITX
	Attribute("id", String, "Zoom meeting ID from ITX", func() {
		Example("1234567890")
	})
	Attribute("passcode", String, "Zoom meeting passcode", func() {
		Example("abc123")
	})
	Attribute("password", String, "UUID password for join page", func() {
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
		Format(FormatUUID)
	})
	Attribute("public_link", String, "Public meeting join URL", func() {
		Example("https://zoom-lfx.platform.linuxfoundation.org/meeting/1234567890")
		Format(FormatURI)
	})
	Attribute("created_at", String, "Creation timestamp (RFC3339)", func() {
		Example("2021-01-01T00:00:00Z")
		Format(FormatDateTime)
	})
	Attribute("modified_at", String, "Last modification timestamp (RFC3339)", func() {
		Example("2021-01-01T00:00:00Z")
		Format(FormatDateTime)
	})
	Attribute("occurrences", ArrayOf(ITXOccurrence), "Meeting occurrences (for recurring)")
	Attribute("registrant_count", Int, "Number of registrants")
	Attribute("response_resets", ArrayOf(ITXResponseReset), "Schedule changes after which earlier invite responses no longer apply")
})

// ITXResponseReset marks a schedule change after which earlier invite responses no longer apply
var ITXResponseReset = Type("ITXResponseReset", func() {
	Description("Schedule change after which invite responses recorded before reset_at no longer apply to the occurrences it covers")
	Attribute("from_occurrence_id", String, "First occurrence covered, as a Unix timestamp in seconds", func() {
		Example("1797552000")
	})
	Attribute("single_occurrence", Boolean, "When true the reset covers only from_occurrence_id; otherwise it covers that occurrence and all later ones")
	Attribute("reset_at", String, "RFC3339 time the reset was recorded, kept for troubleshooting", func() {
		Example("2026-12-16T00:10:40Z")
		Format(FormatDateTime)
	})
	Attribute("ics_sequence", Int, "SEQUENCE of the updated invite that asked guests to confirm again; a response counts only if it answered an invite with at least this SEQUENCE. Absent when not recorded", func() {
		Example(7)
	})
	Required("from_occurrence_id", "reset_at")
})

// ITXOccurrence represents a single occurrence from ITX response
var ITXOccurrence = Type("ITXOccurrence", func() {
	Description("Meeting occurrence from ITX")
	Attribute("occurrence_id", String, "Unix timestamp", func() {
		Example("1640995200")
	})
	Attribute("start_time", String, "RFC3339 start time", func() {
		Example("2021-01-01T10:00:00Z")
		Format(FormatDateTime)
	})
	Attribute("duration", Int, "Duration in minutes")
	Attribute("status", String, "available or cancel", func() {
		Enum("available", "cancel")
	})
	Attribute("registrant_count", Int, "Number of registrants for this occurrence")
	Attribute("title", String, "Title of this occurrence (ITX topic); may differ from the series title")
	Attribute("description", String, "Agenda of this occurrence (ITX agenda); may differ from the series description")
})

// ITXMeetingCountResponse represents the response from getting meeting count via ITX proxy
var ITXMeetingCountResponse = Type("ITXMeetingCountResponse", func() {
	Description("Response from getting meeting count through ITX API proxy")
	Attribute("meeting_count", Int, "Number of meetings for the project", func() {
		Example(42)
	})
	Required("meeting_count")
})

// ForbiddenError is the DSL type for a forbidden error (403).
var ForbiddenError = Type("ForbiddenError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("403")
	})
	Attribute("message", String, "Error message", func() {
		Example("Access forbidden.")
	})
	Required("code", "message")
})

// ITXUser represents a user in the ITX system
var ITXUser = Type("ITXUser", func() {
	Description("User information from ITX")
	Attribute("username", String, "Username", func() {
		Example("jdoe")
	})
	Attribute("name", String, "Full name", func() {
		Example("John Doe")
	})
	Attribute("email", String, "Email address", func() {
		Example("john.doe@example.com")
		Format(FormatEmail)
	})
	Attribute("profile_picture", String, "Profile picture URL", func() {
		Example("https://example.com/avatar.jpg")
		Format(FormatURI)
	})
})

// ITXZoomMeetingRegistrant represents a meeting registrant in ITX
var ITXZoomMeetingRegistrant = Type("ITXZoomMeetingRegistrant", func() {
	Description("Meeting registrant in ITX")

	// Read-only fields
	Attribute("uid", String, "Registrant UID (read-only)")
	Attribute("type", String, "Registrant type: direct or committee (read-only)", func() {
		Enum("direct", "committee")
	})

	// Identity fields
	Attribute("committee_uid", String, "Committee UID (for committee registrants)")
	Attribute("email", String, "Registrant email", func() {
		Format(FormatEmail)
		Example("bobsmith@gmail.com")
	})
	Attribute("username", String, "LF username", func() {
		Example("testuser")
	})
	Attribute("user_id", String, "LF user ID. Sent back on update so that ITX sees the user the registrant is already linked to; only honored on update", func() {
		Example("lfx-user-123")
	})

	// Personal info
	Attribute("first_name", String, "First name (required with email)", func() {
		Example("Bob")
	})
	Attribute("last_name", String, "Last name (required with email)", func() {
		Example("Smith")
	})
	Attribute("org", String, "Organization", func() {
		Example("google")
	})
	Attribute("job_title", String, "Job title", func() {
		Example("developer")
	})
	Attribute("profile_picture", String, "Profile picture URL")

	// Meeting settings
	Attribute("host", Boolean, "Access to host key for the meeting")
	Attribute("attendance", String, "Whether attendance is required or optional. Omitted on update keeps the stored value; omitted in responses means required", func() {
		Enum("required", "optional")
		Example("optional")
	})
	Attribute("occurrence", String, "Specific occurrence ID (blank = all occurrences)", func() {
		Example("1666848600")
	})

	// Tracking fields (read-only)
	Attribute("attended_occurrence_count", Int, "Number of meetings attended (read-only)")
	Attribute("total_occurrence_count", Int, "Total meetings registered (read-only)")
	Attribute("last_invite_received_time", String, "Last invite timestamp RFC3339 (read-only)")
	Attribute("last_invite_received_message_id", String, "Last email message ID (read-only)")
	Attribute("last_invite_delivery_status", String, "delivered or failed (read-only)")
	Attribute("last_invite_delivery_description", String, "Delivery status details (read-only)")

	// Audit fields (read-only)
	Attribute("created_at", String, "Creation timestamp RFC3339 (read-only)")
	Attribute("created_by", ITXUser, "Creator user info (read-only)")
	Attribute("modified_at", String, "Last modified timestamp RFC3339 (read-only)")
	Attribute("updated_by", ITXUser, "Last updater user info (read-only)")
})

// ITXZoomMeetingJoinLink represents a join link response from ITX
var ITXZoomMeetingJoinLink = Type("ITXZoomMeetingJoinLink", func() {
	Description("Zoom meeting join link from ITX API proxy")
	Attribute("link", String, "Zoom meeting join URL", func() {
		Example("https://zoom.us/j/1234567891?pwd=NTNubnB4bnpPTm9zT2VLZFJnQ1RkUT11")
		Format(FormatURI)
	})
	Required("link")
})

// ITXPastZoomMeeting represents a past meeting from ITX
var ITXPastZoomMeeting = Type("ITXPastZoomMeeting", func() {
	Description("Past Zoom meeting from ITX API proxy")

	// Identifiers (read-only)
	Attribute("id", String, "Past meeting ID (meeting_id or meeting_id-occurrence_id)", func() {
		Example("12343245463-1630560600000")
	})
	Attribute("meeting_id", String, "Zoom meeting ID", func() {
		Example("12343245463")
	})
	Attribute("occurrence_id", String, "Zoom occurrence ID (Unix timestamp)", func() {
		Example("1630560600000")
	})

	// Project association
	Attribute("project_uid", String, "LF project UID", func() {
		Example("a1234567-89ab-cdef-0123-456789abcdef")
		Format(FormatUUID)
	})

	// Meeting details
	Attribute("title", String, "Meeting title")
	Attribute("description", String, "Meeting description/agenda")
	Attribute("start_time", String, "Meeting start time (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-06-27T05:30:00Z")
	})
	Attribute("duration", Int, "Meeting duration in minutes")
	Attribute("timezone", String, "Meeting timezone", func() {
		Example("America/Los_Angeles")
	})
	Attribute("visibility", String, "Meeting visibility", func() {
		Enum("public", "private")
	})
	Attribute("restricted", Boolean, "Whether meeting was restricted to invited users only")
	Attribute("meeting_type", String, "Type of meeting", func() {
		Enum("Board", "Maintainers", "Marketing", "Technical", "Legal", "Other", "None")
	})

	// Committee association
	Attribute("committees", ArrayOf(Committee), "Committees associated with the past meeting")

	// Recording/Transcript settings
	Attribute("recording_enabled", Boolean, "Whether recording was enabled")
	Attribute("artifact_visibility", String, "Who has access to meeting artifacts", func() {
		Enum("meeting_hosts", "meeting_participants", "public")
	})
	Attribute("transcript_enabled", Boolean, "Whether transcription was enabled")

	// Metadata
	Attribute("is_manually_created", Boolean, "Whether past meeting was manually created")

	// Security
	Attribute("meeting_password", String, "ITX-generated UUID password used to secure the past meeting join page URL", func() {
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
		Format(FormatUUID)
	})
})

// SummaryDetail represents a detailed summary item with label and content
var SummaryDetail = Type("SummaryDetail", func() {
	Description("Detailed summary item with label and content")

	Attribute("label", String, "Summary label", func() {
		Example("Meeting Summary Label")
	})
	Attribute("summary", String, "Summary content", func() {
		Example("Meeting summary details")
	})

	Required("label", "summary")
})

// PastMeetingSummaryZoomConfig represents Zoom-specific configuration for a past meeting summary
var PastMeetingSummaryZoomConfig = Type("PastMeetingSummaryZoomConfig", func() {
	Description("Zoom-specific configuration for a past meeting summary")

	Attribute("meeting_id", String, "Zoom meeting ID", func() {
		Example("12343245463")
	})
	Attribute("meeting_uuid", String, "Zoom meeting UUID", func() {
		Example("aDYlohsHRtCd4ii1uC2+hA==")
	})
})

// SummaryMarkdownFormat names the format of a summary's content/edited_content: the
// markdown pkg/summaryformat renders and parses, the same text the search index carries.
const SummaryMarkdownFormat = "Summary markdown: `## Overview`, `## Key Topics` with `### <label>` sections, " +
	"`## Next Steps` with `- <step>` lines; the same text the search index carries in `content`/`edited_content`"

// SummaryMarkdownExample is a short sample in that format.
const SummaryMarkdownExample = "## Overview\nTeam discussed Q1 roadmap.\n\n## Key Topics\n### Feature Planning\nFocus on authentication improvements.\n\n## Next Steps\n- Schedule design review"

// SummaryData represents the actual AI-generated summary content
var SummaryData = Type("SummaryData", func() {
	Description("AI-generated summary content for a past meeting")

	Attribute("start_time", String, "Summary start time", func() {
		Format(FormatDateTime)
		Example("2024-01-15T10:00:00Z")
	})
	Attribute("end_time", String, "Summary end time", func() {
		Format(FormatDateTime)
		Example("2024-01-15T11:00:00Z")
	})
	Attribute("title", String, "Summary title", func() {
		Example("Weekly Team Standup Meeting")
	})
	Attribute("content", String, "The main AI-generated summary content. "+SummaryMarkdownFormat, func() {
		Example(SummaryMarkdownExample)
	})
	Attribute("doc_url", String, "URL to the full summary document", func() {
		Example("https://zoom.us/rec/summary/abc123")
	})
	Attribute("edited_content", String, "User-edited summary content. "+SummaryMarkdownFormat, func() {
		Example(SummaryMarkdownExample)
	})

	Required("start_time", "end_time")
})

// PastMeetingSummary represents an AI-generated summary for a past meeting occurrence
var PastMeetingSummary = Type("PastMeetingSummary", func() {
	Description("AI-generated summary for a past meeting occurrence")

	Attribute("uid", String, "The unique identifier of the summary", func() {
		Example("456e7890-e89b-12d3-a456-426614174000")
		Format(FormatUUID)
	})
	Attribute("past_meeting_id", String, "The past meeting identifier (meeting_id-occurrence_id)", func() {
		Example("12343245463-1630560600000")
	})
	Attribute("meeting_id", String, "The meeting identifier", func() {
		Example("12343245463")
	})
	Attribute("platform", String, "Meeting platform", func() {
		Enum("Zoom", "GoogleMeet", "MSTeams", "None")
		Example("Zoom")
	})
	Attribute("password", String, "Password for accessing the summary (if required)", func() {
		Example("abc123")
	})
	Attribute("zoom_config", PastMeetingSummaryZoomConfig, "Zoom-specific configuration")
	Attribute("summary_data", SummaryData, "The actual summary content")
	Attribute("requires_approval", Boolean, "Whether the summary requires approval", func() {
		Example(false)
	})
	Attribute("approved", Boolean, "Whether the summary has been approved", func() {
		Example(true)
	})
	Attribute("email_sent", Boolean, "Whether a summary notification e-mail has been sent; present only when the upstream provides it", func() {
		Example(true)
	})
	Attribute("created_at", String, "Creation timestamp (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2024-01-01T00:00:00Z")
	})
	Attribute("updated_at", String, "Update timestamp (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2024-01-01T00:00:00Z")
	})

	Required("uid", "past_meeting_id", "meeting_id", "platform", "summary_data",
		"requires_approval", "approved", "created_at", "updated_at")
})

// PastMeetingChatMessage is one message of a saved chat. The text is data as the
// provider wrote it; it is never interpreted by the service.
var PastMeetingChatMessage = Type("PastMeetingChatMessage", func() {
	Description("One message of the chat saved with a past meeting recording")
	Attribute("offset", String, "Elapsed time since the recording started, as written in the chat log (HH:MM:SS, possibly with fractional seconds)", func() {
		Example("00:12:34")
	})
	Attribute("sender", String, "Display name of the sender as written in the chat log", func() {
		Example("A. Person")
	})
	Attribute("recipient", String, "Recipient as written in the chat log; always Everyone, since only messages explicitly sent to everyone are returned", func() {
		Example("Everyone")
	})
	Attribute("text", String, "Message text, verbatim; multi-line messages keep their line breaks", func() {
		Example("Link to the agenda is in the invite")
	})
	Required("offset", "sender", "recipient", "text")
})

// PastMeetingChatSession is the chat of one recording session.
var PastMeetingChatSession = Type("PastMeetingChatSession", func() {
	Description("The chat saved with one recording session of a past meeting")
	Attribute("recording_start", String, "Start of the recording session (RFC3339); omitted when the recording record carries no parsable value", func() {
		Format(FormatDateTime)
		Example("2026-10-01T15:00:00Z")
	})
	Attribute("recording_end", String, "End of the recording session (RFC3339); omitted when the recording record carries no parsable value", func() {
		Format(FormatDateTime)
		Example("2026-10-01T16:02:11Z")
	})
	Attribute("message_count", Int, "Number of public (sent to everyone) messages parsed from the chat file, before limit and offset apply", func() {
		Minimum(0)
		Example(42)
	})
	Attribute("truncated", Boolean, "True when the chat file exceeded the byte cap or the message window ends before the last message", func() {
		Example(false)
	})
	Attribute("messages", ArrayOf(PastMeetingChatMessage), "The message window [offset, offset+limit); empty, not omitted, when there is none")
	Required("message_count", "truncated", "messages")
})

// PastMeetingChat is the saved chat of a past meeting. By contract it carries no
// link (download, play or share URL) and no password or passcode.
var PastMeetingChat = Type("PastMeetingChat", func() {
	Description("The chat saved with the recording of a past meeting, one session per CHAT file, ordered by recording start; only messages explicitly sent to everyone are returned")
	Attribute("meeting_and_occurrence_id", String, "The past meeting identifier", func() {
		Example("96365872728-1630560600000")
	})
	Attribute("sessions", ArrayOf(PastMeetingChatSession), "Recording sessions that saved a chat, ordered by recording_start")
	Required("meeting_and_occurrence_id", "sessions")
})

// PastMeetingTranscriptTurn is one speaker turn of a transcript. The text is data as
// the provider wrote it; it is never interpreted by the service.
var PastMeetingTranscriptTurn = Type("PastMeetingTranscriptTurn", func() {
	Description("A run of consecutive transcript cues by one speaker within one recording session, split at a cue boundary before it would reach 40,000 characters; " +
		"a single cue that alone reaches that bound is a turn of its own")
	Attribute("session", Int, "Index of the turn's recording session in sessions", func() {
		Minimum(0)
		Example(0)
	})
	Attribute("offset", String, "Start of the turn's first cue, elapsed since the session's recording started (HH:MM:SS)", func() {
		Example("00:12:34")
	})
	Attribute("speaker", String, "Display name of the speaker as written in the transcript; empty when the cues name none", func() {
		Example("A. Person")
	})
	Attribute("text", String, "The turn's text, verbatim apart from whitespace collapsed to single spaces", func() {
		Example("Let's start with the agenda.")
	})
	Required("session", "offset", "speaker", "text")
})

// PastMeetingTranscriptSession is one recording session of a transcript.
var PastMeetingTranscriptSession = Type("PastMeetingTranscriptSession", func() {
	Description("One recording session (one transcript file) of a past meeting")
	Attribute("recording_start", String, "Start of the recording session (RFC3339); omitted when the recording record carries no parsable value", func() {
		Format(FormatDateTime)
		Example("2026-10-01T15:00:00Z")
	})
	Attribute("recording_end", String, "End of the recording session (RFC3339); omitted when the recording record carries no parsable value", func() {
		Format(FormatDateTime)
		Example("2026-10-01T16:02:11Z")
	})
	Attribute("turn_count", Int, "Number of turns in the session", func() {
		Minimum(0)
		Example(412)
	})
	Required("turn_count")
})

// PastMeetingTranscript is one page of a past meeting's transcript. By contract it
// carries no link (download, play or share URL), no password or passcode, no file id
// or size, no session uuid and no host identifier.
var PastMeetingTranscript = Type("PastMeetingTranscript", func() {
	Description("One page of the transcript saved with the recording of a past meeting, in speaker turns over all sessions in recording order")
	Attribute("meeting_and_occurrence_id", String, "The past meeting identifier", func() {
		Example("96365872728-1630560600000")
	})
	Attribute("total_turns", Int, "Number of turns in the whole transcript", func() {
		Minimum(0)
		Example(412)
	})
	Attribute("offset", Int, "The requested offset", func() {
		Minimum(0)
		Example(0)
	})
	Attribute("next_offset", Int, "Offset of the first turn not returned; omitted when the page reaches the end", func() {
		Minimum(0)
		Example(180)
	})
	Attribute("truncated", Boolean, "True when a transcript file exceeded the byte cap and was cut at its last complete cue", func() {
		Example(false)
	})
	Attribute("speakers", ArrayOf(String), "Distinct speakers of the whole transcript, in order of first appearance", func() {
		Example([]string{"A. Person", "B. Person"})
	})
	Attribute("sessions", ArrayOf(PastMeetingTranscriptSession), "Recording sessions that saved a transcript, ordered by recording_start")
	Attribute("turns", ArrayOf(PastMeetingTranscriptTurn), "The page of turns; empty, not omitted, past the end")
	Required("meeting_and_occurrence_id", "total_turns", "offset", "truncated", "speakers", "sessions", "turns")
})

// ParticipantSession represents a single join/leave session
var ParticipantSession = Type("ParticipantSession", func() {
	Description("A single join/leave session of a participant in a meeting")
	Attribute("participant_uuid", String, "Zoom participant UUID")
	Attribute("join_time", String, "When the participant joined (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-06-27T05:30:37Z")
	})
	Attribute("leave_time", String, "When the participant left (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-06-27T05:59:12Z")
	})
	Attribute("leave_reason", String, "Reason for leaving")
})

// ITXPastMeetingParticipant represents a V2-style unified participant (invitee/attendee)
var ITXPastMeetingParticipant = Type("ITXPastMeetingParticipant", func() {
	Description("Past meeting participant - unified view of invitees and attendees from ITX API")

	// Identifiers
	Attribute("id", String, "Participant identifier (invitee_id or attendee_id or both)", func() {
		Example("ea1e8536-a985-4cf5-b981-a170927a1d11")
	})
	Attribute("invitee_id", String, "Invitee record UUID (if is_invited=true)", func() {
		Example("ea1e8536-a985-4cf5-b981-a170927a1d11")
	})
	Attribute("attendee_id", String, "Attendee record UUID (if is_attended=true)", func() {
		Example("fb2f9647-b096-5dg6-c092-b281938b2e22")
	})
	Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
		Example("99549310079-1747067400000")
	})
	Attribute("meeting_id", String, "Meeting ID", func() {
		Example("99549310079")
	})

	// Identity
	Attribute("email", String, "Primary email address", func() {
		Example("john.doe@example.com")
		Format(FormatEmail)
	})
	Attribute("first_name", String, "First name", func() {
		Example("John")
	})
	Attribute("last_name", String, "Last name", func() {
		Example("Doe")
	})
	Attribute("username", String, "LF SSO username", func() {
		Example("jdoe")
	})
	Attribute("lf_user_id", String, "LF user ID (Salesforce ID)", func() {
		Example("003P000001cRZVVI9A")
	})

	// Organization
	Attribute("org_name", String, "Organization name", func() {
		Example("Google")
	})
	Attribute("job_title", String, "Job title", func() {
		Example("Software Engineer")
	})
	Attribute("org_is_member", Boolean, "Whether org has LF membership")
	Attribute("org_is_project_member", Boolean, "Whether org has project membership")

	// Committee
	Attribute("committee_id", String, "Associated committee UUID", func() {
		Format(FormatUUID)
	})
	Attribute("committee_role", String, "Role within committee", func() {
		Example("Developer Seat")
	})
	Attribute("is_committee_member", Boolean, "Whether participant is a committee member")
	Attribute("committee_voting_status", String, "Voting status in committee", func() {
		Example("Voting Rep")
	})

	// Profile
	Attribute("avatar_url", String, "URL to profile picture", func() {
		Format(FormatURI)
		Example("https://avatars.example.com/jdoe.jpg")
	})

	// Participation flags
	Attribute("is_invited", Boolean, "Whether the participant was invited/registered to this past meeting", func() {
		Example(true)
	})
	Attribute("is_attended", Boolean, "Whether the participant attended this past meeting", func() {
		Example(true)
	})
	Attribute("is_verified", Boolean, "Whether the attendee has been verified (attendees only)")
	Attribute("is_unknown", Boolean, "Whether attendee is marked as unknown (attendees only)")
	Attribute("is_ai_reconciled", Boolean, "Whether the attendee record was updated via AI reconciliation (attendees only)")
	Attribute("is_auto_matched", Boolean, "Whether the attendee name was auto-matched to a registrant's email (attendees only)")
	Attribute("zoom_user_name", String, "Zoom display name of the attendee (attendees only)", func() {
		Example("John Doe")
	})
	Attribute("mapped_invitee_name", String, "Full name of the invitee the attendee was matched to (attendees only)", func() {
		Example("John Doe")
	})

	// Attendance tracking
	Attribute("sessions", ArrayOf(ParticipantSession), "Array of session objects with join/leave times (attendees only)")
	Attribute("average_attendance", Int, "Average attendance percentage (attendees only, calculated)", func() {
		Example(85)
	})

	// Audit fields
	Attribute("created_at", String, "Creation timestamp (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-06-27T05:30:00Z")
	})
	Attribute("created_by", ITXUser, "Creator user info")
	Attribute("modified_at", String, "Last modified timestamp (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-06-27T05:35:00Z")
	})
	Attribute("modified_by", ITXUser, "Last modifier user info")
})

// ============================================================================
// Meeting Response Types
// ============================================================================

// ITXMeetingResponseResult represents the result of submitting a meeting response
var ITXMeetingResponseResult = Type("ITXMeetingResponseResult", func() {
	Description("Result of submitting a meeting response through ITX API proxy")
	Attribute("id", String, "Unique identifier for this response record", func() {
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
		Format(FormatUUID)
	})
	Attribute("meeting_id", String, "The meeting ID this response belongs to", func() {
		Example("1234567890")
	})
	Attribute("registrant_id", String, "The registrant ID that submitted the response", func() {
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
		Format(FormatUUID)
	})
	Attribute("username", String, "Username of the registrant", func() {
		Example("jdoe")
	})
	Attribute("email", String, "Email of the registrant", func() {
		Example("john.doe@example.com")
		Format(FormatEmail)
	})
	Attribute("response", String, "The response value", func() {
		Enum("accepted", "declined", "maybe")
		Example("accepted")
	})
	Attribute("scope", String, "Which occurrences the response applies to", func() {
		Enum("single", "all", "this_and_following")
		Example("all")
	})
	Attribute("occurrence_id", String, "The specific occurrence ID (for single/this_and_following scope)", func() {
		Example("1640995200")
	})
	Attribute("created_at", String, "Creation timestamp (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-01-01T00:00:00Z")
	})
	Attribute("updated_at", String, "Last update timestamp (RFC3339)", func() {
		Format(FormatDateTime)
		Example("2021-01-01T00:00:00Z")
	})
	Attribute("ics_sequence", Int, "SEQUENCE of the invite the response answers. Absent when unknown", func() {
		Example(7)
	})
	Required("id", "meeting_id", "registrant_id", "response", "scope")
})

// ============================================================================
// Attachment Types
// ============================================================================

// ITXMeetingAttachmentRecord has exactly the fields of ITXMeetingAttachment. The attachment
// list returns it instead of ITXMeetingAttachment because Goa cannot deterministically order
// the generated body types when one type is both an array element and the attribute of the
// single-attachment GET result. Goa merges identical schemas, so the OpenAPI 3 specs name
// this type for the list items and for the single GET body; the wire JSON is the same.
var ITXMeetingAttachmentRecord = Type("ITXMeetingAttachmentRecord", func() {
	Extend(ITXMeetingAttachment)
})

// ITXMeetingAttachment represents a meeting attachment
var ITXMeetingAttachment = Type("ITXMeetingAttachment", func() {
	Description("Meeting attachment from ITX service")
	Attribute("uid", String, "Attachment ID", func() {
		Format(FormatUUID)
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
	})
	Attribute("meeting_id", String, "Meeting ID")
	Attribute("occurrence_id", String, "Occurrence this attachment is scoped to (the occurrence start time as a unix timestamp). Omitted when the attachment applies to all occurrences of the meeting", func() {
		Example("1788000000")
	})
	Attribute("type", String, "Attachment type", func() {
		Enum("file", "link")
		Example("file")
	})
	Attribute("source", String, "Attachment source origin", func() {
		Enum("api", "description")
		Example("api")
	})
	Attribute("category", String, "Attachment category", func() {
		Enum("Meeting Minutes", "Notes", "Presentation", "Other")
		Example("Presentation")
	})
	Attribute("link", String, "External link URL (for link-type attachments)")
	Attribute("name", String, "Attachment name or file name")
	Attribute("description", String, "Optional description of the attachment")
	Attribute("file_name", String, "File name (for file-type attachments)")
	Attribute("file_size", Int64, "File size in bytes (for file-type attachments)")
	Attribute("file_url", String, "S3 key path (for file-type attachments)")
	Attribute("file_uploaded", Boolean, "Whether the file has been uploaded to S3")
	Attribute("file_upload_status", String, "Upload status", func() {
		Enum("ongoing", "completed", "failed")
		Example("completed")
	})
	Attribute("file_content_type", String, "MIME type of the file")
	Attribute("created_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("created_by", ITXUser, "User who created the attachment")
	Attribute("updated_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("updated_by", ITXUser, "User who last updated the attachment")
	Attribute("file_uploaded_by", ITXUser, "User who uploaded the file")
	Attribute("file_uploaded_at", String, "ISO 8601 timestamp when file was uploaded", func() {
		Format(FormatDateTime)
	})
	Required("uid", "meeting_id", "type", "category", "name")
})

// ITXPastMeetingAttachment represents a past meeting attachment
var ITXPastMeetingAttachment = Type("ITXPastMeetingAttachment", func() {
	Description("Past meeting attachment from ITX service")
	Attribute("uid", String, "Attachment ID", func() {
		Format(FormatUUID)
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
	})
	Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
	Attribute("meeting_id", String, "Meeting ID")
	Attribute("type", String, "Attachment type", func() {
		Enum("file", "link")
		Example("file")
	})
	Attribute("source", String, "Attachment source origin", func() {
		Enum("api", "scheduled_meeting_api", "scheduled_meeting_description")
		Example("api")
	})
	Attribute("category", String, "Attachment category", func() {
		Enum("Meeting Minutes", "Notes", "Presentation", "Other")
		Example("Presentation")
	})
	Attribute("link", String, "External link URL (for link-type attachments)")
	Attribute("name", String, "Attachment name or file name")
	Attribute("description", String, "Optional description of the attachment")
	Attribute("file_name", String, "File name (for file-type attachments)")
	Attribute("file_size", Int64, "File size in bytes (for file-type attachments)")
	Attribute("file_url", String, "S3 key path (for file-type attachments)")
	Attribute("file_uploaded", Boolean, "Whether the file has been uploaded to S3")
	Attribute("file_upload_status", String, "Upload status", func() {
		Enum("ongoing", "completed", "failed")
		Example("completed")
	})
	Attribute("file_content_type", String, "MIME type of the file")
	Attribute("created_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("created_by", ITXUser, "User who created the attachment")
	Attribute("updated_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("updated_by", ITXUser, "User who last updated the attachment")
	Attribute("file_uploaded_by", ITXUser, "User who uploaded the file")
	Attribute("file_uploaded_at", String, "ISO 8601 timestamp when file was uploaded", func() {
		Format(FormatDateTime)
	})
	Required("uid", "meeting_and_occurrence_id", "meeting_id", "type", "category", "name")
})

// ITXMeetingAttachmentPresignResponse represents the presigned URL response for meeting attachments
var ITXMeetingAttachmentPresignResponse = Type("ITXMeetingAttachmentPresignResponse", func() {
	Description("Presigned URL response for meeting attachment upload")
	Attribute("uid", String, "Attachment ID", func() {
		Format(FormatUUID)
	})
	Attribute("meeting_id", String, "Meeting ID")
	Attribute("occurrence_id", String, "Occurrence this attachment is scoped to (unix timestamp). Omitted when the attachment applies to all occurrences")
	Attribute("type", String, "Attachment type (always 'file' for presign)")
	Attribute("category", String, "Attachment category")
	Attribute("name", String, "File name")
	Attribute("description", String, "Description")
	Attribute("file_name", String, "File name")
	Attribute("file_size", Int64, "File size in bytes")
	Attribute("file_url", String, "Presigned S3 PUT URL (valid for 60 minutes)")
	Attribute("file_upload_status", String, "Upload status (should be 'ongoing')")
	Attribute("file_content_type", String, "MIME type")
	Attribute("created_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("created_by", ITXUser, "User who created the attachment")
	Attribute("updated_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("updated_by", ITXUser, "User who last updated the attachment")
	Required("uid", "meeting_id", "file_url")
})

// ITXPastMeetingAttachmentPresignResponse represents the presigned URL response for past meeting attachments
var ITXPastMeetingAttachmentPresignResponse = Type("ITXPastMeetingAttachmentPresignResponse", func() {
	Description("Presigned URL response for past meeting attachment upload")
	Attribute("uid", String, "Attachment ID", func() {
		Format(FormatUUID)
	})
	Attribute("meeting_and_occurrence_id", String, "Meeting ID and occurrence timestamp")
	Attribute("meeting_id", String, "Meeting ID")
	Attribute("type", String, "Attachment type (always 'file' for presign)")
	Attribute("category", String, "Attachment category")
	Attribute("name", String, "File name")
	Attribute("description", String, "Description")
	Attribute("file_name", String, "File name")
	Attribute("file_size", Int64, "File size in bytes")
	Attribute("file_url", String, "Presigned S3 PUT URL (valid for 60 minutes)")
	Attribute("file_upload_status", String, "Upload status (should be 'ongoing')")
	Attribute("file_content_type", String, "MIME type")
	Attribute("created_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("created_by", ITXUser, "User who created the attachment")
	Attribute("updated_at", String, "ISO 8601 timestamp", func() {
		Format(FormatDateTime)
	})
	Attribute("updated_by", ITXUser, "User who last updated the attachment")
	Required("uid", "meeting_and_occurrence_id", "file_url")
})

// ITXAttachmentDownloadResponse represents the presigned download URL response
var ITXAttachmentDownloadResponse = Type("ITXAttachmentDownloadResponse", func() {
	Description("Presigned URL response for attachment download")
	Attribute("download_url", String, "Presigned S3 URL for file download (valid for 60 minutes)")
	Required("download_url")
})

// ITXAttachmentText is one page of the text of a meeting or past meeting attachment's file.
var ITXAttachmentText = Type("ITXAttachmentText", func() {
	Description("One page of the text extracted from an attachment's file. The response carries no file link, storage key or uploader identity")
	Attribute("attachment_id", String, "Attachment ID", func() {
		Format(FormatUUID)
		Example("7cad5a8d-19d0-41a4-81a6-043453daf9ee")
	})
	Attribute("name", String, "Attachment name, as recorded", func() {
		Example("Board deck Q4.pdf")
	})
	Attribute("file_content_type", String, "The file's media type, as recorded", func() {
		Example("application/pdf")
	})
	Attribute("page_count", Int, "Number of PDF pages or PowerPoint slides; omitted for other formats", func() {
		Example(24)
	})
	Attribute("total_chars", Int, "Number of characters (Unicode code points) of the whole extracted text", func() {
		Example(61234)
	})
	Attribute("offset", Int, "Character offset of the first character of text (the request's offset)", func() {
		Example(0)
	})
	Attribute("next_offset", Int, "Character offset of the first character not returned; omitted when this page reaches the end", func() {
		Example(29871)
	})
	Attribute("truncated", Boolean, "True when the extracted text was cut at the service's character cap, or a Word or PowerPoint file at its decompressed-size cap", func() {
		Example(false)
	})
	Attribute("text", String, "The page's text: at most limit characters starting at offset, ending at a line break or a space where one falls near the end of the window. Empty past the end. PDF pages are marked by a line [page N] and slides by [slide N]", func() {
		Example("[page 1]\nAgenda")
	})
	Required("attachment_id", "name", "file_content_type", "total_chars", "offset", "truncated", "text")
})
