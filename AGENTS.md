# 项目约定

## 版本号与产物命名
- 版本号规则：`-V<主版本>.<次版本>`，可继续加数字，如 V0.7、V0.8、V1.0、V2.0；文件名、压缩包、窗口标题、界面角标统一使用 V 前缀。
- 当前版本定义在 `internal/app/app.go` 的 `Version`（不含 V，如 `"0.7"`）。
- 发布产物固定为：
  - `bin/AI-Client-Configurator-V<版本>.exe`
  - `bin/AI-Client-Configurator-V<版本>-win64.zip`（内含 exe、README 及许可/免责/隐私文档）
- 升版本步骤：
  1. 修改 `internal/app/app.go` 的 `Version`；
  2. 重新生成图标与版本资源：`cd tools/versionres && go run . -icon ../../build/windows/icon.ico -version V<版本> -out ../../rsrc_windows_amd64.syso`；
  3. 构建：`go build -trimpath -buildvcs=false -tags desktop,production -ldflags "-H windowsgui -s -w" -o bin/AI-Client-Configurator-V<版本>.exe .`；
  4. 删除旧版本的 bin 产物，重新打包带版本号的 zip；
  5. 生成 `bin/SHA256SUMS.txt`（格式 `<sha256>  <文件名>`），在 Gitee 创建 tag 为 `V<版本>` 的发行版，上传 exe 与 `SHA256SUMS.txt`；
  6. 启动 exe 做冒烟验证，并检查文件属性中的 FileVersion / ProductVersion。

## 客户端适配基线

- 每个真机验收过的客户端在 `internal/clients/registry.go` 的 `VerifiedVersion` 记录基线版本（只记录做过适配验收的 A 级客户端和 Qoder IDE UI 自动化；B/C 手动客户端可留空）。
- 检测时优先取注册表卸载项的 `DisplayVersion`（Electron 客户端的用户可见版本），其次读 exe 文件版本，CLI shim 再回退 `<exe> --version`；随后与 `VerifiedVersion` 比较。
- 版本不一致时只做黄色「版本未验证」提示并写入检测原因，不阻断 A 级文件适配；Qoder IDE 的 UI 自动化对界面元素敏感，版本不一致或无法识别时直接跳过并要求手动配置。
- 适配新客户端或新版本后：更新对应 `VerifiedVersion`、README 的「已验证版本」列与本文件说明；如有随版本变化的行为（如 Codex `wire_api`），在对应适配器内按版本分支处理。

## 构建与运行注意
- Wails 应用必须使用 `-tags desktop,production`，否则启动会弹 "Wails applications will not build without the correct build tags"。
- `rsrc_windows_amd64.syso` 同时包含图标（资源组 ID 3，与 Wails 约定一致）和 Windows 文件属性版本信息，升版本时必须重新生成。
- API Key 只在内存中使用、不落盘；仅 Base URL 与手动定位的客户端路径写入 `%APPDATA%\ai-client-configurator\config.json`。
- 界面布局约束：1180x800 默认窗口、整页不出现滚动条，新增控件优先放进现有步骤框或弹层。
- 自动更新源：Gitee Releases，仓库路径在 `internal/updater/config.go` 的 `RepoPath`（`owner/repo`）；接口 `GET https://gitee.com/api/v5/repos/<owner>/<repo>/releases/latest`，公开仓库匿名读取，无需也不应内嵌任何 Token。
- 自动更新要求发行版同时附带 exe 与 `SHA256SUMS.txt`；缺少校验文件或程序目录不可写时回退到打开发行页手动下载。
- 更新下载域名校验仅信任 `gitee.com` 及其子域名，且生产环境强制 HTTPS。

## Gitee Go 云构建
- `.workflow/build.yml`：推送到 `main` 时运行测试并交叉编译 Windows exe，只产出制品不发布。
- `.workflow/release.yml`：推送 `V*` tag 时构建并调用 `release@gitee` 插件，自动创建/更新发行版并上传 exe、`SHA256SUMS.txt`、zip。
- 构建逻辑在 `scripts/ci-build.sh`：Gitee Go 内置 `build@golang` 插件版本过旧，改用 `build@gcc` 的 Ubuntu 环境下载 Go 1.26.7；Linux runner 用 `GOOS=windows go test -exec=/bin/true ./...` 仅编译测试（项目依赖 Windows 包，不能直接在 Linux 运行），再用 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -tags desktop,production` 交叉编译。
- 版本号从 `internal/app/app.go` 的 `Version` 读取；发版前需提交 `release-notes/V<版本>.md`，`release.yml` 通过 `release-notes/${RELEASE_TAG}.md` 作为发行版说明（Release 插件从仓库 commit 读取文件，不读构建产物里的临时文件）。
- 流水线通过 `GITEE_PARAMS` 把算出的 `RELEASE_TAG` 传给 Release 阶段。

## 开源发布前检查
- 仓库文件与对外代码中不得出现其他项目名称、内部代号、个人目录/用户名、真实 API Key、Token、Cookie 或生产数据。
- 本地 git 历史与 remote 中可能残留旧项目名/内部交接文档；对外发布必须使用干净历史（重新初始化或 orphan 分支的首个提交），不要把旧提交推送到公开仓库。
- 发布前确认 `LICENSE`、`DISCLAIMER.md`、`PRIVACY.md`、`THIRD_PARTY_NOTICES.md` 已同步，且版本号、`internal/updater/config.go` 的 `RepoPath` 已更新为真实 Gitee 仓库地址。
