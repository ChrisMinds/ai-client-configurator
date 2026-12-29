package claudeconf

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/filetx"
	"ai-client-configurator/internal/jsonx"
)

const (
	// Claude Code appends /v1/messages itself, so the base URL must be the
	// bare origin without /v1.
	BaseURLKey   = "ANTHROPIC_BASE_URL"
	AuthTokenKey = "ANTHROPIC_AUTH_TOKEN"
	ModelKey     = "ANTHROPIC_MODEL"
	MaxTokensKey = "CLAUDE_CODE_MAX_OUTPUT_TOKENS"
)

func ConfigPathFromDir(dir string) string {
	return filepath.Join(dir, "settings.json")
}

func DefaultConfigPath() string {
	return ConfigPathFromDir(adapter.ExpandPath(`%USERPROFILE%\.claude`))
}

func Inspect(path string, endpoint adapter.Endpoint) adapter.InspectResult {
	settings, err := readSettings(path)
	if err != nil {
		if os.IsNotExist(err) {
			return adapter.InspectResult{Status: adapter.StatusNoConfig}
		}
		return adapter.InspectResult{Status: adapter.StatusConfigUnreadable, Reason: "配置文件无法解析"}
	}
	env, _ := settings["env"].(map[string]any)
	if endpoint.MatchesURL(envString(env, BaseURLKey)) {
		return adapter.InspectResult{Status: adapter.StatusConfigPending, Reason: "发现已有配置，Key 尚未验证"}
	}
	return adapter.InspectResult{Status: adapter.StatusNoConfig}
}

type ApplyResult struct {
	Path   string
	Backup string
	Action string // created, updated
}

// Apply writes the endpoint env block into ~/.claude/settings.json while
// preserving unrelated top-level fields and unrelated env entries.
func Apply(dir string, spec adapter.Spec, maxBackups int) (ApplyResult, error) {
	if spec.ModelID == "" || spec.APIKey == "" || !spec.Endpoint.Valid() {
		return ApplyResult{}, errors.New("model ID、接口地址和 Key 不能为空")
	}
	path := ConfigPathFromDir(dir)
	settings, err := readSettings(path)
	if err != nil && !os.IsNotExist(err) {
		return ApplyResult{}, err
	}
	if settings == nil {
		settings = map[string]any{}
	}
	env, _ := settings["env"].(map[string]any)
	if env == nil {
		env = map[string]any{}
	}

	// A different base URL means the user already pointed Claude Code
	// somewhere else; rewriting it silently could break their setup.
	if current := envString(env, BaseURLKey); current != "" && !spec.Endpoint.MatchesURL(current) {
		return ApplyResult{}, fmt.Errorf("已设置 %s=%s，未覆盖", BaseURLKey, current)
	}
	hadOwn := spec.Endpoint.MatchesURL(envString(env, BaseURLKey))

	env[BaseURLKey] = spec.Endpoint.Origin
	env[AuthTokenKey] = spec.APIKey
	env[ModelKey] = spec.ModelID
	if spec.MaxTokens > 0 {
		env[MaxTokensKey] = strconv.Itoa(spec.MaxTokens)
	}
	settings["env"] = env

	if err := os.MkdirAll(dir, 0700); err != nil {
		return ApplyResult{}, err
	}
	backup, err := filetx.Backup(path, maxBackups)
	if err != nil {
		return ApplyResult{}, err
	}
	data, err := jsonx.MarshalIndent(settings, "", "  ")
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

func readSettings(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var settings map[string]any
	if err := jsonx.Unmarshal(data, &settings); err != nil {
		return nil, err
	}
	return settings, nil
}

func envString(env map[string]any, key string) string {
	value, _ := env[key].(string)
	return value
}