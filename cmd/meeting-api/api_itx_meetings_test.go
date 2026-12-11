// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	goahttp "goa.design/goa/v3/http"
	goa "goa.design/goa/v3/pkg"
	"goa.design/goa/v3/security"

	genhttp "github.com/linuxfoundation/lfx-v2-meeting-service/gen/http/meeting_service/server"
	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
	"github.com/linuxfoundation/lfx-v2-meeting-service/internal/domain"
	itxclient "github.com/linuxfoundation/lfx-v2-meeting-service/internal/infrastructure/itx"
	itxservice "github.com/linuxfoundation/lfx-v2-meeting-service/internal/service/itx"
)

// passthroughIDMapper maps every ID to itself, so a test can focus on the request and response headers.
type passthroughIDMapper struct{ domain.IDMapper }

func (passthroughIDMapper) MapProjectV2ToV1(_ context.Context, id string) (string, error) {
	return id, nil
}
func (passthroughIDMapper) MapProjectV1ToV2(_ context.Context, id string) (string, error) {
	return id, nil
}
func (passthroughIDMapper) MapCommitteeV2ToV1(_ context.Context, id string) (string, error) {
	return id, nil
}
func (passthroughIDMapper) MapCommitteeV1ToV2(_ context.Context, id string) (string, error) {
	return id, nil
}

// fakeITX is an ITX that records the If-Match header of the last write and answers reads with a fixed ETag.
type fakeITX struct {
	mu          sync.Mutex
	etag        string // ETag returned by GETs ("" = none)
	writeStatus int    // status of PUTs and DELETEs
	writeBody   string
	ifMatch     string
	ifMatchSent bool
}

func (f *fakeITX) lastWrite() (ifMatch string, sent bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ifMatch, f.ifMatchSent
}

func (f *fakeITX) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	switch r.Method {
	case http.MethodGet:
		if f.etag != "" {
			w.Header().Set("ETag", f.etag)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/zoom/meetings/mtg-1":
			_, _ = w.Write([]byte(`{"id":"mtg-1","project":"proj-1","topic":"Weekly"}`))
			return
		case "/v2/zoom/past_meetings/pm-1":
			_, _ = w.Write([]byte(`{"past_meeting_id":"pm-1","meeting_id":"mtg-1","project_id":"proj-1","topic":"Weekly"}`))
			return
		case "/v2/zoom/meetings/mtg-1/attachments/" + wireAttachmentID:
			_, _ = w.Write([]byte(`{"id":"` + wireAttachmentID + `","meeting_id":"mtg-1","type":"link","category":"Notes","name":"Agenda","link":"https://example.com/agenda"}`))
			return
		case "/v2/zoom/past_meetings/pm-1/attachments/" + wireAttachmentID:
			_, _ = w.Write([]byte(`{"id":"` + wireAttachmentID + `","meeting_and_occurrence_id":"pm-1","type":"link","category":"Notes","name":"Agenda","link":"https://example.com/agenda"}`))
			return
		case "/v2/zoom/past_meetings/pm-1/summaries/" + wireSummaryID:
			_, _ = w.Write([]byte(`{"id":"` + wireSummaryID + `","meeting_and_occurrence_id":"pm-1","requires_approval":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"reg-1","email":"alice@example.com","first_name":"Alice"}`))
	case http.MethodPut, http.MethodDelete:
		f.mu.Lock()
		_, f.ifMatchSent = r.Header["If-Match"]
		f.ifMatch = r.Header.Get("If-Match")
		f.mu.Unlock()
		if f.writeStatus != http.StatusNoContent {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(f.writeStatus)
		_, _ = w.Write([]byte(f.writeBody))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// newITXTestAPI wires the real ITX client, services and handlers to the fake ITX.
func newITXTestAPI(t *testing.T, itx *fakeITX) *MeetingsAPI {
	t.Helper()
	server := httptest.NewServer(itx)
	t.Cleanup(server.Close)
	client := itxclient.NewClientWithHTTPClient(itxclient.Config{BaseURL: server.URL}, server.Client())
	mapper := passthroughIDMapper{}
	return &MeetingsAPI{
		itxMeetingService:    itxservice.NewMeetingService(client, client, mapper, nil, nil),
		itxRegistrantService: itxservice.NewRegistrantService(client, client, mapper, nil, nil),

		itxPastMeetingService:        itxservice.NewPastMeetingService(client.PastMeetings(), client, mapper, nil),
		itxPastMeetingSummaryService: itxservice.NewPastMeetingSummaryService(client.PastMeetingSummaries(), nil, nil),

		itxMeetingAttachmentService:     itxservice.NewMeetingAttachmentService(client.MeetingAttachments(), nil),
		itxPastMeetingAttachmentService: itxservice.NewPastMeetingAttachmentService(client.PastMeetingAttachments(), nil),
	}
}

// wireSummaryID is the summary UID the fake ITX serves; the design requires a UUID.
const wireSummaryID = "456e7890-e89b-12d3-a456-426614174000"

// wireAttachmentID is the attachment ID the fake ITX serves; the design requires a UUID.
const wireAttachmentID = "123e4567-e89b-12d3-a456-426614174000"

const staleBody = `{"message":"this meeting was changed by someone else since you read it"}`

func TestGetItxMeeting_ETag(t *testing.T) {
	t.Run("the revision from ITX is returned as the etag", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{etag: "7"})

		result, err := api.GetItxMeeting(context.Background(), &meetingsvc.GetItxMeetingPayload{MeetingID: "mtg-1"})

		require.NoError(t, err)
		require.NotNil(t, result.Etag)
		assert.Equal(t, "7", *result.Etag)
		assert.Equal(t, "Weekly", *result.Meeting.Title)
	})

	t.Run("no etag is returned when ITX sent none", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{})

		result, err := api.GetItxMeeting(context.Background(), &meetingsvc.GetItxMeetingPayload{MeetingID: "mtg-1"})

		require.NoError(t, err)
		assert.Nil(t, result.Etag)
	})
}

