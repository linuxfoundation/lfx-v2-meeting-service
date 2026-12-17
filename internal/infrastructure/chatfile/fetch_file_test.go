// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package chatfile

import (
	"bytes"
	"context"
	"errors"
	"io"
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
		var dst bytes.Buffer
		require.NoError(t, f.FetchFile(context.Background(), srv.URL+"/a.pdf?X-Amz-Signature=secret", 1024, &dst))
		assert.Equal(t, "%PDF-1.4\x00\x01", dst.String())
	})

	t.Run("a body of exactly the cap is returned; one byte more is too large", func(t *testing.T) {
		srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := 16
			if r.URL.Path == "/over" {
				n = 17
			}
			_, _ = w.Write([]byte(strings.Repeat("x", n)))
		}))
		var dst bytes.Buffer
		require.NoError(t, f.FetchFile(context.Background(), srv.URL+"/exact", 16, &dst))
		assert.Equal(t, 16, dst.Len())
		err := f.FetchFile(context.Background(), srv.URL+"/over", 16, io.Discard)
		assert.ErrorIs(t, err, domain.ErrFileTooLarge)
	})

	t.Run("403, 404 and 410 say the storage no longer has the file, carrying no link", func(t *testing.T) {
		for _, code := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusGone} {
			srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(code)
			}))
			err := f.FetchFile(context.Background(), srv.URL+"/a?X-Amz-Signature=secret", 1024, io.Discard)
			assert.ErrorIs(t, err, ErrStatus, code)
			assert.ErrorIs(t, err, domain.ErrFileGone, code)
			assert.NotContains(t, err.Error(), "secret")
			assert.NotContains(t, err.Error(), srv.URL)
		}
	})

	t.Run("another non-2xx status is a status error, not gone", func(t *testing.T) {
		srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		err := f.FetchFile(context.Background(), srv.URL+"/a", 1024, io.Discard)
		assert.ErrorIs(t, err, ErrStatus)
		assert.NotErrorIs(t, err, domain.ErrFileGone)
	})

	t.Run("a failed write to the destination is its own error, not a fetch failure", func(t *testing.T) {
		srv, f := newTLSServer(t, time.Second, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("some bytes"))
		}))
		diskFull := errors.New("no space left on device")
		err := f.FetchFile(context.Background(), srv.URL+"/a", 1024, failingWriter{diskFull})
		assert.ErrorIs(t, err, diskFull)
		assert.NotErrorIs(t, err, ErrTimeout)
	})

	t.Run("an http link is refused before any request", func(t *testing.T) {
		f := NewFetcher(time.Second, nil)
		err := f.FetchFile(context.Background(), "http://files.example.com/a", 1024, io.Discard)
		assert.ErrorIs(t, err, ErrInvalidLink)
	})

	t.Run("a fetch past the timeout is a timeout carrying no link", func(t *testing.T) {
		srv, f := newTLSServer(t, 50*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		err := f.FetchFile(context.Background(), srv.URL+"/a?X-Amz-Signature=secret", 1024, io.Discard)
		assert.ErrorIs(t, err, ErrTimeout)
		assert.NotContains(t, err.Error(), "secret")
	})
}

// failingWriter fails every write with err.
type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }
