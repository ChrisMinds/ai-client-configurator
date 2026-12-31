package clients

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessRunning reports whether the client is running, given the executable
// names it may use. It only reads the process snapshot; it never opens or
// executes the target binary.
//
// Matching is on the stem rather than the full file name: Electron apps run
// their main window from "<name>-app.exe" (WorkBuddy ships WorkBuddy.exe as
// the launcher but runs WorkBuddy-app.exe), so an exact match on the
// launcher's name would miss a running instance and defeat the
// "refuse to write while the client is running" guard.
func ProcessRunning(names ...string) (bool, error) {
	stems := processStems(names)
	if len(stems) == 0 {
		return false, nil
	}

	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return false, err
	}
	for {
		exe := windows.UTF16ToString(entry.ExeFile[:])
		if processNameMatches(exe, stems) {
			return true, nil
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if err == syscall.ERROR_NO_MORE_FILES {
				return false, nil
			}
			return false, err
		}
	}
}

func processStems(names []string) []string {
	stems := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" {
			continue
		}
		stem := strings.TrimSuffix(strings.ToLower(name), ".exe")
		if stem != "" {
			stems = append(stems, stem)
		}
	}
	return stems
}

// ClientRunning reports whether a specific client is running. Claude Desktop
// and Claude Code share the claude.exe image name, so those two are separated
// by executable path: MSIX Claude Desktop runs from WindowsApps\Claude_*, while
// the Claude Code CLI lives outside WindowsApps.
func ClientRunning(client Client) (bool, error) {
	switch client.ID {
	case "claude-desktop":
		override := pathOverride(client.ID)
		exactOverride := ""
		if override != "" && !strings.EqualFold(filepath.Base(override), "claude-desktop.exe") {
			exactOverride = filepath.Clean(override)
		}
		return processRunningWhere(
			func(exeName string) bool { return strings.EqualFold(exeName, "claude.exe") },
			func(_, imagePath string) bool {
				if exactOverride != "" {
					return strings.EqualFold(filepath.Clean(imagePath), exactOverride)
				}
				return isClaudeDesktopImagePath(imagePath)
			},
		)
	case "claude-code":
		stems := processStems(client.ExeNames)
		nameMatch := func(exeName string) bool { return processNameMatches(exeName, stems) }
		if override := pathOverride(client.ID); override != "" && strings.EqualFold(filepath.Ext(override), ".exe") {
			exact := filepath.Clean(override)
			return processRunningWhere(nameMatch, func(_, imagePath string) bool {
				return imagePath != "" && strings.EqualFold(filepath.Clean(imagePath), exact)
			})
		}
		return processRunningWhere(nameMatch, func(_, imagePath string) bool {
			return !isClaudeDesktopImagePath(imagePath)
		})
	case "qoder", "qoder-cn":
		stems := processStems(client.ExeNames)
		nameMatch := func(exeName string) bool { return processNameMatches(exeName, stems) }
		if override := pathOverride(client.ID); override != "" && strings.EqualFold(filepath.Ext(override), ".exe") {
			exact := filepath.Clean(override)
			return processRunningWhere(nameMatch, func(_, imagePath string) bool {
				return imagePath != "" && strings.EqualFold(filepath.Clean(imagePath), exact) && !isForeignExecutable(client, imagePath)
			})
		}
		return processRunningWhere(nameMatch, func(_, imagePath string) bool {
			if imagePath != "" && isForeignExecutable(client, imagePath) {
				return false
			}
			return true
		})
	default:
		return ProcessRunning(client.ExeNames...)
	}
}

func processRunningWhere(nameMatch func(exeName string) bool, match func(exeName, imagePath string) bool) (bool, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return false, err
	}
	for {
		exe := windows.UTF16ToString(entry.ExeFile[:])
		if nameMatch(exe) {
			image := processImagePath(entry.ProcessID)
			if match(exe, image) {
				return true, nil
			}
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			if err == syscall.ERROR_NO_MORE_FILES {
				return false, nil
			}
			return false, err
		}
	}
}

func isClaudeDesktopImagePath(path string) bool {
	normalized := strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
	return strings.Contains(normalized, "/windowsapps/claude_") && strings.HasSuffix(normalized, "/claude.exe")
}

func runningClaudeDesktopExecutable() string {
	var found string
	_, _ = processRunningWhere(
		func(exeName string) bool { return strings.EqualFold(exeName, "claude.exe") },
		func(_, imagePath string) bool {
			if isClaudeDesktopImagePath(imagePath) {
				found = imagePath
				return true
			}
			return false
		},
	)
	return found
}

// runningExecutableDir resolves the directory of a running process that
// belongs to the client, so installs outside standard locations can still be
// found while the app is open.
func runningExecutableDir(client Client) string {
	if client.ID == "claude-desktop" {
		if path := runningClaudeDesktopExecutable(); path != "" {
			return filepath.Dir(path)
		}
		return ""
	}
	stems := processStems(client.ExeNames)
	if len(stems) == 0 {
		return ""
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return ""
	}
	for {
		exe := windows.UTF16ToString(entry.ExeFile[:])
		if processNameMatches(exe, stems) {
			if path := processImagePath(entry.ProcessID); path != "" {
				if processImageMatchesClient(client.ID, exe, path, stems) {
					return filepath.Dir(path)
				}
			}
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			return ""
		}
	}
}

// processImageMatchesClient filters out same-named images that belong to a
// different product: Claude Code must never adopt a running Claude Desktop
// (MSIX) claude.exe process.
func processImageMatchesClient(clientID, exeName, imagePath string, stems []string) bool {
	if !processNameMatches(exeName, stems) {
		return false
	}
	if clientID == "claude-code" && isClaudeDesktopImagePath(imagePath) {
		return false
	}
	if (clientID == "qoder" || clientID == "qoder-cn") && isQoderIDEExecutablePath(imagePath) {
		return false
	}
	return true
}

func processImagePath(pid uint32) string {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(handle)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// processNameMatches reports whether a running executable belongs to one of
// the client stems. Electron apps run their window from "<name>-app.exe",
// so a stem also matches that suffix and any "<name>-<part>" variant.
func processNameMatches(exeName string, stems []string) bool {
	exeStem := strings.TrimSuffix(strings.ToLower(exeName), ".exe")
	for _, stem := range stems {
		if exeStem == stem || exeStem == stem+"-app" || strings.HasPrefix(exeStem, stem+"-") {
			return true
		}
	}
	return false
}

func exeFileName(path string) string {
	return strings.ToLower(filepath.Base(path))
}
