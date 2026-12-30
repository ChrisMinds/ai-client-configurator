package filetx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// backupMarker identifies backups this tool created, in both the filename and
// the pruning glob.
const backupMarker = ".aicc-backup-"

// Backup copies src to a sibling backup file and returns its path.
func Backup(src string, maxKeep int) (string, error) {
	if maxKeep <= 0 {
		maxKeep = 3
	}
	data, err := os.ReadFile(src)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	dir := filepath.Dir(src)
	name := filepath.Base(src)
	backup := filepath.Join(dir, fmt.Sprintf("%s%s%s", name, backupMarker, timestampSuffix()))
	if err := os.WriteFile(backup, data, fileMode(src, 0600)); err != nil {
		return "", err
	}
	pruneBackups(dir, name, maxKeep)
	return backup, nil
}

func fileMode(src string, fallback os.FileMode) os.FileMode {
	st, err := os.Stat(src)
	if err != nil || st.IsDir() {
		return fallback
	}
	return st.Mode().Perm()
}

func timestampSuffix() string {
	// Deliberately local and collision-safe enough for a desktop tool.
	return timeNow().Format("20060102-150405") + "-" + randomSuffix()
}

// NewBackupSuffix returns a fresh timestamp+random suffix in the same format
// used by backup file names, so sibling backups can be paired by suffix.
func NewBackupSuffix() string {
	return timestampSuffix()
}

// BackupSuffix extracts the suffix after the backup marker from a backup path,
// or returns "" when the name follows a different convention.
func BackupSuffix(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	base := filepath.Base(path)
	idx := strings.Index(base, backupMarker)
	if idx < 0 {
		return ""
	}
	suffix := base[idx+len(backupMarker):]
	if !backupSuffixPattern.MatchString(suffix) {
		return ""
	}
	return suffix
}

func pruneBackups(dir, base string, keep int) {
	matches, err := filepath.Glob(filepath.Join(dir, base+backupMarker+"*"))
	if err != nil || len(matches) <= keep {
		return
	}
	// Keep the most recent files; glob results sort lexically which matches our
	// timestamp prefix.
	for _, stale := range matches[:len(matches)-keep] {
		_ = os.Remove(stale)
	}
}

// AtomicWrite writes data to dest using a temp file in the same directory and
// a Windows atomic replace. On any error it attempts to remove the temp file.
func AtomicWrite(dest string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(dest)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return moveFileEx(tmpPath, dest)
}

func moveFileEx(from, to string) error {
	fromPtr, err := syscall.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	toPtr, err := syscall.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	const movefileReplaceExisting = 0x1
	const movefileWriteThrough = 0x8
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	proc := kernel32.NewProc("MoveFileExW")
	ok, _, _ := proc.Call(
		uintptr(unsafe.Pointer(fromPtr)),
		uintptr(unsafe.Pointer(toPtr)),
		uintptr(movefileReplaceExisting|movefileWriteThrough),
	)
	if ok == 0 {
		return errors.New("MoveFileExW failed")
	}
	return nil
}
