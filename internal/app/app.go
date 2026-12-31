package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/aiderconf"
	"ai-client-configurator/internal/claudeconf"
	"ai-client-configurator/internal/claudedesktopconf"
	"ai-client-configurator/internal/clients"
	"ai-client-configurator/internal/codexconf"
	"ai-client-configurator/internal/continueconf"
	"ai-client-configurator/internal/filetx"
	"ai-client-configurator/internal/pageauto"
	"ai-client-configurator/internal/qoderconf"
	"ai-client-configurator/internal/settings"
	"ai-client-configurator/internal/updater"
	"ai-client-configurator/internal/upstream"
	"ai-client-configurator/internal/workbuddy"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Version is the application version shown in the UI, window title and
// Windows file properties.
const Version = "0.9.19"

// App is the object Wails binds to the frontend. Endpoint is the
// user-supplied OpenAI-compatible gateway; the tool ships without a default.
type App struct {
	Ctx      context.Context
	Endpoint adapter.Endpoint

	pendingUpdateError string
}

func (a *App) Startup(ctx context.Context) {
	a.Ctx = ctx
	clients.SetPathOverrides(settings.Load().ClientPaths)
	a.pendingUpdateError = updater.TakeApplyFailure()
}

// PendingUpdateError returns the failure message recorded by the last
// self-update attempt, or an empty string when the update completed normally.
func (a *App) PendingUpdateError() string {
	return a.pendingUpdateError
}

// Version returns the application version.
func (a *App) Version() string {
	return Version
}

// CheckUpdate queries the Gitee release feed for a newer version.
func (a *App) CheckUpdate() (updater.Info, error) {
	return updater.NewClient().Check(a.context(), Version)
}

// InstallUpdateResult tells the UI whether the automatic restart-and-replace
// flow started, or whether the user should download from the release page.
type InstallUpdateResult struct {
	Started   bool   `json:"started"`
	ManualURL string `json:"manual_url,omitempty"`
	Message   string `json:"message,omitempty"`
}

// InstallUpdate downloads the latest release exe, verifies its SHA-256 and
// launches a detached helper that replaces the executable after this process
// exits. If the install directory is not writable it falls back to a manual
// download link instead of failing.
func (a *App) InstallUpdate() (InstallUpdateResult, error) {
	client := updater.NewClient()
	info, err := client.Check(a.context(), Version)
	if err != nil {
		return InstallUpdateResult{}, err
	}
	if !info.HasUpdate {
		return InstallUpdateResult{Message: "已是最新版本 " + info.Current}, nil
	}
	if !info.CanAutoUpdate {
		return InstallUpdateResult{
			ManualURL: info.ReleaseURL,
			Message:   "该发行版缺少可校验的安装包或校验文件，请打开发行页手动下载",
		}, nil
	}
	target, err := os.Executable()
	if err != nil {
		return InstallUpdateResult{}, fmt.Errorf("无法确定当前程序路径：%v", err)
	}
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	if !dirWritable(filepath.Dir(target)) {
		return InstallUpdateResult{
			ManualURL: info.ReleaseURL,
			Message:   "当前程序目录没有写入权限，请打开发行页手动下载",
		}, nil
	}
	destDir := updater.DefaultUpdateDir()
	newExe, err := client.DownloadAndVerify(a.context(), info, destDir)
	if err != nil {
		return InstallUpdateResult{}, err
	}
	scriptPath := filepath.Join(destDir, "apply-update.ps1")
	if err := updater.WriteApplyScript(scriptPath); err != nil {
		return InstallUpdateResult{}, fmt.Errorf("写入更新脚本失败：%v", err)
	}
	if err := updater.LaunchApplyScript(scriptPath, updater.ApplyResultPath(destDir), os.Getpid(), newExe, target); err != nil {
		return InstallUpdateResult{}, err
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		if a.Ctx != nil {
			wailsruntime.Quit(a.Ctx)
		}
	}()
	return InstallUpdateResult{Started: true, Message: "更新包已校验并保存到 " + newExe + "，程序即将退出并重启完成更新"}, nil
}

