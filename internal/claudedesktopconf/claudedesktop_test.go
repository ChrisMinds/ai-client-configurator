package claudedesktopconf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"ai-client-configurator/internal/adapter"
)

func testEndpoint(t *testing.T) adapter.Endpoint {
	t.Helper()
	ep, err := adapter.ParseEndpoint("https://gateway.example.com/v1")
	require.NoError(t, err)
	return ep
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var obj map[string]any
	require.NoError(t, json.Unmarshal(data, &obj))
	return obj
}

func TestInspectMissingAndMalformed(t *testing.T) {
	dir := t.TempDir()
	res := Inspect(dir, testEndpoint(t))
	require.Equal(t, adapter.StatusNoConfig, res.Status)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte("{"), 0600))
	res = Inspect(dir, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)

	id := "11111111-1111-4111-8111-111111111111"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte(`{"appliedId":"`+id+`","entries":[{"id":"`+id+`","name":"Default"}]}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, id+".json"), []byte("{"), 0600))
	res = Inspect(dir, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)
}

func TestApplyCreatesLibraryEntryWithAllModels(t *testing.T) {
	dir := t.TempDir()
	ep := testEndpoint(t)
	res, err := ApplyMany(dir, []adapter.Spec{
		{ModelID: "claude-opus-5-6", APIKey: "sk-test", Endpoint: ep},
		{ModelID: "claude-opus-5-5", APIKey: "sk-test", Endpoint: ep},
	}, 3)
	require.NoError(t, err)
	require.Equal(t, "created", res.Action)
	require.Equal(t, filepath.Join(dir, filepath.Base(res.Path)), res.Path)
	require.FileExists(t, res.Path)

	meta := readJSON(t, filepath.Join(dir, "_meta.json"))
	appliedID, _ := meta["appliedId"].(string)
	require.Regexp(t, uuidPattern, appliedID)
	require.Equal(t, appliedID+".json", filepath.Base(res.Path))
	entries, _ := meta["entries"].([]any)
	require.Len(t, entries, 1)
	entry, _ := entries[0].(map[string]any)
	require.Equal(t, appliedID, entry["id"])

	cfg := readJSON(t, res.Path)
	require.Equal(t, "gateway", cfg["inferenceProvider"])
	require.Equal(t, "static", cfg["inferenceCredentialKind"])
	require.Equal(t, "https://gateway.example.com", cfg["inferenceGatewayBaseUrl"])
	require.Equal(t, "sk-test", cfg["inferenceGatewayApiKey"])
	require.Equal(t, "x-api-key", cfg["inferenceGatewayAuthScheme"])
	models, _ := cfg["inferenceModels"].([]any)
	require.Len(t, models, 2)
	first, _ := models[0].(map[string]any)
	second, _ := models[1].(map[string]any)
	require.Equal(t, "claude-opus-5-6", first["name"])
	require.Equal(t, "opus", first["anthropicFamilyTier"])
	require.Equal(t, "claude-opus-5-5", second["name"])
	require.Equal(t, "opus", second["anthropicFamilyTier"])
}

func TestApplyUpdatesAppliedEntryPreservingUnrelatedFields(t *testing.T) {
	dir := t.TempDir()
	id := "22222222-2222-4222-8222-222222222222"
	meta := `{"appliedId":"` + id + `","entries":[{"id":"` + id + `","name":"My Setup"}],"extra":"keep"}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte(meta), 0600))
	existing := `{"theme":"dark","inferenceProvider":"gateway","inferenceGatewayBaseUrl":"https://gateway.example.com","inferenceGatewayApiKey":"sk-old","inferenceModels":["old"]}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, id+".json"), []byte(existing), 0600))

	res, err := Apply(dir, adapter.Spec{ModelID: "claude-sonnet-5-6", APIKey: "sk-new", Endpoint: testEndpoint(t)}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	require.NotEmpty(t, res.Backup)
	require.FileExists(t, res.Backup)

	cfg := readJSON(t, res.Path)
	require.Equal(t, "dark", cfg["theme"])
	require.Equal(t, "sk-new", cfg["inferenceGatewayApiKey"])
	require.Equal(t, "https://gateway.example.com", cfg["inferenceGatewayBaseUrl"])
	models, _ := cfg["inferenceModels"].([]any)
	require.Len(t, models, 1)
	require.Equal(t, "claude-sonnet-5-6", models[0].(map[string]any)["name"])
	require.Equal(t, "sonnet", models[0].(map[string]any)["anthropicFamilyTier"])

	afterMeta := readJSON(t, filepath.Join(dir, "_meta.json"))
	require.Equal(t, id, afterMeta["appliedId"])
	require.Equal(t, "keep", afterMeta["extra"])
	metaEntries, _ := afterMeta["entries"].([]any)
	require.Equal(t, "My Setup", metaEntries[0].(map[string]any)["name"])
}

func TestApplyRefusesOtherProviderAndEndpoint(t *testing.T) {
	cases := map[string]struct {
		existing string
		wantErr  string
	}{
		"other provider": {
			existing: `{"inferenceProvider":"bedrock"}`,
			wantErr:  "其他推理提供方",
		},
		"other endpoint": {
			existing: `{"inferenceProvider":"gateway","inferenceGatewayBaseUrl":"https://other.example.net"}`,
			wantErr:  "inferenceGatewayBaseUrl=https://other.example.net",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			id := "33333333-3333-4333-8333-333333333333"
			require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte(`{"appliedId":"`+id+`","entries":[]}`), 0600))
			cfgPath := filepath.Join(dir, id+".json")
			require.NoError(t, os.WriteFile(cfgPath, []byte(tc.existing), 0600))

			_, err := Apply(dir, adapter.Spec{ModelID: "claude-opus-5-6", APIKey: "sk-test", Endpoint: testEndpoint(t)}, 3)
			require.ErrorContains(t, err, tc.wantErr)
			data, readErr := os.ReadFile(cfgPath)
			require.NoError(t, readErr)
			require.Equal(t, tc.existing, string(data))
		})
	}
}

func TestInspectRecognizesConfiguredEndpoint(t *testing.T) {
	dir := t.TempDir()
	id := "44444444-4444-4444-8444-444444444444"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte(`{"appliedId":"`+id+`","entries":[]}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, id+".json"), []byte(`{"inferenceProvider":"gateway","inferenceGatewayBaseUrl":"https://gateway.example.com"}`), 0600))
	res := Inspect(dir, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigPending, res.Status)
	require.Equal(t, filepath.Join(dir, id+".json"), AppliedConfigPath(dir))
}

