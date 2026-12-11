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
		assert.Equal(t, 3, set.wanted[pairKey{"100-200", "alice"}], "the line number is kept")
		assert.Equal(t, 4, set.wanted[pairKey{"300-400", "bob"}], "the auth0| prefix and spaces are stripped")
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

	t.Run("find is exact on meeting and username", func(t *testing.T) {
		_, ok := set.find("100-200", "alice")
		assert.True(t, ok)
		_, ok = set.find("300-400", "auth0|bob")
		assert.True(t, ok, "an auth0| prefixed document username still matches")
		_, ok = set.find("100-200", "bob")
		assert.False(t, ok, "right meeting, other user")
		_, ok = set.find("999-999", "alice")
		assert.False(t, ok, "right user, other meeting")
		_, ok = set.find("100-200", "")
		assert.False(t, ok, "no username")
	})

	t.Run("unmatched lists lines of pairs never marked matched, without usernames", func(t *testing.T) {
		fresh, err := parsePairs(strings.NewReader("300-400,bob\n100-200,alice\n"))
		require.NoError(t, err)
		key, ok := fresh.find("100-200", "alice")
		require.True(t, ok)
		assert.Len(t, fresh.unmatched(), 2, "finding alone does not mark a pair matched")
		fresh.markMatched(key)

		assert.Equal(t, []unmatchedPair{{"300-400", 1}}, fresh.unmatched())
	})

	t.Run("a lookup failure keeps the pair unmatched in either hit order", func(t *testing.T) {
		for _, failFirst := range []bool{true, false} {
			fresh, err := parsePairs(strings.NewReader("100-200,alice\n"))
			require.NoError(t, err)
			key, ok := fresh.find("100-200", "alice")
			require.True(t, ok)
			if failFirst {
				fresh.markLookupFailed(key)
				fresh.markMatched(key)
			} else {
				fresh.markMatched(key)
				fresh.markLookupFailed(key)
			}

			assert.Equal(t, []unmatchedPair{{"100-200", 1}}, fresh.unmatched(), "failFirst=%v", failFirst)
		}
	})
}
