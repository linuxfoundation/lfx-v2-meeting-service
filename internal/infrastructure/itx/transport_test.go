// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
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
