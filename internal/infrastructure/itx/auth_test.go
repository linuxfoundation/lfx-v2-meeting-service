// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package itx

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Not parallel: it replaces the global tracer provider and http.DefaultTransport.
func TestNewAuthenticatedHTTPClient_Spans(t *testing.T) {
	// One TLS server stands in for both Auth0 and ITX.
	var sent url.Values
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/jwks.json":
			_, _ = w.Write([]byte(`{"keys":[]}`))
		case "/oauth/token":
			_, _ = w.Write([]byte(`{"access_token":"access-token","token_type":"Bearer","expires_in":3600}`))
		default:
			sent = r.URL.Query()
		}
	}))
	t.Cleanup(server.Close)

	previousTransport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = previousTransport })

	recorder := tracetest.NewSpanRecorder()
	previousProvider := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previousProvider) })

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	client := newAuthenticatedHTTPClient(Config{
		ClientID:    "client-id",
		PrivateKey:  string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
		Auth0Domain: server.URL,
		Audience:    "audience",
		Timeout:     5 * time.Second,
	})

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		server.URL+"/join_link?email=marker%40example.com&name=marker", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	assert.Equal(t, "marker@example.com", sent.Get("email"))

	var recorded string
	for _, span := range recorder.Ended() {
		recorded += fmt.Sprintf("%s %v %v %v\n", span.Name(), span.Attributes(), span.Events(), span.Status())
	}
	assert.Contains(t, recorded, "/join_link?email=REDACTED&name=REDACTED")
	assert.NotContains(t, recorded, "marker")
}
