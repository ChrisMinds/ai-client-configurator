package aiderconf

import (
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

func TestInspectMissingAndMalformed(t *testing.T) {
	dir := t.TempDir()
	res := Inspect(filepath.Join(dir, ".aider.conf.yml"), testEndpoint(t))
	require.Equal(t, adapter.StatusNoConfig, res.Status)

	malformed := filepath.Join(dir, ".aider.conf.yml")
	require.NoError(t, os.WriteFile(malformed, []byte("model: [unclosed"), 0600))
	res = Inspect(malformed, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)
}

func TestApplyCreatesAndUpdates(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", DisplayName: "Aider", APIKey: "sk-test", Endpoint: testEndpoint(t)}

	res, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "created", res.Action)
	data, err := os.ReadFile(filepath.Join(dir, ".aider.conf.yml"))
	require.NoError(t, err)
	require.Contains(t, string(data), `model: openai/claude-sonnet-4-5`)
	require.Contains(t, string(data), `openai-api-base: https://gateway.example.com/v1`)
	require.Contains(t, string(data), `openai-api-key: sk-test`)
	require.NotContains(t, string(data), "model-settings-file")
	require.NoFileExists(t, filepath.Join(dir, managedSettingsFile))

	res, err = Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	require.NotEmpty(t, res.Backup)
}

func TestInspectRecognizesConfiguredEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".aider.conf.yml")
	require.NoError(t, os.WriteFile(path, []byte("openai-api-base: https://gateway.example.com/v1\n"), 0600))
	res := Inspect(path, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigPending, res.Status)
}

func TestApplyRefusesOtherBaseURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".aider.conf.yml")
	existing := "# my config\nopenai-api-base: https://api.example.com/v1\n"
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.ErrorContains(t, err, "openai-api-base=https://api.example.com/v1")
	data, _ := os.ReadFile(path)
	require.Contains(t, string(data), "https://api.example.com/v1")
}

func TestApplyMaxTokensWritesManagedSettings(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", APIKey: "sk-test", Endpoint: testEndpoint(t), MaxTokens: 16}
	_, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	configData, err := os.ReadFile(filepath.Join(dir, ".aider.conf.yml"))
	require.NoError(t, err)
	require.Contains(t, string(configData), "model-settings-file:")
	settingsPath := filepath.Join(dir, managedSettingsFile)
	require.Contains(t, string(configData), settingsPath)
	settingsData, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	require.Contains(t, string(settingsData), "name: aider/extra_params")
	require.Contains(t, string(settingsData), "max_tokens: 16")
}

func TestApplyMaxTokensRefusesOtherModelSettingsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".aider.conf.yml")
	existing := "model-settings-file: /custom/model-settings.yml\n"
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t), MaxTokens: 16}
	_, err := Apply(dir, spec, 3)
	require.ErrorContains(t, err, "model-settings-file=/custom/model-settings.yml")
	data, _ := os.ReadFile(path)
	require.Equal(t, existing, string(data))
}

func TestApplyPreservesComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".aider.conf.yml")
	existing := "# aider settings\ndark-mode: true\n"
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	data, _ := os.ReadFile(path)
	require.Contains(t, string(data), "# aider settings")
	require.Contains(t, string(data), "dark-mode: true")
}

func TestApplyRefusesNonMappingTopLevel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".aider.conf.yml")
	existing := "- item-one\n- item-two\n"
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.ErrorContains(t, err, "顶层不是映射")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, existing, string(data))
	res := Inspect(path, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)
}
