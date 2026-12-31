package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"

	"ai-client-configurator/internal/codexconf"
	"ai-client-configurator/internal/winversion"
)

var uninstallKeys = []string{
	`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
	`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
}

func registryRoots() []registry.Key {
	return []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER}
}

type registryHit struct {
	InstallLocation string
	DisplayVersion  string
	ExePath         string
}

func scanRegistry(client Client) []registryHit {
	var hits []registryHit
	for _, root := range registryRoots() {
		for _, base := range uninstallKeys {
			key, err := registry.OpenKey(root, base, registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
			if err != nil {
				continue
			}
			names, err := key.ReadSubKeyNames(-1)
			_ = key.Close()
			if err != nil {
				continue
			}
			for _, sub := range names {
				subKey, err := registry.OpenKey(root, base+`\`+sub, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				display, _, _ := subKey.GetStringValue("DisplayName")
				install, _, _ := subKey.GetStringValue("InstallLocation")
				version, _, _ := subKey.GetStringValue("DisplayVersion")
				icon, _, _ := subKey.GetStringValue("DisplayIcon")
				uninstall, _, _ := subKey.GetStringValue("UninstallString")
				_ = subKey.Close()
				if !matchesAny(display, client.RegistryNames) {
					continue
				}
				if install == "" {
					install = iconInstallDir(icon)
				}
				exePath := extractExePath(icon)
				if exePath == "" {
					exePath = extractExePath(uninstall)
				}
				hits = append(hits, registryHit{InstallLocation: install, DisplayVersion: version, ExePath: exePath})
			}
		}
		// Many installers register the launched binary under App Paths even
		// when they omit InstallLocation.
		for _, exe := range client.ExeNames {
			rel := `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\` + exe
			key, err := registry.OpenKey(root, rel, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			path, _, _ := key.GetStringValue("")
			_ = key.Close()
			if path = strings.Trim(strings.TrimSpace(path), `"`); path != "" {
				hits = append(hits, registryHit{ExePath: path})
			}
		}
	}
	return hits
}

// extractExePath pulls an executable path out of registry values such as
// `"C:\App\WorkBuddy.exe",0` (DisplayIcon) or `"C:\App\unins000.exe" /S`
// (UninstallString).
func extractExePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, `"`) {
		if end := strings.Index(raw[1:], `"`); end >= 0 {
			raw = raw[1 : end+1]
		}
	}
	lower := strings.ToLower(raw)
	idx := strings.Index(lower, ".exe")
	if idx < 0 {
		return ""
	}
	path := strings.Trim(raw[:idx+4], `" `)
	if path == "" {
		return ""
	}
	if strings.ContainsAny(path, `%$`) {
		path = ExpandPath(path)
	}
	return path
}

