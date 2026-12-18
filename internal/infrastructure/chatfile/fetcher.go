// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

// Package chatfile fetches text recording files from the provider links held in
// a recording record (FetchText): the saved chat and the transcript, despite the
// package's name. It also fetches whole files of any type (a meeting attachment)
// from their presigned download links (FetchFile). The errors that tell a link
// no longer serves the file (a *StatusError, an HTML page) are classified here;
// what each route answers for them is the route's choice (the transcript route
// answers 410, the chat route 503).
//
// Those links are bearer links: anyone holding one can download the file. The
// fetcher therefore treats the URL as a secret: it is never logged, never put on
// a span (the client is deliberately not instrumented with otelhttp, whose spans
// carry the full URL) and never part of an error. Every error this package
// returns is one of the sentinels below, or a *StatusError (which matches ErrStatus
// and carries only the HTTP status), so callers can log them freely.
package chatfile

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
)

// Sentinel errors. None carries the URL, the host or the file name.
var (
	// ErrInvalidLink means the recording record holds no usable https link.
	ErrInvalidLink = errors.New("recording file link is not a usable https link")
	// ErrTimeout means the fetch did not complete within the timeout.
	ErrTimeout = errors.New("recording file fetch timed out")
	// ErrTransport means the connection or the transfer failed.
	ErrTransport = errors.New("recording file fetch failed")
	// ErrStatus means the provider answered with a non-2xx status. The error
	// returned is a *StatusError, which matches ErrStatus with errors.Is.
	ErrStatus = errors.New("recording file fetch returned a non-success status")
	// ErrNotText means the provider answered with a content type the fetcher does
	// not accept (see isAcceptableContentType), or with an HTML page (ErrHTMLType
	// and ErrHTMLBody match it).
	ErrNotText = errors.New("recording file is not served as text")
	// ErrHTMLType means the provider labelled its answer text/html: a sign-in or
	// error page, not the file. It matches ErrNotText and
	// domain.ErrRecordingFileHTML with errors.Is.
	ErrHTMLType error = &htmlPageError{detail: "served as text/html"}
	// ErrHTMLBody means the body is an HTML document, whatever its content type: a
	// sign-in or error page, not the file. It matches ErrNotText and
	// domain.ErrRecordingFileHTML with errors.Is.
	ErrHTMLBody error = &htmlPageError{detail: "body is an html document"}
)

// htmlPageError is the error for an answer that is an HTML page. It matches both
// ErrNotText (the chat route treats it as any other non-text answer) and
// domain.ErrRecordingFileHTML (the transcript route reads it as an expired link).
type htmlPageError struct {
	detail string
}

func (e *htmlPageError) Error() string { return ErrNotText.Error() + ": " + e.detail }

// Unwrap makes an htmlPageError match ErrNotText and domain.ErrRecordingFileHTML.
func (e *htmlPageError) Unwrap() []error {
	return []error{ErrNotText, domain.ErrRecordingFileHTML}
}

// StatusError is the error for a non-2xx response. It matches ErrStatus with
// errors.Is and carries the status code alone (nothing of the URL or the body), so
// a caller can tell a link the provider no longer serves (403, 404, 410) from a
// provider failure; domain.RecordingFileHTTPStatus reads it.
type StatusError struct {
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s: HTTP %d", ErrStatus.Error(), e.StatusCode)
}

// Unwrap makes a StatusError match ErrStatus.
func (e *StatusError) Unwrap() error { return ErrStatus }

// HTTPStatus returns the provider's status code.
func (e *StatusError) HTTPStatus() int { return e.StatusCode }

// htmlSniffBytes bounds what is read of an answer with a refused label to tell an
// HTML page from any other wrong media type.
const htmlSniffBytes = 4096

// maxRedirects bounds the redirect chain the provider may send the fetch through
// (a download link commonly redirects once to a storage URL).
const maxRedirects = 5

// Fetcher implements domain.RecordingFileFetcher over net/http.
type Fetcher struct {
	client  *http.Client
	timeout time.Duration
}

// Verify interface compliance at compile time.
var _ domain.RecordingFileStreamer = (*Fetcher)(nil)

