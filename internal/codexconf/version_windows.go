package codexconf

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ProbeVersion runs `<codex> --version` to obtain the CLI version string.
// npm/pip shims are batch files, so they are executed through cmd.exe; the
// probe uses a temporary CODEX_HOME to avoid creating state in the user's
// real Codex directory and hides the child window.
func ProbeVersion(exe string) string {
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

	if temp, err := os.MkdirTemp("", "aicc-codex-version-*"); err == nil {
		defer os.RemoveAll(temp)
		cmd.Env = append(os.Environ(),
			"CODEX_HOME="+temp,
			"USERPROFILE="+temp,
			"HOME="+temp,
		)
	}

	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return ParseVersion(string(out))
}
