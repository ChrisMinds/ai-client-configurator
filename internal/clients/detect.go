package clients

import (
	"os"
	"path/filepath"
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
			key, err := registry.OpenKey(root, base, registry.QUERY_VALUE)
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

// probeClientVersion uses the executable's file version first and falls back
// to `--version` for CLI clients installed through shims without version
// resources (Codex needs the version to choose its wire protocol).
func probeClientVersion(clientID, exe string) string {
	if version := probeVersion(exe); version != "" {
		return version
	}
	if clientID == "codex-cli" {
		return codexconf.ProbeVersion(exe)
	}
	return ""
}

// CandidatePaths returns all plausible executable locations for a client,
// combining common install dirs with registry-provided install locations.
func CandidatePaths(client Client) []string {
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
