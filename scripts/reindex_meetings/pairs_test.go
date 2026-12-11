// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePairs(t *testing.T) {
	t.Run("reads pairs, skipping blanks and comments", func(t *testing.T) {
		set, err := parsePairs(strings.NewReader("# affected hosts\n\n100-200,alice\n  300-400 , auth0|bob \n"))

		require.NoError(t, err)
		assert.Len(t, set.wanted, 2)
		assert.Contains(t, set.wanted, pairKey{"100-200", "alice"})
		assert.Contains(t, set.wanted, pairKey{"300-400", "bob"}, "the auth0| prefix and spaces are stripped")
	})

	t.Run("a duplicate pair counts once", func(t *testing.T) {
		set, err := parsePairs(strings.NewReader("100-200,alice\n100-200,alice\n"))

		require.NoError(t, err)
		assert.Len(t, set.wanted, 1)
	})

	t.Run("a malformed line fails the whole file", func(t *testing.T) {
		for _, in := range []string{"100-200\n", "100-200,\n", ",alice\n", "100-200,alice,extra\n"} {
			_, err := parsePairs(strings.NewReader(in))
			assert.Error(t, err, in)
		}
	})

	t.Run("an empty file is an error", func(t *testing.T) {
		_, err := parsePairs(strings.NewReader("# nothing\n\n"))

		assert.Error(t, err)
	})
}

func TestPairSet(t *testing.T) {
	set, err := parsePairs(strings.NewReader("100-200,alice\n300-400,bob\n"))
	require.NoError(t, err)

	t.Run("match is exact on meeting and username", func(t *testing.T) {
		assert.True(t, set.match("100-200", "alice"))
		assert.True(t, set.match("300-400", "auth0|bob"), "an auth0| prefixed document username still matches")
		assert.False(t, set.match("100-200", "bob"), "right meeting, other user")
		assert.False(t, set.match("999-999", "alice"), "right user, other meeting")
		assert.False(t, set.match("100-200", ""), "no username")
	})

	t.Run("unmatched lists the pairs no document matched", func(t *testing.T) {
		fresh, err := parsePairs(strings.NewReader("300-400,bob\n100-200,alice\n"))
		require.NoError(t, err)
		fresh.match("100-200", "alice")

		assert.Equal(t, []pairKey{{"300-400", "bob"}}, fresh.unmatched())
	})
}