func updateMeetingPayload(ifMatch *string) *meetingsvc.UpdateItxMeetingPayload {
	return &meetingsvc.UpdateItxMeetingPayload{
		MeetingID: "mtg-1", ProjectUID: "proj-1", Title: "Weekly", StartTime: "2031-01-01T10:00:00Z",
		Duration: 30, Timezone: "UTC", Visibility: "public", IfMatch: ifMatch,
	}
}

func TestUpdateItxMeeting_IfMatch(t *testing.T) {
	t.Run("a set If-Match is forwarded to ITX", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxMeeting(context.Background(), updateMeetingPayload(strPtr("7"))))

		ifMatch, sent := itx.lastWrite()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
	})

	t.Run("without If-Match the update is unconditional", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxMeeting(context.Background(), updateMeetingPayload(nil)))

		_, sent := itx.lastWrite()
		assert.False(t, sent)
	})

	t.Run("a stale If-Match is answered 412", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: staleBody})

		err := api.UpdateItxMeeting(context.Background(), updateMeetingPayload(strPtr("3")))

		var precondition *meetingsvc.PreconditionFailedError
		require.ErrorAs(t, err, &precondition)
		assert.Equal(t, "412", precondition.Code)
	})
}

func TestUpdateItxOccurrence_IfMatch(t *testing.T) {
	payload := func(ifMatch *string) *meetingsvc.UpdateItxOccurrencePayload {
		return &meetingsvc.UpdateItxOccurrencePayload{MeetingID: "mtg-1", OccurrenceID: "1640995200", Topic: strPtr("Moved"), IfMatch: ifMatch}
	}

	t.Run("a set If-Match, the meeting's ETag, is forwarded to ITX", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxOccurrence(context.Background(), payload(strPtr("7"))))

		ifMatch, sent := itx.lastWrite()
		assert.True(t, sent)
		assert.Equal(t, "7", ifMatch)
	})

	t.Run("without If-Match the update is unconditional", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxOccurrence(context.Background(), payload(nil)))

		_, sent := itx.lastWrite()
		assert.False(t, sent)
	})

	t.Run("a stale If-Match is answered 412", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: staleBody})

		err := api.UpdateItxOccurrence(context.Background(), payload(strPtr("3")))

		var precondition *meetingsvc.PreconditionFailedError
		require.ErrorAs(t, err, &precondition)
		assert.Equal(t, "412", precondition.Code)
	})
}

