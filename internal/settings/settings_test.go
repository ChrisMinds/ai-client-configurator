package settings

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	require.NoError(t, Save(File{BaseURL: "https://gw.example.com/v1"}))
	require.Equal(t, "https://gw.example.com/v1", Load().BaseURL)
}

func TestLoadMissingReturnsZero(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	require.Equal(t, File{}, Load())
}
func TestSaveLoadClientPaths(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	err := Save(File{
		BaseURL:     "https://gw.example.com/v1",
		ClientPaths: map[string]string{"workbuddy": `D:\Apps\WorkBuddy\WorkBuddy.exe`},
	})
	require.NoError(t, err)
	got := Load()
	require.Equal(t, "https://gw.example.com/v1", got.BaseURL)
	require.Equal(t, `D:\Apps\WorkBuddy\WorkBuddy.exe`, got.ClientPaths["workbuddy"])
}
