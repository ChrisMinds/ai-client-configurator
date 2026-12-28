package workbuddy

import (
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