// newWireTestHandler mounts the generated HTTP handlers of the ETag / If-Match endpoints the same way server.go
// does, with the JWT check stubbed out, so a test exercises the header decoding and encoding of the generated code.
func newWireTestHandler(api *MeetingsAPI) http.Handler {
	mux := goahttp.NewMuxer()
	auth := func(ctx context.Context, _ string, _ *security.JWTScheme) (context.Context, error) { return ctx, nil }
	mount := func(mountFn func(goahttp.Muxer, http.Handler), newHandler func(goa.Endpoint, goahttp.Muxer, func(*http.Request) goahttp.Decoder, func(context.Context, http.ResponseWriter) goahttp.Encoder, func(context.Context, http.ResponseWriter, error), func(context.Context, error) goahttp.Statuser) http.Handler, endpoint goa.Endpoint) {
		mountFn(mux, newHandler(endpoint, mux, goahttp.RequestDecoder, createResponseEncoder(), nil, nil))
	}
	mount(genhttp.MountGetItxMeetingHandler, genhttp.NewGetItxMeetingHandler, meetingsvc.NewGetItxMeetingEndpoint(api, auth))
	mount(genhttp.MountUpdateItxMeetingHandler, genhttp.NewUpdateItxMeetingHandler, meetingsvc.NewUpdateItxMeetingEndpoint(api, auth))
	mount(genhttp.MountUpdateItxOccurrenceHandler, genhttp.NewUpdateItxOccurrenceHandler, meetingsvc.NewUpdateItxOccurrenceEndpoint(api, auth))
	mount(genhttp.MountDeleteItxOccurrenceHandler, genhttp.NewDeleteItxOccurrenceHandler, meetingsvc.NewDeleteItxOccurrenceEndpoint(api, auth))
	mount(genhttp.MountGetItxRegistrantHandler, genhttp.NewGetItxRegistrantHandler, meetingsvc.NewGetItxRegistrantEndpoint(api, auth))
	mount(genhttp.MountUpdateItxRegistrantHandler, genhttp.NewUpdateItxRegistrantHandler, meetingsvc.NewUpdateItxRegistrantEndpoint(api, auth))
	mount(genhttp.MountGetItxPastMeetingHandler, genhttp.NewGetItxPastMeetingHandler, meetingsvc.NewGetItxPastMeetingEndpoint(api, auth))
	mount(genhttp.MountUpdateItxPastMeetingHandler, genhttp.NewUpdateItxPastMeetingHandler, meetingsvc.NewUpdateItxPastMeetingEndpoint(api, auth))
	mount(genhttp.MountGetItxPastMeetingSummaryHandler, genhttp.NewGetItxPastMeetingSummaryHandler, meetingsvc.NewGetItxPastMeetingSummaryEndpoint(api, auth))
	mount(genhttp.MountUpdateItxPastMeetingSummaryHandler, genhttp.NewUpdateItxPastMeetingSummaryHandler, meetingsvc.NewUpdateItxPastMeetingSummaryEndpoint(api, auth))
	mount(genhttp.MountGetItxMeetingAttachmentHandler, genhttp.NewGetItxMeetingAttachmentHandler, meetingsvc.NewGetItxMeetingAttachmentEndpoint(api, auth))
	mount(genhttp.MountUpdateItxMeetingAttachmentHandler, genhttp.NewUpdateItxMeetingAttachmentHandler, meetingsvc.NewUpdateItxMeetingAttachmentEndpoint(api, auth))
	mount(genhttp.MountGetItxPastMeetingAttachmentHandler, genhttp.NewGetItxPastMeetingAttachmentHandler, meetingsvc.NewGetItxPastMeetingAttachmentEndpoint(api, auth))
	mount(genhttp.MountUpdateItxPastMeetingAttachmentHandler, genhttp.NewUpdateItxPastMeetingAttachmentHandler, meetingsvc.NewUpdateItxPastMeetingAttachmentEndpoint(api, auth))
	return mux
}

// wireRequest sends one request through the generated HTTP stack. A non-empty ifMatch is sent as the If-Match header.
func wireRequest(h http.Handler, method, path, body, ifMatch string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("Content-Type", "application/json")
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	wireMeetingPath    = "/itx/meetings/mtg-1"
	wireOccurrencePath = "/itx/meetings/mtg-1/occurrences/1640995200"
	wireMeetingBody    = `{"project_uid":"proj-1","title":"Weekly","start_time":"2031-01-01T10:00:00Z","duration":30,"timezone":"UTC","visibility":"public"}`
	wireOccurrenceBody = `{"topic":"Moved"}`
)

