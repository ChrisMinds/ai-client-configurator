package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/clients"
	"ai-client-configurator/internal/settings"
	"ai-client-configurator/internal/workbuddy"
)

func mockModelsServer(t *testing.T, models ...string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		items := make([]map[string]string, 0, len(models))
		for _, id := range models {
			items = append(items, map[string]string{"id": id, "object": "model"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": items})
	}))
	t.Cleanup(server.Close)
	return server
}

func isolateAppConfig(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	appData := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	return home, appData
}

func fakeExecutable(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte("MZ"), 0600))
	return path
}

func TestConfigureSingleModelContractClientsWriteDefaultOnly(t *testing.T) {
	home, _ := isolateAppConfig(t)
	server := mockModelsServer(t, "model-a", "model-b")
	overrides := map[string]string{
		"claude-code": fakeExecutable(t, "claude.exe"),
		"aider":       fakeExecutable(t, "aider.exe"),
	}
	clients.SetPathOverrides(overrides)
	t.Cleanup(func() { clients.SetPathOverrides(nil) })

	a := &App{}
	resp := a.Configure([]ConfigureRequest{
		{
			ClientID: "claude-code",
			ModelIDs: []string{"model-a", "model-b"},
			APIKey:   "sk-test",
			BaseURL:  server.URL + "/v1",
		},
		{
			ClientID: "aider",
			ModelIDs: []string{"model-a", "model-b"},
			APIKey:   "sk-test",
			BaseURL:  server.URL + "/v1",
		},
	})
	require.Len(t, resp.Results, 2)
	for _, result := range resp.Results {
		require.Equal(t, "configured", result.Status, result.ClientID+": "+result.Reason)
		require.Contains(t, result.Reason, "仅写入首选模型 model-a")
	}

	claudeData, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	require.NoError(t, err)
	require.Contains(t, string(claudeData), `"ANTHROPIC_MODEL": "model-a"`)
	require.NotContains(t, string(claudeData), "model-b")

	aiderData, err := os.ReadFile(filepath.Join(home, ".aider.conf.yml"))
	require.NoError(t, err)
	require.Contains(t, string(aiderData), "model: openai/model-a")
	require.NotContains(t, string(aiderData), "model-b")
}

func TestConfigureContinueMaxOutputTokens(t *testing.T) {
	home, _ := isolateAppConfig(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".continue"), 0700))
	server := mockModelsServer(t, "model-a")

	a := &App{}
	resp := a.Configure([]ConfigureRequest{{
		ClientID:        "continue",
		ModelID:         "model-a",
		APIKey:          "sk-test",
		BaseURL:         server.URL + "/v1",
		MaxOutputTokens: 16,
	}})
	require.Equal(t, "configured", resp.Results[0].Status, resp.Results[0].Reason)
	data, err := os.ReadFile(filepath.Join(home, ".continue", "config.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(data), "maxTokens: 16")
}

func TestListBackupsAndRestoreBackup(t *testing.T) {
	home, _ := isolateAppConfig(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".continue"), 0700))
	server := mockModelsServer(t, "model-a", "model-b")

	a := &App{}
	resp := a.Configure([]ConfigureRequest{
		{ClientID: "continue", ModelID: "model-a", APIKey: "sk-test", BaseURL: server.URL + "/v1"},
		{ClientID: "continue", ModelID: "model-b", APIKey: "sk-test", BaseURL: server.URL + "/v1"},
	})
	for _, result := range resp.Results {
		require.Equal(t, "configured", result.Status, result.Reason)
	}

	groups, err := a.ListBackups()
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, "continue", groups[0].ClientID)
	require.Equal(t, filepath.Join(home, ".continue", "config.yaml"), groups[0].ConfigPath)
	require.Len(t, groups[0].Backups, 1)
	backupName := groups[0].Backups[0].Name
	require.NotEmpty(t, groups[0].Backups[0].Time)
	require.NotZero(t, groups[0].Backups[0].Timestamp)

	configPath := filepath.Join(home, ".continue", "config.yaml")
	before, err := os.ReadFile(configPath)
	require.NoError(t, err)
	require.Contains(t, string(before), "model: model-b")

	res, err := a.RestoreBackup("continue", backupName)
	require.NoError(t, err)
	require.Equal(t, backupName, res.RestoredFrom)
	require.NotEmpty(t, res.CurrentBackup)
	require.Contains(t, res.Message, "Continue")
	restored, err := os.ReadFile(configPath)
	require.NoError(t, err)
	require.Contains(t, string(restored), "model: model-a")
	require.NotContains(t, string(restored), "model-b")

	groups, err = a.ListBackups()
	require.NoError(t, err)
	require.Len(t, groups[0].Backups, 2)

	undo, err := a.RestoreBackup("continue", res.CurrentBackup)
	require.NoError(t, err)
	require.NotEmpty(t, undo.CurrentBackup)
	undone, err := os.ReadFile(configPath)
	require.NoError(t, err)
	require.Equal(t, string(before), string(undone))

	_, err = a.RestoreBackup("continue", "../config.yaml")
	require.ErrorContains(t, err, "备份文件名无效")
	_, err = a.RestoreBackup("no-such-client", backupName)
	require.ErrorContains(t, err, "未知客户端")
}

