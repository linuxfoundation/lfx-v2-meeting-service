// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/proxy"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/logging"
	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

const itxScope = "manage:zoom"

const (
	acceptJSON     = "application/json"
	acceptCalendar = "text/calendar"
	// Allow larger calendar downloads than JSON responses while bounding the
	// bytes retained from any ITX response, including non-2xx responses.
	maxJSONResponseBytes     int64 = 8 << 20
	maxCalendarResponseBytes int64 = 16 << 20
)

type apiRequest struct {
	method   string
	path     string
	pathArgs []string
	query    url.Values
	body     any
	accept   string
	// debugOp names the operation for logging purposes. It drives the
	// Debug-level request/response lines below and, unconditionally, the
	// operation name in the Error-level failure log. Every call site should
	// set it.
	debugOp     string
	debugFields []any
	// redactQuery lists query parameter keys whose values must never appear
	// in logs (e.g. email/name/user_id on the join-link request). The real
	// request still sends the unredacted values to ITX; only the URL used
	// in slog output is masked.
	redactQuery []string
	// skipBodyLog suppresses the "request" body field in the Debug request
	// log. Use it when body is a type proxy.RequestJSONForLog's audit-field
	// redaction doesn't know about and that carries PII (e.g. AcceptInvite's
	// email/username) — the op name/method/url/statusCode still log.
	skipBodyLog bool
	// skipResponseLog suppresses the "response" body field in the Debug
	// success log and the Error failure log. Use it when the response type
	// carries fields proxy.ResponseJSONForLog's generic created_by/updated_by/
	// modified_by/file_uploaded_by redaction doesn't reach — e.g. a meeting's
	// host_key/passcode/owner, a join link's URL, or a registrant's direct
	// email/name fields — statusCode and the operation name still log.
	skipResponseLog bool
	parseError      string
	// headers are extra request headers, for example the If-Match precondition of an update. They are set after
	// the standard ones, so a name that matches one of them (Content-Type, Accept, x-scope) replaces it: only pass
	// headers that are not among those.
	headers map[string]string
}

