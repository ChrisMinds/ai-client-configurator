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

func stubPersistedPath(t *testing.T) {
	t.Helper()
	prev := persistedPathValues
	persistedPathValues = func() []string { return nil }
	t.Cleanup(func() { persistedPathValues = prev })
}

func TestDetectContinueViaCLIOrConfigDir(t *testing.T) {
	stubPersistedPath(t)
	home := t.TempDir()
	binDir := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", binDir)

	client := Client{
		ID:            "continue-cli-test",
		DisplayName:   "Continue Test",
		Edition:       "ide-extension",
		ExeNames:      []string{"continue.exe", "cn.exe"},
		RegistryNames: []string{"NoSuchContinueRegistryXYZ"},
		ConfigDirs:    []string{`%USERPROFILE%\.continue`},
		Support:       SupportAutomatic,
	}

	// Neither CLI on PATH nor config dir: not installed.
	d := Detect(client, testEndpoint(t))
	require.False(t, d.Installed)

	// Config directory alone (IDE extension form) counts as installed.
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".continue"), 0700))
	d = Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Contains(t, strings.Join(d.Reasons, " "), "发现配置目录")

	// Fresh CLI install on PATH without a config directory is also installed.
	home2 := t.TempDir()
	t.Setenv("USERPROFILE", home2)
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "cn.cmd"), []byte("@echo off\r\n"), 0600))
	d = Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Equal(t, "cn.cmd", filepath.Base(d.ExePath))
}

func TestDetectOlderVerifiedVersionMatches(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with spaces")
	require.NoError(t, os.MkdirAll(dir, 0700))
	shim := filepath.Join(dir, "codex.cmd")
	require.NoError(t, os.WriteFile(shim, []byte("@echo off\r\necho codex-cli 0.180.0\r\n"), 0600))
	client := Client{
		ID:               "codex-cli",
		DisplayName:      "Codex CLI",
		VerifiedVersion:  "0.181.0",
		VerifiedVersions: []string{"0.180.0", "0.181.0"},
		ExeNames:         []string{"codex.exe"},
		RegistryNames:    []string{"NoSuchCodexRegistryXYZ"},
		ConfigDirs:       []string{`%USERPROFILE%\.codex`},
		Support:          SupportAutomatic,
	}
	SetPathOverrides(map[string]string{"codex-cli": shim})
	t.Cleanup(func() { SetPathOverrides(nil) })

	d := Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Equal(t, "0.180.0", d.Version)
	require.Equal(t, adapter.VersionVerified, d.VersionMatch)
}

func TestDetectCodexVersionFromBatchShim(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with spaces")
	require.NoError(t, os.MkdirAll(dir, 0700))
	shim := filepath.Join(dir, "codex.cmd")
	require.NoError(t, os.WriteFile(shim, []byte("@echo off\r\necho codex-cli 0.94.0\r\n"), 0600))
	client := Client{
		ID:            "codex-cli",
		DisplayName:   "Codex CLI",
		ExeNames:      []string{"codex.exe"},
		RegistryNames: []string{"NoSuchCodexRegistryXYZ"},
		ConfigDirs:    []string{`%USERPROFILE%\.codex`},
		Support:       SupportAutomatic,
		RequiresClose: false,
	}
	SetPathOverrides(map[string]string{"codex-cli": shim})
	t.Cleanup(func() { SetPathOverrides(nil) })

	d := Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Equal(t, "0.94.0", d.Version)
}

func TestDetectFindsNpmCliViaNpmrcPrefix(t *testing.T) {
	home := t.TempDir()
	binDir := filepath.Join(t.TempDir(), "custom prefix")
	require.NoError(t, os.MkdirAll(binDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "aicc-probe-cli.cmd"), []byte("@echo off\r\n"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".npmrc"), []byte("registry=https://registry.npmmirror.com\nprefix="+binDir+"\r\n"), 0600))
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())
	client := Client{
		ID:            "npm-prefix-test",
		DisplayName:   "NPM Prefix Test",
		Edition:       "cli",
		ExeNames:      []string{"aicc-probe-cli.exe"},
		RegistryNames: []string{"NoSuchNpmPrefixRegistryXYZ"},
		Support:       SupportBlocked,
	}
	d := Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Equal(t, filepath.Join(binDir, "aicc-probe-cli.cmd"), d.ExePath)
}

