package qoderconf

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
	"ai-client-configurator/internal/jsonx"
)

const (
	providerPrefix   = "qoder-custom-"
	providerType     = "openai-compatible"
	providerProtocol = "openai"
	providerAuthType = "bearer"
	defaultContext   = 200000
	defaultMaxOutput = 8192
)

func ConfigPathFromDir(dir string) string {
	return filepath.Join(dir, "settings.json")
}

func DefaultConfigPath() string {
	return ConfigPathFromDir(adapter.ExpandPath(`%USERPROFILE%\.qoder`))
}

// Inspect reports whether settings.json already holds a custom provider
// pointing at the configured endpoint, without reading any credential.
func Inspect(path string, endpoint adapter.Endpoint) adapter.InspectResult {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法读取"}
	}
	var settings map[string]any
	if err := jsonx.Unmarshal(data, &settings); err != nil || settings == nil {
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	raw, present := settings["providers"]
	if !present || raw == nil {
		return adapter.InspectResult{Status: adapter.StatusNoConfig}
	}
	providers, ok := raw.(map[string]any)
	if !ok {
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "providers 字段无法解析"}
	}
	for _, item := range providers {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		base, _ := entry["baseUrl"].(string)
		if endpoint.MatchesURL(base) {
			return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
		}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path    string
	Backup  string
	Action  string // created, appended, updated
	Updated int
	Added   int
}

func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	return ApplyMany(dir, []adapter.Spec{spec}, maxBackups)
}

// ProviderID derives a stable provider key for an endpoint so repeated runs
// update the same entry instead of piling up duplicates. The key keeps the
// v4 UUID shape Qoder validates for qoder-custom-* provider entries.
func ProviderID(origin string) string {
	sum := sha256.Sum256([]byte("ai-client-configurator:qoder-provider:" + strings.ToLower(strings.TrimSpace(origin))))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s%x-%x-%x-%x-%x", providerPrefix, b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ApplyMany upserts one qoder-custom-* provider under settings.json's
// "providers" map while preserving unrelated top-level fields (mcpServers,
// enabledPlugins, ...) and every other provider entry. The first spec becomes
// the provider's default model and all selected models are listed in "models".
func ApplyMany(dir string, specs []adapter.Spec, maxBackups int) (ApplyResult, error) {
	if len(specs) == 0 {
		return ApplyResult{}, errors.New("至少需要一个模型")
	}
	endpoint := specs[0].Endpoint
	for _, spec := range specs {
		if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
			return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
		}
		if !endpoint.MatchesURL(spec.Endpoint.BaseV1) {
			return ApplyResult{}, errors.New("多个模型必须使用同一接口地址")
		}
	}

	path := ConfigPathFromDir(dir)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	fileExisted := err == nil && len(strings.TrimSpace(string(data))) > 0
	settings := map[string]any{}
	if fileExisted {
		if err := jsonx.Unmarshal(data, &settings); err != nil || settings == nil {
			return ApplyResult{}, errors.New("settings.json 无法解析，未修改")
		}
	}
	providers := map[string]any{}
	if raw, present := settings["providers"]; present && raw != nil {
		existing, ok := raw.(map[string]any)
		if !ok {
			return ApplyResult{}, errors.New("providers 字段不是对象，未修改")
		}
		providers = existing
	}

	id := ProviderID(endpoint.Origin)
	oldModels := providerModelSet(providers[id])
	updated, added := 0, 0
	models := make([]any, 0, len(specs))
	for _, spec := range specs {
		if oldModels[strings.ToLower(strings.TrimSpace(spec.ModelID))] {
			updated++
		} else {
			added++
		}
		maxOutput := spec.MaxTokens
		if maxOutput <= 0 {
			maxOutput = defaultMaxOutput
		}
		models = append(models, map[string]any{
			"model":           spec.ModelID,
			"displayName":     spec.ModelID,
			"contextWindow":   defaultContext,
			"maxOutputTokens": maxOutput,
			"capabilities": map[string]any{
				"vision": false,
				"thinking": map[string]any{
					"modes":                 []any{},
					"supportsEffort":        false,
					"supportedEffortLevels": []any{},
				},
			},
		})
	}

	_, existed := providers[id]
	providers[id] = map[string]any{
		"baseUrl":  endpoint.BaseV1,
		"apiKey":   specs[0].APIKey,
		"type":     providerType,
		"protocol": providerProtocol,
		"authType": providerAuthType,
		"model":    specs[0].ModelID,
		"models":   models,
	}
	settings["providers"] = providers

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	out, err := jsonx.MarshalIndent(settings, "", "  ")
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(path, out, 0600); err != nil {
		return ApplyResult{}, err
	}
	action := "created"
	if fileExisted {
		if existed {
			action = "updated"
		} else {
			action = "appended"
		}
	}
	return ApplyResult{Path: path, Backup: backup, Action: action, Updated: updated, Added: added}, nil
}

func providerModelSet(raw any) map[string]bool {
	out := map[string]bool{}
	entry, ok := raw.(map[string]any)
	if !ok {
		return out
	}
	items, ok := entry["models"].([]any)
	if !ok {
		return out
	}
	for _, item := range items {
		model, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := model["model"].(string); strings.TrimSpace(id) != "" {
			out[strings.ToLower(strings.TrimSpace(id))] = true
		}
	}
	return out
}