func TestItxMeetingETagWireBehavior(t *testing.T) {
	t.Run("GET returns the ETag as a header and not in the body", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{etag: "7"}))

		rec := wireRequest(h, http.MethodGet, wireMeetingPath, "", "")

		require.Equal(t, http.StatusOK, rec.Code, "response body: %s", rec.Body.String())
		assert.Equal(t, "7", rec.Header().Get("ETag"))
		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "Weekly", body["title"])
		assert.NotContains(t, body, "etag", "the ETag travels in the header only")
	})

	t.Run("GET has no ETag header when ITX sent none", func(t *testing.T) {
		h := newWireTestHandler(newITXTestAPI(t, &fakeITX{}))

		rec := wireRequest(h, http.MethodGet, wireMeetingPath, "", "")

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, rec.Header().Values("ETag"))
	})

	for name, c := range map[string]struct{ path, body string }{
		"meeting":    {wireMeetingPath, wireMeetingBody},
		"occurrence": {wireOccurrencePath, wireOccurrenceBody},
	} {
		t.Run("PUT "+name+" forwards If-Match to ITX and answers 204 with no body or ETag", func(t *testing.T) {
			itx := &fakeITX{writeStatus: http.StatusNoContent}
			h := newWireTestHandler(newITXTestAPI(t, itx))

			rec := wireRequest(h, http.MethodPut, c.path, c.body, "7")

			require.Equal(t, http.StatusNoContent, rec.Code, "response body: %s", rec.Body.String())
			ifMatch, sent := itx.lastWrite()
			assert.True(t, sent)
			assert.Equal(t, "7", ifMatch)
			assert.Empty(t, rec.Body.String())
			assert.Empty(t, rec.Header().Get("ETag"), "an update does not return an ETag; the client reads the resource again")
		})

		t.Run("PUT "+name+" without If-Match is unconditional", func(t *testing.T) {
			itx := &fakeITX{writeStatus: http.StatusNoContent}
			h := newWireTestHandler(newITXTestAPI(t, itx))

			rec := wireRequest(h, http.MethodPut, c.path, c.body, "")

			require.Equal(t, http.StatusNoContent, rec.Code, "response body: %s", rec.Body.String())
			_, sent := itx.lastWrite()
			assert.False(t, sent)
		})

		t.Run("PUT "+name+" with a stale If-Match is answered 412", func(t *testing.T) {
			h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: staleBody}))

			rec := wireRequest(h, http.MethodPut, c.path, c.body, "3")

			require.Equal(t, http.StatusPreconditionFailed, rec.Code, "response body: %s", rec.Body.String())
			var body map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, "412", body["code"])
		})

		t.Run("PUT "+name+" with a malformed If-Match is answered 400 by ITX", func(t *testing.T) {
			h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusBadRequest, writeBody: `{"message":"invalid If-Match"}`}))

			rec := wireRequest(h, http.MethodPut, c.path, c.body, "*")

			assert.Equal(t, http.StatusBadRequest, rec.Code, "response body: %s", rec.Body.String())
		})
	}
}

// PCC-1707: an ITX 409 on an occurrence write reaches the client as 409, not 500.
func TestItxOccurrenceConflictWireBehavior(t *testing.T) {
	const conflictBody = `{"code":"409","message":"this meeting was changed by someone else while you were editing it. Please reload and try again."}`

	for method, body := range map[string]string{
		http.MethodPut:    wireOccurrenceBody,
		http.MethodDelete: "",
	} {
		t.Run(method+" occurrence answers 409 when ITX does", func(t *testing.T) {
			h := newWireTestHandler(newITXTestAPI(t, &fakeITX{writeStatus: http.StatusConflict, writeBody: conflictBody}))

			rec := wireRequest(h, method, wireOccurrencePath, body, "")

			require.Equal(t, http.StatusConflict, rec.Code, "response body: %s", rec.Body.String())
			var resp map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			assert.Equal(t, "409", resp["code"])
		})
	}
}
