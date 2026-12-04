// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	meetingsvc "github.com/linuxfoundation/lfx-v2-meeting-service/gen/meeting_service"
)

func TestGetItxRegistrant_ETag(t *testing.T) {
	t.Run("the revision from ITX is returned as the etag", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{etag: "4"})

		result, err := api.GetItxRegistrant(context.Background(), &meetingsvc.GetItxRegistrantPayload{MeetingID: "mtg-1", RegistrantID: "reg-1"})

		require.NoError(t, err)
		require.NotNil(t, result.Etag)
		assert.Equal(t, "4", *result.Etag)
		assert.Equal(t, "alice@example.com", *result.Registrant.Email)
	})

	t.Run("no etag is returned when ITX sent none", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{})

		result, err := api.GetItxRegistrant(context.Background(), &meetingsvc.GetItxRegistrantPayload{MeetingID: "mtg-1", RegistrantID: "reg-1"})

		require.NoError(t, err)
		assert.Nil(t, result.Etag)
	})
}

func TestUpdateItxRegistrant_IfMatch(t *testing.T) {
	payload := func(ifMatch *string) *meetingsvc.UpdateItxRegistrantPayload {
		return &meetingsvc.UpdateItxRegistrantPayload{MeetingID: "mtg-1", RegistrantID: "reg-1", FirstName: strPtr("Alice"), IfMatch: ifMatch}
	}

	t.Run("a set If-Match is forwarded to ITX", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxRegistrant(context.Background(), payload(strPtr("4"))))

		ifMatch, sent := itx.lastWrite()
		assert.True(t, sent)
		assert.Equal(t, "4", ifMatch)
	})

	t.Run("without If-Match the update is unconditional", func(t *testing.T) {
		itx := &fakeITX{writeStatus: http.StatusNoContent}
		api := newITXTestAPI(t, itx)

		require.NoError(t, api.UpdateItxRegistrant(context.Background(), payload(nil)))

		_, sent := itx.lastWrite()
		assert.False(t, sent)
	})

	t.Run("a stale If-Match is answered 412", func(t *testing.T) {
		api := newITXTestAPI(t, &fakeITX{writeStatus: http.StatusPreconditionFailed, writeBody: `{"message":"this registrant was changed by someone else since you read it"}`})

		err := api.UpdateItxRegistrant(context.Background(), payload(strPtr("1")))

		var precondition *meetingsvc.PreconditionFailedError
		require.ErrorAs(t, err, &precondition)
		assert.Equal(t, "412", precondition.Code)
	})
}
