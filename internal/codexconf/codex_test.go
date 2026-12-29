package codexconf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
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
	missing := filepath.Join(dir, "config.toml")
	res := Inspect(missing, testEndpoint(t))
	require.Equal(t, adapter.StatusNoConfig, res.Status)

	malformed := filepath.Join(dir, "broken.toml")
	require.NoError(t, os.WriteFile(malformed, []byte("[model_providers"), 0600))
	res = Inspect(malformed, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigUnreadable, res.Status)
}

func TestInspectDetectsConfiguredEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `[model_providers.aicc]
base_url = "https://gateway.example.com/v1"
`
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	res := Inspect(path, testEndpoint(t))
	require.Equal(t, adapter.StatusConfigPending, res.Status)

	other := `[model_providers.aicc]
base_url = "https://other.example.net/v1"
`
	require.NoError(t, os.WriteFile(path, []byte(other), 0600))
	res = Inspect(path, testEndpoint(t))
	require.Equal(t, adapter.StatusNoConfig, res.Status)
}

func TestApplyCreatesAndUpdates(t *testing.T) {
	dir := t.TempDir()
	spec := adapter.Spec{ModelID: "gpt-4o", DisplayName: "Codex CLI", APIKey: "sk-test", Endpoint: testEndpoint(t)}

	res, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "created", res.Action)
	var cfg map[string]any
	data, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	require.NoError(t, err)
	require.NoError(t, toml.Unmarshal(data, &cfg))
	require.Equal(t, ProviderID, cfg["model_provider"])
	require.Equal(t, "gpt-4o", cfg["model"])
	provider := cfg["model_providers"].(map[string]any)[ProviderID].(map[string]any)
	require.Equal(t, "https://gateway.example.com/v1", provider["base_url"])
	require.Equal(t, "AICC_API_KEY", provider["env_key"])
	require.Equal(t, "responses", provider["wire_api"])
	require.NotContains(t, string(data), "sk-test")

	res, err = Apply(dir, spec, 3)
	require.NoError(t, err)
	require.Equal(t, "updated", res.Action)
	require.NotEmpty(t, res.Backup)
}

func TestApplyRefusesOtherDefaultProvider(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	existing := `model = "gpt-4o"
model_provider = "openrouter"
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.ErrorContains(t, err, "model_provider=openrouter")
	data, _ := os.ReadFile(path)
	require.Contains(t, string(data), `model_provider = "openrouter"`)
}

func TestApplySelectsWireAPIByVersion(t *testing.T) {
	cases := map[string]string{
		"0.94.0":    "chat",
		"0.95.0":    "responses",
		"0.180.0":   "responses",
		"":          "responses",
	}
	for version, want := range cases {
		dir := t.TempDir()
		spec := adapter.Spec{
			ModelID:       "gpt-4o",
			APIKey:        "sk-test",
			Endpoint:      testEndpoint(t),
			ClientVersion: version,
		}
		_, err := Apply(dir, spec, 3)
		require.NoError(t, err)
		var cfg map[string]any
		data, err := os.ReadFile(filepath.Join(dir, "config.toml"))
		require.NoError(t, err)
		require.NoError(t, toml.Unmarshal(data, &cfg))
		provider := cfg["model_providers"].(map[string]any)[ProviderID].(map[string]any)
		require.Equal(t, want, provider["wire_api"], "version=%q", version)
	}
}

func TestApplyPreservesUnrelatedKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	existing := `approval_policy = "on-request"
`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0600))

	spec := adapter.Spec{ModelID: "gpt-4o", APIKey: "sk-test", Endpoint: testEndpoint(t)}
	_, err := Apply(dir, spec, 3)
	require.NoError(t, err)
	var cfg map[string]any
	data, _ := os.ReadFile(path)
	require.NoError(t, toml.Unmarshal(data, &cfg))
	require.Equal(t, "on-request", cfg["approval_policy"])
	require.Equal(t, ProviderID, cfg["model_provider"])
}