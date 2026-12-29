package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/app"
	"ai-client-configurator/internal/clients"
	"ai-client-configurator/internal/settings"
)

// runCLI handles the headless configure entry point used for UI-automation
// clients (currently qoder-ide). It returns false when no CLI flag is present,
// in which case main() starts the normal Wails window.
//
// API keys are read from stdin, never from argv, so they do not show up in
// process listings or shell history:
//
//	printf '%s\n' "$KEY" | ai-client-configurator-cli.exe --cli-configure=qoder-ide --model=<model-id> --base-url=https://gateway.example.com/v1 --commit
func runCLI() bool {
	if !hasCLIFlag() {
		return false
	}

	fs := flag.NewFlagSet("ai-client-configurator", flag.ContinueOnError)
	clientID := fs.String("cli-configure", "", "客户端 ID（例如 qoder-ide）")
	modelID := fs.String("model", "", "Model ID")
	commit := fs.Bool("commit", false, "自动点击「校验并添加模型」")
	logDir := fs.String("log-dir", "", "自动化日志与证据目录")
	baseURL := fs.String("base-url", "", "上游 OpenAI 兼容端点（例如 https://gateway.example.com/v1；留空使用已保存的设置）")
	maxOutputTokens := fs.Int("max-output-tokens", 0, "可选：设置客户端最大输出 token 数（0 表示不写入）")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *maxOutputTokens < 0 {
		fmt.Fprintln(os.Stderr, "--max-output-tokens 不能为负数")
		os.Exit(1)
	}
	if strings.TrimSpace(*clientID) == "" {
		fmt.Fprintln(os.Stderr, "--cli-configure 不能为空")
		os.Exit(1)
	}
	if strings.TrimSpace(*modelID) == "" {
		fmt.Fprintln(os.Stderr, "--model 不能为空")
		os.Exit(1)
	}

	stat, err := os.Stdin.Stat()
	if err != nil || stat.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprintln(os.Stderr, "请通过管道把 API Key 写入 stdin，例如：echo \"<key>\" | ... --cli-configure=qoder-ide")
		os.Exit(1)
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<10))
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取 stdin 失败:", err)
		os.Exit(1)
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		fmt.Fprintln(os.Stderr, "stdin 中没有 API Key")
		os.Exit(1)
	}

	a := &app.App{Ctx: context.Background()}
	saved := settings.Load()
	clients.SetPathOverrides(saved.ClientPaths)
	if saved.BaseURL != "" {
		if endpoint, err := adapter.ParseEndpoint(saved.BaseURL); err == nil {
			a.Endpoint = endpoint
		}
	}

	resp := a.Configure([]app.ConfigureRequest{{
		ClientID:        *clientID,
		ModelID:         *modelID,
		APIKey:          key,
		Commit:          *commit,
		LogDir:          *logDir,
		BaseURL:         *baseURL,
		MaxOutputTokens: *maxOutputTokens,
	}})

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(resp)

	if len(resp.Results) == 1 {
		switch resp.Results[0].Status {
		case "configured":
			os.Exit(0)
		case "pending":
			os.Exit(2)
		default:
			os.Exit(3)
		}
	}
	os.Exit(3)
	return true
}

func hasCLIFlag() bool {
	for _, arg := range os.Args[1:] {
		if arg == "-cli-configure" || strings.HasPrefix(arg, "-cli-configure=") ||
			arg == "--cli-configure" || strings.HasPrefix(arg, "--cli-configure=") {
			return true
		}
	}
	return false
}