# AI 客户端配置器

当前版本：V0.9.19

Windows 桌面工具（Go + Wails v2）：扫描本机已安装的 AI 编码客户端，把一个 OpenAI 兼容的第三方模型接口一键写入它们的配置。工具不绑定任何模型服务商，上游地址由使用者填写。

## 支持的客户端

| 客户端 | 级别 | 已验证版本 | 写入方式 |
| --- | --- | --- | --- |
| WorkBuddy | A 自动 | 5.11.3 / 5.12.1 / 5.13.2 / 5.14.2 | `~/.workbuddy/models.json`（运行中可直接写入，自动重载） |
| Codex CLI | A 自动 | 0.180.0 | `~/.codex/config.toml` + 用户环境变量 `AICC_API_KEY` |
| Claude Code | A 自动 | 2.1.358 | `~/.claude/settings.json` env 块 |
| Claude Desktop | A 自动 | 20.3155.2 | `%LOCALAPPDATA%\Claude-3p\configLibrary\`（第三方推理 gateway + inferenceModels） |
| Aider | A 自动 | 0.86.2 | `~/.aider.conf.yml`（`openai/` 前缀三键） |
| Continue | A 自动 | 1.5.47 | `~/.continue/config.yaml`（roles=[chat,edit,apply]；支持 CLI `cn` 与 IDE 扩展） |
| Qoder | A 自动 | 0.6.8 / 0.6.13 / 1.2.7（CLI） | `~/.qoder/settings.json` 的 `providers`（`qoder-custom-*` 自定义提供商，桌面端与 Qoder CLI 共用；运行中可直接写入，约 1 分钟内生效，需登录账号） |
| Qoder CN | A 自动 | 0.6.13 | `~/.qoder-cn/settings.json` 的 `providers`（`qoder-custom-*` 自定义提供商；运行中可直接写入，约 1 分钟内生效，需登录账号） |
| Trae IDE | B 辅助（页面自动化） | 3.6.38 / 3.4.46 | 仅对配方登记版本：关闭 Trae 后由工具带调试端口启动，在「设置 → 模型」自动添加/更新自定义模型；未登记版本回退手动引导 |

「已验证版本」是适配器做过真机验收的全部版本，定义在 `internal/clients/registry.go` 的 `VerifiedVersions`（当前最新适配版本另存于 `VerifiedVersion`）。检测到的客户端版本只要匹配列表中任意一个版本就视为已验证，不显示提示；适配新版本时把新版本追加到列表并保留所有已适配老版本。不在列表中的版本仅显示黄色「版本未验证」徽标（悬停可看当前版本与全部已验证版本）并在检测原因中说明，但不阻断 A 级文件适配器写入。适配完成后更新 `VerifiedVersions`、`VerifiedVersion` 与上表即可。

说明：Qoder 与 Qoder CN 桌面端 0.6.x 支持自定义 BYOK 提供商，配置保存在各自配置目录的 `settings.json` 中 `providers` 字段下的 `qoder-custom-<UUID>` 条目（`type=openai-compatible`、`protocol=openai`、`authType=bearer`，含 `baseUrl`、`apiKey`、默认模型 `model` 与 `models` 能力列表）。工具按接口地址维护一个固定 ID 的条目（保留 `mcpServers`、`enabledPlugins` 及其它提供商），客户端运行中可直接写入，无需关闭：实测 0.6.13 国际版与 CN 版在运行中写入后约 1 分钟内模型列表自动刷新（模型策略计数 +1，配置文件未被覆写），在模型列表的 Custom 中选择即可，若仍未看到请重启 Qoder / Qoder CN 再查看；自定义模型需已登录 Qoder 账号才会显示。Qoder 条目与 Qoder CLI 1.2.7 共用 `~/.qoder/settings.json`，因此同时覆盖桌面端与 CLI；Qoder IDE（VS Code 内核）不支持自定义第三方模型，不在支持列表。Trae SOLO 已更名 TraeWork 并合并入全新的 TRAE（即 Trae IDE 条目），不再单独列出。Trae IDE 实测 3.6.38（国际版）与 3.4.46（CN），对这两个版本开放 B 级页面自动化：工具带 `--remote-debugging-port` 启动 Trae，通过 CDP 在「设置 → 模型」添加或更新自定义模型「AI 客户端配置器 · 模型 ID」并完成连通性测试，完成后自动关闭 Trae；未登记版本自动回退到手动配置引导。定制的模型条目保存在 Trae 账号服务端，不写入本地配置文件。

Claude Desktop 通过官方第三方推理模式接入：写入 `%LOCALAPPDATA%\Claude-3p\configLibrary\` 的本地配置（`inferenceProvider=gateway`、裸 origin 网关地址、`x-api-key` 静态 Key 与所选模型列表 `inferenceModels`，首个（首选）模型作为默认模型），写入前需关闭 Claude，重启后生效；应用首次以第三方模式启动时会把 Key 用 Windows DPAPI 加密保存。之后可在登录或账号入口切回 claude.ai 官方模式。若已有其他推理提供方或其他网关地址的配置则不覆盖。

## 使用方式

1. 填写接口地址（Base URL，`https://host` 或 `https://host/v1` 均可，工具会归一化；该地址会记住，下次启动自动填入）。
2. 输入密钥（API Key），验证并拉取可用模型；点击「选择模型」：单模型客户端（Codex CLI、Claude Code、Aider、Trae IDE 页面自动化）为单选，直接选择要写入的模型；多模型客户端（WorkBuddy、Continue、Claude Desktop、Qoder、Qoder CN）勾选要写入的模型，并为其中一个点击「设为首选」，标记为「首选」的模型排在写入列表首位（Claude Desktop 会把它作为默认模型；WorkBuddy/Continue/Qoder/Qoder CN 写入全部模型并把首选排在首位，若客户端未自动选中请在客户端内选择一次）。模型列表在工具栏可按「名称升序 / 名称降序 / 按系列分组」排序并记住偏好，排序结果不受上游返回顺序影响。WorkBuddy 还可用「按推荐设置能力」一键填好能力，或点单个模型的「高级」微调。
3. 勾选客户端，开始配置。

