// Copyright The Linux Foundation and each contributor to LFX.
// SPDX-License-Identifier: MIT

package cgrouplimits

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	return root
}

func TestRead(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  Limits
	}{
		{"cgroup v2 with limits", map[string]string{"memory.max": "67108864\n", "cpu.max": "5000 100000\n"}, Limits{MemoryBytes: 64 << 20, CPUMillicores: 50}},
		{"cgroup v2 without limits", map[string]string{"memory.max": "max\n", "cpu.max": "max 100000\n"}, Limits{}},
		{"cgroup v1 with limits", map[string]string{"memory/memory.limit_in_bytes": "536870912\n", "cpu/cpu.cfs_quota_us": "50000\n", "cpu/cpu.cfs_period_us": "100000\n"}, Limits{MemoryBytes: 512 << 20, CPUMillicores: 500}},
		{"cgroup v1 without limits", map[string]string{"memory/memory.limit_in_bytes": "9223372036854771712\n", "cpu/cpu.cfs_quota_us": "-1\n", "cpu/cpu.cfs_period_us": "100000\n"}, Limits{}},
		{"no cgroup files", map[string]string{}, Limits{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Read(writeFiles(t, c.files))
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("a file that does not parse is an error", func(t *testing.T) {
		_, err := Read(writeFiles(t, map[string]string{"memory.max": "lots\n"}))
		assert.Error(t, err)
		_, err = Read(writeFiles(t, map[string]string{"cpu.max": "5000\n"}))
		assert.Error(t, err)
	})
}
