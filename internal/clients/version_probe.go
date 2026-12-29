package clients

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var cliVersionLinePattern = regexp.MustCompile(`(?m)^\s*(?:[A-Za-z][A-Za-z0-9_.-]*\s+)?v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.\-]+)?)(?:\s|$|\()`)

// probeCommandVersion runs `<exe> --version` with a short timeout and hidden
// window to read CLI client versions. npm/pip shims are executed through
// cmd.exe; only the version line is parsed so dependency warnings on stderr
// cannot be mistaken for the client version.
func probeCommandVersion(exe string) string {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	lower := strings.ToLower(exe)
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		cmd = exec.CommandContext(ctx, comspec)
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow: true,
			CmdLine:    fmt.Sprintf(`"%s" /d /s /c ""%s" --version"`, comspec, exe),
		}
	} else {
		cmd = exec.CommandContext(ctx, exe, "--version")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	}

	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return parseCommandVersion(string(out))
}

func parseCommandVersion(output string) string {
	match := cliVersionLinePattern.FindStringSubmatch(output)
	if match == nil {
		return ""
	}
	return match[1]
}
