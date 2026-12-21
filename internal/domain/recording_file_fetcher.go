// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package domain

import (
	"context"
	"errors"
	"io"
)

// RecordingFileFetcher downloads a text recording file (such as a saved chat) from
// the provider link held in the recording record, on behalf of an authorized caller.
//
// Implementations bound the fetch (timeout, byte cap, text content only) and must
// never log or return the link: the errors they return carry no URL, host or file
// name, so a caller may log them and may pass a generic message to the client. An
// error for a non-2xx response carries the provider's status, which
// RecordingFileHTTPStatus reads, and an error for an HTML page matches
// ErrRecordingFileHTML.
type RecordingFileFetcher interface {
	// FetchText fetches the file at downloadURL and returns at most maxBytes of its
	// body. truncated is true when the body was longer than maxBytes; data then holds
	// the first maxBytes bytes and the caller decides where to cut. An error means
	// the file could not be fetched as text and the caller must fail the request.
	FetchText(ctx context.Context, downloadURL string, maxBytes int64) (data []byte, truncated bool, err error)
}

// RecordingFileStreamer is a RecordingFileFetcher that hands the body to the caller
// as it arrives, instead of returning it whole, under the same bounds and with the
// same errors.
type RecordingFileStreamer interface {
	RecordingFileFetcher
	// StreamText fetches the file at downloadURL and calls read with its body, cut
	// at maxBytes. truncated, valid once body is exhausted, reports whether the
	// file was longer than maxBytes. An error reading body is one of the
	// fetcher's own (no URL); StreamText returns read's error, or the fetch's
	// error when read never ran.
	StreamText(ctx context.Context, downloadURL string, maxBytes int64, read func(body io.Reader, truncated func() bool) error) error
}

// ErrRecordingFileHTML matches a RecordingFileFetcher error for a 2xx answer that is
// an HTML page (by its text/html label or by its content) instead of the file: a
// sign-in or error page. The provider answers an expired link this way.
var ErrRecordingFileHTML = errors.New("recording file link answered an html page")

// RecordingFileHTTPStatus reports the HTTP status the provider answered with when err is
// a RecordingFileFetcher error for a non-2xx response, and false for any other error.
// An implementation exposes the status through an error in the chain that has an
// HTTPStatus() int method; the status is not sensitive, unlike the link.
func RecordingFileHTTPStatus(err error) (int, bool) {
	var withStatus interface{ HTTPStatus() int }
	if errors.As(err, &withStatus) {
		return withStatus.HTTPStatus(), true
	}
	return 0, false
}
