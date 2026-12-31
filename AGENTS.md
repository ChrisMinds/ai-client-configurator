# 项目约定

## 版本号与产物命名
- 版本号规则：`-V<主版本>.<次版本>`，可继续加数字，如 V0.7、V0.8、V1.0、V2.0；文件名、压缩包、窗口标题、界面角标统一使用 V 前缀。
- 当前版本定义在 `internal/app/app.go` 的 `Version`（不含 V，如 `"0.7"`）。
- 发布产物固定为：
  - `bin/AI-Client-Configurator-V<版本>.exe`
  - `bin/AI-Client-Configurator-V<版本>-win64.zip`（内含 exe、README 及许可/免责/隐私文档）
  - 固定名副本 `bin/AI-Client-Configurator-latest.exe`、`bin/AI-Client-Configurator-latest-win64.zip`（供 `releases/download/latest/<文件名>` 与 GitHub `releases/latest/download/<文件名>` 这类不写版本号的下载地址使用）
- 升版本步骤：
  1. 修改 `internal/app/app.go` 的 `Version` 与 `.workflow/release.yml` 的 `variables.RELEASE_TAG`；
  2. 重新生成图标与版本资源：`cd tools/versionres && go run . -icon ../../build/windows/icon.ico -version V<版本> -out ../../rsrc_windows_amd64.syso`；
  3. 构建：`go build -trimpath -buildvcs=false -tags desktop,production -ldflags "-H windowsgui -s -w" -o bin/AI-Client-Configurator-V<版本>.exe .`；
  4. 删除旧版本的 bin 产物，重新打包带版本号的 zip；
  5. 生成 `bin/SHA256SUMS.txt`（格式 `<sha256>  <文件名>`，包含版本号 exe 与 latest 别名 exe 两行），在 Gitee 创建 tag 为 `V<版本>` 的发行版，上传 exe、zip、latest 固定名副本与 `SHA256SUMS.txt`；
  6. 启动 exe 做冒烟验证，并检查文件属性中的 FileVersion / ProductVersion。

## 客户端适配基线

- 每个真机验收过的客户端在 `internal/clients/registry.go` 记录已验证版本：`VerifiedVersions` 保存全部已适配版本列表，`VerifiedVersion` 保存当前最新适配版本（只记录做过适配验收的 A 级客户端；B/C 手动客户端可留空）。
- 检测时优先取注册表卸载项的 `DisplayVersion`（Electron 客户端的用户可见版本），其次读 exe 文件版本，CLI shim 再回退 `<exe> --version`；随后与 `VerifiedVersions` 列表比较，匹配任意一个已适配版本即视为已验证，老版本客户端升级配置器后仍保持兼容、不提示未验证。
- 不在已验证版本列表中的版本只做黄色「版本未验证」提示并写入检测原因，不阻断 A 级文件适配；B/C 客户端按各自配置模式展示引导信息或页面自动化入口。
- WorkBuddy 会监听 `models.json` 变化并自动重载，运行中可直接写入（`RequiresClose` 为 false）；其余文件适配客户端仍需先关闭再写入。
- 适配新客户端或新版本后：把新版本追加到对应 `VerifiedVersions` 并更新 `VerifiedVersion` 为最新版本，不要删除已适配的老版本；同步更新 README 的「已验证版本」列与本文件说明；如有随版本变化的行为（如 Codex `wire_api`），在对应适配器内按检测到的版本分支处理。

## Claude Desktop（第三方推理模式）

- A 级自动适配，已验证版本 `20.3155.2`，配置目录 `%LOCALAPPDATA%\Claude-3p\configLibrary`。
- 写入 `_meta.json`（`appliedId` 指向 `<uuid>.json`）与配置：`inferenceProvider=gateway`、`inferenceCredentialKind=static`、`inferenceGatewayBaseUrl`（裸 origin）、`inferenceGatewayApiKey`、`inferenceGatewayAuthScheme=x-api-key`、`inferenceModels`（全部所选模型，首个为默认，按模型 ID 标注 `anthropicFamilyTier`）。
- 仅桌面版走官方第三方推理模式时生效；写入前必须关闭 Claude（进程按 `WindowsApps\Claude_*\app\Claude.exe` 路径识别，与 Claude Code CLI 的 `claude.exe` 区分），写入后重启应用加载配置；应用在 3P 模式下会用 Windows DPAPI 加密保存明文 Key，并因 `inferenceModels` 为完整模型 ID 跳过网关模型发现。已有其他推理提供方或其他网关地址时不覆盖。
- 桌面版是 MSIX 安装（`WindowsApps` 版本目录 + 执行别名），版本优先读包内 `Claude.exe` 文件版本，其次包目录版本号，最后回退 `Claude-Data\claude_*\config.json` 的 `updaterLastSeenVersion`。

## Qoder / Qoder CN（桌面端 BYOK）

