// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package design

import (
	. "goa.design/goa/v3/dsl" //nolint:staticcheck // ST1001: the recommended way of using the goa DSL package is with the . import
)

// BearerTokenAttribute is a reusable token attribute for JWT authentication.
func BearerTokenAttribute() {
	Token("bearer_token", String, func() {
		Description("JWT token issued by Heimdall")
		Example("eyJhbGci...")
	})
}

// EtagAttribute is a reusable ETag header attribute (for responses).
func EtagAttribute() {
	Attribute("etag", String, "ETag header value", func() {
		Example("123")
	})
}

// IfMatchOptionalNote is appended to the description of every ITX-proxied PUT. If-Match is optional on these
// endpoints because ITX also serves callers that send no revision, so the V2 layer never answers 428 for them.
const IfMatchOptionalNote = "If-Match is optional: V2 forwards it to ITX, and without it the write is unconditional " +
	"(428 does not apply). A malformed value returns 400."

// IfMatchAttribute is a reusable If-Match header attribute (for conditional requests).
func IfMatchAttribute() {
	Attribute("if_match", String, "If-Match header value for conditional requests", func() {
		Example("123")
	})
}

// VersionAttribute is a reusable version attribute.
func VersionAttribute() {
	Attribute("version", String, "Version of the API", func() {
		Enum("1")
		Example("1")
	})
}

// XSyncAttribute is a reusable X-Sync header attribute for synchronous operations.
func XSyncAttribute() {
	Attribute("x_sync", Boolean, "Determines if the operation should be synchronous (true) or asynchronous (false, default)", func() {
		Example(true)
	})
}

// CreatedAtAttribute is a reusable created timestamp attribute.
func CreatedAtAttribute() {
	// Read-only attribute
	Attribute("created_at", String, "The date and time the resource was created", func() {
		Example("2021-01-01T00:00:00Z")
		Format(FormatDateTime)
	})
}

// UpdatedAtAttribute is a reusable updated timestamp attribute.
func UpdatedAtAttribute() {
	// Read-only attribute
	Attribute("updated_at", String, "The date and time the resource was last updated", func() {
		Example("2021-01-01T00:00:00Z")
		Format(FormatDateTime)
	})
}

// UIDAttribute is the DSL attribute for the UID.
func UIDAttribute() {
	Attribute("uid", String, "The unique identifier of the resource", func() {
		Example("456e7890-e89b-12d3-a456-426614174000")
		Format(FormatUUID)
	})
}

//
// Error types
//

// BadRequestError is the DSL type for a bad request error.
var BadRequestError = Type("BadRequestError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("400")
	})
	Attribute("message", String, "Error message", func() {
		Example("The request was invalid.")
	})
	Required("code", "message")
})

// NotFoundError is the DSL type for a not found error.
var NotFoundError = Type("NotFoundError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("404")
	})
	Attribute("message", String, "Error message", func() {
		Example("The resource was not found.")
	})
	Required("code", "message")
})

// ConflictError is the DSL type for a conflict error.
var ConflictError = Type("ConflictError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("409")
	})
	Attribute("message", String, "Error message", func() {
		Example("The resource already exists.")
	})
	Required("code", "message")
})

// PreconditionFailedError is the DSL type for a 412 Precondition Failed error: the If-Match revision is stale.
var PreconditionFailedError = Type("PreconditionFailedError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("412")
	})
	Attribute("message", String, "Error message", func() {
		Example("The resource has been modified since it was read; fetch it again and retry.")
	})
	Required("code", "message")
})

// TooManyRequestsError is the DSL type for a 429 Too Many Requests error: the caller
// made more requests than its limit allows.
var TooManyRequestsError = Type("TooManyRequestsError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("429")
	})
	Attribute("message", String, "Error message", func() {
		Example("too many requests; please try again shortly")
	})
	Attribute("retry_after", Int, "Seconds until the caller's next request is allowed (Retry-After header)", func() {
		Example(12)
	})
	Required("code", "message")
})

