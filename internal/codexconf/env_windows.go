package codexconf

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"ai-client-configurator/internal/filetx"
)

const (
	envBackupPrefix = "env.aicc-backup-"
	legacyEnvBackup = "aicc-env-backup.txt"
	envBackupKeep   = 3
)

// readUserEnv and writeUserEnv are variables so tests can avoid touching the
// real user environment registry key.
var (
	readUserEnv  = readUserEnvRegistry
	writeUserEnv = writeUserEnvRegistry
)

func readUserEnvRegistry() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return "", fmt.Errorf("无法打开用户环境变量：%w", err)
	}
	defer key.Close()
	value, _, _ := key.GetStringValue(EnvVarName)
	return value, nil
}

func writeUserEnvRegistry(value string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("无法打开用户环境变量：%w", err)
	}
	defer key.Close()
	if err := key.SetStringValue(EnvVarName, value); err != nil {
		return fmt.Errorf("写入用户环境变量失败：%w", err)
	}
	broadcastEnvChange()
	return nil
}

func envBackupPath(dir, suffix string) string {
	return filepath.Join(dir, envBackupPrefix+suffix)
}

// ApplyEnv stores the gateway API key in the user environment variable declared
// by env_key, so new terminals and Codex sessions pick it up. A previously
// different value is backed up in ~/.codex using the same suffix as the config
// backup, so restoring a config backup can restore the matching key too.
func ApplyEnv(dir string, apiKey string, configBackupPath string) (backupPath string, changed bool, err error) {
	previous, err := readUserEnv()
	if err != nil {
		return "", false, err
	}
	if previous == apiKey {
		return "", false, nil
	}
	suffix := filetx.BackupSuffix(configBackupPath)
	if suffix == "" {
		suffix = filetx.NewBackupSuffix()
	}
	if previous != "" {
		backupPath = envBackupPath(dir, suffix)
		if err := filetx.AtomicWrite(backupPath, []byte(previous), 0600); err != nil {
			return "", false, fmt.Errorf("旧环境变量备份失败：%w", err)
		}
		pruneEnvBackups(dir, envBackupKeep)
	}
	if err := writeUserEnv(apiKey); err != nil {
		return "", false, err
	}
	removeLegacyEnvBackup(dir)
	return backupPath, true, nil
}

// RestoreEnv restores the user environment key saved with the given config
// backup suffix. The current value is backed up under currentSuffix first so
// the restore can itself be undone. Missing backups (old versions) are a no-op.
func RestoreEnv(dir string, restoreSuffix string, currentSuffix string) error {
	if strings.TrimSpace(restoreSuffix) == "" {
		return nil
	}
	data, err := os.ReadFile(envBackupPath(dir, restoreSuffix))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	current, err := readUserEnv()
	if err != nil {
		return err
	}
	if currentSuffix != "" && current != "" {
		if err := filetx.AtomicWrite(envBackupPath(dir, currentSuffix), []byte(current), 0600); err != nil {
			return fmt.Errorf("备份当前环境变量失败：%w", err)
		}
		pruneEnvBackups(dir, envBackupKeep)
	}
	restored := strings.TrimSpace(string(data))
	if err := writeUserEnv(restored); err != nil {
		return err
	}
	return nil
}

func pruneEnvBackups(dir string, keep int) {
	if keep <= 0 {
		keep = 3
	}
	matches, err := filepath.Glob(filepath.Join(dir, envBackupPrefix+"*"))
	if err != nil || len(matches) <= keep {
		return
	}
	sort.Strings(matches)
	for _, stale := range matches[:len(matches)-keep] {
		_ = os.Remove(stale)
	}
}

func removeLegacyEnvBackup(dir string) {
	_ = os.Remove(filepath.Join(dir, legacyEnvBackup))
}

const (
	wmSettingChange = 0x001A
	hwndBroadcast   = 0xffff
	smtoAbortIfHung = 0x0002
)

func broadcastEnvChange() {
	lp, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")
	var result uintptr
	_, _, _ = proc.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(lp)), smtoAbortIfHung, 1000, uintptr(unsafe.Pointer(&result)))
}
