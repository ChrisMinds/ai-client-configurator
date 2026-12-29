package codexconf

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
)

const (
	// Codex only reads the API key from an environment variable named by
	// env_key; it must never be inlined into config.toml.
	EnvVarName   = "AICC_API_KEY"
	ProviderID   = "aicc"
	ProviderName = "AI Client Configurator"
)

func ConfigPathFromDir(dir string) string {
	return filepath.Join(dir, "config.toml")
}

func DefaultConfigPath() string {
	return ConfigPathFromDir(adapter.ExpandPath(`%USERPROFILE%\.codex`))
}

func Inspect(path string, endpoint adapter.Endpoint) adapter.InspectResult {
	cfg, err := readConfig(path)
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	if endpoint.MatchesURL(providerBaseURL(cfg)) {
		return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path      string
	Backup    string
	Action    string // created, updated
	EnvBackup string
}

// Apply writes the provider into ~/.codex/config.toml and switches the default
// model to it. Comments in existing TOML are lost; filetx keeps timestamped
// backups as the rollback path.
func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
		return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
	}
	path := ConfigPathFromDir(dir)
	cfg, err := readConfig(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	if cfg == nil {
		cfg = map[string]any{}
	}

	// An explicitly configured third-party provider means the user already
	// made their own choice; rewriting it silently could break their setup.
	if current, _ := cfg["model_provider"].(string); current != "" && current != ProviderID {
		return ApplyResult{}, fmt.Errorf("已设置默认 model_provider=%s，未自动切换", current)
	}

	providers, _ := cfg["model_providers"].(map[string]any)
	_, hadOwn := providers[ProviderID].(map[string]any)
	if providers == nil {
		providers = map[string]any{}
	}
	providers[ProviderID] = map[string]any{
		"name":     ProviderName,
		"base_url": spec.Endpoint.BaseV1,
		"env_key":  EnvVarName,
		// Codex 0.95.0+ only accepts the Responses API; older releases still
		// use the legacy chat wire API.
		"wire_api": WireAPIForVersion(spec.ClientVersion),
	}
	cfg["model_providers"] = providers
	cfg["model"] = spec.ModelID
	cfg["model_provider"] = ProviderID

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	data, err := toml.Marshal(cfg)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := filetx.AtomicWrite(path, data, 0600); err != nil {
		return ApplyResult{}, err
	}
	action := "created"
	if hadOwn {
		action = "updated"
	}
	return ApplyResult{Path: path, Backup: backup, Action: action}, nil
}

func readConfig(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func providerBaseURL(cfg map[string]any) string {
	providers, _ := cfg["model_providers"].(map[string]any)
	provider, _ := providers[ProviderID].(map[string]any)
	base, _ := provider["base_url"].(string)
	return base
}