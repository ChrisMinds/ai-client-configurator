package continueconf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"ai-client-configurator/internal/adapter"
)

func testEndpoint(t *testing.T) adapter.Endpoint {
	t.Helper()
	ep, err := adapter.ParseEndpoint("https://gateway.example.com/v1")
	require.NoError(t, err)
	return ep
}

func TestInspectMissingAndMalformed(t *testing.T) {
	dir := t.TempDir()
	res := Inspect(filepath.Join(dir, "config.yaml"), testEndpoint(t))
	require.Equal(t, adapter.StatusNoConfig, res.Status)

	malformed := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(malformed, []byte("models: [unclosed"), 0600))
	res = Inspect(malformed, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)
}

func TestApplyCreatesSkeletonWithRoles(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", DisplayName: "Continue", APIKey: "sk-test", Endpoint: testEndpoint(t)}

	res, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "created", res.Action)
	data, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	require.NoError(t, err)
	text := string(data)
	require.Contains(t, text, "schema: v1")
	require.Contains(t, text, `apiBase: https://gateway.example.com/v1`)
	require.Contains(t, text, "- chat")
	require.Contains(t, text, "- edit")
	require.Contains(t, text, "- apply")
	require.Contains(t, text, "apiKey: sk-test")
	require.NotContains(t, text, "defaultCompletionOptions")
}

func TestApplyWritesMaxTokensOption(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", APIKey: "sk-test", Endpoint: testEndpoint(t), MaxTokens: 16}
	_, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(data), "defaultCompletionOptions:")
	require.Contains(t, string(data), "maxTokens: 16")

	// Updating an existing entry preserves other completion options.
	existing := `name: My Config
version: 0.0.1
schema: v1
models:
  - name: AI Client claude-sonnet-4-5
    provider: openai
    model: claude-sonnet-4-5
    apiBase: https://gateway.example.com/v1
    apiKey: sk-old
    roles: [chat]
    defaultCompletionOptions:
      contextLength: 128000
      temperature: 0.2
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(existing), 0600))
	_, err = Apply(dir, spec, 3)
	require.NoError(t, err)
	data, err = os.ReadFile(filepath.Join(dir, "config.yaml"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	entry := cfg["models"].([]any)[0].(map[string]any)
	options := entry["defaultCompletionOptions"].(map[string]any)
	require.Equal(t, 16, options["maxTokens"])
	require.Equal(t, 128000, options["contextLength"])
}

func TestInspectRecognizesConfiguredEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	existing := `models:
  - name: AI Client demo
    provider: openai
    model: demo
    apiBase: https://gateway.example.com/v1
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))
	res := Inspect(path, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigPending, res.Status)
}