// redactQueryParams returns rawURL with the values of the given query
// parameter keys replaced with "REDACTED", for safe use in log output. The
// original URL (used for the actual outbound request) is left untouched.
func redactQueryParams(rawURL string, keys []string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		// Fail closed: an unparseable URL can't be checked for the sensitive
		// keys we're trying to redact, and rawURL may still carry them (e.g.
		// a malformed BaseURL config with a join-link query attached).
		return "REDACTED (unparseable URL)"
	}
	q := u.Query()
	redacted := false
	for _, k := range keys {
		if q.Has(k) {
			q.Set(k, "REDACTED")
			redacted = true
		}
	}
	if !redacted {
		return rawURL
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// maxLoggedResponseBytes bounds the size of an ITX response body written to
// logs, so a large or malformed upstream response can't flood log storage.
const maxLoggedResponseBytes = 512

// truncateForLog caps s at max bytes, appending a marker if truncated.
func truncateForLog(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "...(truncated)"
}

// apiURL builds an ITX URL from a path template. Each argument is escaped so it
// fills exactly one path segment. Empty and dot-only arguments are rejected,
// because escaping cannot stop them from changing the path.
func (c *Client) apiURL(path string, args ...string) (string, error) {
	if len(args) == 0 {
		return c.config.BaseURL + path, nil
	}
	segments := make([]any, len(args))
	for i, arg := range args {
		if arg == "" || arg == "." || arg == ".." {
			return "", domain.NewValidationError("invalid identifier in request path")
		}
		segments[i] = url.PathEscape(arg)
	}
	return c.config.BaseURL + fmt.Sprintf(path, segments...), nil
}

func withQuery(rawURL string, query url.Values) string {
	if len(query) == 0 {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL + "?" + query.Encode()
	}
	u.RawQuery = query.Encode()
	return u.String()
}

// execute sends the request and returns the response body. See send for the response headers.
func (c *Client) execute(ctx context.Context, req apiRequest) ([]byte, error) {
	body, _, err := c.send(ctx, req)
	return body, err
}

// send sends the request and returns the response body and headers of a 2xx response.
func (c *Client) send(ctx context.Context, req apiRequest) ([]byte, http.Header, error) {
	apiURL, err := c.apiURL(req.path, req.pathArgs...)
	if err != nil {
		return nil, nil, err
	}
	targetURL := withQuery(apiURL, req.query)
	logURL := targetURL
	if len(req.redactQuery) > 0 {
		logURL = redactQueryParams(targetURL, req.redactQuery)
	}

	op := req.debugOp
	if op == "" {
		// Should not happen once every call site sets debugOp; keeps the
		// failure logging below meaningful even if one is missed.
		op = "unnamed ITX request"
	}

	var bodyReader io.Reader
	var bodyBytes []byte
	if req.body != nil {
		var err error
		bodyBytes, err = json.Marshal(req.body)
		if err != nil {
			return nil, nil, domain.NewInternalError("failed to marshal request", err)
		}
		bodyReader = bytes.NewReader(bodyBytes)
	}

	if req.debugOp != "" {
		fields := append([]any{"method", req.method, "url", logURL}, req.debugFields...)
		if req.body != nil && !req.skipBodyLog {
			fields = append(fields, "request", proxy.RequestJSONForLog(req.body))
		}
		slog.DebugContext(ctx, "ITX "+op+" request", fields...)
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.method, targetURL, bodyReader)
	if err != nil {
		return nil, nil, domain.NewInternalError("failed to create request", err)
	}

	if bodyReader != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if req.accept != "" {
		httpReq.Header.Set("Accept", req.accept)
	}
	httpReq.Header.Set("x-scope", itxScope)
	for name, value := range req.headers {
		httpReq.Header.Set(name, value)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		// Error, not Debug: a transport failure (DNS, timeout, connection
		// refused) is exactly the kind of issue that must be visible without
		// flipping LOG_LEVEL, so this is unconditional regardless of debugOp.
		// http.Client.Do commonly returns a *url.Error whose Error() string
		// embeds the full request URL (including query), so the same
		// redaction applied to logURL must also be applied to the error text.
		errMsg := err.Error()
		if len(req.redactQuery) > 0 {
			errMsg = strings.ReplaceAll(errMsg, targetURL, logURL)
		}
		slog.ErrorContext(ctx, "ITX "+op+" request failed",
			"method", req.method, "url", logURL, logging.ErrKey, errMsg)
		return nil, nil, domain.NewUnavailableError("ITX service request failed", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	maxResponseBytes := maxJSONResponseBytes
	if req.accept == acceptCalendar && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		maxResponseBytes = maxCalendarResponseBytes
	}
	if resp.ContentLength > maxResponseBytes {
		slog.ErrorContext(ctx, "ITX "+op+" response exceeds size limit",
			"method", req.method, "url", logURL, "statusCode", resp.StatusCode, "maxBytes", maxResponseBytes)
		return nil, nil, domain.NewUnavailableError("ITX response exceeds size limit")
	}
	// Read one byte beyond the limit to distinguish an exact-limit response
	// from an oversized one without consuming the rest of the upstream stream.
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		slog.ErrorContext(ctx, "ITX "+op+" failed to read response",
			"method", req.method, "url", logURL, "statusCode", resp.StatusCode, logging.ErrKey, err)
		return nil, nil, domain.NewInternalError("failed to read response", err)
	}
	if int64(len(respBody)) > maxResponseBytes {
		slog.ErrorContext(ctx, "ITX "+op+" response exceeds size limit",
			"method", req.method, "url", logURL, "statusCode", resp.StatusCode, "maxBytes", maxResponseBytes)
		return nil, nil, domain.NewUnavailableError("ITX response exceeds size limit")
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Unconditional Error log with the ITX status code — this is the
		// visibility gap #1897 exists to close: previously a non-2xx from ITX
		// left zero trace in application logs. The response body is included
		// unless skipResponseLog or skipBodyLog is set: some ITX error bodies
		// echo the submitted fields verbatim, so an operation whose request
		// carries PII (skipBodyLog) is just as much at risk here as one whose
		// response does.
		errFields := []any{"method", req.method, "url", logURL, "statusCode", resp.StatusCode}
		if !req.skipResponseLog && !req.skipBodyLog {
			errFields = append(errFields, "response", truncateForLog(proxy.ResponseJSONForLog(respBody), maxLoggedResponseBytes))
		}
		slog.ErrorContext(ctx, "ITX "+op+" error response", errFields...)
		return nil, nil, recordAndMapHTTPError(ctx, op, resp.StatusCode, respBody)
	}

	if req.debugOp != "" {
		respFields := []any{"statusCode", resp.StatusCode}
		if !req.skipResponseLog {
			respFields = append(respFields, "response", truncateForLog(proxy.ResponseJSONForLog(respBody), maxLoggedResponseBytes))
		}
		slog.DebugContext(ctx, "ITX "+op+" response", respFields...)
	}

	return respBody, resp.Header, nil
}

func (c *Client) doJSON(ctx context.Context, req apiRequest, dest any) error {
	_, err := c.doJSONWithHeaders(ctx, req, dest)
	return err
}

// doJSONWithHeaders is doJSON that also returns the response headers.
func (c *Client) doJSONWithHeaders(ctx context.Context, req apiRequest, dest any) (http.Header, error) {
	respBody, header, err := c.send(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(respBody) == 0 {
		if dest == nil {
			return header, nil
		}
		return nil, domain.NewInternalError("empty response body", nil)
	}

	parseError := req.parseError
	if parseError == "" {
		parseError = "failed to parse response"
	}
	if err := json.Unmarshal(respBody, dest); err != nil {
		return nil, domain.NewInternalError(parseError, err)
	}
	return header, nil
}

func doJSONTyped[T any](c *Client, ctx context.Context, req apiRequest) (*T, error) {
	var result T
	if err := c.doJSON(ctx, req, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// doJSONTypedWithHeaders is doJSONTyped that also returns the response headers.
func doJSONTypedWithHeaders[T any](c *Client, ctx context.Context, req apiRequest) (*T, http.Header, error) {
	var result T
	header, err := c.doJSONWithHeaders(ctx, req, &result)
	if err != nil {
		return nil, nil, err
	}
	return &result, header, nil
}

func doJSONTypedOptional[T any](c *Client, ctx context.Context, req apiRequest) (*T, error) {
	respBody, err := c.execute(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(respBody) == 0 {
		return nil, nil
	}

	parseError := req.parseError
	if parseError == "" {
		parseError = "failed to unmarshal response"
	}
	var result T
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, domain.NewInternalError(parseError, err)
	}
	return &result, nil
}

func (c *Client) doNoContent(ctx context.Context, req apiRequest) error {
	_, err := c.execute(ctx, req)
	return err
}

func (c *Client) doRaw(ctx context.Context, req apiRequest) ([]byte, error) {
	return c.execute(ctx, req)
}

// recordAndMapHTTPError maps a non-2xx status to a domain error. For 5xx
// responses it also records a status-only error on the active OTel span so
// that Datadog surfaces error.message/error.type without leaking upstream
// PII. 4xx responses are expected client errors, not server faults, so they
// don't flip the span to an error status — instead they get status-code/
// operation attributes, keeping them traceable without polluting error-rate
// monitors.
func recordAndMapHTTPError(ctx context.Context, op string, statusCode int, body []byte) error {
	err := mapHTTPError(statusCode, body)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Int("itx.status_code", statusCode),
		attribute.String("itx.operation", op),
	)
	if statusCode >= 500 {
		span.RecordError(fmt.Errorf("HTTP %d", statusCode))
		span.SetStatus(codes.Error, fmt.Sprintf("HTTP %d", statusCode))
	}
	return err
}

func mapHTTPError(statusCode int, body []byte) error {
	var errMsg itx.ErrorResponse
	_ = json.Unmarshal(body, &errMsg)

	message := errMsg.Message
	if message == "" {
		message = errMsg.Error
	}
	if message == "" {
		message = fmt.Sprintf("HTTP %d error", statusCode)
	}

	var domainErr *domain.DomainError
	switch statusCode {
	case http.StatusBadRequest:
		domainErr = domain.NewValidationError(message)
	case http.StatusUnauthorized, http.StatusForbidden:
		domainErr = domain.NewValidationError(fmt.Sprintf("authentication/authorization failed: %s", message))
	case http.StatusNotFound:
		domainErr = domain.NewNotFoundError(message)
	case http.StatusConflict:
		domainErr = domain.NewConflictError(message)
	case http.StatusPreconditionFailed:
		domainErr = domain.NewPreconditionFailedError(message)
	case http.StatusServiceUnavailable:
		domainErr = domain.NewUnavailableError(message)
	default:
		domainErr = domain.NewInternalError(message)
	}

	// The message carries upstream body text, which can echo participant identifiers.
	// The caller still gets it through Error(); a log attribute shows only LogMessage.
	domainErr.LogMessage = fmt.Sprintf("ITX returned HTTP %d (%s)", statusCode, domainErr.Type)
	return domainErr
}
