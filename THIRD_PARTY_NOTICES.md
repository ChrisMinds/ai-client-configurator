# 第三方组件声明

本项目静态或构建期依赖以下开源组件，其版权归各自作者所有，许可全文以对应模块中的 LICENSE 文件为准：

| 组件 | 用途 | 许可 |
| --- | --- | --- |
| [Wails v2](https://github.com/wailsapp/wails) | 桌面窗口与 WebView2 绑定 | MIT |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) | Windows 系统 API | BSD-3-Clause |
| [pelletier/go-toml/v2](https://github.com/pelletier/go-toml) | Codex CLI 配置读写 | MIT |
| [go.yaml.in/yaml/v3](https://pkg.go.dev/go.yaml.in/yaml/v3) | Aider / Continue 配置读写 | Apache-2.0（部分文件 MIT） |
| [stretchr/testify](https://github.com/stretchr/testify) | 单元测试（仅测试期） | MIT |
| [tc-hib/winres](https://github.com/tc-hib/winres) | 构建期生成图标与版本资源（`tools/versionres`） | ISC |

其他间接依赖及其完整版本见 `go.mod`、`go.sum` 与 `tools/versionres/go.mod`、`tools/versionres/go.sum`。

本软件运行时依赖 Microsoft Edge WebView2 Runtime，其分发与使用条款由 Microsoft 提供。项目图标为本项目原创素材。