func TestFindInDirsRequiresExecutableExtension(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "aicc-nonexec"), []byte("#!/bin/sh\n"), 0600))
	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	require.Empty(t, findInDirs("aicc-nonexec", []string{dir}))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "aicc-nonexec.cmd"), []byte("@echo off\r\n"), 0600))
	require.Equal(t, filepath.Join(dir, "aicc-nonexec.cmd"), findInDirs("aicc-nonexec", []string{dir}))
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

func TestAdaptedClientsHaveVerifiedVersion(t *testing.T) {
	for _, c := range Registry() {
		if c.Support == SupportAutomatic {
			require.NotEmpty(t, c.VerifiedVersion, c.ID)
			require.NotEmpty(t, c.VerifiedVersions, c.ID)
			require.Contains(t, c.AllVerifiedVersions(), c.VerifiedVersion, c.ID)
		}
	}
}

func TestWorkBuddyKeepsOlderVerifiedVersions(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	var workbuddy Client
	for _, c := range Registry() {
		if c.ID == "workbuddy" {
			workbuddy = c
		}
	}
	versions := workbuddy.AllVerifiedVersions()
	require.Contains(t, versions, workbuddy.VerifiedVersion)
	require.Subset(t, versions, []string{"5.11.3", "5.12.1", "5.13.2"})
	require.Equal(t, adapter.VersionVerified, adapter.MatchClientVersion(workbuddy.VerifiedVersion, versions))
	require.Equal(t, adapter.VersionVerified, adapter.MatchClientVersion("5.12.1", versions))
	require.Equal(t, adapter.VersionDifferent, adapter.MatchClientVersion("5.12.10", versions))
}

func TestVerifiedOverridesMergeHistoricalVersions(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	configDir := filepath.Join(os.Getenv("AppData"), "ai-client-configurator")
	require.NoError(t, os.MkdirAll(configDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(configDir, "verified.json"), []byte(`{"workbuddy":["5.13.2","5.14.2"]}`), 0600))

	list := applyLocalVerifiedOverrides([]Client{{ID: "workbuddy", VerifiedVersion: "5.13.2", VerifiedVersions: []string{"5.11.3", "5.12.1", "5.13.2"}}})
	require.Equal(t, "5.14.2", list[0].VerifiedVersion)
	require.ElementsMatch(t, []string{"5.11.3", "5.12.1", "5.13.2", "5.14.2"}, list[0].AllVerifiedVersions())
}

func TestNonAutomaticClientsHaveGuide(t *testing.T) {
	for _, c := range Registry() {
		if c.Support == SupportAutomatic {
			continue
		}
		require.NotEmpty(t, c.Guide, c.ID)
		require.NotEmpty(t, c.GuideNote, c.ID)
		require.NotEmpty(t, c.ManualDoc, c.ID)
	}
}

func TestIconInstallDir(t *testing.T) {
	require.Equal(t, `C:\Users\example\AppData\Local\Programs\Qoder`, iconInstallDir(`C:\Users\example\AppData\Local\Programs\Qoder\uninstallerIcon.ico`))
	require.Equal(t, "", iconInstallDir(`"C:\Apps\WorkBuddy\WorkBuddy.exe",0`))
	require.Equal(t, "", iconInstallDir(`https://example.invalid/icon.ico`))
	require.Equal(t, "", iconInstallDir(`icon.ico`))
}

func TestClaudeDesktopDetectionHelpers(t *testing.T) {
	packagePath := `C:\Program Files\WindowsApps\Claude_20.3155.2.0_x64__pzs8sxrjxfjjc\app\Claude.exe`
	aliasPath := `C:\Users\someone\AppData\Local\Microsoft\WindowsApps\Claude_pzs8sxrjxfjjc\claude-desktop.exe`
	cliPath := `C:\Users\someone\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\bin\claude.exe`
	require.Equal(t, "20.3155.2.0", claudeDesktopPathVersion(packagePath))
	require.Equal(t, "", claudeDesktopPathVersion(aliasPath))
	require.True(t, isClaudeDesktopImagePath(packagePath))
	require.False(t, isClaudeDesktopImagePath(aliasPath))
	require.False(t, isClaudeDesktopImagePath(cliPath))
}

