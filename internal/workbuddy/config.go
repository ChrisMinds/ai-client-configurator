package workbuddy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/clients"
	"ai-client-configurator/internal/filetx"
	"ai-client-configurator/internal/jsonx"
)

const VendorCustom = "Custom"

type ConfigStatusInfo struct {
	State  clients.InstallStatus
	Reason string
}

// InspectConfigStatus inspects models.json without extracting any credential
// field.
func InspectConfigStatus(path string, endpoint adapter.Endpoint) ConfigStatusInfo {
	entries, err := loadRawEntries(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ConfigStatusInfo{State: clients.StatusNoConfig}
		}
		return ConfigStatusInfo{State: clients.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	if hasConfigEntry(entries, endpoint) {
		return ConfigStatusInfo{State: clients.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
	}
	return ConfigStatusInfo{State: clients.StatusNoConfig}
}

type rawEntry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Vendor string `json:"vendor"`
	URL    string `json:"url"`
}

func loadRawEntries(path string) ([]map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []map[string]any
	if err := jsonx.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func hasConfigEntry(entries []map[string]any, endpoint adapter.Endpoint) bool {
	if !endpoint.Valid() {
		return false
	}
	for _, entry := range entries {
		vendor, _ := entry["vendor"].(string)
		url, _ := entry["url"].(string)
		if strings.EqualFold(vendor, VendorCustom) && endpoint.MatchesURL(url) {
			return true
		}
	}
	return false
}

type ModelSpec struct {
	ID       string
	Name     string
	Endpoint string
	APIKey   string
}

type ApplyResult struct {
	Path   string
	Backup string
	Action string // created, appended, updated
	Entry  map[string]any
}

// Apply writes a single model entry to WorkBuddy's models.json while
// preserving unrelated entries and unknown fields.
func Apply(path string, spec ModelSpec, maxBackups int) (ApplyResult, error) {
	return ApplyMany(path, []ModelSpec{spec}, maxBackups)
}

// ApplyMany upserts several model entries in one transaction: one backup and
// one atomic write for the whole batch. A conflict on any model aborts the
// batch without touching the file.
func ApplyMany(path string, specs []ModelSpec, maxBackups int) (ApplyResult, error) {
	if len(specs) == 0 {
		return ApplyResult{}, errors.New("至少需要一个模型")
	}
	for _, spec := range specs {
		if spec.ID == "" || spec.Endpoint == "" || spec.APIKey == "" {
			return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
		}
	}
	entries, err := loadRawEntries(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	if entries == nil {
		entries = []map[string]any{}
	}
	existed := len(entries) > 0
	updated := false
	var lastEntry map[string]any

	for _, spec := range specs {
		var target map[string]any
		for _, entry := range entries {
			id, _ := entry["id"].(string)
			url, _ := entry["url"].(string)
			vendor, _ := entry["vendor"].(string)
			if !strings.EqualFold(id, spec.ID) {
				continue
			}
			if strings.EqualFold(vendor, VendorCustom) && strings.EqualFold(url, spec.Endpoint) {
				target = entry
				break
			}
			// Same model ID but another vendor or endpoint is treated as a conflict
			// because silently rewriting it could break the user's setup.
			return ApplyResult{}, fmt.Errorf("模型 %s 已属于其他供应商或地址，未覆盖", spec.ID)
		}

		entry := map[string]any{
			"id":                spec.ID,
			"name":              spec.Name,
			"vendor":            VendorCustom,
			"url":               spec.Endpoint,
			"apiKey":            spec.APIKey,
			"supportsToolCall":  true,
			"supportsImages":    false,
			"supportsReasoning": false,
			"useCustomProtocol": false,
			"maxInputTokens":    128000,
			"maxOutputTokens":   8192,
		}
		if target != nil {
			for k, v := range entry {
				target[k] = v
			}
			lastEntry = target
			updated = true
		} else {
			entries = append(entries, entry)
			lastEntry = entry
		}
	}

	action := "appended"
	if !existed {
		action = "created"
	} else if updated {
		action = "updated"
	}

	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	data, err := jsonx.MarshalIndent(entries, "", "  ")
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(path, data, 0600); err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{Path: path, Backup: backup, Action: action, Entry: lastEntry}, nil
}

// ConfigPath returns the canonical models.json path for WorkBuddy.
func ConfigPath() string {
	dir := clients.ExpandPath(`%USERPROFILE%\.workbuddy`)
	return filepath.Join(dir, "models.json")
}