## 自动更新

- 更新源为 Gitee Releases：公开仓库为 [mintforge/ai-client-configurator](https://gitee.com/mintforge/ai-client-configurator)，更新源路径在 `internal/updater/config.go` 的 `RepoPath`。
- GitHub 镜像仓库：[ChrisMinds/ai-client-configurator](https://github.com/ChrisMinds/ai-client-configurator)，代码与发行版同步发布；应用内自动更新仍以 Gitee 为准，GitHub 发行版用于手动下载。
- 最新版固定下载地址（不写版本号，始终指向最新发行版；每次发版会额外上传 `AI-Client-Configurator-latest.exe` 与 `AI-Client-Configurator-latest-win64.zip` 固定名副本）：
  - Gitee：`https://gitee.com/mintforge/ai-client-configurator/releases/download/latest/AI-Client-Configurator-latest-win64.zip`（exe 把 zip 文件名替换为 `AI-Client-Configurator-latest.exe`）
  - GitHub：`https://github.com/ChrisMinds/ai-client-configurator/releases/latest/download/AI-Client-Configurator-latest-win64.zip`（exe 同理）
- 启动时静默检查一次，右上角「检查更新」可手动检查；发现新版本后弹层展示版本号与更新说明。
- 自动更新流程：下载 `AI-Client-Configurator-V<版本>.exe` → 用发行版附件 `SHA256SUMS.txt` 校验 SHA-256 → 提示重启并自动替换 exe 后重新启动。更新包与 `apply-update.ps1` 保存在 `%LOCALAPPDATA%\ai-client-configurator\updates\`，同目录 `apply-update.log` 记录替换/重启过程；替换或重启失败时会在下次启动提示原因和更新包位置。
- 更新脚本 `apply-update.ps1` 保持纯 ASCII 并以 UTF-8 BOM 写入（Windows PowerShell 5.1 会把无 BOM 脚本按系统 ANSI 代码页解析，中文会导致语法错误）。V0.9.16 及更早版本内置的旧脚本存在该问题，需手动运行一次下载的更新包或新版 exe 完成首次升级。
- 如果 exe 所在目录没有写入权限、或发行版缺少 exe / 校验文件，会自动回退为打开 Gitee 发行版页面手动下载。
- 发布新版本时，请把 `AI-Client-Configurator-V<版本>.exe` 和 `SHA256SUMS.txt` 一起上传到 Gitee 发行版附件；`SHA256SUMS.txt` 每行格式为 `<sha256>  <文件名>`。

## Windows SmartScreen 提示与校验

当前发行版未做代码签名（“发行者”显示为未知）。从浏览器下载的 exe / zip 带有“来自互联网”标记，首次运行时 Windows 可能弹出“Windows 已保护你的电脑 / Microsoft Defender SmartScreen 阻止了无法识别的应用启动”。这是 SmartScreen 对未知发布者的默认拦截，不是病毒查杀结果。

- 临时启动：在提示窗中点击「更多信息」→「仍要运行」。
- 消除提示（推荐）：下载后先对压缩包右键 → 属性 → 勾选「解除锁定」→ 确定，再解压；若已解压，可对 exe 右键 → 属性 → 勾选「解除锁定」，或在 PowerShell 中执行：

```powershell
Unblock-File -Path .\AI-Client-Configurator-V0.9.17.exe
```

每个新版本的 exe 哈希不同，升级后需要重新解除锁定。

校验下载文件是否完整、未被篡改，可与发行版附件 `SHA256SUMS.txt` 对照：

```powershell
Get-FileHash .\AI-Client-Configurator-V0.9.17.exe -Algorithm SHA256
```

输出哈希应与 `SHA256SUMS.txt` 中 `<sha256>  <文件名>` 的 `<sha256>` 一致（大小写不敏感），也可用 `certutil -hashfile .\AI-Client-Configurator-V0.9.17.exe SHA256`。

## 行为约定

- API Key 只在本工具进程内存中使用，不写入本工具自身的配置文件或日志；按操作写入目标客户端后由对应客户端保存（客户端配置文件或用户环境变量，如 Codex 的 `AICC_API_KEY`），工具生成的备份文件会包含写入时的配置内容（含 Key），保存在对应客户端目录并最多保留 3 份。
- WorkBuddy 会监听 `~/.workbuddy/models.json` 的变化并自动重载，运行中可直接写入，无需关闭或重启；列表未刷新时重开 WorkBuddy 即可。Codex CLI、Claude Code、Claude Desktop 仍需先关闭客户端再配置。
- 模型选择按客户端能力分流：WorkBuddy、Continue、Claude Desktop 支持多选，写入全部所选模型，其中首选模型排在写入列表首位（Claude Desktop 会将其作为默认模型；WorkBuddy/Continue 若未自动选中，请在客户端内选择一次）；Codex CLI、Claude Code、Aider、Trae IDE 页面自动化的配置契约只保存一个模型，选择弹层为单选，仅写入所选模型。共享 Key 模式下同时勾选单模型与多模型客户端时，弹层为多选，单模型客户端仅写入首选模型，预览与结果中会明确提示。
- 客户端安装在非常规目录时：检测会额外读取注册表卸载项的 `DisplayIcon` / `UninstallString`、`App Paths`，以及正在运行进程的可执行文件路径；仍找不到的可点击卡片上的「定位程序」手动选择 exe（如 WorkBuddy 装在 `D:\Apps\WorkBuddy\WorkBuddy.exe`），路径会记入本机配置，下次启动自动复用。
- 配置检查只读结构，不提取、不展示已有凭据。
- 写入前按客户端备份（同目录 `<文件名>.aicc-backup-<时间戳>`，最多 3 份），原子替换；保留无关字段与已有第三方配置，目标键已指向其他端点时报错不覆盖。配置结果区域提供「备份回滚」入口，可按客户端列出本工具创建的备份并恢复（恢复前会再次备份当前配置），界面只显示成功/失败。
- Codex CLI 0.95.0 及更新版本写入 `wire_api = "responses"`，0.94.0 及更早版本根据 `codex --version` 自动写入 `wire_api = "chat"`。
- 输出上限：WorkBuddy 在按模型「高级」里设置输入/输出 token 上限；其他客户端的输出上限将随各自的高级配置提供，未设置时使用客户端默认。第三步不再放置全局输出上限，保持“确认 + 开始”的简洁。
- WorkBuddy 选中后，「选择模型」弹层中每行显示能力标签（工具/图片/思考），已选行可点击「设为首选」指定首选模型，右侧提供「高级」按钮按该模型单独配置工具调用、图片输入、思考模式、仅思考模式、允许关闭思考、自定义协议、OpenAI Responses API、默认/支持的思考强度以及输入/输出 token 上限；「按推荐设置能力」会按模型名称自动填好推荐配置，高级弹层内也有「使用推荐」。未配置的模型仍按保守默认写入并保留已有字段。
- B/C 级（需手动或辅助配置）客户端卡片提供「配置引导」入口：弹层展示分步操作说明，并自动带入当前 Base URL 与已选首选模型，支持一键复制；「说明」按钮通过系统浏览器打开官方文档。
- Trae IDE 页面自动化只对 `internal/pageauto/recipes/trae-ide.yaml` 中 `versions` 精确登记的版本运行，配置前需关闭 Trae；配方按步骤拆分，新版本界面未变时只要把版本 `extends` 到共享基配方，局部变化时用 `overrides` 只覆盖变化的步骤；未登记版本自动回退手动引导。
- 一个客户端失败不影响其他客户端的独立事务，逐项报告结果。
- 完整设计文档见 [docs/ai-client-configurator-feasibility.md](docs/ai-client-configurator-feasibility.md)。

## 隐私

- 本工具不包含遥测、统计、崩溃上报或任何自动上传日志的功能。
- API Key 只在本工具进程内存中使用，不写入本工具自身的配置文件、日志；按操作写入目标客户端后由对应客户端保管，工具备份文件含写入时的 Key 副本（保存在客户端目录，最多保留 3 份）。
- 本机仅保存非秘密配置：上游 Base URL 与手动定位的客户端路径（`%APPDATA%\ai-client-configurator\config.json`）。
- 网络请求只会发往：用户填写的上游 Base URL、自动更新检查的 `gitee.com`。
- 详见 [PRIVACY.md](PRIVACY.md)。

## 免责声明

本软件是第三方开源工具，与 WorkBuddy、Codex CLI、Claude Code、Claude Desktop、Aider、Continue、Qoder、Trae 等客户端的官方厂商无任何关联，也未获得其授权或认可；相关名称与商标归各自权利人所有。本软件按“现状”提供，不提供任何明示或默示担保，使用风险由使用者自行承担。请在使用前阅读 [DISCLAIMER.md](DISCLAIMER.md)。

## 许可证

本项目采用 [MIT License](LICENSE) 开源。第三方依赖许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 构建与测试

依赖：Go 1.26+（Windows）、WebView2 运行时。

```bash
go build -trimpath -buildvcs=false -tags desktop,production -ldflags "-H windowsgui -s -w" -o bin/AI-Client-Configurator-V0.9.17.exe .
go test ./...
```

产物为单文件 exe，无需安装。项目根目录的 `rsrc_windows_amd64.syso` 内嵌了任务栏与窗口图标（`build/windows/icon.ico`，资源组 ID 3，与 Wails 约定一致），重新生成后需随源码一起保留。

云端构建同时使用 Gitee Go 与 GitHub Actions：Gitee Go 的 `.workflow/build.yml` 在推送 `main` 时校验构建，`.workflow/release.yml` 在推送 `V*` tag 时由 `scripts/ci-build.sh` 交叉编译并自动发布 Gitee 发行版；GitHub Actions 的 `.github/workflows/build.yml` 在推送 `main` 时校验构建，`.github/workflows/release.yml` 在推送 `V*` tag 时自动创建 GitHub Release，产物同为 exe、`SHA256SUMS.txt`、zip。

可选代码签名：`scripts/ci-build.sh` 编译完 exe 后检查签名变量，设置 `SIGN_PFX_BASE64`（PFX 证书文件的 Base64）或 `SIGN_PFX_PATH`（本地证书路径）且设置 `SIGN_PFX_PASSWORD`（证书密码）时，用 `osslsigncode` 做 SHA-256 签名并打时间戳（可用 `SIGN_TIMESTAMP_URL` 覆盖，默认 `http://timestamp.digicert.com`；`SIGN_PRODUCT_NAME` 默认 `AI Client Configurator`）；未设置时跳过，构建、哈希、zip 与自动更新流程不变。
