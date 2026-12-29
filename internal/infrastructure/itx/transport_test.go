// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
)

func TestMapHTTPError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		statusCode int
		body       []byte
		wantType   domain.ErrorType
	}{
		{
			name:       "bad request",
			statusCode: 400,
			body:       []byte(`{"message":"invalid input"}`),
			wantType:   domain.ErrorTypeValidation,
		},
		{
			name:       "not found",
			statusCode: 404,
			body:       []byte(`{"error":"meeting not found"}`),
			wantType:   domain.ErrorTypeNotFound,
		},
		{
			name:       "conflict",
			statusCode: 409,
			body:       []byte(`{"message":"already exists"}`),
			wantType:   domain.ErrorTypeConflict,
		},
		{
			name:       "precondition failed",
			statusCode: 412,
			body:       []byte(`{"message":"this meeting was changed by someone else since you read it"}`),
			wantType:   domain.ErrorTypePreconditionFailed,
		},
		{
			name:       "service unavailable",
			statusCode: 503,
			body:       []byte(`{"message":"downstream unavailable"}`),
			wantType:   domain.ErrorTypeUnavailable,
		},
		{
			name:       "unauthorized",
			statusCode: 401,
			body:       []byte(`{"message":"invalid token"}`),
			wantType:   domain.ErrorTypeValidation,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := mapHTTPError(tt.statusCode, tt.body)
			if domain.GetErrorType(err) != tt.wantType {
				t.Fatalf("GetErrorType() = %v, want %v (err=%v)", domain.GetErrorType(err), tt.wantType, err)
			}
		})
	}
}

func TestMapHTTPError_LogValueOmitsUpstreamText(t *testing.T) {
	t.Parallel()

	const marker = "alice@example.com"
	statuses := []int{400, 401, 403, 404, 409, 412, 500, 503}

	for _, status := range statuses {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()
			err := mapHTTPError(status, []byte(`{"message":"rejected `+marker+`"}`))

			if !strings.Contains(err.Error(), marker) {
				t.Fatalf("Error() = %q, want it to keep the upstream message", err.Error())
			}

			var buf bytes.Buffer
			slog.New(slog.NewJSONHandler(&buf, nil)).Error("failed", "error", err)
			if strings.Contains(buf.String(), marker) {
				t.Fatalf("log record holds upstream text: %s", buf.String())
			}
			want := fmt.Sprintf("ITX returned HTTP %d (%s)", status, domain.GetErrorType(err))
			if !strings.Contains(buf.String(), want) {
				t.Fatalf("log record = %s, want it to contain %q", buf.String(), want)
			}
		})
	}
}

func TestAPIURL(t *testing.T) {
	t.Parallel()

	c := &Client{config: Config{BaseURL: "https://itx.example.test"}}

	tests := []struct {
		name string
		arg  string
		want string
	}{
		{name: "plain", arg: "12343245463-1630560600000", want: "12343245463-1630560600000"},
		{name: "separator", arg: "1/join_link", want: "1%2Fjoin_link"},
		{name: "query", arg: "1?register=true", want: "1%3Fregister=true"},
		{name: "fragment", arg: "1#x", want: "1%23x"},
		{name: "encoded separator", arg: "1%2F2", want: "1%252F2"},
		{name: "dot segments", arg: "../past_meetings", want: "..%2Fpast_meetings"},
		{name: "whitespace and control", arg: "1 \n", want: "1%20%0A"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := c.apiURL("/v2/zoom/meetings/%s", tt.arg)
			if err != nil {
				t.Fatalf("apiURL() error = %v", err)
			}
			if want := "https://itx.example.test/v2/zoom/meetings/" + tt.want; got != want {
				t.Fatalf("apiURL() = %q, want %q", got, want)
			}
		})
	}

	for _, arg := range []string{"", ".", ".."} {
		t.Run("rejects "+strconv.Quote(arg), func(t *testing.T) {
			t.Parallel()
			_, err := c.apiURL("/v2/zoom/meetings/%s/registrants/%s", "1", arg)
			if domain.GetErrorType(err) != domain.ErrorTypeValidation {
				t.Fatalf("apiURL() error = %v, want validation error", err)
			}
		})
	}
}
