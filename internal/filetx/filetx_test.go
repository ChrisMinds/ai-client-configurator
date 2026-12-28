package filetx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAtomicWriteCreatesAndReplaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"a":1}`), 0600))

	require.NoError(t, AtomicWrite(path, []byte(`{"a":2}`), 0600))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, `{"a":2}`, string(data))
}

func TestBackupAndPrune(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, []byte("one"), 0600))

	backup, err := Backup(path, 2)
	require.NoError(t, err)
	require.FileExists(t, backup)
	data, err := os.ReadFile(backup)
	require.NoError(t, err)
	require.Equal(t, "one", string(data))

	require.NoError(t, os.WriteFile(path, []byte("two"), 0600))
	_, err = Backup(path, 2)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("three"), 0600))
	_, err = Backup(path, 2)
	require.NoError(t, err)

	matches, err := filepath.Glob(filepath.Join(dir, "config.json.aicc-backup-*"))
	require.NoError(t, err)
	require.Len(t, matches, 2)
}

func TestBackupMissingFileIsEmpty(t *testing.T) {
	backup, err := Backup(filepath.Join(t.TempDir(), "missing.json"), 3)
	require.NoError(t, err)
	require.Empty(t, backup)
}