- A 级自动适配，已验证版本：Qoder 桌面端 `0.6.8` / `0.6.13`（另兼容共用配置的 Qoder CLI `1.2.7`），Qoder CN 桌面端 `0.6.13`。配置目录 `%USERPROFILE%\.qoder` 与 `%USERPROFILE%\.qoder-cn`，适配器在 `internal/qoderconf`。
- 写入各自配置目录 `settings.json` 的 `providers.<qoder-custom-UUID>`：`baseUrl`（`/v1` 根）、`apiKey`、`type=openai-compatible`、`protocol=openai`、`authType=bearer`、`model`（首选模型）、`models[]`（`model`/`displayName`/`contextWindow`/`maxOutputTokens`/`capabilities`）。provider ID 由接口地址确定性派生（sha256 后置 v4 UUID 位），重复配置原地更新，不改动 `mcpServers`、`enabledPlugins` 与其它提供商。
- 要求客户端先登录 Qoder 账号（未登录不显示自定义模型）。客户端运行中可直接写入（`RequiresClose` 为 false）：实测 0.6.13 国际版与 CN 版在运行中写入后约 1 分钟内模型列表自动刷新（模型策略计数 +1，配置文件未被覆写；应用端自身写入走文件锁并在变更前重读 `settings.json`）；写入后在模型列表的 Custom 中选择，若约 1 分钟后仍未看到需提醒用户重启 Qoder / Qoder CN；全局当前模型选择没有稳定契约，不自动切换。
- 桌面端安装目录为 `%LOCALAPPDATA%\Programs\Qoder( CN)\.qoder-versions\<版本>\`，生效版本读取 `%LOCALAPPDATA%\Qoder( CN)\Qoder( CN) Launcher\state.ini`；版本号优先读 exe 同级 `resources/build-manifest.json` 的 `productVersion`。Qoder 条目在未发现桌面端时回退识别 `~/.qoder/bin/qodercli/qodercli.exe`。
- Qoder IDE（`C:\Program Files\Qoder IDE` / `C:\Program Files\Qoder`，VS Code 内核）不支持自定义第三方模型，检测时明确排除（路径判断见 `isQoderIDEExecutablePath`）。
- 适配新版本后按 `VerifiedVersions` 追加；若 Qoder 调整 `providers` 结构或新增必填字段，需要重新核对 0.6.13 安装包 `app.asar` 中的 provider 保存逻辑与界面验证。

## 页面自动化（Trae IDE）

- Trae IDE 使用 CDP 页面自动化（B 辅助级，非 A 级文件适配）：`internal/pageauto` 启动客户端时附带 `--remote-debugging-port`，按配方在「设置 → 模型」添加或更新自定义模型「AI 客户端配置器 · 模型 ID」，等待连通性测试通过后关闭客户端；客户端运行中会跳过并提示先关闭。
- 配方文件为 `internal/pageauto/recipes/trae-ide.yaml`，只对 `versions` 精确登记的版本运行，当前为 `3.6.38`（国际版）与 `3.4.46`（CN）；未登记版本跳过并回退到「配置引导」手动说明。
- 复用规则：公共步骤放在 `steps` 中按步骤 ID 引用；新版本界面与步骤没变时新增一个 `extends` 共享基配方的条目即可；只有个别步骤变化时在 `overrides` 里只覆盖变化步骤，不要复制整份流程。适配新版本后更新配方版本列表、`registry.go` 中的说明与 README。
- 页面自动化失败时要记录步骤与超时原因，且不得把 API Key 或页面表达式写入错误信息或日志；实测时双方账号会新增或更新对应自定义模型条目。

## 构建与运行注意
- Wails 应用必须使用 `-tags desktop,production`，否则启动会弹 "Wails applications will not build without the correct build tags"。
- `rsrc_windows_amd64.syso` 同时包含图标（资源组 ID 3，与 Wails 约定一致）和 Windows 文件属性版本信息，升版本时必须重新生成。
- API Key 只在本工具进程内存中使用，不写入本工具自身的配置文件或日志；按客户端契约写入目标客户端配置或其用户环境变量（Codex 使用 `AICC_API_KEY`），工具生成的客户端配置备份（`.aicc-backup-*`、Codex 环境变量备份 `env.aicc-backup-*`）会包含写入时的 Key，最多保留 3 份；仅 Base URL 与手动定位的客户端路径写入 `%APPDATA%\ai-client-configurator\config.json`。
- 界面布局约束：1180x800 默认窗口、整页不出现滚动条，新增控件优先放进现有步骤框或弹层。
- 自动更新源：Gitee Releases，仓库路径在 `internal/updater/config.go` 的 `RepoPath`（`owner/repo`）；接口 `GET https://gitee.com/api/v5/repos/<owner>/<repo>/releases/latest`，公开仓库匿名读取，无需也不应内嵌任何 Token。
- 自动更新要求发行版同时附带 exe 与 `SHA256SUMS.txt`；缺少校验文件或程序目录不可写时回退到打开发行页手动下载。
- 更新下载域名校验仅信任 `gitee.com` 及其子域名，且生产环境强制 HTTPS。
- `internal/updater/updater.go` 的 `apply-update.ps1` 必须保持纯 ASCII 并以 UTF-8 BOM 写入：Windows PowerShell 5.1 会把无 BOM 的 `.ps1` 按系统 ANSI（中文系统 GBK）解析，中文字符串会导致语法错误、脚本静默退出而不替换也不写失败标记。脚本需用 try/catch 兜底，任何失败写入 `apply-result.txt`（`CODE|source|message`）并在 `apply-update.log` 记录过程；更新包保存在 `%LOCALAPPDATA%\ai-client-configurator\updates\`。

## Gitee Go 云构建
- `.workflow/build.yml`：推送到 `main` 时运行测试并交叉编译 Windows exe，只产出制品不发布。
- `.workflow/release.yml`：推送 `V*` tag 时构建并调用 `release@gitee` 插件，自动创建/更新发行版并上传 exe、`SHA256SUMS.txt`、zip 及 `AI-Client-Configurator-latest.exe` / `-latest-win64.zip` 固定名副本。
- 构建逻辑在 `scripts/ci-build.sh`：Gitee Go 内置 `build@golang` 插件版本过旧，改用 `build@gcc` 的 Ubuntu 环境下载 Go 1.26.7；Linux runner 用 `GOOS=windows go test -exec=/bin/true ./...` 仅编译测试（项目依赖 Windows 包，不能直接在 Linux 运行），再用 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -tags desktop,production` 交叉编译。
- 版本号从 `internal/app/app.go` 的 `Version` 读取；发版前需提交 `release-notes/V<版本>.md`，`release.yml` 通过 `release-notes/${RELEASE_TAG}.md` 作为发行版说明（Release 插件从仓库 commit 读取文件，不读构建产物里的临时文件）。
- 流水线通过 `.workflow/release.yml` 顶部的 `variables.RELEASE_TAG` 把版本号传给 Release 阶段；每次升版本必须同步修改这个变量（`GITEE_PARAMS` 动态传参在 Gitee Go 上未生效，勿依赖）。`allowUpdate: true` 允许同标签重新发布时覆盖已有发行版。