func TestApplyAppendsAndUpdates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	existing := `name: My Config
version: 0.0.1
schema: v1
models:
  - name: Local
    provider: ollama
    model: llama3
    apiBase: http://localhost:11434
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	res, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "appended", res.Action)

	data, _ := os.ReadFile(path)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	models := cfg["models"].([]any)
	require.Len(t, models, 2)
	ollama := models[0].(map[string]any)
	require.Equal(t, "llama3", ollama["model"])
	require.Equal(t, "http://localhost:11434", ollama["apiBase"])

	res, err = Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	require.NotEmpty(t, res.Backup)
	data, _ = os.ReadFile(path)
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	models = cfg["models"].([]any)
	require.Len(t, models, 2)
}

func TestApplyRefusesNonListModels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("models: broken\n"), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.ErrorContains(t, err, "models 字段不是列表")
}
func TestApplyManyWritesMultipleModelsSameEndpoint(t *testing.T) {
	dir := t.TempDir()
	ep := testEndpoint(t)
	specs := []adapter.Spec{
		{ModelID: "model-a", APIKey: "sk-test", Endpoint: ep},
		{ModelID: "model-b", APIKey: "sk-test", Endpoint: ep},
	}
	res, err := ApplyMany(dir, specs, 3)
	require.NoError(t, err)
	require.Equal(t, "created", res.Action)

	data, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	models := cfg["models"].([]any)
	require.Len(t, models, 2)
	require.Equal(t, "model-a", models[0].(map[string]any)["model"])
	require.Equal(t, "model-b", models[1].(map[string]any)["model"])

	// Re-applying updates both entries in place instead of duplicating them.
	res, err = ApplyMany(dir, specs, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	data, err = os.ReadFile(filepath.Join(dir, "config.yaml"))
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	require.Len(t, cfg["models"].([]any), 2)
}

func TestApplyManyAppendsOnlyNewModel(t *testing.T) {
	dir := t.TempDir()
	ep := testEndpoint(t)
	_, err := Apply(dir, adapter.Spec{ModelID: "model-a", APIKey: "sk-test", Endpoint: ep}, 3)
	require.NoError(t, err)

	res, err := ApplyMany(dir, []adapter.Spec{
		{ModelID: "model-a", APIKey: "sk-test", Endpoint: ep},
		{ModelID: "model-b", APIKey: "sk-test", Endpoint: ep},
	}, 3)
	require.NoError(t, err)
	require.Equal(t, "appended", res.Action)

	data, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	models := cfg["models"].([]any)
	require.Len(t, models, 2)
	require.Equal(t, "model-a", models[0].(map[string]any)["model"])
	require.Equal(t, "model-b", models[1].(map[string]any)["model"])
}

func TestApplyMatchesManualEntryByNormalizedNameSameEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	existing := `name: My Config
version: 0.0.1
schema: v1
models:
  - name: GPT 6.3 Astra
    provider: openai
    model: GPT 6.3 Astra
    apiBase: https://gateway.example.com/v1
    apiKey: sk-old
  - name: Local
    provider: ollama
    model: llama3
    apiBase: http://localhost:11434
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	res, err := Apply(dir, adapter.Spec{ModelID: "gpt-6.3-astra", APIKey: "sk-new", Endpoint: testEndpoint(t)}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	require.Equal(t, 1, res.Updated)
	require.Equal(t, 0, res.Added)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	models := cfg["models"].([]any)
	require.Len(t, models, 2)
	updated := models[0].(map[string]any)
	require.Equal(t, "gpt-6.3-astra", updated["model"])
	require.Equal(t, "sk-new", updated["apiKey"])
}

func TestApplyKeepsOtherProviderWithSameModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	existing := `name: My Config
version: 0.0.1
schema: v1
models:
  - name: Official
    provider: anthropic
    model: claude-opus-5-6
    apiBase: https://api.anthropic.com/v1
    apiKey: sk-other
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	res, err := Apply(dir, adapter.Spec{ModelID: "claude-opus-5-6", APIKey: "sk-new", Endpoint: testEndpoint(t)}, 3)
	require.NoError(t, err)
	require.Equal(t, "appended", res.Action)
	require.Equal(t, 1, res.Added)
	data, _ := os.ReadFile(path)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	models := cfg["models"].([]any)
	require.Len(t, models, 2)
	require.Equal(t, "sk-other", models[0].(map[string]any)["apiKey"])
}

func TestApplyDeduplicatesExistingModelEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	existing := `name: My Config
version: 0.0.1
schema: v1
models:
  - name: GPT 6.3 Astra
    provider: openai
    model: gpt-6.3-astra
    apiBase: https://gateway.example.com/v1
    apiKey: sk-first
  - name: GPT-6.3-Astra
    provider: openai
    model: GPT-6.3-Astra
    apiBase: https://old.example.com/v1
    apiKey: sk-dup
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	res, err := Apply(dir, adapter.Spec{ModelID: "gpt-6.3-astra", APIKey: "sk-new", Endpoint: testEndpoint(t)}, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	data, _ := os.ReadFile(path)
	var cfg map[string]any
	require.NoError(t, yaml.Unmarshal(data, &cfg))
	require.Len(t, cfg["models"].([]any), 1)
}
