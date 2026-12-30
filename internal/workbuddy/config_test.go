package workbuddy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-client-configurator/internal/adapter"
)

const testEndpointURL = "https://gateway.example.com/v1"

func testEndpoint(t *testing.T) adapter.Endpoint {
	t.Helper()
	ep, err := adapter.ParseEndpoint(testEndpointURL)
	require.NoError(t, err)
	return ep
}

func TestApplyCreatesFileWhenMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")

	result, err := Apply(path, ModelSpec{
		ID:       "test-model",
		Name:     "test-model",
		Endpoint: testEndpointURL,
		APIKey:   "sk-test",
	}, 3)
	require.NoError(t, err)
	require.Equal(t, "created", result.Action)
	require.Empty(t, result.Backup)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `"vendor": "Custom"`)
	require.Contains(t, string(data), `"url": "`+testEndpointURL+`"`)
}

func TestApplyPreservesOtherEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"other","name":"Other","vendor":"OpenAI","url":"https://example.invalid/v1","apiKey":"sk-other","unknown":"keep"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	result, err := Apply(path, ModelSpec{ID: "demo", Name: "Demo", Endpoint: testEndpointURL, APIKey: "sk-test"}, 3)
	require.NoError(t, err)
	require.Equal(t, "appended", result.Action)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `"unknown": "keep"`)
	require.Contains(t, string(data), `"vendor": "OpenAI"`)
	require.Contains(t, string(data), `"vendor": "Custom"`)
}

func TestApplyUpdatesSameModelSameEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"demo","name":"Demo","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-old"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	result, err := Apply(path, ModelSpec{ID: "demo", Name: "Demo", Endpoint: testEndpointURL, APIKey: "sk-new"}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(data), `"apiKey": "sk-new"`)
	require.NotContains(t, string(data), `"apiKey": "sk-old"`)
}

func TestApplyDoesNotOverwriteOtherVendorWithSameID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"same","name":"Same","vendor":"OpenAI","url":"https://example.invalid/v1","apiKey":"sk-other"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	_, err := Apply(path, ModelSpec{ID: "same", Name: "Same", Endpoint: testEndpointURL, APIKey: "sk-test"}, 3)
	require.Error(t, err)
	require.Contains(t, err.Error(), "已属于其他供应商")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, existing, string(data))
}

func TestConfigStatusDoesNotExposeCredential(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	require.NoError(t, os.WriteFile(path, []byte(`[{"id":"demo","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-secret"}]`), 0600))

	status := InspectConfigStatus(path, testEndpoint(t))
	require.Equal(t, "config_pending", string(status.State))
	require.NotContains(t, status.Reason, "sk-secret")
}
func TestApplyManyWritesAllModelsWithSingleBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"other","name":"Other","vendor":"OpenAI","url":"https://example.invalid/v1","apiKey":"sk-other"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	specs := []ModelSpec{
		{ID: "model-a", Name: "model-a", Endpoint: testEndpointURL, APIKey: "sk-test"},
		{ID: "model-b", Name: "model-b", Endpoint: testEndpointURL, APIKey: "sk-test"},
	}
	result, err := ApplyMany(path, specs, 3)
	require.NoError(t, err)
	require.Equal(t, "appended", result.Action)
	require.NotEmpty(t, result.Backup)

	entries, err := loadRawEntries(path)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	require.Equal(t, "model-a", entries[1]["id"])
	require.Equal(t, "model-b", entries[2]["id"])

	matches, err := filepath.Glob(path + ".aicc-backup-*")
	require.NoError(t, err)
	require.Len(t, matches, 1)
}

func TestApplyManyConflictLeavesFileUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"conflict","name":"Conflict","vendor":"OpenAI","url":"https://example.invalid/v1","apiKey":"sk-other"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	specs := []ModelSpec{
		{ID: "model-a", Name: "model-a", Endpoint: testEndpointURL, APIKey: "sk-test"},
		{ID: "conflict", Name: "Conflict", Endpoint: testEndpointURL, APIKey: "sk-test"},
	}
	_, err := ApplyMany(path, specs, 3)
	require.ErrorContains(t, err, "已属于其他供应商")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, existing, string(data))
}