func TestConfigureContinueWritesAllSelectedModels(t *testing.T) {
	home, _ := isolateAppConfig(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".continue"), 0700))
	server := mockModelsServer(t, "model-a", "model-b")

	a := &App{}
	resp := a.Configure([]ConfigureRequest{{
		ClientID: "continue",
		ModelIDs: []string{"model-a", "model-b"},
		APIKey:   "sk-test",
		BaseURL:  server.URL + "/v1",
	}})
	require.Len(t, resp.Results, 1)
	result := resp.Results[0]
	require.Equal(t, "configured", result.Status, result.Reason)
	require.Contains(t, result.Reason, "已写入 2 个模型")
	require.NotContains(t, result.Reason, "sk-test")

	data, err := os.ReadFile(filepath.Join(home, ".continue", "config.yaml"))
	require.NoError(t, err)
	text := string(data)
	require.Contains(t, text, "model: model-a")
	require.Contains(t, text, "model: model-b")
	require.True(t, strings.Contains(text, "- chat"))
}

func TestConfigureClaudeDesktopWritesThirdPartyInferenceConfig(t *testing.T) {
	_, _ = isolateAppConfig(t)
	localAppData := os.Getenv("LOCALAPPDATA")
	server := mockModelsServer(t, "claude-opus-5-6", "claude-opus-5-5")
	clients.SetPathOverrides(map[string]string{
		"claude-desktop": fakeExecutable(t, "Claude.exe"),
	})
	t.Cleanup(func() { clients.SetPathOverrides(nil) })

	a := &App{}
	resp := a.Configure([]ConfigureRequest{{
		ClientID: "claude-desktop",
		ModelIDs: []string{"claude-opus-5-6", "claude-opus-5-5"},
		APIKey:   "sk-test",
		BaseURL:  server.URL + "/v1",
	}})
	require.Len(t, resp.Results, 1)
	result := resp.Results[0]
	require.Equal(t, "configured", result.Status, result.Reason)
	require.Contains(t, result.Reason, "2 个模型")
	require.NotContains(t, result.Reason, "sk-test")

	libDir := filepath.Join(localAppData, "Claude-3p", "configLibrary")
	metaData, err := os.ReadFile(filepath.Join(libDir, "_meta.json"))
	require.NoError(t, err)
	var meta map[string]any
	require.NoError(t, json.Unmarshal(metaData, &meta))
	appliedID, _ := meta["appliedId"].(string)
	require.NotEmpty(t, appliedID)
	cfgPath := filepath.Join(libDir, appliedID+".json")
	cfgData, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	text := string(cfgData)
	require.Contains(t, text, `"inferenceProvider": "gateway"`)
	require.Contains(t, text, `"inferenceGatewayBaseUrl": "`+server.URL+`"`)
	require.Contains(t, text, `"claude-opus-5-6"`)
	require.Contains(t, text, `"claude-opus-5-5"`)

	// A second run updates in place and creates a backup that can be restored.
	resp = a.Configure([]ConfigureRequest{{
		ClientID: "claude-desktop",
		ModelIDs: []string{"claude-opus-5-6"},
		APIKey:   "sk-test",
		BaseURL:  server.URL + "/v1",
	}})
	require.Equal(t, "configured", resp.Results[0].Status, resp.Results[0].Reason)
	require.Equal(t, "updated", resp.Results[0].Action)
	require.NotEmpty(t, resp.Results[0].Backup)

	groups, err := a.ListBackups()
	require.NoError(t, err)
	var desktopGroupFound bool
	var backupName string
	for _, group := range groups {
		if group.ClientID != "claude-desktop" {
			continue
		}
		desktopGroupFound = true
		require.Equal(t, cfgPath, group.ConfigPath)
		require.NotEmpty(t, group.Backups)
		backupName = group.Backups[0].Name
	}
	require.True(t, desktopGroupFound)

	restored, err := a.RestoreBackup("claude-desktop", backupName)
	require.NoError(t, err)
	require.Equal(t, backupName, restored.RestoredFrom)
	require.Contains(t, restored.Message, "Claude Desktop")
	afterRestore, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	require.Contains(t, string(afterRestore), `"claude-opus-5-5"`)
}