// TextFetchUnavailableError is the 503 of the routes that fetch a file to read as
// text: the standard body, and a Retry-After header when waiting helps (the
// replica is already running as many fetches as it allows). The other routes keep
// ServiceUnavailableError.
var TextFetchUnavailableError = Type("TextFetchUnavailableError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("503")
	})
	Attribute("message", String, "Error message", func() {
		Example("transcript could not be retrieved; please retry")
	})
	Attribute("retry_after", Int, "Seconds to wait before retrying, when waiting helps (Retry-After header)", func() {
		Example(5)
	})
	Required("code", "message")
})

// UnsupportedMediaTypeError is the DSL type for a 415 Unsupported Media Type error: the
// resource's media type cannot be served by the operation.
var UnsupportedMediaTypeError = Type("UnsupportedMediaTypeError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("415")
	})
	Attribute("message", String, "Error message", func() {
		Example("this file type cannot be read as text")
	})
	Required("code", "message")
})

// GoneError is the DSL type for a 410 Gone error: the record still names the resource,
// but its upstream copy is no longer served.
var GoneError = Type("GoneError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("410")
	})
	Attribute("message", String, "Error message", func() {
		Example("The resource is no longer available.")
	})
	Required("code", "message")
})

// UnprocessableEntityError is the DSL type for a 422 Unprocessable Entity error: the
// resource exists but cannot be processed as asked.
var UnprocessableEntityError = Type("UnprocessableEntityError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("422")
	})
	Attribute("message", String, "Error message", func() {
		Example("no text could be extracted from this file")
	})
	Required("code", "message")
})

// InternalServerError is the DSL type for an internal server error.
var InternalServerError = Type("InternalServerError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("500")
	})
	Attribute("message", String, "Error message", func() {
		Example("An internal server error occurred.")
	})
	Required("code", "message")
})

// ServiceUnavailableError is the DSL type for a service unavailable error.
var ServiceUnavailableError = Type("ServiceUnavailableError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("503")
	})
	Attribute("message", String, "Error message", func() {
		Example("The service is unavailable.")
	})
	Required("code", "message")
})

// UnauthorizedError is the DSL type for an unauthorized error.
var UnauthorizedError = Type("UnauthorizedError", func() {
	Attribute("code", String, "HTTP status code", func() {
		Example("401")
	})
	Attribute("message", String, "Error message", func() {
		Example("Unauthorized request.")
	})
	Required("code", "message")
})

// ZoomWebhookPayload represents the payload structure for Zoom webhook events
var ZoomWebhookPayload = Type("ZoomWebhookPayload", func() {
	Description("Zoom webhook event payload")
	Attribute("event", String, "The type of event", func() {
		Example("meeting.started")
		Enum(
			"meeting.started",
			"meeting.ended",
			"meeting.deleted",
			"meeting.participant_joined",
			"meeting.participant_left",
			"recording.completed",
			"recording.transcript_completed",
			"meeting.summary_completed",
			"endpoint.url_validation",
		)
	})
	Attribute("event_ts", Int64, "Event timestamp in milliseconds", func() {
		Example(1609459200000)
	})
	Attribute("payload", Any, "Event-specific payload data", func() {
		Description("Contains meeting, participant, or recording data depending on event type")
	})
	Attribute("zoom_signature", String, "Zoom webhook signature for verification", func() {
		Description("HMAC-SHA256 signature of the request body")
	})
	Attribute("zoom_timestamp", String, "Zoom timestamp header for replay protection", func() {
		Description("Timestamp when the webhook was sent")
	})
	Required("event", "event_ts", "payload", "zoom_signature", "zoom_timestamp")
})

// ZoomWebhookResponse represents the response for webhook processing
var ZoomWebhookResponse = Type("ZoomWebhookResponse", func() {
	Description("Response indicating successful webhook processing")
	Attribute("status", String, "Processing status", func() {
		Example("success")
	})
	Attribute("message", String, "Optional message", func() {
		Example("Event processed successfully")
	})
	Attribute("plainToken", String, "Plain token for endpoint validation", func() {
		Description("The plain token received in the validation request")
		Example("vLbBnxzIJx4L8xRndWdW2g")
	})
	Attribute("encryptedToken", String, "Encrypted token for endpoint validation", func() {
		Description("The HMAC SHA-256 hash of the plain token")
		Example("b2e92a9dffc3c9116a64cfdccf0a0ffdcaa89e86affa09a26e008a2e0e9f92a0")
	})
	// No required fields - all fields are optional to support different response types
})
