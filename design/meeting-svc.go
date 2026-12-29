// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package design

import (
	. "goa.design/goa/v3/dsl" //nolint:staticcheck // ST1001: the recommended way of using the goa DSL package is with the . import
)

// JWTAuth is the DSL JWT security type for authentication.
var JWTAuth = JWTSecurity("jwt", func() {
	Description("Heimdall authorization")
})

var _ = Service("Meeting Service", func() {
	Description("The ITX Meeting Proxy service provides a lightweight proxy layer to the ITX Zoom API for LF projects.")

	Method("readyz", func() {
		Description("Check if the service is able to take inbound requests.")
		Meta("swagger:generate", "false")
		Result(Bytes, func() {
			Example("OK")
		})
		Error("ServiceUnavailable", ServiceUnavailableError, "Service is unavailable")
		HTTP(func() {
			GET("/readyz")
			Response(StatusOK, func() {
				ContentType("text/plain")
			})
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("livez", func() {
		Description("Check if the service is alive.")
		Meta("swagger:generate", "false")
		Result(Bytes, func() {
			Example("OK")
		})
		HTTP(func() {
			GET("/livez")
			Response(StatusOK, func() {
				ContentType("text/plain")
			})
		})
	})

	// ITX Zoom API Proxy endpoints
	Method("create-itx-meeting", func() {
		Description("Create a Zoom meeting through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			XSyncAttribute()
			// Request fields
			ITXProjectUIDAttribute()
			TitleAttribute()
			StartTimeAttribute()
			DurationAttribute()
			TimezoneAttribute()
			VisibilityAttribute()
			DescriptionAttribute()
			RestrictedAttribute()
			CreateCommitteesAttribute()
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
			OwnerAttribute()
			Required("project_uid", "title", "start_time", "duration", "timezone", "visibility")
		})

		Result(ITXZoomMeetingResponse)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("Conflict", ConflictError, "Conflict with existing meeting")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings")
			Param("version:v")
			Header("bearer_token:Authorization")
			Header("x_sync:X-Sync")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-meeting", func() {
		Description("Get a Zoom meeting through ITX API proxy. The ETag response header carries the meeting's revision for use as If-Match on update")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The Zoom meeting ID", func() {
				Example("1234567890")
			})
			Required("meeting_id")
		})

		Result(func() {
			Attribute("meeting", ITXZoomMeetingResponse)
			EtagAttribute()
			Required("meeting")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}")
			Param("version:v")
			Param("meeting_id")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("meeting")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-meeting", func() {
		Description("Delete a Zoom meeting through ITX API proxy. " +
			"Accepts an optional JSON body {\"note\": \"...\"} (at most 4000 characters) that is forwarded to ITX " +
			"with the cancellation. The body is read by hand so a request without one stays valid.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The Zoom meeting ID", func() {
				Example("1234567890")
			})
			Required("meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/meetings/{meeting_id}")
			Param("version:v")
			Param("meeting_id")
			Header("bearer_token:Authorization")
			// Goa treats a declared body as required, which would reject the existing body-less callers.
			SkipRequestBodyEncodeDecode()
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-meeting", func() {
		Description("Update a Zoom meeting through ITX API proxy. An optional If-Match header (the ETag from a GET) makes the update fail with 412 if it changed since it was read. " + IfMatchOptionalNote + " " +
			"Semantics: full replacement. Send the whole representation of the meeting, as returned by GET; the required fields are enforced. Exceptions: an omitted owner, show_meeting_attendees or auto_email_reminder_enabled keeps the stored value. ITX owns the persistence of any other omitted optional field. Sending back a GET body is not lossless for artifact access: artifact_visibility is one shared policy, applied on update to the recording, transcript and AI summary access of every artifact that is enabled, while a GET reports a single value (the first of recording, transcript and AI summary access that is set). If the stored access differs between artifacts, such as a public recording and a hosts-only transcript, an update that sends the GET value back makes them all the same. project_uid is immutable: a value that differs from the stored one returns 403.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			XSyncAttribute()
			Attribute("meeting_id", String, "The Zoom meeting ID", func() {
				Example("1234567890")
			})
			// Request fields (same as create)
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
			UpdateNoteAttribute()
			OwnerAttribute()
			IfMatchAttribute()
			Required("meeting_id", "project_uid", "title", "start_time", "duration", "timezone", "visibility")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("Conflict", ConflictError, "Conflict with existing meeting")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/meetings/{meeting_id}")
			Param("version:v")
			Param("meeting_id")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Header("x_sync:X-Sync")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-meeting-count", func() {
		Description("Get the count of Zoom meetings for a project through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			ITXProjectUIDAttribute()
			Required("project_uid")
		})

		Result(ITXMeetingCountResponse)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Project not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meeting_count")
			Param("version:v")
			Param("project_uid")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("create-itx-registrant", func() {
		Description("Create a meeting registrant through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Extend(ITXZoomMeetingRegistrant)
			Required("meeting_id")
		})

		Result(ITXZoomMeetingRegistrant)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("Conflict", ConflictError, "Registrant already exists")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/registrants")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("self-register-itx-meeting", func() {
		Description("Register the authenticated user for a meeting through ITX API proxy. Only public meetings are supported; private meetings return 403. Requires viewer access on the meeting.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("first_name", String, "First name", func() {
				Example("Bob")
			})
			Attribute("last_name", String, "Last name", func() {
				Example("Smith")
			})
			Attribute("org", String, "Organization", func() {
				Example("google")
			})
			Attribute("job_title", String, "Job title", func() {
				Example("developer")
			})
			Attribute("occurrence", String, "Specific occurrence ID to register for (blank = all occurrences)", func() {
				Example("1666848600")
			})
			Required("meeting_id", "first_name", "last_name")
		})

		Result(ITXZoomMeetingRegistrant)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Meeting is not public or is not accessible")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("Conflict", ConflictError, "Already registered for this meeting")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/registrants/self")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("self-unregister-itx-meeting", func() {
		Description("Unregister the authenticated user from a meeting through ITX API proxy. The caller must be the registrant themselves; you cannot unregister another user. Requires viewer access on the meeting.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant (must belong to the authenticated user)", func() {
				Example("zjkfsdfjdfhg")
			})
			Required("meeting_id", "registrant_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Registrant does not belong to the authenticated user")
		Error("NotFound", NotFoundError, "Meeting or registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/meetings/{meeting_id}/registrants/self")
			Param("version:v")
			Param("registrant_id")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-registrant", func() {
		Description("Get a meeting registrant through ITX API proxy. The ETag response header carries the registrant's revision for use as If-Match on update")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant", func() {
				Example("zjkfsdfjdfhg")
			})
			Required("meeting_id", "registrant_id")
		})

		Result(func() {
			Attribute("registrant", ITXZoomMeetingRegistrant)
			EtagAttribute()
			Required("registrant")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/registrants/{registrant_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("registrant")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-registrant", func() {
		Description("Update a meeting registrant through ITX API proxy. An optional If-Match header (the ETag from a GET) makes the update fail with 412 if it changed since it was read. " + IfMatchOptionalNote + " " +
			"Semantics: full replacement. Send the registrant's editable fields, the same ones as on create plus user_id. The read-only fields of a GET (id, type, counts, invite delivery and audit fields) are ignored, and an empty value or false is not sent to ITX. ITX owns the persistence of omitted optional fields, with one exception: an omitted attendance keeps the stored value. user_id and username must be sent back as stored: ITX rejects a changed or omitted value on a linked registrant with 400.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant", func() {
				Example("zjkfsdfjdfhg")
			})
			Extend(ITXZoomMeetingRegistrant)
			IfMatchAttribute()
			Required("meeting_id", "registrant_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Registrant not found")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/meetings/{meeting_id}/registrants/{registrant_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-registrant", func() {
		Description("Delete a meeting registrant through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant", func() {
				Example("zjkfsdfjdfhg")
			})
			Required("meeting_id", "registrant_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/meetings/{meeting_id}/registrants/{registrant_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-join-link", func() {
		Description("Get join link for a meeting through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("use_email", Boolean, "Use email for identification instead of user_id")
			Attribute("user_id", String, "LF user ID", func() {
				Example("user123")
			})
			Attribute("name", String, "User's full name", func() {
				Example("John Doe")
			})
			Attribute("email", String, "User's email address", func() {
				Example("john.doe@example.com")
				Format(FormatEmail)
			})
			Attribute("register", Boolean, "Register user as guest if not already registered")
			Required("meeting_id")
		})

		Result(ITXZoomMeetingJoinLink)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/join_link")
			Param("version:v")
			Param("use_email")
			Param("user_id")
			Param("name")
			Param("email")
			Param("register")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-registrant-ics", func() {
		Description("Get ICS calendar file for a meeting registrant through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant", func() {
				Example("zjkfsdfjdfhg")
			})
			Required("meeting_id", "registrant_id")
		})

		Result(Bytes)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/registrants/{registrant_id}/ics")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				ContentType("text/calendar")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("resend-itx-registrant-invitation", func() {
		Description("Resend meeting invitation to a registrant through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant", func() {
				Example("zjkfsdfjdfhg")
			})
			Required("meeting_id", "registrant_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/registrants/{registrant_id}/resend")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("self-resend-itx-registrant-invitation", func() {
		Description("Resend the meeting invitation to the authenticated user's own registrant record through ITX API proxy. The caller must be the registrant themselves; you cannot resend the invitation of another registrant. Requires viewer access on the meeting.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("registrant_id", String, "The ID of the registrant (must belong to the authenticated user)", func() {
				Example("zjkfsdfjdfhg")
			})
			Required("meeting_id", "registrant_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Registrant does not belong to the authenticated user")
		Error("NotFound", NotFoundError, "Meeting or registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/registrants/{registrant_id}/self_resend")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("resend-itx-meeting-invitations", func() {
		Description("Resend meeting invitations to all registrants through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("exclude_registrant_ids", ArrayOf(String), "Registrant IDs to exclude from resend", func() {
				Example([]string{"reg123", "reg456"})
			})
			Required("meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/resend")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("register-itx-committee-members", func() {
		Description("Register committee members to a meeting asynchronously through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Required("meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/register_committee_members")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-occurrence", func() {
		Description("Update a specific occurrence of a recurring meeting through ITX API proxy. An optional If-Match header (the ETag of a GET of the meeting) makes the update fail with 412 if the meeting changed since it was read. " + IfMatchOptionalNote + " " +
			"Semantics: targeted change of one occurrence, not a replacement of the meeting. Every body field is optional, and a field that is omitted is not sent to ITX, so this request does not change it. An empty topic or agenda counts as omitted, so neither can be cleared here. duration and start_time must be omitted to stay unchanged: a duration of 0 or an empty start_time fails validation with 400. recurrence is sent as one object: a partial recurrence sends an omitted type or repeat_interval as 0, so send those two whenever recurrence is sent. ITX owns the persistence of the occurrence.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("occurrence_id", String, "The ID of the occurrence (Unix timestamp)", func() {
				Example("1640995200")
			})
			Attribute("start_time", String, "Meeting start time in RFC3339 format", func() {
				Example("2024-01-15T10:00:00Z")
				Format(FormatDateTime)
			})
			Attribute("duration", Int, "Meeting duration in minutes", func() {
				Example(60)
				Minimum(1)
			})
			Attribute("topic", String, "Meeting topic/title")
			Attribute("agenda", String, "Meeting agenda/description")
			Attribute("recurrence", Recurrence, "Recurrence settings")
			IfMatchAttribute()
			Required("meeting_id", "occurrence_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting or occurrence not found")
		Error("Conflict", ConflictError, "Conflict reported by ITX, such as a concurrent change to the meeting")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/meetings/{meeting_id}/occurrences/{occurrence_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-occurrence", func() {
		Description("Delete a specific occurrence of a recurring meeting through ITX API proxy. " +
			"Accepts an optional JSON body {\"note\": \"...\"} (at most 4000 characters) that ITX includes in the " +
			"cancellation emails sent to registrants. The body is read by hand so a request without one stays valid.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The ID of the meeting", func() {
				Example("1234567890")
			})
			Attribute("occurrence_id", String, "The ID of the occurrence (Unix timestamp)", func() {
				Example("1640995200")
			})
			Required("meeting_id", "occurrence_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting or occurrence not found")
		Error("Conflict", ConflictError, "Conflict reported by ITX, such as a concurrent change to the meeting")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/meetings/{meeting_id}/occurrences/{occurrence_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			// Goa treats a declared body as required, which would reject the existing body-less callers.
			SkipRequestBodyEncodeDecode()
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("submit-itx-meeting-response", func() {
		Description("Submit a meeting response (invite response) for a meeting or occurrence through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "The Zoom meeting ID", func() {
				Example("98574728662")
			})
			Attribute("occurrence_id", String, "The occurrence ID for recurring meetings (concatenated with meeting_id as meeting_id-occurrence_id when calling ITX)", func() {
				Example("1772906400000")
			})
			Attribute("response", String, "The meeting response value", func() {
				Enum("accepted", "declined", "maybe")
				Example("accepted")
			})
			Attribute("scope", String, "Which occurrences the response applies to", func() {
				Enum("single", "all", "this_and_following")
				Example("single")
			})
			Attribute("registrant_id", String, "ID of the registrant submitting the response", func() {
				Example("ea1e8536-a985-4cf5-b981-a170927a1d11")
				Format(FormatUUID)
			})
			Required("meeting_id", "response", "scope", "registrant_id")
		})

		Result(ITXMeetingResponseResult)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting or registrant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/responses")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("create-itx-past-meeting", func() {
		Description("Create a past meeting through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()

			// Required fields
			Attribute("meeting_id", String, "Zoom meeting ID", func() {
				Example("12343245463")
				Pattern(`^[0-9]+$`)
			})
			Attribute("occurrence_id", String, "Zoom occurrence ID (Unix timestamp)", func() {
				Example("1630560600000")
				Pattern(`^[0-9]+$`)
			})
			ITXProjectUIDAttribute()
			StartTimeAttribute()
			DurationAttribute()
			TimezoneAttribute()

			// Optional fields
			DescriptionAttribute()
			RestrictedAttribute()
			CommitteesAttribute()
			MeetingTypeAttribute()
			RecordingEnabledAttribute()
			TranscriptEnabledAttribute()
			ArtifactVisibilityAttribute()
			VisibilityAttribute()
			TitleAttribute()

			Required("meeting_id", "occurrence_id", "project_uid", "start_time", "duration", "timezone")
		})

		Result(ITXPastZoomMeeting)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Project or meeting not found")
		Error("Conflict", ConflictError, "Past meeting already exists")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/past_meetings")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-past-meeting", func() {
		Description("Get a past meeting through ITX API proxy. The ETag response header carries the past meeting's revision for use as If-Match on update")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id or meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Required("past_meeting_id")
		})

		Result(func() {
			Attribute("past_meeting", ITXPastZoomMeeting)
			EtagAttribute()
			Required("past_meeting")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{past_meeting_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("past_meeting")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-past-meeting", func() {
		Description("Delete a past meeting through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id or meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Required("past_meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/past_meetings/{past_meeting_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// Past meeting recording, transcript and summary deletion. Each is proxied to ITX, which deletes the asset from
	// Zoom and keeps the record as a tombstone (deleted_at / deleted_by) so a late Zoom webhook cannot restore it.
	// The caller's identity is stamped by the service as deleted_by; none of the three takes a request body.
	Method("delete-itx-past-meeting-recording", func() {
		Description("Delete a past meeting's recording (the video, audio and chat files) through ITX API proxy. The files are moved to Zoom's trash. Deleting twice succeeds.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Required("past_meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting or recording not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/past_meetings/{past_meeting_id}/recording")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-past-meeting-transcript", func() {
		Description("Delete a past meeting's transcript through ITX API proxy. The transcript files are moved to Zoom's trash. Deleting twice succeeds.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Required("past_meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting or transcript not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/past_meetings/{past_meeting_id}/transcript")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// Restoring a deleted past meeting recording or transcript undoes the delete while Zoom still has the files in its
	// trash (30 days). ITX recovers the files and clears the tombstone. The caller is stamped by the service as
	// restored_by; neither takes a request body. Restoring something that is not deleted succeeds.
	Method("restore-itx-past-meeting-recording", func() {
		Description("Restore a past meeting's deleted recording through ITX API proxy. The files are recovered from Zoom's trash, which keeps them for 30 days. Restoring a recording that is not deleted succeeds.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Required("past_meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting or recording not found")
		Error("Conflict", ConflictError, "Zoom no longer has the files in its trash, so the recording cannot be restored")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/past_meetings/{past_meeting_id}/recording/restore")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("restore-itx-past-meeting-transcript", func() {
		Description("Restore a past meeting's deleted transcript through ITX API proxy. The files are recovered from Zoom's trash, which keeps them for 30 days. Restoring a transcript that is not deleted succeeds.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Required("past_meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting or transcript not found")
		Error("Conflict", ConflictError, "Zoom no longer has the files in its trash, so the transcript cannot be restored")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/past_meetings/{past_meeting_id}/transcript/restore")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Conflict", StatusConflict)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-past-meeting-summary", func() {
		Description("Delete a past meeting's AI summary through ITX API proxy. The summary is deleted from Zoom and its content is cleared from the record. Deleting twice succeeds.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("summary_uid", String, "Summary UID", func() {
				Example("456e7890-e89b-12d3-a456-426614174000")
				Format(FormatUUID)
			})
			Required("past_meeting_id", "summary_uid")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Summary not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-past-meeting", func() {
		Description("Update a past meeting through ITX API proxy. An optional If-Match header (the ETag from a GET) makes the update fail with 412 if it changed since it was read. " + IfMatchOptionalNote + " " +
			"Semantics: full replacement of the past meeting's editable attributes. Send the whole set of editable fields. artifact_visibility is one shared policy applied to both recording and transcript access, while a GET reports only the recording access, so sending it back can overwrite a different transcript access. A GET response is not a safe PUT body: GET can return meeting_type values (for example Board) that PUT rejects with 400, because PUT accepts only regular or webinar, so omit meeting_type or send one of those. Optional empty values and false are not sent to ITX, but meeting_id, occurrence_id, start_time, duration and timezone are always sent: when omitted they go to ITX as empty strings and 0, so omission does not preserve them and a client must send their current values on every update. meeting_id and project_uid are immutable: a value that differs from the stored one returns 403, and echoing the stored value is accepted. Which stored fields ITX leaves alone, because other writers own them, is owned by ITX.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id or meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("project_uid", String, "Project UID (v2)", func() {
				Example("a09eaa48-231b-43e5-93ba-91c2e0a0e5f1")
			})
			Attribute("meeting_id", String, "Zoom meeting ID", func() {
				Example("12343245463")
			})
			Attribute("occurrence_id", String, "Zoom occurrence ID", func() {
				Example("1630560600000")
			})
			Attribute("start_time", String, "Meeting start time in RFC3339 format", func() {
				Example("2024-01-15T10:00:00Z")
				Format(FormatDateTime)
			})
			Attribute("duration", Int, "Meeting duration in minutes", func() {
				Example(60)
				Minimum(1)
			})
			Attribute("timezone", String, "Meeting timezone", func() {
				Example("UTC")
			})
			Attribute("title", String, "Meeting title/topic")
			Attribute("description", String, "Meeting description/agenda")
			Attribute("restricted", Boolean, "Whether the meeting is restricted")
			Attribute("meeting_type", String, "Type of meeting (e.g., regular, webinar)", func() {
				Enum("regular", "webinar")
			})
			Attribute("visibility", String, "Meeting visibility", func() {
				Enum("public", "private")
			})
			Attribute("recording_enabled", Boolean, "Whether recording is enabled")
			Attribute("transcript_enabled", Boolean, "Whether transcript is enabled")
			Attribute("artifact_visibility", String, "Visibility of meeting artifacts (recordings, transcripts)", func() {
				Enum("meeting_hosts", "meeting_participants", "public")
			})
			Attribute("committees", ArrayOf(Committee), "Committees associated with the meeting")
			IfMatchAttribute()
			Required("past_meeting_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting not found")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/past_meetings/{past_meeting_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-past-meeting-summary", func() {
		Description("Get a specific past meeting summary through ITX API proxy. The ETag response header carries the summary's revision for use as If-Match on update")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("summary_uid", String, "Summary UID", func() {
				Example("456e7890-e89b-12d3-a456-426614174000")
				Format(FormatUUID)
			})
			Required("past_meeting_id", "summary_uid")
		})

		Result(func() {
			Attribute("summary", PastMeetingSummary)
			EtagAttribute()
			Required("summary")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Summary not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("summary")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-past-meeting-summary", func() {
		Description("Update a past meeting summary through ITX API proxy. An optional If-Match header (the ETag from a GET) makes the update fail with 412 if it changed since it was read. " + IfMatchOptionalNote + " " +
			"Semantics: targeted change of the edited content and the approval, not a replacement of the summary. Only edited_content and approved are accepted, and a field that is omitted is not sent to ITX, so this request does not change it. The generated summary content is read-only.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("summary_uid", String, "Summary UID", func() {
				Example("456e7890-e89b-12d3-a456-426614174000")
				Format(FormatUUID)
			})
			Attribute("edited_content", String, "User-edited summary content. "+SummaryMarkdownFormat+
				". Replaces the whole edited summary in ITX when present and non-empty; absent or empty leaves the edits untouched (approval-only update)", func() {
				Example(SummaryMarkdownExample)
			})
			Attribute("approved", Boolean, "Approval status")
			IfMatchAttribute()
			Required("past_meeting_id", "summary_uid")
		})

		Result(PastMeetingSummary)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Summary not found")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/past_meetings/{past_meeting_id}/summaries/{summary_uid}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// Past Meeting Chat Endpoint. The chat is not proxied from ITX: the service reads
	// the recording record, fetches the CHAT file(s) from the provider server side and
	// returns the parsed text. Authorization is Heimdall's recording_viewer check on
	// v1_past_meeting:{meeting_and_occurrence_id} (see the chart's ruleset).
	Method("get-itx-past-meeting-chat", func() {
		Description("Get the chat saved with a past meeting's recording, parsed into messages. " +
			"The response carries no provider link and no password. limit and offset apply to the messages of each session.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting ID (meeting_and_occurrence_id of the recording record)", func() {
				Example("96365872728-1630560600000")
			})
			Attribute("limit", Int, "Maximum number of messages returned per session", func() {
				Default(500)
				Minimum(1)
				Maximum(2000)
				Example(500)
			})
			Attribute("offset", Int, "Number of messages skipped per session before the window starts", func() {
				Default(0)
				Minimum(0)
				Example(0)
			})
			Required("meeting_and_occurrence_id")
		})

		Result(PastMeetingChat)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "No saved chat for this past meeting")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{meeting_and_occurrence_id}/chat")
			Param("version:v")
			Param("limit")
			Param("offset")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// Past Meeting Transcript Endpoint. Like the chat endpoint, the transcript is not
	// proxied from ITX: the service reads the recording record, fetches the TRANSCRIPT
	// file(s) from the provider server side, reading each as it arrives, and returns
	// them compacted into speaker turns. The parsed turns are kept for a short time in
	// the in-memory text cache, after the record read on each request; nothing is
	// stored or indexed. The path parameter keeps the name of the
	// DELETE and restore routes on the same path. Authorization is Heimdall's
	// transcript_viewer check on v1_past_meeting:{past_meeting_id} (see the chart's ruleset).
	Method("get-itx-past-meeting-transcript", func() {
		Description("Get the transcript saved with a past meeting's recording, compacted into speaker turns and paged. " +
			"The response carries no provider link and no password. limit and offset count turns over all sessions; " +
			"a page also stops before its speakers and texts reach 40,000 characters; a run of one speaker is split into turns " +
			"before it would reach that bound, so only a single cue that alone reaches it can exceed it.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id, the meeting_and_occurrence_id of the recording record)", func() {
				Example("96365872728-1630560600000")
			})
			Attribute("limit", Int, "Maximum number of turns returned", func() {
				Default(500)
				Minimum(1)
				Maximum(2000)
				Example(500)
			})
			Attribute("offset", Int, "Number of turns skipped, over all sessions, before the window starts", func() {
				Default(0)
				Minimum(0)
				Example(0)
			})
			Required("past_meeting_id")
		})

		Result(PastMeetingTranscript)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "No transcript for this past meeting")
		Error("Gone", GoneError, "The recording provider no longer serves the transcript")
		Error("TooManyRequests", TooManyRequestsError, "The caller fetched too many files in the last minute")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", TextFetchUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{past_meeting_id}/transcript")
			Param("version:v")
			Param("limit")
			Param("offset")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Gone", StatusGone)
			Response("TooManyRequests", StatusTooManyRequests, func() {
				Header("retry_after:Retry-After")
			})
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable, func() {
				Header("retry_after:Retry-After")
			})
		})
	})

	// Past Meeting Participant Endpoints (unified invitee/attendee interface)
	Method("create-itx-past-meeting-participant", func() {
		Description("Create a past meeting participant through ITX API proxy - routes to invitee and/or attendee endpoints based on flags")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id format)", func() {
				Example("12343245463-1630560600000")
			})

			// Identity fields - at least one required
			Attribute("email", String, "Email address", func() {
				Format(FormatEmail)
				Example("john.doe@example.com")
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

			// Organization fields
			Attribute("org_name", String, "Organization name", func() {
				Example("Google")
			})
			Attribute("job_title", String, "Job title", func() {
				Example("Software Engineer")
			})
			Attribute("org_is_member", Boolean, "Whether org has LF membership")
			Attribute("org_is_project_member", Boolean, "Whether org has project membership")

			// Committee fields
			Attribute("committee_id", String, "Associated committee UUID", func() {
				Format(FormatUUID)
			})
			Attribute("committee_role", String, "Role within committee", func() {
				Example("Developer Seat")
			})
			Attribute("committee_voting_status", String, "Voting status in committee", func() {
				Example("Voting Rep")
			})

			// Profile
			Attribute("avatar_url", String, "URL to profile picture", func() {
				Format(FormatURI)
				Example("https://avatars.example.com/jdoe.jpg")
			})

			// Participation flags
			Attribute("is_invited", Boolean, "Whether the participant was invited/registered - creates invitee record if true", func() {
				Example(true)
			})
			Attribute("is_attended", Boolean, "Whether the participant attended - creates attendee record if true", func() {
				Example(true)
			})

			// Attendee-specific fields
			Attribute("is_verified", Boolean, "Whether the attendee has been verified (attendee only)")
			Attribute("is_unknown", Boolean, "Whether attendee is marked as unknown (attendee only)")
			Attribute("is_ai_reconciled", Boolean, "Whether the attendee record was last updated via AI reconciliation (attendee only)")
			Attribute("is_auto_matched", Boolean, "Whether the attendee was automatically matched to an invitee by name (attendee only)")
			Attribute("zoom_user_name", String, "Zoom display name of the attendee (attendee only)", func() {
				Example("John D. (Zoom)")
			})
			Attribute("mapped_invitee_name", String, "Full name of the invitee the attendee was matched to (attendee only)", func() {
				Example("John Doe")
			})
			Attribute("sessions", ArrayOf(ParticipantSession), "Array of session objects with join/leave times (attendee only)")

			Required("past_meeting_id")
		})

		Result(ITXPastMeetingParticipant)

		Error("BadRequest", BadRequestError, "Invalid request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/past_meetings/{past_meeting_id}/participants")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-past-meeting-participant", func() {
		Description("Get a past meeting participant through ITX API proxy - the merged view of its invitee and attendee records. The ETag response header carries the revisions of those records, combined, for use as If-Match on update")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id format)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("participant_id", String, "Participant ID (invitee_id or attendee_id)", func() {
				Example("ea1e8536-a985-4cf5-b981-a170927a1d11")
			})
			Required("past_meeting_id", "participant_id")
		})

		Result(func() {
			Attribute("participant", ITXPastMeetingParticipant)
			EtagAttribute()
			Required("participant")
		})

		Error("BadRequest", BadRequestError, "Invalid request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Participant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{past_meeting_id}/participants/{participant_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("participant")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-past-meeting-participant", func() {
		Description("Update a past meeting participant through ITX API proxy - updates invitee and/or attendee records as needed. An optional If-Match header (the ETag from a GET of the participant) makes the update fail with 412 if a record it changes was modified since it was read. " + IfMatchOptionalNote + " " +
			"Semantics: partial merge. Only the fields that are sent change, and omitted fields keep their stored values, with these exceptions. Invitee fields are applied only when is_invited is true; without it they are ignored. first_name and last_name are always sent to ITX, which requires them, so an omitted one is sent as an empty string: send both on every invitee update. Empty values cannot clear a field, because they are not sent to ITX: on an invitee org_name, job_title, committee_role, committee_voting_status, email, lf_user_id and username; on an attendee org_name, job_title, committee_role, committee_voting_status, email, lf_user_id and username, the name taken from first_name and last_name, and is_verified false, so a verified attendee cannot be cleared here. An explicit false for is_unknown, is_ai_reconciled or is_auto_matched, and an empty zoom_user_name or mapped_invitee_name, are sent and do clear. An attendee has one full name, not a first and a last name: when the request also changes an attendee field, the name sent to ITX is built only from the first_name and last_name in the body, never merged with the stored name. first_name alone sends only that, last_name alone sends only that, and both send them joined by a space, so send first_name and last_name together or a partial name replaces the whole attendee name and loses the rest. With neither, the stored name is not sent. An invitee keeps its two names separately, and an omitted one is sent as an empty string, as described above. The ETag is opaque and covers both records; a value that is not a participant ETag returns 400. Setting is_invited or is_attended to false deletes the record. Setting one to true creates a missing record only when the body also carries data for that record, and is_invited and is_attended themselves are not data: for an invitee any of first_name, last_name, org_name, job_title, committee_role, committee_voting_status, email, lf_user_id or username; for an attendee any of org_name, job_title, committee_role, committee_voting_status, is_verified, is_unknown, is_ai_reconciled, is_auto_matched, zoom_user_name, mapped_invitee_name, email, lf_user_id or username, and first_name and last_name alone do not count. Without that data the request succeeds without creating the record; If-Match is checked only for updates of existing records: creating a record and is_invited or is_attended false take no precondition, with one exception: an If-Match that names a record (for example the attendee in i7.a3) returns 412 when that record has been removed since the GET and the request tries to keep or recreate it.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id format)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("participant_id", String, "Participant ID (invitee_id or attendee_id)", func() {
				Example("ea1e8536-a985-4cf5-b981-a170927a1d11")
			})
			Attribute("invitee_id", String, "Optional invitee ID to use directly (avoids ID mapping lookup)", func() {
				Example("inv_abc123")
			})
			Attribute("attendee_id", String, "Optional attendee ID to use directly (avoids ID mapping lookup)", func() {
				Example("att_xyz789")
			})

			// Status flags
			Attribute("is_invited", Boolean, "Whether the participant is invited (if false, invitee record will be deleted)")
			Attribute("is_attended", Boolean, "Whether the participant attended (if false, attendee record will be deleted)")

			// Identity fields (used for creating invitee/attendee if they don't exist, or
			// for attaching a matched identity to an already-existing attendee record)
			Attribute("email", String, "Email address (used for creation, or to attach identity to an existing attendee)", func() {
				Format(FormatEmail)
				Example("john.doe@example.com")
			})
			Attribute("username", String, "LF SSO username (used for creation, or to attach identity to an existing attendee)", func() {
				Example("johndoe")
			})
			Attribute("lf_user_id", String, "LF user ID (used for creation, or to attach identity to an existing attendee)", func() {
				Example("abc123")
			})

			// Updatable fields
			Attribute("first_name", String, "First name (required for invitee updates)", func() {
				Example("John")
			})
			Attribute("last_name", String, "Last name (required for invitee updates)", func() {
				Example("Doe")
			})
			Attribute("org_name", String, "Organization name", func() {
				Example("Microsoft")
			})
			Attribute("job_title", String, "Job title", func() {
				Example("Senior Software Engineer")
			})
			Attribute("committee_role", String, "Role within committee", func() {
				Example("Lead Developer")
			})
			Attribute("committee_voting_status", String, "Voting status in committee", func() {
				Example("Alt Voting Rep")
			})
			Attribute("is_verified", Boolean, "Whether the attendee has been verified (attendee only)")
			Attribute("is_unknown", Boolean, "Whether attendee is marked as unknown (attendee only)")
			Attribute("is_ai_reconciled", Boolean, "Whether the attendee record was last updated via AI reconciliation (attendee only)")
			Attribute("is_auto_matched", Boolean, "Whether the attendee was automatically matched to an invitee by name (attendee only)")
			Attribute("zoom_user_name", String, "Zoom display name of the attendee (attendee only)", func() {
				Example("John D. (Zoom)")
			})
			Attribute("mapped_invitee_name", String, "Full name of the invitee the attendee was matched to (attendee only)", func() {
				Example("John Doe")
			})

			IfMatchAttribute()

			Required("past_meeting_id", "participant_id")
		})

		Result(ITXPastMeetingParticipant)

		Error("BadRequest", BadRequestError, "Invalid request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Participant not found")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the participant changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/past_meetings/{past_meeting_id}/participants/{participant_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-past-meeting-participant", func() {
		Description("Delete a past meeting participant through ITX API proxy - deletes invitee and/or attendee records as needed")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("past_meeting_id", String, "Past meeting ID (meeting_id-occurrence_id format)", func() {
				Example("12343245463-1630560600000")
			})
			Attribute("participant_id", String, "Participant ID (invitee_id or attendee_id)", func() {
				Example("ea1e8536-a985-4cf5-b981-a170927a1d11")
			})

			Required("past_meeting_id", "participant_id")
		})

		Error("BadRequest", BadRequestError, "Invalid request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Participant not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/past_meetings/{past_meeting_id}/participants/{participant_id}")
			Param("version:v")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	// ============================================================================
	// ITX Meeting Attachment Methods
	// ============================================================================

	Method("get-itx-meeting-attachments", func() {
		Description("List the attachments of a meeting through ITX API proxy. With occurrence_id, returns the attachments that apply to that occurrence: the ones scoped to it plus the ones that apply to all occurrences")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID")
			Attribute("occurrence_id", String, "Only return the attachments that apply to this occurrence (its start time as a unix timestamp). Without it, every attachment on the meeting is returned", func() {
				Example("1788000000")
			})
			Required("meeting_id")
		})

		Result(ArrayOf(ITXMeetingAttachmentRecord))

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/attachments")
			Param("version:v")
			Param("meeting_id")
			Param("occurrence_id")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("create-itx-meeting-attachment", func() {
		Description("Create a meeting attachment through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID", func() {
				Example("1234567890")
			})
			Attribute("occurrence_id", String, "Scope the attachment to a single occurrence of a recurring meeting by passing the occurrence ID (its start time as a unix timestamp). It must be an upcoming, non-cancelled occurrence. Omit it to apply the attachment to all occurrences", func() {
				Example("1788000000")
			})
			Attribute("type", String, "Attachment type", func() {
				Enum("file", "link")
			})
			Attribute("category", String, "Attachment category", func() {
				Enum("Meeting Minutes", "Notes", "Presentation", "Other")
			})
			Attribute("link", String, "External link URL (required if type is 'link')")
			Attribute("name", String, "Attachment name", func() {
				MinLength(1)
			})
			Attribute("description", String, "Optional description")
			Required("meeting_id", "type", "category", "name")
		})

		Result(ITXMeetingAttachment)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/attachments")
			Param("version:v")
			Param("meeting_id")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-meeting-attachment", func() {
		Description("Get a meeting attachment through ITX API proxy. The ETag response header carries the attachment's revision for use as If-Match on update. Uploading the file and moving the attachment to another occurrence also change the record, so they make an ETag held earlier stale")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Required("meeting_id", "attachment_id")
		})

		Result(func() {
			Attribute("attachment", ITXMeetingAttachment)
			EtagAttribute()
			Required("attachment")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/attachments/{attachment_id}")
			Param("version:v")
			Param("meeting_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("attachment")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-meeting-attachment", func() {
		Description("Update a meeting attachment through ITX API proxy. The update leaves the file's upload state as it is: the upload owns it. An optional If-Match header (the ETag from a GET) makes the update fail with 412 if the attachment changed since it was read. A successful update returns no ETag: read the attachment again before updating it a second time. " + IfMatchOptionalNote + " " +
			"Semantics: full replacement of the attachment's metadata. Send the whole representation, as returned by GET: type, category and name are required, type must match the stored type, and link is required for a link attachment. occurrence_id is replaced on every update. ITX owns the persistence of omitted optional fields. The file upload fields (file_*) are not changed by this request.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Attribute("occurrence_id", String, "Scope the attachment to a single occurrence of a recurring meeting by passing the occurrence ID (its start time as a unix timestamp). It must be an upcoming, non-cancelled occurrence. Omit it to apply the attachment to all occurrences. The scope is replaced on every update, so omitting it changes a scoped attachment back to all occurrences", func() {
				Example("1788000000")
			})
			Attribute("type", String, "Attachment type", func() {
				Enum("file", "link")
			})
			Attribute("category", String, "Attachment category", func() {
				Enum("Meeting Minutes", "Notes", "Presentation", "Other")
			})
			Attribute("link", String, "External link URL (required if type is 'link')")
			Attribute("name", String, "Attachment name")
			Attribute("description", String, "Optional description")
			IfMatchAttribute()
			Required("meeting_id", "attachment_id", "type", "category", "name")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/meetings/{meeting_id}/attachments/{attachment_id}")
			Param("version:v")
			Param("meeting_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-meeting-attachment", func() {
		Description("Delete a meeting attachment through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Required("meeting_id", "attachment_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/meetings/{meeting_id}/attachments/{attachment_id}")
			Param("version:v")
			Param("meeting_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("create-itx-meeting-attachment-presign", func() {
		Description("Generate presigned URL for meeting attachment upload through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID")
			Attribute("occurrence_id", String, "Scope the attachment to a single occurrence of a recurring meeting by passing the occurrence ID (its start time as a unix timestamp). It must be an upcoming, non-cancelled occurrence. Omit it to apply the attachment to all occurrences", func() {
				Example("1788000000")
			})
			Attribute("name", String, "File name")
			Attribute("description", String, "Optional description")
			Attribute("category", String, "Attachment category", func() {
				Enum("Meeting Minutes", "Notes", "Presentation", "Other")
			})
			Attribute("file_size", Int64, "File size in bytes")
			Attribute("file_type", String, "MIME type")
			Required("meeting_id", "name", "file_size", "file_type")
		})

		Result(ITXMeetingAttachmentPresignResponse)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/meetings/{meeting_id}/attachments/presign")
			Param("version:v")
			Param("meeting_id")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-meeting-attachment-download", func() {
		Description("Generate presigned URL for meeting attachment download through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Required("meeting_id", "attachment_id")
		})

		Result(ITXAttachmentDownloadResponse)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/attachments/{attachment_id}/download")
			Param("version:v")
			Param("meeting_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-meeting-attachment-text", func() {
		Description("Get one page of the text of a meeting attachment's file, extracted on request. " +
			"Readable formats: PDF (pages marked [page N]), plain text, Markdown, CSV, Word (.docx) and PowerPoint (.pptx, slides marked [slide N], speaker notes after Notes:). " +
			"offset and limit count characters (Unicode code points) of the extracted text; a page ends at a line break, else a space, in its last 2,000 characters. " +
			"The text is kept in memory for 15 minutes, keyed by the file's identity, so a replaced file is read again. " +
			"The response carries no file link, storage key or uploader identity.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_id", String, "Meeting ID", func() {
				Example("96365872728")
			})
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Attribute("offset", Int, "Character offset of the first character returned", func() {
				Default(0)
				Minimum(0)
				Example(0)
			})
			Attribute("limit", Int, "Maximum number of characters returned", func() {
				Default(30000)
				Minimum(1000)
				Maximum(36000)
				Example(30000)
			})
			Required("meeting_id", "attachment_id")
		})

		Result(ITXAttachmentText)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "No readable file for this attachment (no such attachment), or a file never fully uploaded")
		Error("Gone", GoneError, "The storage no longer has the file its record says was uploaded")
		Error("UnsupportedMediaType", UnsupportedMediaTypeError, "The file type cannot be read as text")
		Error("UnprocessableEntity", UnprocessableEntityError, "The attachment cannot be read as text: a link attachment (its document lives at the link), or a file too large, with no text in it, password-protected, damaged, or too complex for the service's limits")
		Error("TooManyRequests", TooManyRequestsError, "The caller fetched too many files in the last minute")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", TextFetchUnavailableError, "Service unavailable: the file could not be retrieved (retry), or attachment text is not available in this environment")

		HTTP(func() {
			GET("/itx/meetings/{meeting_id}/attachments/{attachment_id}/text")
			Param("version:v")
			Param("meeting_id")
			Param("attachment_id")
			Param("offset")
			Param("limit")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Gone", StatusGone)
			Response("UnsupportedMediaType", StatusUnsupportedMediaType)
			Response("UnprocessableEntity", StatusUnprocessableEntity)
			Response("TooManyRequests", StatusTooManyRequests, func() {
				Header("retry_after:Retry-After")
			})
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable, func() {
				Header("retry_after:Retry-After")
			})
		})
	})

	// ============================================================================
	// ITX Past Meeting Attachment Methods
	// ============================================================================

	Method("create-itx-past-meeting-attachment", func() {
		Description("Create a past meeting attachment through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
			Attribute("type", String, "Attachment type", func() {
				Enum("file", "link")
			})
			Attribute("category", String, "Attachment category", func() {
				Enum("Meeting Minutes", "Notes", "Presentation", "Other")
			})
			Attribute("link", String, "External link URL (required if type is 'link')")
			Attribute("name", String, "Attachment name", func() {
				MinLength(1)
			})
			Attribute("description", String, "Optional description")
			Required("meeting_and_occurrence_id", "type", "category", "name")
		})

		Result(ITXPastMeetingAttachment)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/past_meetings/{meeting_and_occurrence_id}/attachments")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-past-meeting-attachment", func() {
		Description("Get a past meeting attachment through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Required("meeting_and_occurrence_id", "attachment_id")
		})

		Result(func() {
			Attribute("attachment", ITXPastMeetingAttachment)
			EtagAttribute()
			Required("attachment")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Response(StatusOK, func() {
				Body("attachment")
				Header("etag:ETag")
			})
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("update-itx-past-meeting-attachment", func() {
		Description("Update a past meeting attachment through ITX API proxy. The update leaves the file's upload state and the link to the scheduled meeting attachment it was copied from as they are: other writers own them. An optional If-Match header (the ETag from a GET) makes the update fail with 412 if the attachment changed since it was read. A successful update returns no ETag: read the attachment again before updating it a second time. " + IfMatchOptionalNote + " " +
			"Semantics: full replacement of the attachment's metadata. Send the whole representation, as returned by GET: type, category and name are required, type must match the stored type, and link is required for a link attachment. ITX owns the persistence of omitted optional fields. The file upload fields (file_*) and source_meeting_attachment_id are not changed by this request.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Attribute("type", String, "Attachment type", func() {
				Enum("file", "link")
			})
			Attribute("category", String, "Attachment category", func() {
				Enum("Meeting Minutes", "Notes", "Presentation", "Other")
			})
			Attribute("link", String, "External link URL (required if type is 'link')")
			Attribute("name", String, "Attachment name")
			Attribute("description", String, "Optional description")
			IfMatchAttribute()
			Required("meeting_and_occurrence_id", "attachment_id", "type", "category", "name")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("PreconditionFailed", PreconditionFailedError, "If-Match is stale: the resource changed since it was read")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			PUT("/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Header("if_match:If-Match")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("PreconditionFailed", StatusPreconditionFailed)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("delete-itx-past-meeting-attachment", func() {
		Description("Delete a past meeting attachment through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Required("meeting_and_occurrence_id", "attachment_id")
		})

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			DELETE("/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Response(StatusNoContent)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("create-itx-past-meeting-attachment-presign", func() {
		Description("Generate presigned URL for past meeting attachment upload through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
			Attribute("name", String, "File name")
			Attribute("description", String, "Optional description")
			Attribute("category", String, "Attachment category", func() {
				Enum("Meeting Minutes", "Notes", "Presentation", "Other")
			})
			Attribute("file_size", Int64, "File size in bytes")
			Attribute("file_type", String, "MIME type")
			Required("meeting_and_occurrence_id", "name", "file_size", "file_type")
		})

		Result(ITXPastMeetingAttachmentPresignResponse)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Past meeting not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			POST("/itx/past_meetings/{meeting_and_occurrence_id}/attachments/presign")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Header("bearer_token:Authorization")
			Response(StatusCreated)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-past-meeting-attachment-download", func() {
		Description("Generate presigned URL for past meeting attachment download through ITX API proxy")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID")
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Required("meeting_and_occurrence_id", "attachment_id")
		})

		Result(ITXAttachmentDownloadResponse)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "Attachment not found")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", ServiceUnavailableError, "Service unavailable")

		HTTP(func() {
			GET("/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/download")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Param("attachment_id")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable)
		})
	})

	Method("get-itx-past-meeting-attachment-text", func() {
		Description("Get one page of the text of a past meeting attachment's file, extracted on request. " +
			"Readable formats: PDF (pages marked [page N]), plain text, Markdown, CSV, Word (.docx) and PowerPoint (.pptx, slides marked [slide N], speaker notes after Notes:). " +
			"offset and limit count characters (Unicode code points) of the extracted text; a page ends at a line break, else a space, in its last 2,000 characters. " +
			"The text is kept in memory for 15 minutes, keyed by the file's identity, so a replaced file is read again. " +
			"The response carries no file link, storage key or uploader identity.")

		Security(JWTAuth)

		Payload(func() {
			BearerTokenAttribute()
			VersionAttribute()
			Attribute("meeting_and_occurrence_id", String, "Past meeting and occurrence ID", func() {
				Example("96365872728-1630560600000")
			})
			Attribute("attachment_id", String, "Attachment ID", func() {
				Format(FormatUUID)
			})
			Attribute("offset", Int, "Character offset of the first character returned", func() {
				Default(0)
				Minimum(0)
				Example(0)
			})
			Attribute("limit", Int, "Maximum number of characters returned", func() {
				Default(30000)
				Minimum(1000)
				Maximum(36000)
				Example(30000)
			})
			Required("meeting_and_occurrence_id", "attachment_id")
		})

		Result(ITXAttachmentText)

		Error("BadRequest", BadRequestError, "Bad request")
		Error("Unauthorized", UnauthorizedError, "Unauthorized")
		Error("Forbidden", ForbiddenError, "Forbidden")
		Error("NotFound", NotFoundError, "No readable file for this attachment (no such attachment), or a file never fully uploaded")
		Error("Gone", GoneError, "The storage no longer has the file its record says was uploaded")
		Error("UnsupportedMediaType", UnsupportedMediaTypeError, "The file type cannot be read as text")
		Error("UnprocessableEntity", UnprocessableEntityError, "The attachment cannot be read as text: a link attachment (its document lives at the link), or a file too large, with no text in it, password-protected, damaged, or too complex for the service's limits")
		Error("TooManyRequests", TooManyRequestsError, "The caller fetched too many files in the last minute")
		Error("InternalServerError", InternalServerError, "Internal server error")
		Error("ServiceUnavailable", TextFetchUnavailableError, "Service unavailable: the file could not be retrieved (retry), or attachment text is not available in this environment")

		HTTP(func() {
			GET("/itx/past_meetings/{meeting_and_occurrence_id}/attachments/{attachment_id}/text")
			Param("version:v")
			Param("meeting_and_occurrence_id")
			Param("attachment_id")
			Param("offset")
			Param("limit")
			Header("bearer_token:Authorization")
			Response(StatusOK)
			Response("BadRequest", StatusBadRequest)
			Response("Unauthorized", StatusUnauthorized)
			Response("Forbidden", StatusForbidden)
			Response("NotFound", StatusNotFound)
			Response("Gone", StatusGone)
			Response("UnsupportedMediaType", StatusUnsupportedMediaType)
			Response("UnprocessableEntity", StatusUnprocessableEntity)
			Response("TooManyRequests", StatusTooManyRequests, func() {
				Header("retry_after:Retry-After")
			})
			Response("InternalServerError", StatusInternalServerError)
			Response("ServiceUnavailable", StatusServiceUnavailable, func() {
				Header("retry_after:Retry-After")
			})
		})
	})

	// Serve the file gen/http/openapi3.json for requests sent to /openapi.json.
	Files("/_meetings/openapi.json", "gen/http/openapi.json", func() {
		Meta("swagger:generate", "false")
	})
	Files("/_meetings/openapi.yaml", "gen/http/openapi.yaml", func() {
		Meta("swagger:generate", "false")
	})
	Files("/_meetings/openapi3.json", "gen/http/openapi3.json", func() {
		Meta("swagger:generate", "false")
	})
	Files("/_meetings/openapi3.yaml", "gen/http/openapi3.yaml", func() {
		Meta("swagger:generate", "false")
	})
})
