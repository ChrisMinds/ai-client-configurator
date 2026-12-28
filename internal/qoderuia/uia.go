// Package qoderuia drives the Qoder (international edition) desktop UI through
// Windows UI Automation to add an OpenAI-compatible custom model.
//
// It is deliberately a thin wrapper: the heavy lifting lives in an embedded
// PowerShell 5.1 script that talks to the .NET UIAutomation client. The API key
// only ever travels through stdin to that script and is never logged.
package qoderuia

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed qoder-uia.ps1
var scripts embed.FS

// Options configures one UI-automation run.
type Options struct {
	LogDir  string        // directory for run.log, tree dumps and screenshots
	ModelID string        // model ID typed into the form
	BaseURL string        // OpenAI-compatible endpoint (user-supplied, e.g. https://gateway.example.com/v1)
	APIKey  string        // passed via stdin, never written to disk
	Commit  bool          // click "校验并添加模型"
	Timeout time.Duration // overall timeout; defaults to 4 minutes
}

// Result is the structured outcome printed by the PowerShell script.
type Result struct {
	Status     string `json:"status"` // saved | validation_failed | filled | error
	Step       string `json:"step"`
	Detail     string `json:"detail"`
	ModelID    string `json:"model_id"`
	LogDir     string `json:"log_dir"`
	DurationMS int64  `json:"duration_ms"`
}

// Configure runs the automation. A non-nil error means the script itself could
// not be executed or produced no parsable result; UI-level failures are
// reported through Result.Status.
func Configure(ctx context.Context, opts Options) (Result, error) {
	start := time.Now()
	if strings.TrimSpace(opts.APIKey) == "" {
		return Result{}, errors.New("API Key 为空")
	}
	if strings.TrimSpace(opts.ModelID) == "" {
		return Result{}, errors.New("Model ID 为空")
	}
	if strings.TrimSpace(opts.BaseURL) == "" {
		return Result{}, errors.New("BaseURL 为空")
	}
	if strings.TrimSpace(opts.LogDir) == "" {
		return Result{}, errors.New("日志目录为空")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 4 * time.Minute
	}
	if err := os.MkdirAll(opts.LogDir, 0o700); err != nil {
		return Result{}, fmt.Errorf("创建日志目录失败: %w", err)
	}

	scriptPath := filepath.Join(opts.LogDir, "qoder-uia.ps1")
	raw, err := scripts.ReadFile("qoder-uia.ps1")
	if err != nil {
		return Result{}, fmt.Errorf("读取内嵌脚本失败: %w", err)
	}
	// PowerShell 5.1 decodes BOM-less files as ANSI, which corrupts Chinese
	// literals. Always write the script with a UTF-8 BOM.
	content := append([]byte{0xEF, 0xBB, 0xBF}, raw...)
	if err := os.WriteFile(scriptPath, content, 0o600); err != nil {
		return Result{}, fmt.Errorf("写入自动化脚本失败: %w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	args := []string{
		"-NoProfile",
		"-ExecutionPolicy", "Bypass",
		"-File", scriptPath,
		"-LogDir", opts.LogDir,
		"-ModelID", opts.ModelID,
		"-BaseURL", opts.BaseURL,
	}
	if opts.Commit {
		args = append(args, "-Commit")
	}

	cmd := exec.CommandContext(runCtx, "powershell.exe", args...)
	cmd.Stdin = strings.NewReader(opts.APIKey + "\r\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	runErr := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	result, parseErr := parseResult(stdout.Bytes())
	if parseErr != nil {
		detail := redact(strings.TrimSpace(stderr.String()), opts.APIKey)
		if detail == "" {
			detail = redact(strings.TrimSpace(stdout.String()), opts.APIKey)
		}
		if runErr != nil {
			return Result{DurationMS: elapsed}, fmt.Errorf("PowerShell 执行失败: %v; 输出: %s", runErr, truncate(detail, 800))
		}
		return Result{DurationMS: elapsed}, fmt.Errorf("自动化脚本未返回可解析结果: %v; 输出: %s", parseErr, truncate(detail, 800))
	}
	result.DurationMS = elapsed
	if runCtx.Err() == context.DeadlineExceeded {
		return result, fmt.Errorf("自动化执行超时（%s），请查看日志 %s", opts.Timeout, opts.LogDir)
	}
	if runErr != nil && result.Status == "" {
		return result, fmt.Errorf("PowerShell 退出异常: %v", runErr)
	}
	return result, nil
}

func parseResult(out []byte) (Result, error) {
	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var r Result
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return Result{}, err
		}
		if r.Status == "" {
			return Result{}, errors.New("结果缺少 status 字段")
		}
		return r, nil
	}
	return Result{}, errors.New("stdout 中没有 JSON 结果")
}

func redact(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "***")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
