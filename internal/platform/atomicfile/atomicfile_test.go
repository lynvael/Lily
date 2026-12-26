package atomicfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/platform/atomicfile"
)

func TestWriteSucceeds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		relPath  string
		existing string
		data     string
	}{
		{
			name:    "creates file in new nested directory",
			relPath: filepath.Join("nested", "deeper", "data.json"),
			data:    `{"ok":true}`,
		},
		{
			name:     "replaces existing file",
			relPath:  "data.json",
			existing: `{"old":true}`,
			data:     `{"new":true}`,
		},
		{
			name:     "replaces existing file with shorter content",
			relPath:  "data.json",
			existing: `{"old":true,"padding":"xxxxxxxx"}`,
			data:     `{}`,
		},
		{
			name:     "writes empty file over existing content",
			relPath:  "data.json",
			existing: "content",
			data:     "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := filepath.Join(dir, tc.relPath)
			if tc.existing != "" {
				require.NoError(t, os.WriteFile(path, []byte(tc.existing), 0o600))
			}

			require.NoError(t, atomicfile.Write(path, []byte(tc.data)))

			got, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, tc.data, string(got))
			assertOnlyEntry(t, filepath.Dir(path), filepath.Base(path))
		})
	}
}

func TestWriteFails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		prepare     func(t *testing.T, dir string) string
		wantStep    string
		wantEntries []string
	}{
		{
			name: "parent path is a file",
			prepare: func(t *testing.T, dir string) string {
				blocker := filepath.Join(dir, "blocker")
				require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
				return filepath.Join(blocker, "target.json")
			},
			wantStep:    "create dir",
			wantEntries: []string{"blocker"},
		},
		{
			name: "target is a directory",
			prepare: func(t *testing.T, dir string) string {
				target := filepath.Join(dir, "target.json")
				require.NoError(t, os.Mkdir(target, 0o700))
				return target
			},
			wantStep:    "rename to",
			wantEntries: []string{"target.json"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			path := tc.prepare(t, dir)

			err := atomicfile.Write(path, []byte("payload"))
			require.ErrorContains(t, err, tc.wantStep)
			require.NotContains(t, err.Error(), "atomicfile", "the shared helper must not bake in a package prefix")

			entries, readErr := os.ReadDir(dir)
			require.NoError(t, readErr)
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			require.ElementsMatch(t, tc.wantEntries, names, "failed writes must leave no temp file")
		})
	}
}

func assertOnlyEntry(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temp files may remain")
	require.Equal(t, name, entries[0].Name())
}
