package settings

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSaveLoadClientPaths(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	require.NoError(t, Save(File{
		ClientPaths: map[string]string{"workbuddy": `D:\Apps\WorkBuddy\WorkBuddy.exe`},
	}))
	got := Load()
	require.Equal(t, `D:\Apps\WorkBuddy\WorkBuddy.exe`, got.ClientPaths["workbuddy"])
}

func TestLoadMissingReturnsZero(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	require.Equal(t, File{}, Load())
}