// iconInstallDir derives an install directory from a DisplayIcon value that
// points at an icon file (Electron-style installers rarely write
// InstallLocation). Values that already point at an executable are left to
// extractExePath.
func iconInstallDir(raw string) string {
	raw = strings.Trim(strings.TrimSpace(raw), `"`)
	if raw == "" || strings.Contains(raw, "://") || strings.Contains(strings.ToLower(raw), ".exe") {
		return ""
	}
	idx := strings.LastIndex(raw, `\`)
	if idx <= 0 {
		return ""
	}
	dir := strings.Trim(strings.TrimSpace(raw[:idx]), `"`)
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Clean(dir)
}

func matchesAny(value string, needles []string) bool {
	if value == "" {
		return false
	}
	lower := strings.ToLower(value)
	for _, needle := range needles {
		if strings.Contains(lower, strings.ToLower(needle)) {
			return true
		}
	}
	return false
}

func probeVersion(exe string) string {
	if version, err := winversion.FileVersion(exe); err == nil {
		return version
	}
	return ""
}

// registryVersionForExe returns the installer-registered version for exactly
// this executable's install, falling back to the executable's file version.
// Electron clients often carry a framework file version (0.4.4) while their
// user-facing version (0.6.8) lives in the uninstall entry.
func registryVersionForExe(client Client, exe string) string {
	if strings.TrimSpace(exe) == "" {
		return ""
	}
	exeClean := filepath.Clean(exe)
	exeDir := strings.ToLower(filepath.Dir(exeClean))
	for _, hit := range scanRegistry(client) {
		version := strings.TrimSpace(hit.DisplayVersion)
		if version == "" {
			continue
		}
		if hit.ExePath != "" {
			hitExe := filepath.Clean(hit.ExePath)
			if strings.EqualFold(hitExe, exeClean) || strings.EqualFold(filepath.Dir(hitExe), exeDir) {
				return version
			}
		}
		if hit.InstallLocation != "" && strings.EqualFold(filepath.Clean(hit.InstallLocation), exeDir) {
			return version
		}
	}
	return ""
}

// probeClientVersion prefers versioned-layout metadata for WorkBuddy, then
// the installer-registered version, then the executable's file version, and
// finally `--version` for CLI clients installed through shims without version
// resources (Codex also needs the version to choose its wire protocol).
func probeClientVersion(client Client, exe string) string {
	if client.ID == "workbuddy" {
		if version := workBuddyVersionedVersion(exe); version != "" {
			return version
		}
	}
	if client.ID == "claude-desktop" {
		if version := probeVersion(exe); version != "" {
			return version
		}
		if version := claudeDesktopPathVersion(exe); version != "" {
			return version
		}
		if version := claudeDesktopDataVersion(); version != "" {
			return version
		}
	}
	if version := registryVersionForExe(client, exe); version != "" {
		return version
	}
	if client.ID == "qoder" || client.ID == "qoder-cn" {
		if version := qoderExecutableVersion(exe); version != "" {
			return version
		}
	}
	if version := probeVersion(exe); version != "" {
		return version
	}
	if client.ID == "codex-cli" {
		return codexconf.ProbeVersion(exe)
	}
	if client.Edition == "cli" || client.ID == "continue" {
		return probeCommandVersion(exe)
	}
	return ""
}

// CandidatePaths returns all plausible executable locations for a client,
// combining common install dirs with registry-provided install locations.
func CandidatePaths(client Client) []string {
	if client.ID == "claude-desktop" {
		return candidatePathsForClaudeDesktop()
	}
	if client.ID == "qoder" || client.ID == "qoder-cn" {
		return candidatePathsForQoder(client)
	}
	var dirs []string
	dirs = append(dirs,
		filepath.Join(os.Getenv("ProgramFiles"), client.DisplayName),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), client.DisplayName),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", client.DisplayName),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", client.ID),
	)
	// Per-user Electron-style installers use the executable stem as folder name
	// (e.g. "Qoder CN.exe" lives in %LOCALAPPDATA%\Programs\Qoder CN), which
	// rarely matches DisplayName or ID.
	for _, exe := range client.ExeNames {
		stem := strings.TrimSuffix(exe, filepath.Ext(exe))
		if stem != "" {
			dirs = append(dirs, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", stem))
		}
	}
	var direct []string
	for _, hit := range scanRegistry(client) {
		if hit.InstallLocation != "" {
			dirs = append(dirs, hit.InstallLocation)
		}
		if hit.ExePath != "" {
			direct = append(direct, hit.ExePath)
			dirs = append(dirs, filepath.Dir(hit.ExePath))
		}
	}
	var out []string
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, exe := range client.ExeNames {
			out = append(out, filepath.Join(dir, exe))
		}
	}
	return append(out, direct...)
}

// candidatePathsForClaudeDesktop finds the MSIX package executable: the
// running process reveals its real path, otherwise the versioned package
// folder under Program Files\WindowsApps is checked before the app execution
// alias. The alias itself is a 0-byte reparse point with no file version.
func candidatePathsForClaudeDesktop() []string {
	var out []string
	if exe := runningClaudeDesktopExecutable(); exe != "" {
		out = append(out, exe)
	}
	if programFiles := os.Getenv("ProgramFiles"); programFiles != "" {
		matches, _ := filepath.Glob(filepath.Join(programFiles, "WindowsApps", "Claude_*", "app", "Claude.exe"))
		sort.Slice(matches, func(i, j int) bool {
			return compareVersionLoose(claudeDesktopPathVersion(matches[i]), claudeDesktopPathVersion(matches[j])) > 0
		})
		out = append(out, matches...)
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		matches, _ := filepath.Glob(filepath.Join(localAppData, "Microsoft", "WindowsApps", "Claude_*", "claude-desktop.exe"))
		sort.Strings(matches)
		out = append(out, matches...)
	}
	return out
}

