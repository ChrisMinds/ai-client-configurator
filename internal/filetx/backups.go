package filetx

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// BackupInfo describes one backup file created by this tool.
type BackupInfo struct {
	Name    string
	Path    string
	Created time.Time
	Size    int64
}

var backupSuffixPattern = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{8}$`)

// ListBackups returns backups created by this tool for dest, newest first.
// Only files matching the exact backup naming convention are included.
func ListBackups(dest string) ([]BackupInfo, error) {
	dir := filepath.Dir(dest)
	base := filepath.Base(dest)
	matches, err := filepath.Glob(filepath.Join(dir, base+backupMarker+"*"))
	if err != nil {
		return nil, err
	}
	backups := make([]BackupInfo, 0, len(matches))
	for _, match := range matches {
		name := filepath.Base(match)
		created, ok := parseBackupName(base, name)
		if !ok {
			continue
		}
		st, err := os.Stat(match)
		if err != nil || st.IsDir() {
			continue
		}
		backups = append(backups, BackupInfo{
			Name:    name,
			Path:    match,
			Created: created,
			Size:    st.Size(),
		})
	}
	sort.Slice(backups, func(i, j int) bool {
		if backups[i].Created.Equal(backups[j].Created) {
			return backups[i].Name > backups[j].Name
		}
		return backups[i].Created.After(backups[j].Created)
	})
	return backups, nil
}

// Restore replaces dest with the selected tool backup. The current dest is
// backed up first so the restore itself is reversible. backupName must be a
// bare file name matching dest's backup convention.
func Restore(dest, backupName string, maxKeep int) (currentBackup string, err error) {
	if backupName == "" || filepath.Base(backupName) != backupName {
		return "", errors.New("备份文件名无效")
	}
	dir := filepath.Dir(dest)
	base := filepath.Base(dest)
	if _, ok := parseBackupName(base, backupName); !ok {
		return "", errors.New("备份文件名无效")
	}
	src := filepath.Join(dir, backupName)
	st, err := os.Stat(src)
	if err != nil || st.IsDir() {
		return "", errors.New("备份文件不存在")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	currentBackup, err = Backup(dest, maxKeep)
	if err != nil {
		return "", err
	}
	if err := AtomicWrite(dest, data, 0600); err != nil {
		return currentBackup, err
	}
	return currentBackup, nil
}

func parseBackupName(base, name string) (time.Time, bool) {
	prefix := base + backupMarker
	if !strings.HasPrefix(name, prefix) {
		return time.Time{}, false
	}
	suffix := strings.TrimPrefix(name, prefix)
	if !backupSuffixPattern.MatchString(suffix) {
		return time.Time{}, false
	}
	created, err := time.ParseInLocation("20060102-150405", suffix[:15], time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return created, true
}
