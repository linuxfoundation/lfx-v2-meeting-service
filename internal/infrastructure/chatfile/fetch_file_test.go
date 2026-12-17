// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package chatfile

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
)

func TestFetcher_FetchFile(t *testing.T) {
	t.Run("returns a binary body whatever its media type", func(t *testing.T) {
		srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.4\x00\x01"))
		}))
		data, err := f.FetchFile(context.Background(), srv.URL+"/a.pdf?X-Amz-Signature=secret", 1024)
		require.NoError(t, err)
		assert.Equal(t, "%PDF-1.4\x00\x01", string(data))
	})

	t.Run("a body of exactly the cap is returned; one byte more is too large", func(t *testing.T) {
		srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := 16
			if r.URL.Path == "/over" {
				n = 17
			}
			_, _ = w.Write([]byte(strings.Repeat("x", n)))
		}))
		data, err := f.FetchFile(context.Background(), srv.URL+"/exact", 16)
		require.NoError(t, err)
		assert.Len(t, data, 16)
		_, err = f.FetchFile(context.Background(), srv.URL+"/over", 16)
		assert.ErrorIs(t, err, domain.ErrFileTooLarge)
	})

	t.Run("a non-2xx status is a status error carrying no link", func(t *testing.T) {
		srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		_, err := f.FetchFile(context.Background(), srv.URL+"/a?X-Amz-Signature=secret", 1024)
		assert.ErrorIs(t, err, ErrStatus)
		assert.NotContains(t, err.Error(), "secret")
		assert.NotContains(t, err.Error(), srv.URL)
	})

	t.Run("an http link is refused before any request", func(t *testing.T) {
		f := NewFetcher(time.Second, nil)
		_, err := f.FetchFile(context.Background(), "http://files.example.com/a", 1024)
		assert.ErrorIs(t, err, ErrInvalidLink)
	})

	t.Run("a fetch past the timeout is a timeout carrying no link", func(t *testing.T) {
		srv, f := newTLSServer(t, 50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		_, err := f.FetchFile(context.Background(), srv.URL+"/a?X-Amz-Signature=secret", 1024)
		assert.ErrorIs(t, err, ErrTimeout)
		assert.NotContains(t, err.Error(), "secret")
	})
}