func TestAllowedExternalHost(t *testing.T) {
	require.True(t, allowedExternalHost("gitee.com"))
	require.True(t, allowedExternalHost("api.gitee.com"))
	require.True(t, allowedExternalHost("docs.qoder.com"))
	require.True(t, allowedExternalHost("docs.trae.ai"))
	require.True(t, allowedExternalHost("docs.trae.cn"))
	require.True(t, allowedExternalHost("DOCS.CONTINUE.DEV"))
	require.True(t, allowedExternalHost("claude.com"))
	require.False(t, allowedExternalHost("example.com"))
	require.False(t, allowedExternalHost("evilgitee.com"))
	require.False(t, allowedExternalHost("docs.qoder.com.evil.com"))
}

func TestConfigureQoderWritesCustomProvider(t *testing.T) {
	home, _ := isolateAppConfig(t)
	qoderDir := filepath.Join(home, ".qoder")
	require.NoError(t, os.MkdirAll(qoderDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(qoderDir, "settings.json"), []byte(`{"mcpServers":{"demo":{"command":"demo.exe"}}}`), 0600))
	server := mockModelsServer(t, "model-a", "model-b")
	clients.SetPathOverrides(map[string]string{
		"qoder":    fakeExecutable(t, "Qoder.exe"),
		"qoder-cn": fakeExecutable(t, "Qoder CN.exe"),
	})
	t.Cleanup(func() { clients.SetPathOverrides(nil) })

	a := &App{}
	resp := a.Configure([]ConfigureRequest{
		{ClientID: "qoder", ModelIDs: []string{"model-a", "model-b"}, APIKey: "sk-test", BaseURL: server.URL + "/v1"},
		{ClientID: "qoder-cn", ModelIDs: []string{"model-a"}, APIKey: "sk-test2", BaseURL: server.URL + "/v1"},
	})
	require.Len(t, resp.Results, 2)
	for _, result := range resp.Results {
		require.Equal(t, "configured", result.Status, result.ClientID+": "+result.Reason)
		require.NotContains(t, result.Reason, "sk-test")
		require.NotContains(t, result.Reason, "sk-test2")
	}
	require.Contains(t, resp.Results[0].Reason, "已写入 2 个模型")
	require.Contains(t, resp.Results[0].Reason, "重启 Qoder")

	data, err := os.ReadFile(filepath.Join(qoderDir, "settings.json"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, json.Unmarshal(data, &cfg))
	require.Contains(t, cfg, "mcpServers")
	providers := cfg["providers"].(map[string]any)
	require.Len(t, providers, 1)
	for key, raw := range providers {
		require.Regexp(t, `^qoder-custom-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, key)
		entry := raw.(map[string]any)
		require.Equal(t, server.URL+"/v1", entry["baseUrl"])
		require.Equal(t, "sk-test", entry["apiKey"])
		require.Equal(t, "openai-compatible", entry["type"])
		require.Equal(t, "model-a", entry["model"])
		require.Len(t, entry["models"].([]any), 2)
	}

	cnData, err := os.ReadFile(filepath.Join(home, ".qoder-cn", "settings.json"))
	require.NoError(t, err)
	require.Contains(t, string(cnData), `"qoder-custom-`)
	require.Contains(t, string(cnData), "sk-test2")
}

func TestConfigureCachesModelListPerKeyBatch(t *testing.T) {
	home, _ := isolateAppConfig(t)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".continue"), 0700))
	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]string{{"id": "model-a", "object": "model"}},
		})
	}))
	defer server.Close()

	clients.SetPathOverrides(map[string]string{"claude-code": fakeExecutable(t, "claude.exe")})
	t.Cleanup(func() { clients.SetPathOverrides(nil) })

	a := &App{}
	resp := a.Configure([]ConfigureRequest{
		{ClientID: "claude-code", ModelID: "model-a", APIKey: "sk-test", BaseURL: server.URL + "/v1"},
		{ClientID: "continue", ModelID: "model-a", APIKey: "sk-test", BaseURL: server.URL + "/v1"},
	})
	require.Len(t, resp.Results, 2)
	for _, result := range resp.Results {
		require.Equal(t, "configured", result.Status, result.ClientID+": "+result.Reason)
	}
	require.Equal(t, int32(1), atomic.LoadInt32(&hits))
}

