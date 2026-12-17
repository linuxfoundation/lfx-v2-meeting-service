// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package chatfile

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
)

// Verify interface compliance at compile time.
var _ domain.FileFetcher = (*Fetcher)(nil)

// FetchFile streams a whole file of any media type from downloadURL (a meeting
// attachment's presigned download link) into dst, under the same rules as
// FetchText: an https link, at most five https redirects with the Referer removed,
// the Fetcher's timeout over the whole exchange, and no URL in any error. The media
// type is not checked: the caller reads the file by the type its record holds. A
// body longer than maxBytes, counted on the stream, is domain.ErrFileTooLarge
// (dst then holds a cut copy the caller discards); a 403, 404 or 410 from the file
// host is domain.ErrFileGone, as well as ErrStatus.
func (f *Fetcher) FetchFile(ctx context.Context, downloadURL string, maxBytes int64, dst io.Writer) error {
	if !isHTTPSLink(downloadURL) {
		return ErrInvalidLink
	}

	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return ErrInvalidLink
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return classifyTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		// Presigned storage answers 403 for a deleted object as well as 404.
		return fmt.Errorf("%w: %w: HTTP %d", ErrStatus, domain.ErrFileGone, resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("%w: HTTP %d", ErrStatus, resp.StatusCode)
	}

	w := &countingWriter{w: dst}
	if _, err := io.Copy(w, io.LimitReader(resp.Body, maxBytes+1)); err != nil {
		if w.err != nil {
			// Writing to dst failed (the disk is full, for example): not the fetch.
			return fmt.Errorf("write the fetched file: %w", w.err)
		}
		return classifyTransportError(ctx, err)
	}
	if w.n > maxBytes {
		return domain.ErrFileTooLarge
	}
	return nil
}

// countingWriter counts the bytes written through it and keeps its write error.
type countingWriter struct {
	w   io.Writer
	n   int64
	err error
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	if err != nil {
		c.err = err
	}
	return n, err
}