func TestModelFamilyTier(t *testing.T) {
	require.Equal(t, "opus", modelFamilyTier("claude-opus-5-6"))
	require.Equal(t, "sonnet", modelFamilyTier("claude-sonnet-5-6"))
	require.Equal(t, "haiku", modelFamilyTier("claude-haiku-4-5-20251001"))
	require.Equal(t, "", modelFamilyTier("gpt-4o"))
}

func TestApplyManyPreservesExtraInferenceModels(t *testing.T) {
	dir := t.TempDir()
	id := "55555555-5555-4555-8555-555555555555"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte(`{"appliedId":"`+id+`","entries":[]}`), 0600))
	cfgPath := filepath.Join(dir, id+".json")
	existing := `{"inferenceProvider":"gateway","inferenceGatewayBaseUrl":"https://gateway.example.com","inferenceModels":[{"name":"user-added","anthropicFamilyTier":"sonnet"},{"name":"claude-opus-5-6"}]}`
	require.NoError(t, os.WriteFile(cfgPath, []byte(existing), 0600))

	ep := testEndpoint(t)
	_, err := ApplyMany(dir, []adapter.Spec{{ModelID: "claude-opus-5-6", APIKey: "sk-test", Endpoint: ep}}, 3)
	require.NoError(t, err)

	cfg := readJSON(t, cfgPath)
	models, _ := cfg["inferenceModels"].([]any)
	require.Len(t, models, 2)
	first, _ := models[0].(map[string]any)
	second, _ := models[1].(map[string]any)
	require.Equal(t, "claude-opus-5-6", first["name"])
	require.Equal(t, "user-added", second["name"])
	require.Equal(t, "sonnet", second["anthropicFamilyTier"])
}

func TestApplyManyDeduplicatesNormalizedModels(t *testing.T) {
	dir := t.TempDir()
	id := "66666666-6666-4666-8666-666666666666"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "_meta.json"), []byte(`{"appliedId":"`+id+`","entries":[]}`), 0600))
	cfgPath := filepath.Join(dir, id+".json")
	existing := `{"inferenceProvider":"gateway","inferenceGatewayBaseUrl":"https://gateway.example.com","inferenceModels":[{"name":"GPT 6.3 Astra"},{"name":"gpt-6.3-astra"},{"name":"user-added"},{"name":"User Added"}]}`
	require.NoError(t, os.WriteFile(cfgPath, []byte(existing), 0600))

	ep := testEndpoint(t)
	_, err := ApplyMany(dir, []adapter.Spec{{ModelID: "gpt-6.3-astra", APIKey: "sk-test", Endpoint: ep}}, 3)
	require.NoError(t, err)

	cfg := readJSON(t, cfgPath)
	models, _ := cfg["inferenceModels"].([]any)
	require.Len(t, models, 2)
	first, _ := models[0].(map[string]any)
	second, _ := models[1].(map[string]any)
	require.Equal(t, "gpt-6.3-astra", first["name"])
	require.Equal(t, "user-added", second["name"])
}
