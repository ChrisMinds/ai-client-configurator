package clients

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/aiderconf"
	"ai-client-configurator/internal/claudeconf"
	"ai-client-configurator/internal/codexconf"
	"ai-client-configurator/internal/continueconf"
	"ai-client-configurator/internal/jsonx"
)

type SupportLevel string

const (
	SupportAutomatic SupportLevel = "A"
	SupportAssisted  SupportLevel = "B"
	SupportBlocked   SupportLevel = "C"
	SupportUnknown   SupportLevel = "D"
)

// InstallStatus aliases the shared adapter vocabulary so existing callers
// (app, workbuddy, tests) keep compiling against clients.Status*.
type InstallStatus = adapter.InstallStatus

const (
	StatusNotInstalled     = adapter.StatusNotInstalled
	StatusNoConfig         = adapter.StatusNoConfig
	StatusConfigPending    = adapter.StatusConfigPending
	StatusConfigUnreadable = adapter.StatusConfigUnreadable
	StatusNotSupportedHere = adapter.StatusNotSupportedHere
)

type Client struct {
	ID                string       `json:"id"`
	DisplayName       string       `json:"display_name"`
	Edition           string       `json:"edition"`
	VerifiedVersion   string       `json:"verified_version,omitempty"`
	ExeNames          []string     `json:"exe_names"`
	RegistryNames     []string     `json:"registry_names"`
	ConfigDirs        []string     `json:"config_dirs"`
	Support           SupportLevel `json:"support"`
	ConfigMode        string       `json:"config_mode"` // file, official-wizard, manual
	AutoAddModel      bool         `json:"auto_add_model"`
	AutoSelectDefault bool         `json:"auto_select_default"`
	RequiresClose     bool         `json:"requires_close"`
	SupportsBackup    bool         `json:"supports_backup"`
	ManualDoc         string       `json:"manual_doc"`
	Reason            string       `json:"reason,omitempty"`
}

type Detection struct {
	Client       Client               `json:"client"`
	Installed    bool                 `json:"installed"`
	Version      string               `json:"version,omitempty"`
	VersionMatch adapter.VersionMatch `json:"version_match,omitempty"`
	ExePath      string               `json:"exe_path,omitempty"`
	ConfigDir    string               `json:"config_dir,omitempty"`
	Status       InstallStatus        `json:"status"`
	Running      bool                 `json:"running"`
	Reasons      []string             `json:"reasons"`
	Writable     bool                 `json:"writable"`
}

