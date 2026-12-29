package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// applyLocalVerifiedOverrides merges runtime-verified client baselines written
// by the local update monitor into the compiled registry. The file stays under
// user config so source and released binaries are not rewritten on every update.
func applyLocalVerifiedOverrides(list []Client) []Client {
	dir, err := os.UserConfigDir()
	if err != nil {
		return list
	}
	data, err := os.ReadFile(filepath.Join(dir, "ai-client-configurator", "verified.json"))
	if err != nil {
		return list
	}
	var overrides map[string]string
	if err := json.Unmarshal(data, &overrides); err != nil {
		return list
	}
	for i := range list {
		if version := strings.TrimSpace(overrides[list[i].ID]); version != "" {
			list[i].VerifiedVersion = version
		}
	}
	return list
}