func TestClaudeDesktopRegistryEntry(t *testing.T) {
	var desktop Client
	for _, c := range Registry() {
		if c.ID == "claude-desktop" {
			desktop = c
		}
	}
	require.Equal(t, "claude-desktop", desktop.ID)
	require.Equal(t, "Claude Desktop", desktop.DisplayName)
	require.Equal(t, "20.3155.2", desktop.VerifiedVersion)
	require.Equal(t, SupportAutomatic, desktop.Support)
	require.Equal(t, "file", desktop.ConfigMode)
	require.True(t, desktop.RequiresClose)
	require.True(t, desktop.SupportsBackup)
	require.Equal(t, []string{`%LOCALAPPDATA%\Claude-3p\configLibrary`}, desktop.ConfigDirs)
}

func TestParseCommandVersionIgnoresWarnings(t *testing.T) {
	out := "RequestsDependencyWarning: urllib3 (2.6.3) does not match\naider 0.86.2\n"
	require.Equal(t, "0.86.2", parseCommandVersion(out))
	require.Equal(t, "2.1.358", parseCommandVersion("2.1.358 (Claude Code)\r\n"))
	require.Equal(t, "1.5.47", parseCommandVersion("1.5.47\n"))
	require.Equal(t, "", parseCommandVersion("no version here"))
}

func TestClaudeCodeIgnoresClaudeDesktopImagePath(t *testing.T) {
	msix := `C:\Program Files\WindowsApps\Claude_20.3155.2.0_x64__pzs8sxrjxfjjc\app\Claude.exe`
	cli := `C:\Users\someone\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\bin\claude.exe`
	stems := []string{"claude"}
	require.False(t, processImageMatchesClient("claude-code", "claude.exe", msix, stems))
	require.True(t, processImageMatchesClient("claude-code", "claude.exe", cli, stems))
	require.True(t, processImageMatchesClient("claude-desktop", "claude.exe", msix, stems))
	require.False(t, processImageMatchesClient("claude-code", "other.exe", cli, stems))
	require.True(t, isForeignExecutable(Client{ID: "claude-code"}, msix))
	require.False(t, isForeignExecutable(Client{ID: "claude-code"}, cli))
	require.False(t, isForeignExecutable(Client{ID: "workbuddy"}, msix))
}

func TestQoderRegistryEntries(t *testing.T) {
	byID := map[string]Client{}
	for _, c := range Registry() {
		byID[c.ID] = c
	}
	qoder, ok := byID["qoder"]
	require.True(t, ok)
	require.Equal(t, "Qoder", qoder.DisplayName)
	require.Equal(t, "0.6.13", qoder.VerifiedVersion)
	require.ElementsMatch(t, []string{"0.6.8", "0.6.13", "1.2.7"}, qoder.AllVerifiedVersions())
	require.Equal(t, SupportAutomatic, qoder.Support)
	require.Equal(t, "file", qoder.ConfigMode)
	require.False(t, qoder.RequiresClose)
	require.True(t, qoder.SupportsBackup)
	require.Equal(t, []string{`%USERPROFILE%\.qoder`}, qoder.ConfigDirs)

	cn, ok := byID["qoder-cn"]
	require.True(t, ok)
	require.Equal(t, "Qoder CN", cn.DisplayName)
	require.Equal(t, "0.6.13", cn.VerifiedVersion)
	require.Equal(t, SupportAutomatic, cn.Support)
	require.Equal(t, "file", cn.ConfigMode)
	require.False(t, cn.RequiresClose)
	require.True(t, cn.SupportsBackup)
	require.Equal(t, []string{`%USERPROFILE%\.qoder-cn`}, cn.ConfigDirs)

	_, hasOldCLI := byID["qoder-cli"]
	require.False(t, hasOldCLI)
}

