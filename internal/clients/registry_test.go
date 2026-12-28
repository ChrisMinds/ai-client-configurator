package clients

import (
	"os"
	"path/filepath"
	"strings"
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

func TestRegistryHasNineClients(t *testing.T) {
	require.Len(t, Registry(), 9)
}

func TestDetectMissingClientIsNotInstalled(t *testing.T) {
	client := Client{
		ID:            "missing",
		DisplayName:   "Missing",
		Edition:       "desktop",
		ExeNames:      []string{"missing.exe"},
		RegistryNames: []string{"Missing"},
		Support:       SupportBlocked,
	}
	d := Detect(client, testEndpoint(t))
	require.False(t, d.Installed)
	require.Equal(t, StatusNotInstalled, d.Status)
	require.False(t, d.Writable)
}

func TestWorkBuddyConfigStatusStates(t *testing.T) {
	endpoint := testEndpoint(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	state, _ := workBuddyConfigStatus(path, endpoint)
	require.Equal(t, StatusNoConfig, state)
	require.NoError(t, os.WriteFile(path, []byte(`[]`), 0600))
	state, _ = workBuddyConfigStatus(path, endpoint)
	require.Equal(t, StatusNoConfig, state)
	require.NoError(t, os.WriteFile(path, []byte(`[{"vendor":"Custom","url":"https://gateway.example.com/v1"}]`), 0600))
	state, _ = workBuddyConfigStatus(path, endpoint)
	require.Equal(t, StatusConfigPending, state)
	require.NoError(t, os.WriteFile(path, []byte(`{`), 0600))
	state, _ = workBuddyConfigStatus(path, endpoint)
	require.Equal(t, StatusConfigUnreadable, state)
}

func TestWorkBuddyConfigStatusIgnoresOtherEndpoints(t *testing.T) {
	endpoint := testEndpoint(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "models.json")
	require.NoError(t, os.WriteFile(path, []byte(`[{"vendor":"Custom","url":"https://other.example.net/v1"}]`), 0600))
	state, _ := workBuddyConfigStatus(path, endpoint)
	require.Equal(t, StatusNoConfig, state)
}

// The running check is what stops the configurator from writing into a
// client's config while that client is live. Electron apps launch their
// window from "<name>-app.exe", so an exact match on the launcher's name
// would miss them and let the write through.
func TestProcessRunningMatchesElectronAppBinary(t *testing.T) {
	self, err := os.Executable()
	require.NoError(t, err)

	running, err := ProcessRunning(filepath.Base(self))
	require.NoError(t, err)
	require.True(t, running, "the test binary itself must be detected")

	running, err = ProcessRunning("definitely-not-running-xyz.exe")
	require.NoError(t, err)
	require.False(t, running)

	running, err = ProcessRunning()
	require.NoError(t, err)
	require.False(t, running)
}

func TestDetectReportsRunningForThisProcess(t *testing.T) {
	self, err := os.Executable()
	require.NoError(t, err)
	stem := strings.TrimSuffix(strings.ToLower(filepath.Base(self)), ".exe")
	require.True(t, processNameMatches(filepath.Base(self), []string{stem}))
	require.True(t, processNameMatches("WorkBuddy-app.exe", []string{"workbuddy"}))
	require.True(t, processNameMatches("workbuddy.exe", []string{"workbuddy"}))
	require.False(t, processNameMatches("something-else.exe", []string{"workbuddy"}))
	require.False(t, processNameMatches("workbuddyx.exe", []string{"workbuddy"}))
}
func TestExtractExePathFromRegistryValues(t *testing.T) {
	cases := map[string]string{
		`"D:\Apps\WorkBuddy\WorkBuddy.exe",0`:         `D:\Apps\WorkBuddy\WorkBuddy.exe`,
		`"D:\Apps\WorkBuddy\unins000.exe" /S`:         `D:\Apps\WorkBuddy\unins000.exe`,
		`D:\Program Files\WorkBuddy\WorkBuddy.exe -x`: `D:\Program Files\WorkBuddy\WorkBuddy.exe`,
		`https://example.invalid`:                     ``,
		``:                                            ``,
	}
	for in, want := range cases {
		require.Equal(t, want, extractExePath(in), "input=%q", in)
	}
}

func TestValidateExecutable(t *testing.T) {
	client := Client{ID: "workbuddy", DisplayName: "WorkBuddy", ExeNames: []string{"workbuddy.exe"}}
	dir := t.TempDir()
	ok := filepath.Join(dir, "WorkBuddy.exe")
	require.NoError(t, os.WriteFile(ok, []byte("MZ"), 0600))
	require.NoError(t, ValidateExecutable(client, ok))

	bad := filepath.Join(dir, "other.exe")
	require.NoError(t, os.WriteFile(bad, []byte("MZ"), 0600))
	require.ErrorContains(t, ValidateExecutable(client, bad), "不是 WorkBuddy 的可执行文件")
	require.Error(t, ValidateExecutable(client, dir))
}

func TestDetectUsesLocatedExecutableOverride(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "WorkBuddy.exe")
	require.NoError(t, os.WriteFile(exe, []byte("MZ"), 0600))
	client := Client{
		ID:            "custom-located-test",
		DisplayName:   "Custom Located",
		ExeNames:      []string{"WorkBuddy.exe"},
		RegistryNames: []string{"NoSuchRegistryNameXYZ"},
		Support:       SupportBlocked,
	}
	SetPathOverrides(map[string]string{"custom-located-test": exe})
	t.Cleanup(func() { SetPathOverrides(nil) })

	d := Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Equal(t, exe, d.ExePath)
}
