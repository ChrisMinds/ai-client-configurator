package claudeconf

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
	res := Inspect(filepath.Join(dir, "settings.json"), testEndpoint(t))
	require.Equal(t, adapter.StatusNoConfig, res.Status)

	malformed := filepath.Join(dir, "settings.json")
	require.NoError(t, os.WriteFile(malformed, []byte("{"), 0600))
	res = Inspect(malformed, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)
}

func TestApplyCreatesAndUpdates(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", DisplayName: "Claude Code", APIKey: "sk-test", Endpoint: testEndpoint(t)}

	res, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "created", res.Action)
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	require.NoError(t, err)
	require.Contains(t, string(data), `"ANTHROPIC_BASE_URL": "https://gateway.example.com"`)
	require.Contains(t, string(data), `"ANTHROPIC_AUTH_TOKEN"`)
	require.Contains(t, string(data), `"ANTHROPIC_MODEL": "claude-sonnet-4-5"`)

	res, err = Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	require.NotEmpty(t, res.Backup)
}

func TestInspectRecognizesConfiguredEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	existing := `{"env": {"ANTHROPIC_BASE_URL": "https://gateway.example.com"}}`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))
	res := Inspect(path, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigPending, res.Status)
}

func TestApplyRefusesOtherBaseURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	existing := `{"env": {"ANTHROPIC_BASE_URL": "https://api.example.com"}}`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.ErrorContains(t, err, "ANTHROPIC_BASE_URL=https://api.example.com")
	data, _ := os.ReadFile(path)
	require.Contains(t, string(data), "https://api.example.com")
}

func TestApplyWritesMaxTokensOption(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", APIKey: "sk-test", Endpoint: testEndpoint(t), MaxTokens: 16}
	_, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	require.NoError(t, err)
	require.Contains(t, string(data), `"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "16"`)
}

func TestApplyPreservesUnrelatedFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	existing := `{"model": "opusplan", "env": {"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "32000"}}`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "claude-sonnet-4-5", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	data, _ := os.ReadFile(path)
	require.Contains(t, string(data), `"model": "opusplan"`)
	require.Contains(t, string(data), `"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "32000"`)
}