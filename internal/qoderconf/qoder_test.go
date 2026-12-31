package qoderconf

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-client-configurator/internal/adapter"
)

var providerIDPattern = regexp.MustCompile(`^qoder-custom-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func testSpec(t *testing.T, model string, maxTokens int) adapter.Spec {
	t.Helper()
	endpoint, err := adapter.ParseEndpoint("https://gateway.example.com/v1")
	require.NoError(t, err)
	return adapter.Spec{
		ModelID:   model,
		APIKey:    "sk-test",
		Endpoint:  endpoint,
		MaxTokens: maxTokens,
	}
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(data, &out))
	return out
}

func TestProviderIDIsStableV4Shaped(t *testing.T) {
	a := ProviderID("https://gateway.example.com")
	b := ProviderID("https://gateway.example.com")
	c := ProviderID("https://other.example.com")
	require.Equal(t, a, b)
	require.NotEqual(t, a, c)
	require.Regexp(t, providerIDPattern, a)
}

func TestInspectStates(t *testing.T) {
	endpoint, err := adapter.ParseEndpoint("https://gateway.example.com/v1")
	require.NoError(t, err)
	dir := t.TempDir()
	path := ConfigPathFromDir(dir)

	state := Inspect(path, endpoint)
	require.Equal(t, adapter.StatusNoConfig, state.Status)

	require.NoError(t, os.WriteFile(path, []byte(`{`), 0600))
	state = Inspect(path, endpoint)
	require.Equal(t, adapter.StatusConfigUnreadable, state.Status)

	require.NoError(t, os.WriteFile(path, []byte(`{"mcpServers":{}}`), 0600))
	state = Inspect(path, endpoint)
	require.Equal(t, adapter.StatusNoConfig, state.Status)

	require.NoError(t, os.WriteFile(path, []byte(`{"providers":{"qoder-custom-abc":{"baseUrl":"https://other.example.net/v1","type":"openai-compatible"}}}`), 0600))
	state = Inspect(path, endpoint)
	require.Equal(t, adapter.StatusNoConfig, state.Status)

	require.NoError(t, os.WriteFile(path, []byte(`{"providers":{"qoder-custom-abc":{"baseUrl":"https://gateway.example.com/v1","type":"openai-compatible"}}}`), 0600))
	state = Inspect(path, endpoint)
	require.Equal(t, adapter.StatusConfigPending, state.Status)
}

func TestApplyManyCreatesProviderAndPreservesOtherSettings(t *testing.T) {
	dir := t.TempDir()
	path := ConfigPathFromDir(dir)
	existing := `{"mcpServers":{"demo":{"command":"demo.exe"}},"providers":{"qoder-custom-11111111-1111-4111-8111-111111111111":{"baseUrl":"https://other.example.net/v1","apiKey":"sk-other","type":"openai-compatible","protocol":"openai","authType":"bearer","model":"m1","models":[{"model":"m1"}]}}}`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	specs := []adapter.Spec{
		testSpec(t, "model-a", 4096),
		testSpec(t, "model-b", 0),
	}
	applied, err := ApplyMany(dir, specs, 3)
	require.NoError(t, err)
	require.Equal(t, path, applied.Path)
	require.Equal(t, "appended", applied.Action)
	require.Equal(t, 0, applied.Updated)
	require.Equal(t, 2, applied.Added)
	require.NotEmpty(t, applied.Backup)

	cfg := readJSON(t, path)
	servers, ok := cfg["mcpServers"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, servers, "demo")

	providers := cfg["providers"].(map[string]any)
	require.Contains(t, providers, "qoder-custom-11111111-1111-4111-8111-111111111111")

	key := ProviderID("https://gateway.example.com")
	require.Regexp(t, providerIDPattern, key)
	entry, ok := providers[key].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "https://gateway.example.com/v1", entry["baseUrl"])
	require.Equal(t, "sk-test", entry["apiKey"])
	require.Equal(t, "openai-compatible", entry["type"])
	require.Equal(t, "openai", entry["protocol"])
	require.Equal(t, "bearer", entry["authType"])
	require.Equal(t, "model-a", entry["model"])

	models := entry["models"].([]any)
	require.Len(t, models, 2)
	first := models[0].(map[string]any)
	require.Equal(t, "model-a", first["model"])
	require.Equal(t, "model-a", first["displayName"])
	require.Equal(t, float64(4096), first["maxOutputTokens"])
	require.Equal(t, float64(defaultContext), first["contextWindow"])
	caps := first["capabilities"].(map[string]any)
	require.Equal(t, false, caps["vision"])
	thinking := caps["thinking"].(map[string]any)
	require.Equal(t, false, thinking["supportsEffort"])
	second := models[1].(map[string]any)
	require.Equal(t, float64(defaultMaxOutput), second["maxOutputTokens"])

	backupData, err := os.ReadFile(applied.Backup)
	require.NoError(t, err)
	require.Contains(t, string(backupData), `"mcpServers"`)
	require.NotContains(t, string(backupData), "model-b")
}

func TestApplyManyUpdatesInPlace(t *testing.T) {
	dir := t.TempDir()
	first, err := ApplyMany(dir, []adapter.Spec{testSpec(t, "model-a", 0)}, 3)
	require.NoError(t, err)
	require.Equal(t, "created", first.Action)
	require.Equal(t, 1, first.Added)

	second, err := ApplyMany(dir, []adapter.Spec{testSpec(t, "model-a", 0), testSpec(t, "model-b", 0)}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", second.Action)
	require.Equal(t, 1, second.Updated)
	require.Equal(t, 1, second.Added)

	cfg := readJSON(t, ConfigPathFromDir(dir))
	providers := cfg["providers"].(map[string]any)
	require.Len(t, providers, 1)
	entry := providers[ProviderID("https://gateway.example.com")].(map[string]any)
	require.Len(t, entry["models"].([]any), 2)

	// A different endpoint creates a second provider and appends.
	otherEndpoint, err := adapter.ParseEndpoint("https://other.example.com/v1")
	require.NoError(t, err)
	otherSpec := adapter.Spec{ModelID: "model-c", APIKey: "sk-other", Endpoint: otherEndpoint}
	third, err := ApplyMany(dir, []adapter.Spec{otherSpec}, 3)
	require.NoError(t, err)
	require.Equal(t, "appended", third.Action)
	cfg = readJSON(t, ConfigPathFromDir(dir))
	require.Len(t, cfg["providers"].(map[string]any), 2)
}

func TestApplyManyRejectsMalformedProviders(t *testing.T) {
	dir := t.TempDir()
	path := ConfigPathFromDir(dir)
	require.NoError(t, os.WriteFile(path, []byte(`{"providers":[]}`), 0600))
	_, err := ApplyMany(dir, []adapter.Spec{testSpec(t, "model-a", 0)}, 3)
	require.ErrorContains(t, err, "providers 字段不是对象")

	require.NoError(t, os.WriteFile(path, []byte(`[]`), 0600))
	_, err = ApplyMany(dir, []adapter.Spec{testSpec(t, "model-a", 0)}, 3)
	require.ErrorContains(t, err, "settings.json 无法解析")
}