var allowedDocHosts = map[string]bool{
	"docs.qoder.com":        true,
	"docs.trae.ai":          true,
	"docs.trae.cn":          true,
	"docs.continue.dev":     true,
	"code.claude.com":       true,
	"claude.com":            true,
	"aider.chat":            true,
	"developers.openai.com": true,
}

func allowedExternalHost(host string) bool {
	host = strings.ToLower(host)
	if host == "gitee.com" || strings.HasSuffix(host, ".gitee.com") {
		return true
	}
	return allowedDocHosts[host]
}

// OpenURL opens a Gitee release or official documentation page in the
// default browser.
func (a *App) OpenURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || !strings.EqualFold(u.Scheme, "https") {
		return errors.New("只支持打开 HTTPS 链接")
	}
	if !allowedExternalHost(u.Hostname()) {
		return errors.New("只支持打开 Gitee 或官方文档页面")
	}
	wailsruntime.BrowserOpenURL(a.context(), u.String())
	return nil
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".aicc-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// CurrentEndpoint returns the normalized base URL currently in use.
func (a *App) CurrentEndpoint() string {
	return a.Endpoint.BaseV1
}

// SetEndpoint validates the base URL, makes it current and remembers it for
// the next launch. Only the endpoint is persisted, never a key.
func (a *App) SetEndpoint(baseURL string) (string, error) {
	endpoint, err := adapter.ParseEndpoint(baseURL)
	if err != nil {
		return "", err
	}
	saved := settings.Load()
	saved.BaseURL = endpoint.BaseV1
	if err := settings.Save(saved); err != nil {
		return "", fmt.Errorf("保存设置失败：%w", err)
	}
	a.Endpoint = endpoint
	return endpoint.BaseV1, nil
}

// LocateClient asks the user to pick the client's executable (for installs in
// custom directories), validates the file name, and remembers the path.
func (a *App) LocateClient(clientID string) (string, error) {
	client, ok := findClient(clientID)
	if !ok {
		return "", errors.New("未知客户端")
	}
	if len(client.ExeNames) == 0 {
		return "", errors.New("该客户端没有独立可执行文件")
	}
	path, err := wailsruntime.OpenFileDialog(a.context(), wailsruntime.OpenDialogOptions{
		Title: fmt.Sprintf("选择 %s 的可执行文件（%s）", client.DisplayName, strings.Join(client.ExeNames, " / ")),
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "可执行文件 (*.exe)", Pattern: "*.exe"},
		},
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if err := clients.ValidateExecutable(client, path); err != nil {
		return "", err
	}
	saved := settings.Load()
	if saved.ClientPaths == nil {
		saved.ClientPaths = map[string]string{}
	}
	saved.ClientPaths[client.ID] = path
	if err := settings.Save(saved); err != nil {
		return "", err
	}
	clients.SetPathOverride(client.ID, path)
	return path, nil
}

type ClientStatus struct {
	Client            clients.Client        `json:"client"`
	Installed         bool                  `json:"installed"`
	Version           string                `json:"version,omitempty"`
	VersionMatch      adapter.VersionMatch  `json:"version_match,omitempty"`
	ExePath           string                `json:"exe_path,omitempty"`
	ConfigDir         string                `json:"config_dir,omitempty"`
	Status            clients.InstallStatus `json:"status"`
	Running           bool                  `json:"running"`
	Support           clients.SupportLevel  `json:"support"`
	Reasons           []string              `json:"reasons"`
	Writable          bool                  `json:"writable"`
	UIAutomationReady bool                  `json:"ui_automation_ready,omitempty"`
}

type ModelsResult struct {
	Models []string `json:"models"`
	Masked string   `json:"masked"`
}