// NewFetcher creates a Fetcher whose every fetch, body included, is bounded by timeout.
// transport may be nil, in which case a plain http.Transport is used; it must not be
// an instrumented transport that records URLs.
func NewFetcher(timeout time.Duration, transport http.RoundTripper) *Fetcher {
	if transport == nil {
		transport = &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			MaxIdleConns:        10,
			IdleConnTimeout:     30 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		}
	}
	return &Fetcher{
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return ErrTransport
				}
				if req.URL.Scheme != "https" {
					return ErrInvalidLink
				}
				// net/http sets Referer to the previous URL (path and query included)
				// before calling this hook; the previous URL is the bearer link, so it
				// must not reach the redirect destination or its logs.
				req.Header.Del("Referer")
				return nil
			},
		},
		timeout: timeout,
	}
}

// FetchText fetches downloadURL and returns at most maxBytes of its body.
// truncated reports whether the body was longer than maxBytes.
//
// The link must be https; redirects to anything else are refused, and the Referer
// header net/http would derive from the link is removed on every redirect. The response
// must be 2xx with a content type isAcceptableContentType admits: text/* other than
// text/html, or application/octet-stream, which is what the recording provider
// actually labels its recording files with (observed on production; a chat file
// is text whatever its label). The label alone is not trusted: after the body is
// read, isHTMLDocument refuses an HTML document under any label, since a sign-in
// or error page served on a redirect can arrive as text/plain or octet-stream as
// well as text/html; an answer under any other refused label is sniffed the same
// way, so an HTML page is reported as one whatever its label. The body is
// streamed and counted, so a missing or understated Content-Length cannot defeat
// the cap; the sniff reads only the bytes within it.
func (f *Fetcher) FetchText(ctx context.Context, downloadURL string, maxBytes int64) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	resp, err := f.openText(ctx, downloadURL, maxBytes)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = resp.Body.Close() }()

	// Read one byte past the cap to learn whether the body continues.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, false, classifyTransportError(ctx, err)
	}
	// Fail closed on a body that opens like HTML whatever the label said. The
	// error carries nothing of the body.
	if isHTMLDocument(data) {
		return nil, false, ErrHTMLBody
	}
	if int64(len(data)) > maxBytes {
		return data[:maxBytes], true, nil
	}
	return data, false, nil
}

// StreamText fetches downloadURL as FetchText does and calls read with its body as
// it arrives, cut at maxBytes, instead of returning it whole. The HTML check runs
// on the first bytes (htmlSniffBytes, within the cap) before read is called; a
// body that opens like HTML is ErrHTMLBody and read never runs. Errors reading the
// body are this package's sentinels. truncated, once the body is exhausted,
// reports whether the file was longer than maxBytes.
func (f *Fetcher) StreamText(ctx context.Context, downloadURL string, maxBytes int64, read func(body io.Reader, truncated func() bool) error) error {
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	resp, err := f.openText(ctx, downloadURL, maxBytes)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	body := bufio.NewReaderSize(&classifiedReader{ctx: ctx, r: resp.Body}, htmlSniffBytes)
	head, err := body.Peek(int(min(htmlSniffBytes, maxBytes)))
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return err
	}
	if isHTMLDocument(head) {
		return ErrHTMLBody
	}
	capped := &capReader{r: body, left: maxBytes}
	return read(capped, capped.truncated)
}

// openText sends the request and checks the answer's status and label, as
// FetchText describes. The caller closes the body.
func (f *Fetcher) openText(ctx context.Context, downloadURL string, maxBytes int64) (*http.Response, error) {
	if !isHTTPSLink(downloadURL) {
		return nil, ErrInvalidLink
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, ErrInvalidLink
	}
	req.Header.Set("Accept", "text/plain, text/*;q=0.9, application/octet-stream;q=0.8")

	resp, err := f.client.Do(req)
	if err != nil {
		// err is a *url.Error carrying the URL: classify it and drop it.
		return nil, classifyTransportError(ctx, err)
	}
	fail := func(err error) (*http.Response, error) {
		_ = resp.Body.Close()
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fail(&StatusError{StatusCode: resp.StatusCode})
	}
	contentType := resp.Header.Get("Content-Type")
	if isHTMLContentType(contentType) {
		return fail(ErrHTMLType)
	}
	if !isAcceptableContentType(contentType) {
		// Any other label is refused, but an HTML page under it (an error page
		// mislabelled as JSON, say) is still reported as one: the first bytes are
		// sniffed, bounded by htmlSniffBytes and the cap.
		sniff, err := io.ReadAll(io.LimitReader(resp.Body, min(htmlSniffBytes, maxBytes)))
		if err == nil && isHTMLDocument(sniff) {
			return fail(ErrHTMLBody)
		}
		return fail(ErrNotText)
	}
	return resp, nil
}