// candidatePathsForQoder follows the launcher's active version directory and
// the retained .qoder-versions layout. Qoder also ships a standalone CLI
// (qodercli.exe under ~/.qoder/bin) that shares the same settings.json, so it
// is accepted as an executable for the same entry. The Qoder IDE under
// Program Files is a different product and is never returned here.
func candidatePathsForQoder(client Client) []string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return nil
	}
	var installDir, launcherState, exeName string
	switch client.ID {
	case "qoder":
		installDir = filepath.Join(localAppData, "Programs", "Qoder")
		launcherState = filepath.Join(localAppData, "Qoder", "Qoder Launcher", "state.ini")
		exeName = "Qoder.exe"
	case "qoder-cn":
		installDir = filepath.Join(localAppData, "Programs", "Qoder CN")
		launcherState = filepath.Join(localAppData, "Qoder CN", "Qoder CN Launcher", "state.ini")
		exeName = "Qoder CN.exe"
	}
	var out []string
	if active := qoderLauncherExecutable(launcherState); active != "" && qoderFileExists(active) {
		out = append(out, active)
	}
	if len(out) == 0 {
		// Older retained .qoder-versions directories are update leftovers, not
		// separate installs; only the highest version folder is offered when
		// the launcher state is unavailable.
		matches, _ := filepath.Glob(filepath.Join(installDir, ".qoder-versions", "*", exeName))
		sort.Slice(matches, func(i, j int) bool {
			return compareVersionLoose(qoderVersionFromPath(matches[i]), qoderVersionFromPath(matches[j])) > 0
		})
		for _, match := range matches {
			if qoderFileExists(match) {
				out = append(out, match)
				break
			}
		}
		if len(out) == 0 {
			root := filepath.Join(installDir, exeName)
			if qoderFileExists(root) {
				out = append(out, root)
			}
		}
	}
	if len(out) == 0 && client.ID == "qoder" {
		if home := os.Getenv("USERPROFILE"); home != "" {
			cli := filepath.Join(home, ".qoder", "bin", "qodercli", "qodercli.exe")
			if qoderFileExists(cli) {
				out = append(out, cli)
			}
		}
	}
	return out
}

func qoderFileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// qoderLauncherExecutable reads the active app executable recorded in the
// Qoder launcher's state.ini ([launcher] section, key=value lines).
func qoderLauncherExecutable(statePath string) string {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return ""
	}
	var installDir, appExe string
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "installdir":
			installDir = strings.TrimSpace(value)
		case "appexecutable":
			appExe = strings.TrimSpace(value)
		}
	}
	if appExe == "" {
		return ""
	}
	if filepath.IsAbs(appExe) {
		return appExe
	}
	if installDir == "" {
		return ""
	}
	return filepath.Join(installDir, appExe)
}

// qoderVersionFromPath reads the version segment from
// ...\.qoder-versions\<version>\Qoder.exe.
func qoderVersionFromPath(path string) string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], ".qoder-versions") {
			return parts[i+1]
		}
	}
	return ""
}

// qoderExecutableVersion reads productVersion from the versioned build
// manifest next to the app executable, and falls back to `--version` for the
// CLI binary.
func qoderExecutableVersion(exe string) string {
	base := strings.ToLower(filepath.Base(exe))
	if strings.HasPrefix(base, "qodercli") || strings.HasPrefix(base, "qoder-cli") {
		return probeCommandVersion(exe)
	}
	manifest := filepath.Join(filepath.Dir(exe), "resources", "build-manifest.json")
	if data, err := os.ReadFile(manifest); err == nil {
		var m struct {
			ProductVersion string `json:"productVersion"`
		}
		if json.Unmarshal(data, &m) == nil && strings.TrimSpace(m.ProductVersion) != "" {
			return strings.TrimSpace(m.ProductVersion)
		}
	}
	return probeVersion(exe)
}

// claudeDesktopPathVersion extracts the MSIX package version from a path like
// ...\WindowsApps\Claude_20.3155.2.0_x64__hash\app\Claude.exe.
func claudeDesktopPathVersion(path string) string {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if !strings.HasPrefix(strings.ToLower(part), "claude_") {
			continue
		}
		rest := part[len("claude_"):]
		if i := strings.Index(rest, "_"); i > 0 {
			if _, err := strconv.Atoi(strings.Split(rest[:i], ".")[0]); err == nil {
				return rest[:i]
			}
		}
	}
	return ""
}

