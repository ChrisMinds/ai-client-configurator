package codexconf

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"ai-client-configurator/internal/filetx"
)

// ApplyEnv stores the gateway API key in the user environment variable declared by
// env_key, so new terminals and Codex sessions pick it up. A previously
// different value is backed up inside ~/.codex before being overwritten.
func ApplyEnv(dir string, apiKey string) (backupPath string, changed bool, err error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return "", false, fmt.Errorf("无法打开用户环境变量：%w", err)
	}
	defer key.Close()
	previous, _, _ := key.GetStringValue(EnvVarName)
	if previous == apiKey {
		return "", false, nil
	}
	if previous != "" {
		backupPath = filepath.Join(dir, "aicc-env-backup.txt")
		if err := filetx.AtomicWrite(backupPath, []byte(previous), 0600); err != nil {
			return "", false, fmt.Errorf("旧环境变量备份失败：%w", err)
		}
	}
	if err := key.SetStringValue(EnvVarName, apiKey); err != nil {
		return "", false, fmt.Errorf("写入用户环境变量失败：%w", err)
	}
	broadcastEnvChange()
	return backupPath, true, nil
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