// classifiedReader replaces an error reading the body with this package's
// sentinel: the transport's own errors may carry the URL.
type classifiedReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *classifiedReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = classifyTransportError(c.ctx, err)
	}
	return n, err
}

// capReader gives at most left bytes of r. Once they are given, it reads one more
// byte to learn whether the body continues (truncated).
type capReader struct {
	r    io.Reader
	left int64
	more bool
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		n, err := c.r.Read(one[:])
		if n > 0 {
			c.more = true
		} else if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		return 0, io.EOF
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

func (c *capReader) truncated() bool { return c.more }

// isHTTPSLink reports whether s parses as an absolute https URL with a host.
func isHTTPSLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// isAcceptableContentType accepts the two labels a recording provider puts on a
// chat file: a text/* media type other than text/html, and
// application/octet-stream, the generic label the provider serves its recording
// files with on production (parameters such as charset are ignored). text/html is
// refused before the body is read: it is a sign-in or error page even when it
// comes with a 200 after a redirect; isHTMLDocument catches the same page under
// another label. An absent or unparsable Content-Type is not accepted.
func isAcceptableContentType(header string) bool {
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil {
		return false
	}
	if mediaType == "application/octet-stream" {
		return true
	}
	return strings.HasPrefix(mediaType, "text/") && mediaType != "text/html"
}

// isHTMLContentType reports whether header names the text/html media type
// (parameters such as charset ignored).
func isHTMLContentType(header string) bool {
	mediaType, _, err := mime.ParseMediaType(header)
	return err == nil && mediaType == "text/html"
}

// isHTMLDocument reports whether body opens like an HTML document: after an
// optional UTF-8 byte-order mark, leading whitespace, and any leading HTML
// comments ("<!-- -->") or XML prologs and processing instructions ("<? ?>",
// the start of an XHTML page), which pages commonly open with, it starts with
// "<" followed by an ASCII letter or "!": a document declaration ("<!DOCTYPE",
// even truncated), a CDATA section, or any tag ("<html", "<head", "<body",
// "<script", "<div", in any case). A leading comment or prolog left
// unterminated within the bytes read is taken as HTML too. A real chat line
// opens with a timestamp, so nothing a chat file starts with is lost; the
// route fails closed on everything else that opens like markup. An empty body
// is not HTML (an empty chat file is a session with no messages), and "<"
// followed by anything else (a digit, a space, "/", the end of the body) is
// left to the parser. The body is already bounded by the caller; the scan is
// linear in it.
func isHTMLDocument(body []byte) bool {
	body = bytes.TrimPrefix(body, []byte("\xEF\xBB\xBF"))
	for {
		body = bytes.TrimLeft(body, " \t\r\n\f")
		var closer []byte
		switch {
		case bytes.HasPrefix(body, []byte("<!--")):
			closer = []byte("-->")
		case bytes.HasPrefix(body, []byte("<?")):
			closer = []byte("?>")
		default:
			if len(body) < 2 || body[0] != '<' {
				return false
			}
			c := body[1]
			return c == '!' || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
		}
		end := bytes.Index(body[2:], closer)
		if end < 0 {
			return true
		}
		body = body[2+end+len(closer):]
	}
}

// classifyTransportError maps a transport-level error to a sentinel. The
// original error is dropped on purpose: *url.Error and *net.OpError format the
// URL or the host into their messages.
func classifyTransportError(ctx context.Context, err error) error {
	if errors.Is(err, ErrInvalidLink) {
		return ErrInvalidLink
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimeout
	}
	return ErrTransport
}