// claudeDesktopDataVersion falls back to the version the desktop app last
// recorded in its local config when only the versionless alias is reachable.
func claudeDesktopDataVersion() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(localAppData, "Claude-Data", "claude_*", "config.json"))
	best := ""
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cfg struct {
			UpdaterLastSeenVersion string `json:"updaterLastSeenVersion"`
		}
		if json.Unmarshal(data, &cfg) != nil {
			continue
		}
		version := strings.TrimSpace(cfg.UpdaterLastSeenVersion)
		if version != "" && (best == "" || compareVersionLoose(version, best) > 0) {
			best = version
		}
	}
	return best
}

// pathSearchDirs returns directories searched for command shims. It merges the
// process PATH with the persisted user/machine PATH values, because GUI apps
// launched before a PATH change keep the stale environment, plus the usual
// npm/pnpm global locations.
func pathSearchDirs() []string {
	var dirs []string
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	for _, value := range persistedPathValues() {
		dirs = append(dirs, filepath.SplitList(value)...)
	}
	var extras []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		extras = append(extras, filepath.Join(appData, "npm"))
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		extras = append(extras, filepath.Join(localAppData, "pnpm"))
	}
	extras = append(extras, os.Getenv("PNPM_HOME"), npmrcPrefix())
	for _, extra := range extras {
		dirs = append(dirs, extra)
	}
	seen := make(map[string]bool, len(dirs))
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.Trim(strings.TrimSpace(ExpandPath(dir)), `"`)
		if dir == "" || seen[strings.ToLower(dir)] {
			continue
		}
		seen[strings.ToLower(dir)] = true
		out = append(out, dir)
	}
	return out
}

// persistedPathValues reads the user and machine PATH stored in the registry.
// It is a variable so tests can isolate themselves from the host PATH.
var persistedPathValues = func() []string {
	return []string{
		persistedPath(registry.CURRENT_USER, `Environment`),
		persistedPath(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`),
	}
}

func persistedPath(root registry.Key, subkey string) string {
	key, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	value, _, err := key.GetStringValue("Path")
	if err != nil {
		return ""
	}
	return ExpandPath(value)
}

// npmrcPrefix reads `prefix=` from the user's .npmrc so npm global installs
// with a custom prefix are found even when that directory is not on PATH.
func npmrcPrefix() string {
	home := os.Getenv("USERPROFILE")
	if home == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".npmrc"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(strings.ToLower(key)) != "prefix" {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"`)
	}
	return ""
}

// findInDirs resolves a command name the way Windows shells do: exact name
// first, then each PATHEXT extension. Plain extensionless shims are skipped.
func findInDirs(name string, dirs []string) string {
	exts := []string{""}
	if filepath.Ext(name) == "" {
		exts = executableExtensions()
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		for _, ext := range exts {
			path := filepath.Join(dir, name+ext)
			if st, err := os.Stat(path); err == nil && !st.IsDir() {
				return path
			}
		}
	}
	return ""
}

func executableExtensions() []string {
	pathext := os.Getenv("PATHEXT")
	if pathext == "" {
		pathext = ".COM;.EXE;.BAT;.CMD"
	}
	var exts []string
	for _, ext := range strings.Split(pathext, ";") {
		ext = strings.TrimSpace(ext)
		if ext == "" {
			continue
		}
		exts = append(exts, strings.ToLower(ext))
	}
	return exts
}

// workBuddyVersionedVersion reads the active versioned layout under
// <install>/versions/<version>/resources/install-manifest.json. WorkBuddy's
// uninstall registry entry can lag behind the versioned runtime it launches.
func workBuddyVersionedVersion(exe string) string {
	versionsDir := filepath.Join(filepath.Dir(exe), "versions")
	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		return ""
	}
	best := ""
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		candidate := entry.Name()
		manifest := filepath.Join(versionsDir, entry.Name(), "resources", "install-manifest.json")
		if data, err := os.ReadFile(manifest); err == nil {
			var m struct {
				AppVersion string `json:"appVersion"`
			}
			if json.Unmarshal(data, &m) == nil && strings.TrimSpace(m.AppVersion) != "" {
				candidate = strings.TrimSpace(m.AppVersion)
			}
		}
		if best == "" || compareVersionLoose(candidate, best) > 0 {
			best = candidate
		}
	}
	return best
}

func compareVersionLoose(a, b string) int {
	parse := func(raw string) []int {
		raw = strings.TrimPrefix(strings.TrimSpace(raw), "v")
		parts := strings.Split(raw, ".")
		out := make([]int, len(parts))
		for i, part := range parts {
			n, _ := strconv.Atoi(part)
			out[i] = n
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}
