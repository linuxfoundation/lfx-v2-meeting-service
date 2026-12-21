// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package domain

import (
	"errors"
	"log/slog"
	"time"
)

// ErrorType represents the semantic category of an error
type ErrorType int

const (
	ErrorTypeValidation           ErrorType = iota // Input validation errors (400 Bad Request)
	ErrorTypeForbidden                             // Business-logic forbidden errors (403 Forbidden)
	ErrorTypeNotFound                              // Resource not found errors (404 Not Found)
	ErrorTypeConflict                              // Resource conflict errors (409 Conflict)
	ErrorTypeInternal                              // Internal server errors (500 Internal Server Error)
	ErrorTypeUnavailable                           // Service unavailable errors (503 Service Unavailable)
	ErrorTypePreconditionFailed                    // If-Match precondition failed: the resource changed since it was read (412 Precondition Failed)
	ErrorTypeGone                                  // The resource existed but its upstream copy is no longer available (410 Gone)
	ErrorTypeTooManyRequests                       // The caller made more requests than its limit allows (429 Too Many Requests)
	ErrorTypeUnsupportedMediaType                  // The resource's media type cannot be served by the operation (415 Unsupported Media Type)
	ErrorTypeUnprocessable                         // The resource exists but cannot be processed as asked (422 Unprocessable Entity)
)

// DomainError represents an error with semantic type information
type DomainError struct {
	Type    ErrorType
	Message string
	Err     error // underlying error for wrapping

	// LogMessage, when set, is a description of the failure that is safe to log. It is
	// for errors whose Message carries upstream content that may hold identifiers (such
	// as an email address echoed in a response body): the detailed Message still reaches
	// the caller through Error(), but a log attribute shows only LogMessage.
	LogMessage string

	// RetryAfter, when set, is how long the caller should wait before trying again
	// (an HTTP Retry-After), for an error that waiting resolves.
	RetryAfter time.Duration
}

// WithRetryAfter sets how long the caller should wait before trying again. It
// returns e.
func (e *DomainError) WithRetryAfter(d time.Duration) *DomainError {
	e.RetryAfter = d
	return e
}

// RetryAfterOf returns the wait a domain error in err's chain sets, if any.
func RetryAfterOf(err error) (time.Duration, bool) {
	var de *DomainError
	if errors.As(err, &de) && de.RetryAfter > 0 {
		return de.RetryAfter, true
	}
	return 0, false
}

func (e *DomainError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *DomainError) Unwrap() error {
	return e.Err
}

// LogValue implements slog.LogValuer so that logging a DomainError as an attribute
// (e.g. logging.ErrKey) emits LogMessage when one is set, and the full error text
// otherwise. It only takes effect while the error is logged as-is: once the error is
// wrapped or formatted into another message, that text is logged instead.
func (e *DomainError) LogValue() slog.Value {
	if e.LogMessage != "" {
		return slog.StringValue(e.LogMessage)
	}
	return slog.StringValue(e.Error())
}

// GetErrorType returns the semantic type of an error
func GetErrorType(err error) ErrorType {
	var domainErr *DomainError
	if errors.As(err, &domainErr) {
		return domainErr.Type
	}
	return ErrorTypeInternal // default fallback
}

// String returns the stable wire-format string for the error type. Callers such as the
// preferred_email NATS responder forward this in the reply envelope so consumers can
// classify failures without matching on the free-text error message.
func (t ErrorType) String() string {
	switch t {
	case ErrorTypeValidation:
		return "validation"
	case ErrorTypeForbidden:
		return "forbidden"
	case ErrorTypeNotFound:
		return "not_found"
	case ErrorTypeConflict:
		return "conflict"
	case ErrorTypePreconditionFailed:
		return "precondition_failed"
	case ErrorTypeUnsupportedMediaType:
		return "unsupported_media_type"
	case ErrorTypeUnprocessable:
		return "unprocessable"
	case ErrorTypeUnavailable:
		return "unavailable"
	case ErrorTypeInternal:
		return "internal"
	case ErrorTypeGone:
		return "gone"
	case ErrorTypeTooManyRequests:
		return "too_many_requests"
	default:
		return "internal"
	}
}

// Error constructors for different types
func NewValidationError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeValidation, Message: message, Err: errors.Join(err...)}
}

func NewNotFoundError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeNotFound, Message: message, Err: errors.Join(err...)}
}

func NewConflictError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeConflict, Message: message, Err: errors.Join(err...)}
}

// NewPreconditionFailedError creates an error for an If-Match precondition that failed: the resource changed
// since the revision the caller read (412 Precondition Failed).
func NewPreconditionFailedError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypePreconditionFailed, Message: message, Err: errors.Join(err...)}
}

// NewUnsupportedMediaTypeError creates an error for a resource whose media type the
// operation cannot serve (415 Unsupported Media Type), such as a file that cannot be
// read as text.
func NewUnsupportedMediaTypeError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeUnsupportedMediaType, Message: message, Err: errors.Join(err...)}
}

// NewUnprocessableError creates an error for a resource that exists but cannot be
// processed as asked (422 Unprocessable Entity), such as a file too large to read or
// one with no text in it.
func NewUnprocessableError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeUnprocessable, Message: message, Err: errors.Join(err...)}
}

func NewInternalError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeInternal, Message: message, Err: errors.Join(err...)}
}

func NewUnavailableError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeUnavailable, Message: message, Err: errors.Join(err...)}
}

func NewForbiddenError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeForbidden, Message: message, Err: errors.Join(err...)}
}

// NewGoneError creates an error for a resource whose record still names it but whose upstream copy is no longer
// served (410 Gone), such as a recording file the provider has removed.
func NewGoneError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeGone, Message: message, Err: errors.Join(err...)}
}

// NewTooManyRequestsError creates an error for a caller over its request limit (429 Too Many Requests).
func NewTooManyRequestsError(message string, err ...error) *DomainError {
	return &DomainError{Type: ErrorTypeTooManyRequests, Message: message, Err: errors.Join(err...)}
}

// ErrUserNotFound is returned by UserReader when no registered user matches the lookup.
var ErrUserNotFound = errors.New("user not found")

// ErrInviteNotFound is returned by InviteLookup when the invite service has no record
// for the requested invite UID.
var ErrInviteNotFound = errors.New("invite not found")

// ErrEmailNotSynced marks a preferred-email selection that matched a known address on the
// user's profile but has not yet synced from Auth0 to SFDC. It is wrapped inside a
// NewUnavailableError so callers can detect this specific retryable case with errors.Is
// instead of matching on the error message.
var ErrEmailNotSynced = errors.New("email not yet synced")

// ErrMappingTombstoned marks a v1/v2 ID mapping lookup whose mapping was deleted (the
// v1-sync-helper `error: mapping_tombstoned` reply). It is wrapped inside a
// NewValidationError, the same type as a missing mapping, so callers that skip or degrade
// on a missing mapping do the same for a deleted one instead of retrying it as an outage;
// callers that must tell the two apart use errors.Is.
var ErrMappingTombstoned = errors.New("mapping tombstoned")
