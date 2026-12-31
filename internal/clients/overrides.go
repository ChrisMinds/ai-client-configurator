package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	overrideMu    sync.RWMutex
	pathOverrides = map[string]string{}
)

// SetPathOverrides replaces the user-located executable paths keyed by client
// ID. Called at startup from persisted settings.
func SetPathOverrides(overrides map[string]string) {
	overrideMu.Lock()
	defer overrideMu.Unlock()
	pathOverrides = map[string]string{}
	for id, path := range overrides {
		if strings.TrimSpace(path) != "" {
			pathOverrides[strings.ToLower(id)] = path
		}
	}
}

// SetPathOverride remembers one user-located executable for this process.
func SetPathOverride(clientID, path string) {
	overrideMu.Lock()
	defer overrideMu.Unlock()
	pathOverrides[strings.ToLower(clientID)] = path
}

func pathOverride(clientID string) string {
	overrideMu.RLock()
	defer overrideMu.RUnlock()
	return pathOverrides[strings.ToLower(clientID)]
}

// ValidateExecutable rejects files whose name does not match one of the
// client's known executable names.
func ValidateExecutable(client Client, path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("无法读取所选文件：%v", err)
	}
	if st.IsDir() {
		return fmt.Errorf("请选择 %s 的可执行文件，而不是目录", client.DisplayName)
	}
	if isForeignExecutable(client, path) {
		return fmt.Errorf("所选文件属于其它产品，不是 %s 的可执行文件", client.DisplayName)
	}
	base := filepath.Base(path)
	for _, name := range client.ExeNames {
		if strings.EqualFold(base, name) {
			return nil
		}
	}
	return fmt.Errorf("所选文件不是 %s 的可执行文件（应为 %s）", client.DisplayName, strings.Join(client.ExeNames, " / "))
}