func TestBuildWorkBuddySpecsMapsOptionsPerModel(t *testing.T) {
	optsA := &workbuddy.Options{SupportsImages: true, UseResponsesAPI: true}
	optsC := &workbuddy.Options{SupportsReasoning: true}
	specs := buildWorkBuddySpecs(
		[]string{"Model-A", "model-b", "MODEL-C"},
		"https://gateway.example.com/v1",
		"sk-test",
		4096,
		map[string]*workbuddy.Options{"model-a": optsA, "model-c": optsC},
	)
	require.Len(t, specs, 3)
	require.Equal(t, optsA, specs[0].Options)
	require.Nil(t, specs[1].Options)
	require.Equal(t, optsC, specs[2].Options)
	require.Equal(t, 4096, specs[0].MaxTokens)
}

func TestModelWriteSummary(t *testing.T) {
	require.Equal(t, "已写入 2 个模型", modelWriteSummary(2, 0))
	require.Equal(t, "已更新 1 个模型", modelWriteSummary(0, 1))
	require.Equal(t, "已更新 1 个、新增 2 个模型", modelWriteSummary(2, 1))
}

func TestWorkBuddyConfiguredModelsReturnsNonSecretEntries(t *testing.T) {
	home, _ := isolateAppConfig(t)
	dir := filepath.Join(home, ".workbuddy")
	require.NoError(t, os.MkdirAll(dir, 0700))
	existing := `[{"id":"gpt-6.3-astra","name":"gpt-6.3-astra","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-secret","supportsToolCall":true,"supportsReasoning":true,"reasoning":{"supportedEfforts":["low","high"]}}]`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "models.json"), []byte(existing), 0600))

	endpoint, err := adapter.ParseEndpoint("https://gateway.example.com/v1")
	require.NoError(t, err)
	a := &App{Endpoint: endpoint}
	models, err := a.WorkBuddyConfiguredModels()
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.Equal(t, "gpt-6.3-astra", models[0].ID)
	require.NotNil(t, models[0].Options)
	require.True(t, models[0].Options.SupportsReasoning)
	require.Equal(t, []string{"low", "high"}, models[0].Options.SupportedEfforts)
}

func TestListModelsSortsBySavedPreference(t *testing.T) {
	_, _ = isolateAppConfig(t)
	server := mockModelsServer(t, "gpt-10", "claude-sonnet-4-6", "gpt-4", "claude-opus-4-6", "gpt-5")
	endpoint, err := adapter.ParseEndpoint(server.URL + "/v1")
	require.NoError(t, err)
	a := &App{Endpoint: endpoint}

	result, err := a.ListModels("sk-test")
	require.NoError(t, err)
	require.Equal(t, []string{"claude-opus-4-6", "claude-sonnet-4-6", "gpt-4", "gpt-5", "gpt-10"}, result.Models)

	_, err = a.SetModelSortMode("name_desc")
	require.NoError(t, err)
	result, err = a.ListModels("sk-test")
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-10", "gpt-5", "gpt-4", "claude-sonnet-4-6", "claude-opus-4-6"}, result.Models)

	_, err = a.SetModelSortMode("family")
	require.NoError(t, err)
	result, err = a.ListModels("sk-test")
	require.NoError(t, err)
	require.Equal(t, []string{"claude-opus-4-6", "claude-sonnet-4-6", "gpt-4", "gpt-5", "gpt-10"}, result.Models)
}

func TestModelSortModePersistsAndValidates(t *testing.T) {
	_, _ = isolateAppConfig(t)
	a := &App{}
	require.Equal(t, "name_asc", a.ModelSortMode())

	mode, err := a.SetModelSortMode("bogus")
	require.NoError(t, err)
	require.Equal(t, "name_asc", mode)
	require.Equal(t, "name_asc", settings.Load().ModelSort)

	mode, err = a.SetModelSortMode("family")
	require.NoError(t, err)
	require.Equal(t, "family", mode)
	require.Equal(t, "family", settings.Load().ModelSort)

	require.Equal(t, []string{"claude-opus-4-6", "claude-sonnet-4-6", "gpt-4o-mini", "gpt-5"}, a.ResortModels([]string{"gpt-5", "claude-sonnet-4-6", "gpt-4o-mini", "claude-opus-4-6"}))
}
