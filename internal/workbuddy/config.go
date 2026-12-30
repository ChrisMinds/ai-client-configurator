package workbuddy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

// ConfiguredModel is the non-secret view of an existing WorkBuddy entry used
// to pre-select already-configured models in the picker.
type ConfiguredModel struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Options *Options `json:"options,omitempty"`
}

// ListConfigured returns WorkBuddy custom models already pointing at the
// endpoint without extracting credential fields. Entries for other vendors or
// endpoints are ignored and duplicate models collapse to the first one.
func ListConfigured(path string, endpoint adapter.Endpoint) ([]ConfiguredModel, error) {
	if !endpoint.Valid() {
		return nil, nil
	}
	entries, err := loadRawEntries(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	seen := map[string]bool{}
	models := make([]ConfiguredModel, 0, len(entries))
	for _, entry := range entries {
		vendor, _ := entry["vendor"].(string)
		if vendor != "" && !strings.EqualFold(vendor, VendorCustom) {
			continue
		}
		url, _ := entry["url"].(string)
		if !sameEndpoint(url, endpoint.BaseV1) {
			continue
		}
		id, _ := entry["id"].(string)
		name, _ := entry["name"].(string)
		idKey := adapter.NormalizeModelKey(id)
		nameKey := adapter.NormalizeModelKey(name)
		if idKey == "" && nameKey == "" {
			continue
		}
		if (idKey != "" && seen[idKey]) || (nameKey != "" && seen[nameKey]) {
			continue
		}
		if idKey != "" {
			seen[idKey] = true
		}
		if nameKey != "" {
			seen[nameKey] = true
		}
		item := ConfiguredModel{ID: id, Name: name}
		if opts, ok := optionsFromEntry(entry); ok {
			item.Options = &opts
		}
		models = append(models, item)
	}
	return models, nil
}

func optionsFromEntry(entry map[string]any) (Options, bool) {
	managed := []string{
		"supportsToolCall", "supportsImages", "supportsReasoning", "onlyReasoning",
		"useCustomProtocol", "api", "reasoning", "maxInputTokens", "maxOutputTokens",
	}
	found := false
	for _, key := range managed {
		if _, ok := entry[key]; ok {
			found = true
			break
		}
	}
	if !found {
		return Options{}, false
	}
	opts := Options{CanDisableThinking: true}
	opts.SupportsToolCall, _ = entry["supportsToolCall"].(bool)
	opts.SupportsImages, _ = entry["supportsImages"].(bool)
	opts.SupportsReasoning, _ = entry["supportsReasoning"].(bool)
	opts.OnlyReasoning, _ = entry["onlyReasoning"].(bool)
	opts.UseCustomProtocol, _ = entry["useCustomProtocol"].(bool)
	if api, _ := entry["api"].(string); api == ResponsesAPI {
		opts.UseResponsesAPI = true
	}
	if reasoning, ok := entry["reasoning"].(map[string]any); ok {
		if effort, _ := reasoning["defaultEffort"].(string); allowedEfforts[effort] {
			opts.DefaultEffort = effort
		}
		if list, ok := reasoning["supportedEfforts"].([]any); ok {
			for _, item := range list {
				if effort, _ := item.(string); allowedEfforts[effort] {
					opts.SupportedEfforts = append(opts.SupportedEfforts, effort)
				}
			}
		}
		if canDisable, ok := reasoning["canDisableThinking"].(bool); ok {
			opts.CanDisableThinking = canDisable
		}
	}
	opts.MaxInputTokens = positiveIntFromAny(entry["maxInputTokens"])
	opts.MaxOutputTokens = positiveIntFromAny(entry["maxOutputTokens"])
	normalized, err := normalizeOptions(opts)
	if err != nil {
		return Options{}, false
	}
	return normalized, true
}

func positiveIntFromAny(v any) *int {
	switch n := v.(type) {
	case json.Number:
		if parsed, err := strconv.Atoi(n.String()); err == nil && parsed > 0 {
			return &parsed
		}
	case float64:
		if n > 0 && n == float64(int(n)) {
			i := int(n)
			return &i
		}
	case int:
		if n > 0 {
			return &n
		}
	case int64:
		if n > 0 {
			i := int(n)
			return &i
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && parsed > 0 {
			return &parsed
		}
	}
	return nil
}

// ResponsesAPI is the WorkBuddy "api" value selecting the OpenAI Responses API.
const ResponsesAPI = "openai-responses"

// Options mirrors the WorkBuddy custom-model advanced form. A non-nil Options
// applies all capability fields explicitly; nil keeps the legacy defaults
// (and preserves existing fields on update).
type Options struct {
	SupportsToolCall   bool     `json:"supports_tool_call"`
	SupportsImages     bool     `json:"supports_images"`
	SupportsReasoning  bool     `json:"supports_reasoning"`
	OnlyReasoning      bool     `json:"only_reasoning"`
	CanDisableThinking bool     `json:"can_disable_thinking"`
	UseCustomProtocol  bool     `json:"use_custom_protocol"`
	UseResponsesAPI    bool     `json:"use_responses_api"`
	DefaultEffort      string   `json:"default_effort"`
	SupportedEfforts   []string `json:"supported_efforts"`
	MaxInputTokens     *int     `json:"max_input_tokens"`
	MaxOutputTokens    *int     `json:"max_output_tokens"`
}

var effortValues = []string{"low", "medium", "high", "xhigh", "max"}

var allowedEfforts = map[string]bool{
	"low":    true,
	"medium": true,
	"high":   true,
	"xhigh":  true,
	"max":    true,
}

type ModelSpec struct {
	ID        string
	Name      string
	Endpoint  string
	APIKey    string
	MaxTokens int
	Options   *Options
}

func normalizeOptions(opts Options) (Options, error) {
	if opts.MaxInputTokens != nil && *opts.MaxInputTokens <= 0 {
		return Options{}, errors.New("输入 token 上限需为正整数")
	}
	if opts.MaxOutputTokens != nil && *opts.MaxOutputTokens <= 0 {
		return Options{}, errors.New("输出 token 上限需为正整数")
	}
	if opts.DefaultEffort != "" && !allowedEfforts[opts.DefaultEffort] {
		return Options{}, fmt.Errorf("不支持的默认思考强度 %q", opts.DefaultEffort)
	}
	requested := map[string]bool{}
	for _, effort := range opts.SupportedEfforts {
		if !allowedEfforts[effort] {
			return Options{}, fmt.Errorf("不支持的思考强度 %q", effort)
		}
		requested[effort] = true
	}
	var efforts []string
	for _, effort := range effortValues {
		if requested[effort] {
			efforts = append(efforts, effort)
		}
	}
	opts.SupportedEfforts = efforts
	if !opts.SupportsReasoning {
		opts.OnlyReasoning = false
		opts.DefaultEffort = ""
		opts.SupportedEfforts = nil
		opts.CanDisableThinking = true
	}
	return opts, nil
}

func applyOptions(entry map[string]any, opts Options) {
	entry["supportsToolCall"] = opts.SupportsToolCall
	entry["supportsImages"] = opts.SupportsImages
	entry["supportsReasoning"] = opts.SupportsReasoning
	entry["useCustomProtocol"] = opts.UseCustomProtocol
	if opts.UseResponsesAPI {
		entry["api"] = ResponsesAPI
	} else if current, _ := entry["api"].(string); current == ResponsesAPI {
		delete(entry, "api")
	}
	if !opts.SupportsReasoning {
		delete(entry, "onlyReasoning")
		delete(entry, "reasoning")
	} else {
		if opts.OnlyReasoning {
			entry["onlyReasoning"] = true
		} else {
			delete(entry, "onlyReasoning")
		}
		reasoning := map[string]any{}
		if opts.DefaultEffort != "" {
			reasoning["defaultEffort"] = opts.DefaultEffort
		}
		if len(opts.SupportedEfforts) > 0 {
			list := make([]any, 0, len(opts.SupportedEfforts))
			for _, effort := range opts.SupportedEfforts {
				list = append(list, effort)
			}
			reasoning["supportedEfforts"] = list
		}
		if !opts.CanDisableThinking {
			reasoning["canDisableThinking"] = false
		}
		if len(reasoning) > 0 {
			entry["reasoning"] = reasoning
		} else {
			delete(entry, "reasoning")
		}
	}
	if opts.MaxInputTokens != nil {
		entry["maxInputTokens"] = *opts.MaxInputTokens
	} else {
		delete(entry, "maxInputTokens")
	}
	if opts.MaxOutputTokens != nil {
		entry["maxOutputTokens"] = *opts.MaxOutputTokens
	} else {
		delete(entry, "maxOutputTokens")
	}
}

type ApplyResult struct {
	Path    string
	Backup  string
	Action  string // created, appended, updated
	Entry   map[string]any
	Updated int
	Added   int
}

// entryMatchesSpec treats an existing entry as the same model when its id
// matches regardless of address (the user already added this model, possibly
// on an older gateway URL), or when the same gateway address carries a
// normalized-equal id/name (a manual entry like "GPT 6.3 Astra").
func entryMatchesSpec(entry map[string]any, spec ModelSpec) bool {
	id, _ := entry["id"].(string)
	name, _ := entry["name"].(string)
	url, _ := entry["url"].(string)
	if sameModelID(id, spec.ID) || sameModelID(id, spec.Name) {
		return true
	}
	if !sameEndpoint(url, spec.Endpoint) {
		return false
	}
	if adapter.SameModelIdentity(id, spec.ID) || adapter.SameModelIdentity(name, spec.ID) {
		return true
	}
	return adapter.SameModelIdentity(id, spec.Name) || adapter.SameModelIdentity(name, spec.Name)
}

func sameModelID(a, b string) bool {
	return b != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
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
	normalized := make([]ModelSpec, len(specs))
	for i, spec := range specs {
		if spec.ID == "" || spec.Endpoint == "" || spec.APIKey == "" {
			return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
		}
		if spec.Options != nil {
			opts, err := normalizeOptions(*spec.Options)
			if err != nil {
				return ApplyResult{}, err
			}
			spec.Options = &opts
		}
		normalized[i] = spec
	}
	specs = normalized
	entries, err := loadRawEntries(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	if entries == nil {
		entries = []map[string]any{}
	}
	existed := len(entries) > 0
	updated := false
	updatedCount := 0
	addedCount := 0
	var lastEntry map[string]any

	for _, spec := range specs {
		var target map[string]any
		matches := make([]int, 0, 1)
		for i, entry := range entries {
			if !entryMatchesSpec(entry, spec) {
				continue
			}
			vendor, _ := entry["vendor"].(string)
			if vendor != "" && !strings.EqualFold(vendor, VendorCustom) {
				// A built-in/official provider model with the same ID is not ours
				// to rewrite; silently changing it could break the user's setup.
				return ApplyResult{}, fmt.Errorf("模型 %s 已属于其他供应商或地址，未覆盖", spec.ID)
			}
			matches = append(matches, i)
		}
		if len(matches) > 0 {
			target = entries[matches[0]]
			if len(matches) > 1 {
				drop := make(map[int]bool, len(matches)-1)
				for _, idx := range matches[1:] {
					drop[idx] = true
				}
				kept := entries[:0]
				for i, entry := range entries {
					if drop[i] {
						continue
					}
					kept = append(kept, entry)
				}
				entries = kept
			}
		}

		if spec.Options != nil {
			entry := target
			if entry == nil {
				entry = map[string]any{}
				entries = append(entries, entry)
				addedCount++
			} else {
				updated = true
				updatedCount++
			}
			entry["id"] = spec.ID
			entry["name"] = spec.Name
			entry["vendor"] = VendorCustom
			entry["url"] = spec.Endpoint
			entry["apiKey"] = spec.APIKey
			applyOptions(entry, *spec.Options)
			lastEntry = entry
			continue
		}

		defaultOutputTokens := 8192
		if spec.MaxTokens > 0 {
			defaultOutputTokens = spec.MaxTokens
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
			"maxOutputTokens":   defaultOutputTokens,
		}
		if target != nil {
			for k, v := range entry {
				switch k {
				case "id", "name", "vendor", "url", "apiKey":
					target[k] = v
				case "maxOutputTokens":
					if spec.MaxTokens > 0 {
						target[k] = v
					} else if _, exists := target[k]; !exists {
						target[k] = v
					}
				default:
					// Preserve fields the user customised on an existing entry.
					if _, exists := target[k]; !exists {
						target[k] = v
					}
				}
			}
			lastEntry = target
			updated = true
			updatedCount++
		} else {
			entries = append(entries, entry)
			lastEntry = entry
			addedCount++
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
	return ApplyResult{Path: path, Backup: backup, Action: action, Entry: lastEntry, Updated: updatedCount, Added: addedCount}, nil
}

// sameEndpoint compares a stored URL with the configured endpoint using the
// shared normalisation so a trailing slash does not look like a conflict.
func sameEndpoint(stored, configured string) bool {
	if strings.EqualFold(strings.TrimSpace(stored), strings.TrimSpace(configured)) {
		return true
	}
	endpoint, err := adapter.ParseEndpoint(configured)
	if err != nil {
		return false
	}
	return endpoint.MatchesURL(stored)
}

// ConfigPath returns the canonical models.json path for WorkBuddy.
func ConfigPath() string {
	dir := clients.ExpandPath(`%USERPROFILE%\.workbuddy`)
	return filepath.Join(dir, "models.json")
}