## GitHub 镜像与双推送
- GitHub 镜像仓库：`https://github.com/ChrisMinds/ai-client-configurator`（账号 `ChrisMinds`，公开，默认分支 `main`）。应用内自动更新仍只认 Gitee，GitHub 只作代码与发行版镜像。
- 本地远端：`gitee` = `git@gitee.com:mintforge/ai-client-configurator.git`（SSH 密钥 `~/.ssh/id_ed25519_gitee`，`~/.ssh/config` 已配置 `Host gitee.com`）；`github` = `https://ChrisMinds@github.com/ChrisMinds/ai-client-configurator.git`（PAT 存在 Windows 凭据管理器，用户名 `ChrisMinds`，需 `repo`、`workflow` scope）；`publish` 同时推送两个仓库。`origin` 仍是旧 CNB 仓库，绝不推送。
- 发版：在 `release` 分支提交（新提交身份用 `ChrisMinds <375048039+ChrisMinds@users.noreply.github.com>`，不修改 git config），`git push publish release:main`，再打 tag 并 `git push publish V<版本>`；Gitee Go 与 GitHub Actions 各自构建并创建发行版，发版前同样先提交 `release-notes/V<版本>.md`。
- GitHub Actions：`.github/workflows/release.yml` 在 `V*` tag 触发，执行 `scripts/ci-build.sh` 后用 `gh release create` 上传 exe、zip、`SHA256SUMS.txt` 及 latest 固定名副本；`.github/workflows/build.yml` 在推送 `main` 时仅构建校验。可选代码签名对应 GitHub secrets `SIGN_PFX_BASE64` / `SIGN_PFX_PASSWORD` 与变量 `SIGN_TIMESTAMP_URL`，未配置则跳过。
- `scripts/ci-build.sh` 两端共用：检测到已装 1.26.7 时复用（GitHub Actions 的 setup-go），否则下载到 `RUNNER_TEMP`（Gitee Go）；仅在设置 `GITEE_PARAMS` 时写入 `RELEASE_TAG`。

## 开源发布前检查
- 仓库文件与对外代码中不得出现其他项目名称、内部代号、个人目录/用户名、真实 API Key、Token、Cookie 或生产数据。
- 本地 git 历史与 remote 中可能残留旧项目名/内部交接文档；对外发布必须使用干净历史（重新初始化或 orphan 分支的首个提交），不要把旧提交推送到公开仓库。
- 发布前确认 `LICENSE`、`DISCLAIMER.md`、`PRIVACY.md`、`THIRD_PARTY_NOTICES.md` 已同步，且版本号、`internal/updater/config.go` 的 `RepoPath` 已更新为真实 Gitee 仓库地址。
