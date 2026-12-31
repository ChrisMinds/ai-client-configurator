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
	"ai-client-configurator/internal/claudedesktopconf"
	"ai-client-configurator/internal/codexconf"
	"ai-client-configurator/internal/continueconf"
	"ai-client-configurator/internal/jsonx"
	"ai-client-configurator/internal/qoderconf"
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
	VerifiedVersions  []string     `json:"verified_versions,omitempty"`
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
	Guide             []string     `json:"guide,omitempty"`
	GuideNote         string       `json:"guide_note,omitempty"`
	Reason            string       `json:"reason,omitempty"`
}

// AllVerifiedVersions returns every client release the adapter has been
// verified against. Old versions stay in the list after newer ones are adapted.
func (c Client) AllVerifiedVersions() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(c.VerifiedVersions)+1)
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		key := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, v)
	}
	for _, v := range c.VerifiedVersions {
		add(v)
	}
	add(c.VerifiedVersion)
	return out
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
			VerifiedVersion:   "5.14.2",
			VerifiedVersions:  []string{"5.11.3", "5.12.1", "5.13.2", "5.14.2"},
			ExeNames:          []string{"workbuddy.exe"},
			RegistryNames:     []string{"WorkBuddy"},
			ConfigDirs:        []string{`%USERPROFILE%\.workbuddy`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: false,
			RequiresClose:     false,
			SupportsBackup:    true,
			Reason:            "本机验证过 models.json 配置契约；会监听配置变化自动重载，运行中可直接写入",
		},
		{
			ID:                "codex-cli",
			DisplayName:       "Codex CLI",
			Edition:           "cli",
			VerifiedVersion:   "0.180.0",
			VerifiedVersions:  []string{"0.180.0"},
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
			VerifiedVersions:  []string{"2.1.358"},
			ExeNames:          []string{"claude.exe"},
			RegistryNames:     []string{"Claude Code"},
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
			ID:                "claude-desktop",
			DisplayName:       "Claude Desktop",
			Edition:           "desktop",
			VerifiedVersion:   "20.3155.2",
			VerifiedVersions:  []string{"20.3155.2"},
			ExeNames:          []string{"claude-desktop.exe", "Claude.exe"},
			RegistryNames:     []string{"Claude Desktop"},
			ConfigDirs:        []string{`%LOCALAPPDATA%\Claude-3p\configLibrary`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: true,
			RequiresClose:     true,
			SupportsBackup:    true,
			ManualDoc:         "https://claude.com/docs/third-party/claude-desktop/overview",
			Reason:            "写入 %LOCALAPPDATA%\\Claude-3p\\configLibrary 的第三方推理配置（gateway + inferenceModels）；需关闭 Claude 后写入，重启生效",
		},
		{
			ID:                "aider",
			DisplayName:       "Aider",
			Edition:           "cli",
			VerifiedVersion:   "0.86.2",
			VerifiedVersions:  []string{"0.86.2"},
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
			VerifiedVersions:  []string{"1.5.47"},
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
			ID:                "qoder",
			DisplayName:       "Qoder",
			Edition:           "desktop",
			VerifiedVersion:   "0.6.13",
			VerifiedVersions:  []string{"0.6.8", "0.6.13", "1.2.7"},
			ExeNames:          []string{"Qoder.exe", "qodercli.exe"},
			ConfigDirs:        []string{`%USERPROFILE%\.qoder`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: false,
			RequiresClose:     false,
			SupportsBackup:    true,
			ManualDoc:         "https://docs.qoder.com/cli/custom-models",
			Reason:            "写入 ~/.qoder/settings.json 的 providers（qoder-custom-* 自定义提供商，桌面端与 Qoder CLI 共用）；运行中可直接写入，约 1 分钟内模型列表刷新，若未看到请重启 Qoder；需登录 Qoder 账号",
		},
		{
			ID:                "qoder-cn",
			DisplayName:       "Qoder CN",
			Edition:           "desktop",
			VerifiedVersion:   "0.6.13",
			VerifiedVersions:  []string{"0.6.13"},
			ExeNames:          []string{"Qoder CN.exe"},
			ConfigDirs:        []string{`%USERPROFILE%\.qoder-cn`},
			Support:           SupportAutomatic,
			ConfigMode:        "file",
			AutoAddModel:      true,
			AutoSelectDefault: false,
			RequiresClose:     false,
			SupportsBackup:    true,
			ManualDoc:         "https://docs.qoder.com/cli/custom-models",
			Reason:            "写入 ~/.qoder-cn/settings.json 的 providers（qoder-custom-* 自定义提供商）；运行中可直接写入，约 1 分钟内模型列表刷新，若未看到请重启 Qoder CN；需登录 Qoder CN 账号",
		},
		{
			ID:            "trae-ide",
			DisplayName:   "Trae IDE",
			Edition:       "ide",
			ExeNames:      []string{"trae.exe", "Trae CN.exe"},
			RegistryNames: []string{"Trae"},
			ConfigDirs:    []string{`%APPDATA%\Trae`, `%USERPROFILE%\.trae`, `%APPDATA%\Trae CN`, `%USERPROFILE%\.trae-cn`},
			Support:       SupportAssisted,
			ConfigMode:    "ui-automation",
			RequiresClose: true,
			ManualDoc:     "https://docs.trae.ai/ide/models",
			Guide: []string{
				"打开 Trae 后按 Ctrl+, 进入设置（也可从账号菜单进入设置），左侧选择「模型」。",
				"点击「+ 添加模型」，选择「自定义模型」。",
				"API 格式保持「OpenAI Chat Completions 格式」。",
				"自定义请求地址填 {base_url}（不要以斜杠结尾，Trae 会自动补 /chat/completions）。",
				"API 密钥粘贴你的 Key，模型 ID 填 {model_id}（可从下拉选择，或选「自定义」后手动输入）。",
				"模型展示名称可填便于识别的名称，点击「添加模型」；连通性测试通过后自动保存并生效。",
			},
			GuideNote: "页面自动化仅对已验证版本开放（当前 3.6.38 国际版 / 3.4.46 CN）；其它版本请按以上步骤手动添加。配置保存在 Trae 账号服务端并同步，不写入本地配置文件。",
			Reason:    "页面自动化（仅已验证版本 3.6.38 国际版 / 3.4.46 CN）：关闭 Trae 后由工具带调试端口启动，在「设置 → 模型」自动添加或更新自定义模型；其它版本按配置引导手动添加；配置由账号服务端同步",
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

// isForeignExecutable filters same-named binaries that belong to another
// product. Claude Code's claude.exe must not resolve to the Claude Desktop
// MSIX package; Qoder's Qoder.exe must not resolve to the Qoder IDE (VS Code
// fork) install under Program Files. Windows path matching is
// case-insensitive.
func isForeignExecutable(client Client, path string) bool {
	if client.ID == "claude-code" && isClaudeDesktopImagePath(path) {
		return true
	}
	if (client.ID == "qoder" || client.ID == "qoder-cn") && isQoderIDEExecutablePath(path) {
		return true
	}
	return false
}

func isQoderIDEExecutablePath(path string) bool {
	normalized := strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
	for _, prefix := range []string{"/program files/qoder/", "/program files/qoder ide/", "/program files (x86)/qoder/", "/program files (x86)/qoder ide/"} {
		if strings.Contains(normalized, prefix) {
			return true
		}
	}
	return false
}

func findAllExecutablePaths(client Client) []string {
	var out []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" || isForeignExecutable(client, path) {
			return
		}
		cleaned := filepath.Clean(path)
		key := strings.ToLower(cleaned)
		if seen[key] {
			return
		}
		if st, err := os.Stat(cleaned); err != nil || st.IsDir() {
			return
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	// A path the user located manually always wins, e.g. installs under a
	// custom directory such as D:\Apps\WorkBuddy.
	if override := pathOverride(client.ID); override != "" {
		add(override)
	}
	for _, path := range CandidatePaths(client) {
		add(path)
	}
	// A running instance reveals its real install directory even when the
	// app lives outside standard paths and is missing from the registry.
	if dir := runningExecutableDir(client); dir != "" {
		for _, name := range client.ExeNames {
			add(filepath.Join(dir, name))
		}
	}
	// CLI tools installed via npm/pip live outside the usual install dirs but
	// are reachable through PATH (including .cmd shims). The persisted PATH
	// is searched too: GUI apps launched before a PATH change keep the stale
	// environment and would otherwise miss newly installed CLIs.
	// Claude Desktop is an MSIX app; its shared claude.exe name must never be
	// looked up on PATH (that is the Claude Code CLI). Qoder desktop and its
	// shared-config CLI are resolved by candidatePathsForQoder instead, so a
	// second PATH hit does not show up as a separate install.
	if client.ID != "claude-desktop" && client.ID != "qoder" && client.ID != "qoder-cn" {
		dirs := pathSearchDirs()
		for _, name := range client.ExeNames {
			stem := strings.TrimSuffix(name, filepath.Ext(name))
			for _, candidate := range []string{stem, name} {
				if path := findInDirs(candidate, dirs); path != "" {
					add(path)
				}
			}
		}
	}
	return out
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
	paths := findAllExecutablePaths(client)
	if len(paths) > 0 {
		exe := paths[0]
		out.Installed = true
		out.ExePath = exe
		out.Version = probeClientVersion(client, exe)
		out.VersionMatch = adapter.MatchClientVersion(out.Version, client.AllVerifiedVersions())
		out.Reasons = append(out.Reasons, fmt.Sprintf("发现可执行文件 %s", exe))
		if len(paths) > 1 {
			out.Reasons = append(out.Reasons, fmt.Sprintf("检测到多个可执行文件：%s；当前使用 %s，可用「切换程序」选择其它安装", strings.Join(paths, "；"), exe))
		}
		if out.VersionMatch == adapter.VersionDifferent {
			out.Reasons = append(out.Reasons, fmt.Sprintf("客户端版本 v%s 不在已验证版本（%s）中，可能尚未适配", out.Version, strings.Join(client.AllVerifiedVersions(), " / ")))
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
		running, err := ClientRunning(client)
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
	case "claude-desktop":
		res := claudedesktopconf.Inspect(configDir, endpoint)
		return res.Status, res.Reason
	case "aider":
		res := aiderconf.Inspect(aiderconf.ConfigPathFromDir(configDir), endpoint)
		return res.Status, res.Reason
	case "continue":
		res := continueconf.Inspect(continueconf.ConfigPathFromDir(configDir), endpoint)
		return res.Status, res.Reason
	case "qoder", "qoder-cn":
		res := qoderconf.Inspect(qoderconf.ConfigPathFromDir(configDir), endpoint)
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
