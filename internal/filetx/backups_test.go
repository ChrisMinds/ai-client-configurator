package filetx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestListBackupsFiltersAndSorts(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(dest, []byte("current"), 0600))

	older := filepath.Join(dir, "config.json.aicc-backup-20260101-010101-aaaaaaaa")
	newer := filepath.Join(dir, "config.json.aicc-backup-20260102-020202-bbbbbbbb")
	unrelated := filepath.Join(dir, "config.json.manual-backup")
	otherBase := filepath.Join(dir, "other.json.aicc-backup-20260103-030303-cccccccc")
	badSuffix := filepath.Join(dir, "config.json.aicc-backup-not-a-timestamp")
	for _, path := range []string{older, newer, unrelated, otherBase, badSuffix} {
		require.NoError(t, os.WriteFile(path, []byte("x"), 0600))
	}

	backups, err := ListBackups(dest)
	require.NoError(t, err)
	require.Len(t, backups, 2)
	require.Equal(t, filepath.Base(newer), backups[0].Name)
	require.Equal(t, filepath.Base(older), backups[1].Name)
	require.Equal(t, int64(1), backups[0].Size)
}

func TestRestoreBacksUpCurrentAndReplaces(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(dest, []byte("one"), 0600))

	backup, err := Backup(dest, 3)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(dest, []byte("two"), 0600))

	before, err := ListBackups(dest)
	require.NoError(t, err)
	require.Len(t, before, 1)

	currentBackup, err := Restore(dest, filepath.Base(backup), 3)
	require.NoError(t, err)
	require.FileExists(t, currentBackup)

	data, err := os.ReadFile(dest)
	require.NoError(t, err)
	require.Equal(t, "one", string(data))

	restoredCurrent, err := os.ReadFile(currentBackup)
	require.NoError(t, err)
	require.Equal(t, "two", string(restoredCurrent))

	after, err := ListBackups(dest)
	require.NoError(t, err)
	require.Len(t, after, 2)
}

func TestRestoreRejectsInvalidNames(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(dest, []byte("current"), 0600))

	_, err := Restore(dest, "../config.json", 3)
	require.ErrorContains(t, err, "备份文件名无效")
	_, err = Restore(dest, "config.json", 3)
	require.ErrorContains(t, err, "备份文件名无效")
	_, err = Restore(dest, "config.json.aicc-backup-20260101-010101-dddddddd", 3)
	require.ErrorContains(t, err, "备份文件不存在")
}
