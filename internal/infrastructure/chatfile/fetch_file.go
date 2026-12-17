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

// FetchFile fetches a whole file of any media type from downloadURL (a meeting
// attachment's presigned download link), under the same rules as FetchText: an https
// link, at most five https redirects with the Referer removed, the Fetcher's timeout
// over the whole exchange, and no URL in any error. The media type is not checked:
// the caller reads the file by the type its record holds. A body longer than
// maxBytes, counted on the stream, is domain.ErrFileTooLarge.
func (f *Fetcher) FetchFile(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, error) {
	if !isHTTPSLink(downloadURL) {
		return nil, ErrInvalidLink
	}

	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, ErrInvalidLink
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, classifyTransportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrStatus, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, classifyTransportError(ctx, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, domain.ErrFileTooLarge
	}
	return data, nil
}