func TestApplyUpdatePreservesUserFieldsAndHonorsMaxTokens(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"demo","name":"Old","vendor":"Custom","url":"https://gateway.example.com/v1/","apiKey":"sk-old","supportsImages":true,"supportsReasoning":true,"maxInputTokens":64000,"maxOutputTokens":4096}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	result, err := Apply(path, ModelSpec{ID: "demo", Name: "New", Endpoint: testEndpointURL, APIKey: "sk-new", MaxTokens: 2048}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)

	entries, err := loadRawEntries(path)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	entry := entries[0]
	require.Equal(t, "New", entry["name"])
	require.Equal(t, "sk-new", entry["apiKey"])
	require.Equal(t, "2048", fmt.Sprint(entry["maxOutputTokens"]))
	require.Equal(t, true, entry["supportsImages"])
	require.Equal(t, true, entry["supportsReasoning"])
	require.Equal(t, "64000", fmt.Sprint(entry["maxInputTokens"]))
}

func intPtr(v int) *int { return &v }

func readEntriesStandard(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var entries []map[string]any
	require.NoError(t, json.Unmarshal(data, &entries))
	return entries
}

func TestApplyWithAdvancedOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	opts := &Options{
		SupportsToolCall:   true,
		SupportsImages:     true,
		SupportsReasoning:  true,
		OnlyReasoning:      true,
		CanDisableThinking: false,
		UseCustomProtocol:  true,
		UseResponsesAPI:    true,
		DefaultEffort:      "high",
		SupportedEfforts:   []string{"max", "low", "high"},
		MaxInputTokens:     intPtr(200000),
		MaxOutputTokens:    intPtr(32768),
	}
	result, err := Apply(path, ModelSpec{ID: "demo", Name: "Demo", Endpoint: testEndpointURL, APIKey: "sk-test", Options: opts}, 3)
	require.NoError(t, err)
	require.Equal(t, "created", result.Action)

	entries := readEntriesStandard(t, path)
	require.Len(t, entries, 1)
	entry := entries[0]
	require.Equal(t, true, entry["supportsToolCall"])
	require.Equal(t, true, entry["supportsImages"])
	require.Equal(t, true, entry["supportsReasoning"])
	require.Equal(t, true, entry["onlyReasoning"])
	require.Equal(t, true, entry["useCustomProtocol"])
	require.Equal(t, "openai-responses", entry["api"])
	require.Equal(t, float64(200000), entry["maxInputTokens"])
	require.Equal(t, float64(32768), entry["maxOutputTokens"])
	reasoning, ok := entry["reasoning"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "high", reasoning["defaultEffort"])
	require.Equal(t, []any{"low", "high", "max"}, reasoning["supportedEfforts"])
	require.Equal(t, false, reasoning["canDisableThinking"])
}

func TestApplyOptionsOverwritesControlledFieldsAndClearsStale(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"demo","name":"Demo","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-old","supportsToolCall":true,"supportsImages":true,"supportsReasoning":true,"onlyReasoning":true,"reasoning":{"defaultEffort":"high","supportedEfforts":["high"],"canDisableThinking":false},"useCustomProtocol":true,"api":"openai-responses","maxInputTokens":123,"maxOutputTokens":456,"temperature":0.7,"custom":"keep"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	opts := &Options{
		SupportsToolCall:   true,
		SupportsImages:     false,
		SupportsReasoning:  false,
		OnlyReasoning:      true,
		CanDisableThinking: false,
		UseCustomProtocol:  false,
		UseResponsesAPI:    false,
		DefaultEffort:      "max",
		SupportedEfforts:   []string{"max"},
	}
	result, err := Apply(path, ModelSpec{ID: "demo", Name: "Renamed", Endpoint: testEndpointURL, APIKey: "sk-new", Options: opts}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)

	entries := readEntriesStandard(t, path)
	entry := entries[0]
	require.Equal(t, "Renamed", entry["name"])
	require.Equal(t, "sk-new", entry["apiKey"])
	require.Equal(t, false, entry["supportsImages"])
	require.Equal(t, false, entry["supportsReasoning"])
	require.Equal(t, false, entry["useCustomProtocol"])
	_, hasOnly := entry["onlyReasoning"]
	_, hasReasoning := entry["reasoning"]
	_, hasAPI := entry["api"]
	_, hasInput := entry["maxInputTokens"]
	_, hasOutput := entry["maxOutputTokens"]
	require.False(t, hasOnly)
	require.False(t, hasReasoning)
	require.False(t, hasAPI)
	require.False(t, hasInput)
	require.False(t, hasOutput)
	require.Equal(t, 0.7, entry["temperature"])
	require.Equal(t, "keep", entry["custom"])
}

func TestApplyOptionsValidationLeavesFileUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"demo","name":"Demo","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-old"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	_, err := Apply(path, ModelSpec{ID: "demo", Name: "Demo", Endpoint: testEndpointURL, APIKey: "sk-new", Options: &Options{DefaultEffort: "extreme"}}, 3)
	require.ErrorContains(t, err, "不支持的默认思考强度")
	_, err = Apply(path, ModelSpec{ID: "demo", Name: "Demo", Endpoint: testEndpointURL, APIKey: "sk-new", Options: &Options{MaxInputTokens: intPtr(0)}}, 3)
	require.ErrorContains(t, err, "输入 token 上限")
	_, err = Apply(path, ModelSpec{ID: "demo", Name: "Demo", Endpoint: testEndpointURL, APIKey: "sk-new", Options: &Options{SupportedEfforts: []string{"ultra"}}}, 3)
	require.ErrorContains(t, err, "不支持的思考强度")
	data, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.Equal(t, existing, string(data))
}

func TestApplyManyPerModelOptionsIndependent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	specs := []ModelSpec{
		{
			ID: "model-a", Name: "model-a", Endpoint: testEndpointURL, APIKey: "sk-test",
			Options: &Options{
				SupportsToolCall: true, SupportsImages: true, SupportsReasoning: true,
				DefaultEffort: "high", SupportedEfforts: []string{"low", "high"},
				MaxInputTokens: intPtr(65536), MaxOutputTokens: intPtr(16384),
			},
		},
		{ID: "model-b", Name: "model-b", Endpoint: testEndpointURL, APIKey: "sk-test"},
	}
	_, err := ApplyMany(path, specs, 3)
	require.NoError(t, err)
	entries := readEntriesStandard(t, path)
	require.Len(t, entries, 2)
	a := entries[0]
	b := entries[1]
	require.Equal(t, true, a["supportsImages"])
	require.Equal(t, true, a["supportsReasoning"])
	require.Equal(t, "high", a["reasoning"].(map[string]any)["defaultEffort"])
	require.Equal(t, float64(65536), a["maxInputTokens"])
	require.Equal(t, false, b["supportsImages"])
	require.Equal(t, false, b["supportsReasoning"])
	require.Equal(t, float64(128000), b["maxInputTokens"])
	require.Equal(t, float64(8192), b["maxOutputTokens"])
	_, hasBReasoning := b["reasoning"]
	require.False(t, hasBReasoning)
}

func TestApplyMatchesManualEntryByNormalizedNameSameEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"manual-1","name":"GPT 6.3 Astra","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-old","temperature":0.3}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	result, err := Apply(path, ModelSpec{ID: "gpt-6.3-astra", Name: "gpt-6.3-astra", Endpoint: testEndpointURL, APIKey: "sk-new"}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)
	require.Equal(t, 1, result.Updated)
	require.Equal(t, 0, result.Added)

	entries, err := loadRawEntries(path)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "gpt-6.3-astra", entries[0]["id"])
	require.Equal(t, "sk-new", entries[0]["apiKey"])
	require.Equal(t, "0.3", fmt.Sprint(entries[0]["temperature"]))
}

func TestApplyRewritesSameModelOnOlderCustomEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"GPT-6.3-Astra","name":"GPT-6.3-Astra","vendor":"Custom","url":"https://old-gateway.example.com/v1","apiKey":"sk-old"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	result, err := Apply(path, ModelSpec{ID: "gpt-6.3-astra", Name: "gpt-6.3-astra", Endpoint: testEndpointURL, APIKey: "sk-new"}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)
	entries := readEntriesStandard(t, path)
	require.Len(t, entries, 1)
	require.Equal(t, testEndpointURL, entries[0]["url"])
	require.Equal(t, "sk-new", entries[0]["apiKey"])
}

func TestApplyDeduplicatesExistingEntriesForSameModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[
		{"id":"gpt-6.3-astra","name":"GPT 6.3 Astra","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-first"},
		{"id":"GPT-6.3-Astra","name":"GPT 6.3 Astra","vendor":"Custom","url":"https://old.example.com/v1","apiKey":"sk-dup"},
		{"id":"other","name":"Other","vendor":"OpenAI","url":"https://example.invalid/v1","apiKey":"sk-other"}
	]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	result, err := Apply(path, ModelSpec{ID: "gpt-6.3-astra", Name: "gpt-6.3-astra", Endpoint: testEndpointURL, APIKey: "sk-new"}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)
	entries := readEntriesStandard(t, path)
	require.Len(t, entries, 2)
	require.Equal(t, "gpt-6.3-astra", entries[0]["id"])
	require.Equal(t, "sk-new", entries[0]["apiKey"])
	require.Equal(t, "other", entries[1]["id"])
}

