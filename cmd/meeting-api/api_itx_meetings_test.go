// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	writeStatus int    // status of PUTs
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
		if r.URL.Path == "/v2/zoom/meetings/mtg-1" {
			_, _ = w.Write([]byte(`{"id":"mtg-1","project":"proj-1","topic":"Weekly"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"reg-1","email":"alice@example.com","first_name":"Alice"}`))
	case http.MethodPut:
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
	}
}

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
