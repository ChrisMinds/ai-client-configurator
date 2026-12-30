package codexconf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBroadcastEnvChangeDoesNotPanic(t *testing.T) {
	broadcastEnvChange()
}

func TestApplyEnvBacksUpAndRestoresPairedKey(t *testing.T) {
	dir := t.TempDir()
	prevRead, prevWrite := readUserEnv, writeUserEnv
	value := "sk-old"
	readUserEnv = func() (string, error) { return value, nil }
	writeUserEnv = func(v string) error { value = v; return nil }
	t.Cleanup(func() { readUserEnv, writeUserEnv = prevRead, prevWrite })

	legacy := filepath.Join(dir, legacyEnvBackup)
	require.NoError(t, os.WriteFile(legacy, []byte("sk-ancient"), 0600))

	suffix := "20260101-120000-abcdef12"
	configBackup := filepath.Join(dir, "config.toml.aicc-backup-"+suffix)
	backupPath, changed, err := ApplyEnv(dir, "sk-new", configBackup)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, envBackupPath(dir, suffix), backupPath)
	require.Equal(t, "sk-new", value)
	require.FileExists(t, backupPath)
	require.NoFileExists(t, legacy)
	data, err := os.ReadFile(backupPath)
	require.NoError(t, err)
	require.Equal(t, "sk-old", string(data))

	currentSuffix := "20260101-130000-12345678"
	require.NoError(t, RestoreEnv(dir, suffix, currentSuffix))
	require.Equal(t, "sk-old", value)
	currentBackup := envBackupPath(dir, currentSuffix)
	require.FileExists(t, currentBackup)
	currentData, err := os.ReadFile(currentBackup)
	require.NoError(t, err)
	require.Equal(t, "sk-new", string(currentData))

	// Restoring without a matching environment backup is a no-op.
	require.NoError(t, RestoreEnv(dir, "20260101-140000-00000000", ""))
	require.Equal(t, "sk-old", value)
}
