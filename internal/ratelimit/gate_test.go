// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package ratelimit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGate(t *testing.T) {
	t.Run("admits up to n at once, then refuses until one leaves", func(t *testing.T) {
		g := NewGate(2)
		leave1, ok := g.TryEnter()
		require.True(t, ok)
		leave2, ok := g.TryEnter()
		require.True(t, ok)
		_, ok = g.TryEnter()
		assert.False(t, ok, "a third request while two run is refused")

		leave1()
		leave3, ok := g.TryEnter()
		assert.True(t, ok, "a place freed is taken again")
		leave2()
		leave3()
	})

	t.Run("zero or less sets no bound", func(t *testing.T) {
		for _, n := range []int{0, -1} {
			g := NewGate(n)
			assert.Nil(t, g)
			for range 100 {
				leave, ok := g.TryEnter()
				require.True(t, ok)
				leave()
			}
		}
	})
}