func TestListConfiguredFiltersEndpointAndParsesOptions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[
		{"id":"gpt-6.3-astra","name":"gpt-6.3-astra","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-secret","supportsToolCall":true,"supportsImages":false,"supportsReasoning":true,"useCustomProtocol":false,"maxInputTokens":128000,"maxOutputTokens":8192,"reasoning":{"supportedEfforts":["low","medium","high","xhigh","max"]}},
		{"id":"manual-1","name":"GPT 6.2 Astra","vendor":"Custom","url":"https://gateway.example.com/v1/","apiKey":"sk-secret","supportsToolCall":true,"supportsReasoning":true,"reasoning":{"defaultEffort":"high","supportedEfforts":["high","low"],"canDisableThinking":false},"api":"openai-responses"},
		{"id":"other-endpoint","name":"Other","vendor":"Custom","url":"https://other.example.com/v1","apiKey":"sk-secret"},
		{"id":"builtin","name":"Builtin","vendor":"OpenAI","url":"https://gateway.example.com/v1","apiKey":"sk-secret"},
		{"id":"dup","name":"gpt-6.3-astra","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-secret"}
	]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	models, err := ListConfigured(path, testEndpoint(t))
	require.NoError(t, err)
	require.Len(t, models, 2)
	require.Equal(t, "gpt-6.3-astra", models[0].ID)
	require.NotNil(t, models[0].Options)
	require.True(t, models[0].Options.SupportsToolCall)
	require.False(t, models[0].Options.SupportsImages)
	require.True(t, models[0].Options.SupportsReasoning)
	require.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, models[0].Options.SupportedEfforts)
	require.Equal(t, "", models[0].Options.DefaultEffort)
	require.Equal(t, 128000, *models[0].Options.MaxInputTokens)
	require.Equal(t, 8192, *models[0].Options.MaxOutputTokens)

	require.Equal(t, "manual-1", models[1].ID)
	require.Equal(t, "GPT 6.2 Astra", models[1].Name)
	require.NotNil(t, models[1].Options)
	require.True(t, models[1].Options.UseResponsesAPI)
	require.Equal(t, "high", models[1].Options.DefaultEffort)
	require.Equal(t, []string{"low", "high"}, models[1].Options.SupportedEfforts)
	require.False(t, models[1].Options.CanDisableThinking)
	require.Nil(t, models[1].Options.MaxInputTokens)
}

func TestListConfiguredMissingFileReturnsEmpty(t *testing.T) {
	models, err := ListConfigured(filepath.Join(t.TempDir(), "models.json"), testEndpoint(t))
	require.NoError(t, err)
	require.Empty(t, models)
}

func TestListConfiguredOptionsRoundTripKeepsEntryFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	existing := `[{"id":"gpt-6.3-astra","name":"gpt-6.3-astra","vendor":"Custom","url":"https://gateway.example.com/v1","apiKey":"sk-old","supportsToolCall":true,"supportsImages":false,"supportsReasoning":true,"useCustomProtocol":false,"maxInputTokens":128000,"maxOutputTokens":8192,"reasoning":{"supportedEfforts":["low","medium","high","xhigh","max"]},"custom":"keep"}]`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	configured, err := ListConfigured(path, testEndpoint(t))
	require.NoError(t, err)
	require.Len(t, configured, 1)
	entryBefore, err := loadRawEntries(path)
	require.NoError(t, err)

	result, err := Apply(path, ModelSpec{
		ID:       configured[0].ID,
		Name:     configured[0].Name,
		Endpoint: testEndpointURL,
		APIKey:   "sk-new",
		Options:  configured[0].Options,
	}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", result.Action)

	entries, err := loadRawEntries(path)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "sk-new", entries[0]["apiKey"])
	before := entryBefore[0]
	after := entries[0]
	for _, key := range []string{
		"id", "name", "vendor", "url", "supportsToolCall", "supportsImages",
		"supportsReasoning", "useCustomProtocol", "maxInputTokens", "maxOutputTokens",
		"reasoning", "custom",
	} {
		require.Equal(t, before[key], after[key], key)
	}
}
