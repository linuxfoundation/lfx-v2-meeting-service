// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package domain

import (
	"context"
	"errors"
)

// ErrFileTooLarge means a file fetched for reading is larger than the caller's cap.
var ErrFileTooLarge = errors.New("file is larger than the size cap")

// FileFetcher downloads a whole file (such as a meeting attachment) from a bearer
// link, on behalf of an authorized caller.
//
// Implementations bound the fetch (timeout, byte cap) and must never log or return
// the link: the errors they return carry no URL, host or file name, so a caller may
// log them and may pass a generic message to the client.
type FileFetcher interface {
	// FetchFile fetches the file at downloadURL. A body longer than maxBytes is
	// ErrFileTooLarge: a cut file is of no use to a parser. Any other error means
	// the file could not be fetched.
	FetchFile(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, error)
}
