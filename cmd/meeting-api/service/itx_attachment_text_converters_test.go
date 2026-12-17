// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/linuxfoundation/lfx-v2-meeting-service/pkg/models/itx"
)

func TestConvertAttachmentTextToGoa(t *testing.T) {
	t.Run("page_count is omitted at zero, next_offset at the end; the rest is always present", func(t *testing.T) {
		g := ConvertAttachmentTextToGoa(&itx.AttachmentTextResponse{
			AttachmentID: "a1", Name: "notes.md", FileContentType: "text/markdown", TotalChars: 0, Text: "",
		})
		require.NotNil(t, g)
		assert.Nil(t, g.PageCount)
		assert.Nil(t, g.NextOffset)
		assert.Equal(t, "", g.Text)
		assert.False(t, g.Truncated)
	})

	t.Run("every field is carried", func(t *testing.T) {
		next := 29871
		g := ConvertAttachmentTextToGoa(&itx.AttachmentTextResponse{
			AttachmentID: "a1", Name: "deck.pdf", FileContentType: "application/pdf", PageCount: 24,
			TotalChars: 61234, Offset: 0, NextOffset: &next, Truncated: true, Text: "[page 1]",
		})
		require.NotNil(t, g.PageCount)
		assert.Equal(t, 24, *g.PageCount)
		require.NotNil(t, g.NextOffset)
		assert.Equal(t, 29871, *g.NextOffset)
		assert.Equal(t, 61234, g.TotalChars)
		assert.True(t, g.Truncated)
		assert.Equal(t, "[page 1]", g.Text)
		assert.Equal(t, "deck.pdf", g.Name)
		assert.Equal(t, "application/pdf", g.FileContentType)
	})

	t.Run("nil stays nil", func(t *testing.T) {
		assert.Nil(t, ConvertAttachmentTextToGoa(nil))
	})
}
