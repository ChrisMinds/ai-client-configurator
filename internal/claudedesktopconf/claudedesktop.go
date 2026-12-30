package claudedesktopconf

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
	"ai-client-configurator/internal/jsonx"
)

const (
	metaFileName    = "_meta.json"
	configName      = "AI Client Configurator"
	providerGateway = "gateway"
	authScheme      = "x-api-key"
	credentialKind  = "static"
)

var (
	uuidPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	familyTiers = map[string]bool{
		"opus":   true,
		"sonnet": true,
		"haiku":  true,
		"fable":  true,
		"mythos": true,
	}
)

// AppliedConfigPath resolves the config file Claude Desktop currently applies.
// When no applied entry exists it falls back to the library index so callers
// enumerating backups get an empty result instead of an error.
func AppliedConfigPath(dir string) string {
	meta, err := readObject(filepath.Join(dir, metaFileName))
	if err != nil {
		return filepath.Join(dir, metaFileName)
	}
	id := appliedID(meta)
	if id == "" {
		return filepath.Join(dir, metaFileName)
	}
	return filepath.Join(dir, id+".json")
}

func Inspect(dir string, endpoint adapter.Endpoint) adapter.InspectResult {
	meta, err := readObject(filepath.Join(dir, metaFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	id := appliedID(meta)
	if id == "" {
		return adapter.InspectResult{Status: adapter.StatusNoConfig}
	}
	cfg, err := readObject(filepath.Join(dir, id+".json"))
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	provider, _ := cfg["inferenceProvider"].(string)
	baseURL, _ := cfg["inferenceGatewayBaseUrl"].(string)
	if strings.EqualFold(provider, providerGateway) && endpoint.MatchesURL(baseURL) {
		return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path   string
	Backup string
	Action string // created, updated
}

// Apply writes a single-model third-party inference configuration.
func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	return ApplyMany(dir, []adapter.Spec{spec}, maxBackups)
}

// ApplyMany writes the selected models into Claude Desktop's local third-party
// inference configuration. The first model becomes the default. A new library
// entry is created when the app has no applied configuration yet; an existing
// gateway entry for the same endpoint is updated in place while preserving
// unrelated keys. Existing configurations for other providers or endpoints are
// never overwritten.
func ApplyMany(dir string, specs []adapter.Spec, maxBackups int) (ApplyResult, error) {
	if len(specs) == 0 {
		return ApplyResult{}, errors.New("至少需要一个模型")
	}
	for _, spec := range specs {
		if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
			return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
		}
	}
	endpoint := specs[0].Endpoint
	metaPath := filepath.Join(dir, metaFileName)
	meta, err := readObject(metaPath)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, errors.New("配置索引无法解析，未修改")
	}
	if meta == nil {
		meta = map[string]any{}
	}

	id := appliedID(meta)
	cfgPath := ""
	var cfg map[string]any
	action := "updated"
	if id != "" {
		path := filepath.Join(dir, id+".json")
		if data, readErr := os.ReadFile(path); readErr == nil {
			if err := jsonx.Unmarshal(data, &cfg); err != nil || cfg == nil {
				return ApplyResult{}, errors.New("配置文件无法解析，未修改")
			}
			cfgPath = path
		} else if !os.IsNotExist(readErr) {
			return ApplyResult{}, readErr
		}
	}
	newEntry := false
	if cfgPath == "" {
		newID, err := newUUID()
		if err != nil {
			return ApplyResult{}, err
		}
		id = newID
		cfgPath = filepath.Join(dir, id+".json")
		cfg = map[string]any{}
		action = "created"
		newEntry = true
	}

	provider, _ := cfg["inferenceProvider"].(string)
	if provider != "" && !strings.EqualFold(provider, providerGateway) {
		return ApplyResult{}, fmt.Errorf("已配置其他推理提供方（inferenceProvider=%s），未覆盖", provider)
	}
	if current, _ := cfg["inferenceGatewayBaseUrl"].(string); current != "" && !endpoint.MatchesURL(current) {
		return ApplyResult{}, fmt.Errorf("已设置 inferenceGatewayBaseUrl=%s，未覆盖", current)
	}

	cfg["inferenceProvider"] = providerGateway
	cfg["inferenceCredentialKind"] = credentialKind
	cfg["inferenceGatewayBaseUrl"] = endpoint.Origin
	cfg["inferenceGatewayApiKey"] = specs[0].APIKey
	cfg["inferenceGatewayAuthScheme"] = authScheme
	selected := make(map[string]bool, len(specs))
	models := make([]any, 0, len(specs))
	for _, spec := range specs {
		selected[adapter.NormalizeModelKey(spec.ModelID)] = true
		entry := map[string]any{"name": spec.ModelID}
		if tier := modelFamilyTier(spec.ModelID); tier != "" {
			entry["anthropicFamilyTier"] = tier
		}
		models = append(models, entry)
	}
	// Keep models the user added inside Claude Desktop that are not part of
	// this selection so reconfiguring does not wipe them; drop entries that
	// refer to a selected model (e.g. "GPT 6.3 Astra" vs "gpt-6.3-astra") or
	// duplicate each other so no model appears twice.
	if existing, ok := cfg["inferenceModels"].([]any); ok {
		seen := make(map[string]bool, len(specs))
		for _, item := range existing {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _ := entry["name"].(string)
			key := adapter.NormalizeModelKey(name)
			if key == "" || selected[key] || seen[key] {
				continue
			}
			seen[key] = true
			models = append(models, entry)
		}
	}
	cfg["inferenceModels"] = models

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	backup, err := filetx.Backup(cfgPath, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	cfgData, err := jsonx.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(cfgPath, cfgData, 0600); err != nil {
		return ApplyResult{}, err
	}
	if newEntry {
		meta["appliedId"] = id
		entries, _ := meta["entries"].([]any)
		entries = append(entries, map[string]any{"id": id, "name": configName})
		meta["entries"] = entries
		metaData, err := jsonx.MarshalIndent(meta, "", "  ")
		if err != nil {
			return ApplyResult{Path: cfgPath, Backup: backup, Action: action}, err
		}
		if err := filetx.AtomicWrite(metaPath, metaData, 0600); err != nil {
			return ApplyResult{Path: cfgPath, Backup: backup, Action: action}, err
		}
	}
	return ApplyResult{Path: cfgPath, Backup: backup, Action: action}, nil
}

func appliedID(meta map[string]any) string {
	raw, _ := meta["appliedId"].(string)
	id := strings.ToLower(strings.TrimSpace(raw))
	if !uuidPattern.MatchString(id) {
		return ""
	}
	return id
}

func readObject(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := jsonx.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func modelFamilyTier(modelID string) string {
	lower := strings.ToLower(modelID)
	for _, token := range strings.FieldsFunc(lower, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if familyTiers[token] {
			return token
		}
	}
	return ""
}
