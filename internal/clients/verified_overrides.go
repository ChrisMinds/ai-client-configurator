package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"ai-client-configurator/internal/adapter"
)

// applyLocalVerifiedOverrides merges locally verified client versions written
// in the runtime override file into the compiled registry. Values may be a
// single version string (older format) or an array of every verified version.
// Compiled history is kept so older adapted releases remain verified.
func applyLocalVerifiedOverrides(list []Client) []Client {
	dir, err := os.UserConfigDir()
	if err != nil {
		return list
	}
	data, err := os.ReadFile(filepath.Join(dir, "ai-client-configurator", "verified.json"))
	if err != nil {
		return list
	}
	var overrides map[string]json.RawMessage
	if err := json.Unmarshal(data, &overrides); err != nil {
		return list
	}
	for i := range list {
		raw, ok := overrides[list[i].ID]
		if !ok {
			continue
		}
		merged := list[i].AllVerifiedVersions()
		for _, version := range decodeOverrideVersions(raw) {
			version = strings.TrimSpace(version)
			if version == "" || containsClientVersion(merged, version) {
				continue
			}
			merged = append(merged, version)
			list[i].VerifiedVersion = version
		}
		list[i].VerifiedVersions = merged
	}
	return list
}

func decodeOverrideVersions(raw json.RawMessage) []string {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return []string{single}
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	return nil
}

func containsClientVersion(list []string, version string) bool {
	for _, item := range list {
		if adapter.CompareClientVersion(item, version) == adapter.VersionVerified {
			return true
		}
	}
	return false
}