func Registry() []Client {
	list := []Client{
		{
			ID:                "workbuddy",
			DisplayName:       "WorkBuddy",
			Edition:           "desktop",
			VerifiedVersion:   "5.13.2",
			ExeNames:          []string{"workbuddy.exe"},
			RegistryNames:     []string{"WorkBuddy"},
			ConfigDirs:        []string{`%USERPROFILE%\.workbuddy`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: false,
			RequiresClose:     true,
			SupportsBackup:    true,
			Reason:            "本机验证过 models.json 配置契约",
		},
		{
			ID:                "codex-cli",
			DisplayName:       "Codex CLI",
			Edition:           "cli",
			VerifiedVersion:   "0.180.0",
			ExeNames:          []string{"codex.exe"},
			RegistryNames:     []string{"Codex CLI", "OpenAI Codex"},
			ConfigDirs:        []string{`%USERPROFILE%\.codex`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: true,
			RequiresClose:     true,
			SupportsBackup:    true,
			ManualDoc:         "https://developers.openai.com/codex/config-advanced",
			Reason:            fmt.Sprintf("官方 config.toml model_providers 契约；Key 写入用户环境变量 %s，需新开终端生效", codexconf.EnvVarName),
		},
		{
			ID:                "claude-code",
			DisplayName:       "Claude Code",
			Edition:           "cli",
			VerifiedVersion:   "2.1.358",
			ExeNames:          []string{"claude.exe"},
			RegistryNames:     []string{"Claude Code", "Claude"},
			ConfigDirs:        []string{`%USERPROFILE%\.claude`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: true,
			RequiresClose:     true,
			SupportsBackup:    true,
			ManualDoc:         "https://code.claude.com/docs/en/settings",
			Reason:            "写入 ~/.claude/settings.json 的 env 块（ANTHROPIC_BASE_URL/ANTHROPIC_AUTH_TOKEN/ANTHROPIC_MODEL）",
		},
		{
			ID:                "aider",
			DisplayName:       "Aider",
			Edition:           "cli",
			VerifiedVersion:   "0.86.2",
			ExeNames:          []string{"aider.exe"},
			RegistryNames:     []string{"Aider"},
			ConfigDirs:        []string{`%USERPROFILE%`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: true,
			RequiresClose:     false,
			SupportsBackup:    true,
			ManualDoc:         "https://aider.chat/docs/config/aider_conf.html",
			Reason:            "写入 ~/.aider.conf.yml（model=openai/<模型>、openai-api-base、openai-api-key）",
		},
		{
			ID:                "continue",
			DisplayName:       "Continue",
			Edition:           "ide-extension",
			VerifiedVersion:   "1.5.47",
			ExeNames:          []string{"continue.exe", "cn.exe"},
			RegistryNames:     []string{"Continue"},
			ConfigDirs:        []string{`%USERPROFILE%\.continue`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: false,
			RequiresClose:     false,
			SupportsBackup:    true,
			ManualDoc:         "https://docs.continue.dev/customize/model-providers/top-level/openai",
			Reason:            "写入 ~/.continue/config.yaml 并加 roles=[chat,edit,apply]；支持 Continue CLI (cn) 或 IDE 扩展，重新加载 Continue 生效",
		},
		{
			ID:              "qoder-ide",
			DisplayName:     "Qoder IDE",
			Edition:         "ide",
			VerifiedVersion: "0.6.6",
			ExeNames:        []string{"qoder.exe", "Qoder CN.exe"},
			RegistryNames:   []string{"Qoder"},
			ConfigDirs:      []string{`%APPDATA%\Qoder`, `%APPDATA%\com.qoder.app.stable`, `%USERPROFILE%\.qoder`, `%APPDATA%\com.qodercn.app.stable`, `%USERPROFILE%\.qoder-cn`},
			Support:         SupportAssisted,
			ConfigMode:      "ui-automation",
			ManualDoc:       "https://docs.qoder.com/user-guide/chat/custom-models",
			Reason:          "实验性：仅对 Qoder 国际版 0.6.6 做 UI 自动化（Windows UIAutomation），需通过 CLI 入口运行；其它版本与 Qoder CN 回退手动配置",
		},
		{
			ID:            "qoder-cli",
			DisplayName:   "Qoder CLI",
			Edition:       "cli",
			ExeNames:      []string{"qoder-cli.exe", "qoder.cmd"},
			RegistryNames: []string{"Qoder CLI"},
			ConfigDirs:    []string{`%USERPROFILE%\.qoder`},
			Support:       SupportAssisted,
			ConfigMode:    "official-wizard",
			ManualDoc:     "https://docs.qoder.com/cli/custom-models",
			Reason:        "官方要求通过 /model 向导添加 BYOK，不应手工写 settings.json",
		},
		{
			ID:            "trae-ide",
			DisplayName:   "Trae IDE",
			Edition:       "ide",
			ExeNames:      []string{"trae.exe", "Trae CN.exe"},
			RegistryNames: []string{"Trae"},
			ConfigDirs:    []string{`%APPDATA%\Trae`, `%USERPROFILE%\.trae`, `%APPDATA%\Trae CN`, `%USERPROFILE%\.trae-cn`},
			Support:       SupportBlocked,
			ConfigMode:    "manual",
			ManualDoc:     "https://docs.trae.ai/ide/models",
			Reason:        "含 CN 版（Trae CN.exe）；界面支持 Custom Model，但公开配置文件契约未确认",
		},
		{
			ID:            "trae-solo",
			DisplayName:   "Trae SOLO",
			Edition:       "solo",
			ExeNames:      []string{"trae-solo.exe"},
			RegistryNames: []string{"Trae SOLO"},
			ConfigDirs:    []string{`%APPDATA%\Trae SOLO`, `%USERPROFILE%\.trae-solo`},
			Support:       SupportBlocked,
			ConfigMode:    "manual",
			ManualDoc:     "https://docs.trae.ai/solo/models",
			Reason:        "界面支持模型配置，但自动化方式未确认",
		},
	}
	return applyLocalVerifiedOverrides(list)
}

// ExpandPath delegates to the shared adapter helper so config adapters and
// the registry resolve paths identically.
func ExpandPath(path string) string {
	return adapter.ExpandPath(path)
}

func expandAll(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, ExpandPath(p))
	}
	return out
}

func findExecutable(client Client) (string, string, bool) {
	// A path the user located manually always wins, e.g. installs under a
	// custom directory such as D:\Apps\WorkBuddy.
	if override := pathOverride(client.ID); override != "" {
		if st, err := os.Stat(override); err == nil && !st.IsDir() {
			return override, filepath.Dir(override), true
		}
	}
	for _, path := range CandidatePaths(client) {
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path, filepath.Dir(path), true
		}
	}
	// A running instance reveals its real install directory even when the
	// app lives outside standard paths and is missing from the registry.
	if dir := runningExecutableDir(client); dir != "" {
		for _, name := range client.ExeNames {
			path := filepath.Join(dir, name)
			if st, err := os.Stat(path); err == nil && !st.IsDir() {
				return path, dir, true
			}
		}
	}
	// CLI tools installed via npm/pip live outside the usual install dirs but
	// are reachable through PATH (including .cmd shims). The persisted PATH
	// is searched too: GUI apps launched before a PATH change keep the stale
	// environment and would otherwise miss newly installed CLIs.
	dirs := pathSearchDirs()
	for _, name := range client.ExeNames {
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		for _, candidate := range []string{stem, name} {
			if path := findInDirs(candidate, dirs); path != "" {
				return path, filepath.Dir(path), true
			}
		}
	}
	return "", "", false
}

// ConfigDir resolves the client's configuration directory, preferring an
// existing directory from ConfigDirs and otherwise returning the default
// (first) entry.
func ConfigDir(client Client) string {
	if dir := findConfigDir(client); dir != "" {
		return dir
	}
	if len(client.ConfigDirs) > 0 {
		return ExpandPath(client.ConfigDirs[0])
	}
	return ""
}

func findConfigDir(client Client) string {
	for _, raw := range client.ConfigDirs {
		dir := ExpandPath(raw)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func Detect(client Client, endpoint adapter.Endpoint) Detection {
	out := Detection{Client: client, Status: StatusNotInstalled}
	out.ConfigDir = ConfigDir(client)
	exe, _, found := findExecutable(client)
	if found {
		out.Installed = true
		out.ExePath = exe
		out.Version = probeClientVersion(client, exe)
		out.VersionMatch = adapter.CompareClientVersion(out.Version, client.VerifiedVersion)
		out.Reasons = append(out.Reasons, fmt.Sprintf("发现可执行文件 %s", exe))
		if out.VersionMatch == adapter.VersionDifferent {
			out.Reasons = append(out.Reasons, fmt.Sprintf("客户端版本 v%s 与已验证基线 v%s 不一致，可能尚未适配", out.Version, client.VerifiedVersion))
		}
	} else if len(client.ExeNames) == 0 || client.Edition == "ide-extension" {
		// Clients without their own binary (IDE extensions) count as installed
		// when their config directory exists. Continue also ships a CLI (cn),
		// so it may be either executable-based or extension-based.
		if out.ConfigDir != "" && dirExists(out.ConfigDir) {
			out.Installed = true
			out.Reasons = append(out.Reasons, fmt.Sprintf("发现配置目录 %s", out.ConfigDir))
		} else {
			out.Reasons = append(out.Reasons, "未发现可执行文件或配置目录")
			return out
		}
	} else {
		out.Reasons = append(out.Reasons, "未在常见安装目录、注册表或 PATH 中发现客户端")
		return out
	}
	if client.Support == SupportAutomatic {
		status, reason := inspectConfig(client, out.ConfigDir, endpoint)
		out.Status = status
		if reason != "" {
			out.Reasons = append(out.Reasons, reason)
		}
	} else {
		out.Status = StatusNotSupportedHere
		out.Reasons = append(out.Reasons, client.Reason)
	}
	if len(client.ExeNames) > 0 {
		running, err := ProcessRunning(client.ExeNames...)
		if err != nil {
			out.Reasons = append(out.Reasons, "无法读取进程列表")
		} else if running {
			out.Running = true
		}
	}
	return out
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// inspectConfig reads the client's own config file and reports whether an
// entry pointing at the configured endpoint is already present, without
// extracting credentials.
func inspectConfig(client Client, configDir string, endpoint adapter.Endpoint) (InstallStatus, string) {
	switch client.ID {
	case "workbuddy":
		return workBuddyConfigStatus(filepath.Join(configDir, "models.json"), endpoint)
	case "codex-cli":
		res := codexconf.Inspect(codexconf.ConfigPathFromDir(configDir), endpoint)
		return res.Status, res.Reason
	case "claude-code":
		res := claudeconf.Inspect(claudeconf.ConfigPathFromDir(configDir), endpoint)
		return res.Status, res.Reason
	case "aider":
		res := aiderconf.Inspect(aiderconf.ConfigPathFromDir(configDir), endpoint)
		return res.Status, res.Reason
	case "continue":
		res := continueconf.Inspect(continueconf.ConfigPathFromDir(configDir), endpoint)
		return res.Status, res.Reason
	}
	return StatusNoConfig, ""
}

func DetectAll(endpoint adapter.Endpoint) []Detection {
	list := Registry()
	out := make([]Detection, len(list))
	var wg sync.WaitGroup
	for i, c := range list {
		wg.Add(1)
		go func(i int, c Client) {
			defer wg.Done()
			out[i] = Detect(c, endpoint)
		}(i, c)
	}
	wg.Wait()
	return out
}

// workBuddyConfigStatus inspects the local models.json array without
// extracting any credential field.
func workBuddyConfigStatus(path string, endpoint adapter.Endpoint) (InstallStatus, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return StatusNoConfig, ""
		}
		return StatusConfigUnreadable, "配置文件无法读取"
	}
	var entries []map[string]any
	if err := jsonx.Unmarshal(data, &entries); err != nil {
		return StatusConfigUnreadable, "配置文件无法解析"
	}
	for _, entry := range entries {
		vendor, _ := entry["vendor"].(string)
		url, _ := entry["url"].(string)
		if strings.EqualFold(vendor, "Custom") && endpoint.MatchesURL(url) {
			return StatusConfigPending, "发现已有配置，Key 尚未验证"
		}
	}
	return StatusNoConfig, ""
}