func TestQoderCandidatePathsAndVersion(t *testing.T) {
	localAppData := t.TempDir()
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", localAppData)
	t.Setenv("USERPROFILE", home)

	stateDir := filepath.Join(localAppData, "Qoder", "Qoder Launcher")
	require.NoError(t, os.MkdirAll(stateDir, 0700))
	installDir := filepath.Join(localAppData, "Programs", "Qoder")
	activeExe := filepath.Join(installDir, ".qoder-versions", "0.6.8", "Qoder.exe")
	require.NoError(t, os.MkdirAll(filepath.Dir(activeExe), 0700))
	require.NoError(t, os.WriteFile(activeExe, []byte("MZ"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(stateDir, "state.ini"), []byte("[launcher]\ninstallDir="+installDir+"\nappExecutable=.qoder-versions\\0.6.8\\Qoder.exe\n"), 0600))

	newerExe := filepath.Join(installDir, ".qoder-versions", "0.6.13", "Qoder.exe")
	manifestDir := filepath.Join(filepath.Dir(newerExe), "resources")
	require.NoError(t, os.MkdirAll(manifestDir, 0700))
	require.NoError(t, os.WriteFile(newerExe, []byte("MZ"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(manifestDir, "build-manifest.json"), []byte(`{"productVersion":"0.6.13"}`), 0600))

	cliExe := filepath.Join(home, ".qoder", "bin", "qodercli", "qodercli.exe")
	require.NoError(t, os.MkdirAll(filepath.Dir(cliExe), 0700))
	require.NoError(t, os.WriteFile(cliExe, []byte("MZ"), 0600))

	var qoder Client
	for _, c := range Registry() {
		if c.ID == "qoder" {
			qoder = c
		}
	}
	// The launcher state pins the active version; retained older version
	// folders and the CLI binary are not offered as separate installs.
	paths := CandidatePaths(qoder)
	require.Equal(t, []string{activeExe}, paths)

	// Without launcher state the highest versioned folder is used.
	require.NoError(t, os.Remove(filepath.Join(stateDir, "state.ini")))
	paths = CandidatePaths(qoder)
	require.Equal(t, []string{newerExe}, paths)

	require.Equal(t, "0.6.13", qoderExecutableVersion(newerExe))
	require.Equal(t, "0.6.8", qoderVersionFromPath(activeExe))

	// A CLI-only install is detected through the shared config directory.
	require.NoError(t, os.RemoveAll(installDir))
	paths = CandidatePaths(qoder)
	require.Equal(t, []string{cliExe}, paths)
}

func TestQoderIgnoresQoderIDEExecutable(t *testing.T) {
	ide := `C:\Program Files\Qoder IDE\Qoder IDE.exe`
	oldIDE := `C:\Program Files\Qoder\Qoder.exe`
	desktop := `C:\Users\someone\AppData\Local\Programs\Qoder\.qoder-versions\0.6.13\Qoder.exe`
	require.True(t, isForeignExecutable(Client{ID: "qoder"}, ide))
	require.True(t, isForeignExecutable(Client{ID: "qoder"}, oldIDE))
	require.False(t, isForeignExecutable(Client{ID: "qoder"}, desktop))
	require.False(t, isForeignExecutable(Client{ID: "qoder-cn"}, `C:\Users\someone\AppData\Local\Programs\Qoder CN\.qoder-versions\0.6.13\Qoder CN.exe`))
}

func TestFindAllExecutablePathsReportsMultipleInstalls(t *testing.T) {
	stubPersistedPath(t)
	binDir := t.TempDir()
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("PATH", binDir)
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "aicc-multi-a.exe"), []byte("MZ"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "aicc-multi-b.exe"), []byte("MZ"), 0600))
	client := Client{
		ID:            "multi-install-test",
		DisplayName:   "Multi",
		Edition:       "cli",
		ExeNames:      []string{"aicc-multi-a.exe", "aicc-multi-b.exe"},
		RegistryNames: []string{"NoSuchMultiRegistryXYZ"},
		Support:       SupportBlocked,
	}
	paths := findAllExecutablePaths(client)
	require.Len(t, paths, 2)
	d := Detect(client, testEndpoint(t))
	require.True(t, d.Installed)
	require.Contains(t, strings.Join(d.Reasons, " "), "检测到多个可执行文件")
}