type ConfigureRequest struct {
	ClientID string `json:"client_id"`
	ModelID  string `json:"model_id"`
	// ModelIDs lists all models the user selected, in selection order; the
	// first one is the default. ModelID is kept for single-model callers (CLI).
	ModelIDs []string `json:"model_ids,omitempty"`
	APIKey   string   `json:"api_key"`
	// BaseURL overrides the current endpoint for this call only.
	BaseURL string `json:"base_url,omitempty"`
	// MaxOutputTokens optionally caps model output in clients that support it;
	// zero leaves the client's own output limit untouched.
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
	// WorkBuddyModelOptions maps each selected WorkBuddy model ID to its own
	// advanced settings; models without an entry keep the legacy defaults.
	WorkBuddyModelOptions map[string]*workbuddy.Options `json:"workbuddy_model_options,omitempty"`
}

type ConfigureResult struct {
	ClientID    string `json:"client_id"`
	DisplayName string `json:"display_name"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
	Backup      string `json:"backup,omitempty"`
	Action      string `json:"action,omitempty"`
}

type ConfigureResponse struct {
	Results []ConfigureResult `json:"results"`
}

// BackupItem is one tool-created config backup. Only the bare file name,
// display time and size are sent to the UI; backup contents are never exposed.
type BackupItem struct {
	Name      string `json:"name"`
	Time      string `json:"time"`
	Timestamp int64  `json:"timestamp"`
	Size      int64  `json:"size,omitempty"`
}

type ClientBackupGroup struct {
	ClientID      string       `json:"client_id"`
	DisplayName   string       `json:"display_name"`
	ConfigPath    string       `json:"config_path,omitempty"`
	Running       bool         `json:"running,omitempty"`
	RequiresClose bool         `json:"requires_close,omitempty"`
	Backups       []BackupItem `json:"backups"`
}

// RestoreBackupResult tells the UI which backup was restored and the name of
// the automatic backup of the pre-restore config (used for one-click undo).
type RestoreBackupResult struct {
	ClientID      string `json:"client_id"`
	DisplayName   string `json:"display_name"`
	RestoredFrom  string `json:"restored_from"`
	CurrentBackup string `json:"current_backup,omitempty"`
	Message       string `json:"message"`
}

// ListBackups returns clients that have rollback-capable config backups.
func (a *App) ListBackups() ([]ClientBackupGroup, error) {
	groups := make([]ClientBackupGroup, 0)
	for _, client := range clients.Registry() {
		if !client.SupportsBackup {
			continue
		}
		path, err := clientConfigPath(client)
		if err != nil {
			continue
		}
		backups, err := filetx.ListBackups(path)
		if err != nil || len(backups) == 0 {
			continue
		}
		running := false
		if client.RequiresClose && len(client.ExeNames) > 0 {
			if r, err := clients.ClientRunning(client); err == nil {
				running = r
			}
		}
		items := make([]BackupItem, 0, len(backups))
		for _, backup := range backups {
			items = append(items, BackupItem{
				Name:      backup.Name,
				Time:      backup.Created.Format("2006-01-02 15:04:05"),
				Timestamp: backup.Created.UnixMilli(),
				Size:      backup.Size,
			})
		}
		groups = append(groups, ClientBackupGroup{
			ClientID:      client.ID,
			DisplayName:   client.DisplayName,
			ConfigPath:    path,
			Running:       running,
			RequiresClose: client.RequiresClose,
			Backups:       items,
		})
	}
	return groups, nil
}

// RestoreBackup restores one config backup for a single client, backing up the
// current config first so the restore can itself be undone.
func (a *App) RestoreBackup(clientID, backupName string) (RestoreBackupResult, error) {
	client, ok := findClient(clientID)
	if !ok {
		return RestoreBackupResult{}, errors.New("未知客户端")
	}
	if !client.SupportsBackup {
		return RestoreBackupResult{}, errors.New("该客户端不支持恢复备份")
	}
	if client.RequiresClose && len(client.ExeNames) > 0 {
		running, err := clients.ClientRunning(client)
		if err != nil {
			return RestoreBackupResult{}, errors.New("无法检查客户端运行状态")
		}
		if running {
			return RestoreBackupResult{}, errors.New("客户端正在运行，请关闭后重试")
		}
	}
	path, err := clientConfigPath(client)
	if err != nil {
		return RestoreBackupResult{}, err
	}
	currentBackup, err := filetx.Restore(path, backupName, 3)
	if err != nil {
		return RestoreBackupResult{}, err
	}
	message := "已恢复备份，请重新打开 " + client.DisplayName + " 后生效"
	if client.ID == "workbuddy" {
		message = "已恢复备份；WorkBuddy 自动加载，通常即时生效，若列表未刷新请重开 WorkBuddy"
	}
	if client.ID == "codex-cli" {
		restoreErr := codexconf.RestoreEnv(
			filepath.Dir(path),
			filetx.BackupSuffix(backupName),
			filetx.BackupSuffix(currentBackup),
		)
		if restoreErr != nil {
			message += "；环境变量恢复失败：" + restoreErr.Error()
		} else if strings.TrimSpace(filetx.BackupSuffix(backupName)) != "" {
			message += "（含环境变量 " + codexconf.EnvVarName + "）"
		}
	}
	if currentBackup != "" {
		currentBackup = filepath.Base(currentBackup)
	}
	return RestoreBackupResult{
		ClientID:      client.ID,
		DisplayName:   client.DisplayName,
		RestoredFrom:  backupName,
		CurrentBackup: currentBackup,
		Message:       message,
	}, nil
}

func clientConfigPath(client clients.Client) (string, error) {
	dir := clients.ConfigDir(client)
	if dir == "" {
		return "", errors.New("无法确定配置目录")
	}
	switch client.ID {
	case "workbuddy":
		return filepath.Join(dir, "models.json"), nil
	case "codex-cli":
		return codexconf.ConfigPathFromDir(dir), nil
	case "claude-code":
		return claudeconf.ConfigPathFromDir(dir), nil
	case "claude-desktop":
		return claudedesktopconf.AppliedConfigPath(dir), nil
	case "aider":
		return aiderconf.ConfigPathFromDir(dir), nil
	case "continue":
		return continueconf.ConfigPathFromDir(dir), nil
	case "qoder", "qoder-cn":
		return qoderconf.ConfigPathFromDir(dir), nil
	}
	return "", errors.New("该客户端不支持自动配置")
}

// Scan returns all registered clients and their current install/config state.
func (a *App) Scan() []ClientStatus {
	var out []ClientStatus
	for _, d := range clients.DetectAll(a.Endpoint) {
		uiReady := d.Client.ConfigMode == "ui-automation" && d.Installed && pageauto.Supports(d.Client.ID, d.Version)
		out = append(out, ClientStatus{
			Client:            d.Client,
			Installed:         d.Installed,
			Version:           d.Version,
			VersionMatch:      d.VersionMatch,
			ExePath:           d.ExePath,
			ConfigDir:         d.ConfigDir,
			Status:            d.Status,
			Running:           d.Running,
			Support:           d.Client.Support,
			Reasons:           d.Reasons,
			Writable:          d.Client.Support == clients.SupportAutomatic || uiReady,
			UIAutomationReady: uiReady,
		})
	}
	return out
}

// ListModels validates one key in memory and returns its available models.
func (a *App) ListModels(apiKey string) (ModelsResult, error) {
	key := upstream.NormalizeKey(apiKey)
	if key == "" {
		return ModelsResult{}, errors.New("请先输入 API Key")
	}
	client, err := a.upstreamClient(a.Endpoint)
	if err != nil {
		return ModelsResult{}, err
	}
	result, err := client.ListModels(a.context(), key)
	if err != nil {
		return ModelsResult{}, err
	}
	if len(result.Models) == 0 {
		return ModelsResult{}, errors.New("该 Key 没有可用模型")
	}
	return ModelsResult{Models: upstream.SortModels(result.Models, a.ModelSortMode()), Masked: upstream.MaskKey(key)}, nil
}

// ModelSortMode returns the saved model list ordering preference.
func (a *App) ModelSortMode() string {
	return upstream.NormalizeSortMode(settings.Load().ModelSort)
}

// SetModelSortMode validates and remembers the model list ordering preference.
func (a *App) SetModelSortMode(mode string) (string, error) {
	normalized := upstream.NormalizeSortMode(mode)
	saved := settings.Load()
	saved.ModelSort = normalized
	if err := settings.Save(saved); err != nil {
		return "", fmt.Errorf("保存排序设置失败：%w", err)
	}
	return normalized, nil
}

// ResortModels sorts an already fetched model list with the saved preference,
// so changing the ordering does not need to re-query the gateway.
func (a *App) ResortModels(models []string) []string {
	return upstream.SortModels(models, a.ModelSortMode())
}

// WorkBuddyConfiguredModels returns WorkBuddy's already-configured custom
// models for the current endpoint without exposing credential fields.
func (a *App) WorkBuddyConfiguredModels() ([]workbuddy.ConfiguredModel, error) {
	if !a.Endpoint.Valid() {
		return nil, nil
	}
	return workbuddy.ListConfigured(workbuddy.ConfigPath(), a.Endpoint)
}

// TestModel runs a very small chat call for the selected model.
func (a *App) TestModel(apiKey, modelID string) error {
	if strings.TrimSpace(modelID) == "" {
		return errors.New("请先选择模型")
	}
	client, err := a.upstreamClient(a.Endpoint)
	if err != nil {
		return err
	}
	return client.ChatTest(a.context(), upstream.NormalizeKey(apiKey), modelID)
}

// Configure applies one independent transaction per selected client. Keys and
// key-to-client mappings are only used for this call and never persisted.
func (a *App) Configure(requests []ConfigureRequest) ConfigureResponse {
	var results []ConfigureResult
	cache := allowedModelsCache{}
	for _, req := range requests {
		result := a.configureOne(req, cache)
		results = append(results, result)
	}
	return ConfigureResponse{Results: results}
}

func (a *App) configureOne(req ConfigureRequest, cache allowedModelsCache) ConfigureResult {
	base := ConfigureResult{ClientID: req.ClientID}
	client, ok := findClient(req.ClientID)
	if !ok {
		base.Status = "skipped"
		base.Reason = "未知客户端"
		return base
	}
	base.DisplayName = client.DisplayName
	endpoint := a.Endpoint
	if raw := strings.TrimSpace(req.BaseURL); raw != "" {
		parsed, err := adapter.ParseEndpoint(raw)
		if err != nil {
			base.Status = "skipped"
			base.Reason = err.Error()
			return base
		}
		endpoint = parsed
	}
	if client.ConfigMode == "ui-automation" {
		return a.configurePageAutomation(req, client, endpoint, cache)
	}
	if client.Support != clients.SupportAutomatic {
		base.Status = "skipped"
		base.Reason = "该客户端当前不支持自动配置"
		return base
	}
	if !endpoint.Valid() {
		base.Status = "skipped"
		base.Reason = "请先设置上游 Base URL"
		return base
	}
	models := requestModelIDs(req)
	if len(models) == 0 {
		base.Status = "skipped"
		base.Reason = "未选择模型"
		return base
	}
	key := upstream.NormalizeKey(req.APIKey)
	if key == "" {
		base.Status = "skipped"
		base.Reason = "未输入 API Key"
		return base
	}
	detection := clients.Detect(client, endpoint)
	if !detection.Installed {
		base.Status = "skipped"
		base.Reason = "未检测到客户端安装"
		return base
	}
	if detection.Status == clients.StatusConfigUnreadable {
		base.Status = "skipped"
		base.Reason = "已有配置文件无法解析，未自动写入"
		return base
	}
	if detection.Running && client.RequiresClose {
		base.Status = "skipped"
		base.Reason = "客户端正在运行，请关闭后重试"
		return base
	}
	allowed, err := a.allowedModelsForKeyCached(cache, key, endpoint)
	if err != nil {
		base.Status = "skipped"
		base.Reason = err.Error()
		return base
	}
	for _, modelID := range models {
		if !allowed[strings.ToLower(modelID)] {
			base.Status = "skipped"
			base.Reason = fmt.Sprintf("所选模型 %s 对该 Key 不可用", modelID)
			return base
		}
	}
	defaultModel := models[0]
	spec := adapter.Spec{
		ModelID:       defaultModel,
		DisplayName:   client.DisplayName,
		APIKey:        key,
		Endpoint:      endpoint,
		ClientVersion: detection.Version,
		MaxTokens:     req.MaxOutputTokens,
	}
	switch client.ID {
	case "workbuddy":
		specs := buildWorkBuddySpecs(models, endpoint.BaseV1, key, req.MaxOutputTokens, req.WorkBuddyModelOptions)
		applied, err := workbuddy.ApplyMany(workbuddy.ConfigPath(), specs, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		base.Reason = fmt.Sprintf("%s（%s）；WorkBuddy 自动加载，通常即时生效，若列表未刷新请重开 WorkBuddy", modelWriteSummary(applied.Added, applied.Updated), strings.Join(models, "、"))
	case "codex-cli":
		applied, err := codexconf.Apply(detection.ConfigDir, spec, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		envBackup, _, envErr := codexconf.ApplyEnv(detection.ConfigDir, key, applied.Backup)
		if envErr != nil {
			base.Status = "failed"
			base.Reason = "config.toml 已写入，但环境变量写入失败：" + envErr.Error()
			return base
		}
		if envBackup != "" {
			if base.Backup != "" {
				base.Backup = applied.Backup + "；旧环境变量备份：" + filepath.Base(envBackup)
			} else {
				base.Backup = "旧环境变量备份：" + filepath.Base(envBackup)
			}
		}
		base.Reason = "已写入 config.toml 与用户环境变量 " + codexconf.EnvVarName + "；请重新打开终端生效" + singleModelNote(models)
	case "claude-code":
		applied, err := claudeconf.Apply(detection.ConfigDir, spec, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		base.Reason = "已写入 settings.json；重启 Claude Code 生效" + singleModelNote(models)
	case "claude-desktop":
		specs := make([]adapter.Spec, 0, len(models))
		for _, modelID := range models {
			sp := spec
			sp.ModelID = modelID
			specs = append(specs, sp)
		}
		applied, err := claudedesktopconf.ApplyMany(detection.ConfigDir, specs, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		base.Reason = fmt.Sprintf("已写入第三方推理配置（%d 个模型：%s）；重新打开 Claude Desktop 后生效", len(models), strings.Join(models, "、"))
	case "aider":
		applied, err := aiderconf.Apply(detection.ConfigDir, spec, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		base.Reason = "已写入 .aider.conf.yml" + singleModelNote(models)
	case "continue":
		specs := make([]adapter.Spec, 0, len(models))
		for _, modelID := range models {
			sp := spec
			sp.ModelID = modelID
			specs = append(specs, sp)
		}
		applied, err := continueconf.ApplyMany(detection.ConfigDir, specs, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		base.Reason = fmt.Sprintf("%s（%s）；在 IDE 中重新加载 Continue 生效", modelWriteSummary(applied.Added, applied.Updated), strings.Join(models, "、"))
	case "qoder", "qoder-cn":
		specs := make([]adapter.Spec, 0, len(models))
		for _, modelID := range models {
			sp := spec
			sp.ModelID = modelID
			specs = append(specs, sp)
		}
		applied, err := qoderconf.ApplyMany(detection.ConfigDir, specs, 3)
		if err != nil {
			base.Status = "failed"
			base.Reason = err.Error()
			return base
		}
		base.Action = applied.Action
		base.Backup = applied.Backup
		base.Reason = fmt.Sprintf("%s（%s）；客户端无需关闭，约 1 分钟内模型列表自动刷新，若未看到请重启 %s 后在 Custom 中选择（需已登录账号）", modelWriteSummary(applied.Added, applied.Updated), strings.Join(models, "、"), client.DisplayName)
	default:
		base.Status = "skipped"
		base.Reason = "该客户端暂不支持自动写入"
		return base
	}
	base.Status = "configured"
	return base
}

// modelWriteSummary describes how many model entries were newly added versus
// updated in place when writing a list-based client config.
func modelWriteSummary(added, updated int) string {
	switch {
	case added > 0 && updated > 0:
		return fmt.Sprintf("已更新 %d 个、新增 %d 个模型", updated, added)
	case updated > 0:
		return fmt.Sprintf("已更新 %d 个模型", updated)
	default:
		return fmt.Sprintf("已写入 %d 个模型", added)
	}
}

func buildWorkBuddySpecs(models []string, endpoint, key string, maxTokens int, options map[string]*workbuddy.Options) []workbuddy.ModelSpec {
	byModel := make(map[string]*workbuddy.Options, len(options))
	for id, opts := range options {
		if trimmed := strings.TrimSpace(id); trimmed != "" && opts != nil {
			byModel[strings.ToLower(trimmed)] = opts
		}
	}
	specs := make([]workbuddy.ModelSpec, 0, len(models))
	for _, modelID := range models {
		specs = append(specs, workbuddy.ModelSpec{
			ID:        modelID,
			Name:      modelID,
			Endpoint:  endpoint,
			APIKey:    key,
			MaxTokens: maxTokens,
			Options:   byModel[strings.ToLower(modelID)],
		})
	}
	return specs
}

func (a *App) configurePageAutomation(req ConfigureRequest, client clients.Client, endpoint adapter.Endpoint, cache allowedModelsCache) ConfigureResult {
	base := ConfigureResult{
		ClientID:    client.ID,
		DisplayName: client.DisplayName,
		Action:      "page-automation",
	}
	if !endpoint.Valid() {
		base.Status = "skipped"
		base.Reason = "请先设置上游 Base URL"
		return base
	}
	models := requestModelIDs(req)
	if len(models) == 0 {
		base.Status = "skipped"
		base.Reason = "未选择模型"
		return base
	}
	key := upstream.NormalizeKey(req.APIKey)
	if key == "" {
		base.Status = "skipped"
		base.Reason = "未输入 API Key"
		return base
	}
	detection := clients.Detect(client, endpoint)
	if !detection.Installed {
		base.Status = "skipped"
		base.Reason = "未检测到客户端安装"
		return base
	}
	if detection.Running {
		base.Status = "skipped"
		base.Reason = "客户端正在运行，请关闭后重试"
		return base
	}
	if _, ok := pageauto.PlanFor(client.ID, detection.Version); !ok {
		base.Status = "skipped"
		base.Reason = fmt.Sprintf("当前版本 %s 未登记页面自动化配方（已支持 %s），请按配置引导手动添加",
			versionLabel(detection.Version), strings.Join(pageauto.SupportedVersions(client.ID), " / "))
		return base
	}
	allowed, err := a.allowedModelsForKeyCached(cache, key, endpoint)
	if err != nil {
		base.Status = "skipped"
		base.Reason = err.Error()
		return base
	}
	for _, modelID := range models {
		if !allowed[strings.ToLower(modelID)] {
			base.Status = "skipped"
			base.Reason = fmt.Sprintf("所选模型 %s 对该 Key 不可用", modelID)
			return base
		}
	}
	res, err := pageauto.Configure(a.context(), pageauto.Options{
		ClientID: client.ID,
		Version:  detection.Version,
		ExePath:  detection.ExePath,
		BaseURL:  endpoint.BaseV1,
		APIKey:   key,
		ModelID:  models[0],
		Timeout:  2 * time.Minute,
	})
	if err != nil {
		base.Status = "failed"
		base.Reason = fmt.Sprintf("页面自动化失败：%v", err)
		return base
	}
	note := ""
	if len(models) > 1 {
		note = fmt.Sprintf("；仅添加首选模型 %s，其余 %d 个模型需在 Trae 界面手动添加", models[0], len(models)-1)
	}
	base.Status = "configured"
	base.Reason = fmt.Sprintf("已通过页面自动化添加/更新自定义模型「%s」并完成连通性测试%s", res.DisplayName, note)
	return base
}

func versionLabel(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return "未识别"
	}
	return "v" + version
}

func findClient(id string) (clients.Client, bool) {
	for _, c := range clients.Registry() {
		if strings.EqualFold(c.ID, id) {
			return c, true
		}
	}
	return clients.Client{}, false
}

func (a *App) context() context.Context {
	if a.Ctx != nil {
		return a.Ctx
	}
	return context.Background()
}

func (a *App) upstreamClient(endpoint adapter.Endpoint) (*upstream.Client, error) {
	if !endpoint.Valid() {
		return nil, errors.New("请先设置上游 Base URL")
	}
	return upstream.NewClient(endpoint.BaseV1)
}

// requestModelIDs returns the selected models in selection order, falling back
// to the legacy single ModelID field.
func requestModelIDs(req ConfigureRequest) []string {
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		id := strings.TrimSpace(raw)
		if id == "" {
			return
		}
		key := strings.ToLower(id)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, id)
	}
	for _, id := range req.ModelIDs {
		add(id)
	}
	if len(out) == 0 {
		add(req.ModelID)
	}
	return out
}

// singleModelNote explains that clients whose config contract holds one model
// only receive the preferred (first selected) model.
func singleModelNote(models []string) string {
	if len(models) <= 1 {
		return ""
	}
	return fmt.Sprintf("；仅写入首选模型 %s，其余 %d 个模型需在客户端内切换", models[0], len(models)-1)
}

// allowedModelsForKey revalidates selected models server-side so the desktop
// UI cannot bypass model visibility by sending an arbitrary model ID.
func (a *App) allowedModelsForKey(key string, endpoint adapter.Endpoint) (map[string]bool, error) {
	client, err := a.upstreamClient(endpoint)
	if err != nil {
		return nil, err
	}
	result, err := client.ListModels(a.context(), key)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(result.Models))
	for _, model := range result.Models {
		allowed[strings.ToLower(model)] = true
	}
	return allowed, nil
}

type allowedModelsEntry struct {
	allowed map[string]bool
	err     error
}

// allowedModelsCache keeps the per-batch /models result so configuring several
// clients with the same key performs one upstream request instead of one each.
type allowedModelsCache map[string]allowedModelsEntry

func (a *App) allowedModelsForKeyCached(cache allowedModelsCache, key string, endpoint adapter.Endpoint) (map[string]bool, error) {
	if cache == nil {
		return a.allowedModelsForKey(key, endpoint)
	}
	cacheKey := endpoint.BaseV1 + "\x00" + key
	if entry, ok := cache[cacheKey]; ok {
		return entry.allowed, entry.err
	}
	allowed, err := a.allowedModelsForKey(key, endpoint)
	cache[cacheKey] = allowedModelsEntry{allowed: allowed, err: err}
	return allowed, err
}

// OpenClient starts the detected executable. It is intentionally only offered
// for clients the scanner recognized.
func (a *App) OpenClient(clientID string) error {
	client, ok := findClient(clientID)
	if !ok {
		return errors.New("未知客户端")
	}
	detection := clients.Detect(client, a.Endpoint)
	if detection.ExePath == "" {
		return errors.New("未找到客户端可执行文件")
	}
	return openPath(detection.ExePath)
}

func openPath(path string) error {
	dir := filepath.Dir(path)
	file := filepath.Base(path)
	// On Windows, explorer.exe can start the file with its default association.
	// We only start binaries we detected ourselves.
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return startProcess(dir, file)
}
