[![CI](https://github.com/devcxl/coding-plan-usage/actions/workflows/ci.yml/badge.svg)](https://github.com/devcxl/coding-plan-usage/actions/workflows/ci.yml)
[![Release](https://github.com/devcxl/coding-plan-usage/actions/workflows/release.yml/badge.svg)](https://github.com/devcxl/coding-plan-usage/actions/workflows/release.yml)

# Coding Plan Usage

一个用 [MyGo 1.0](https://github.com/egoist/mygo) 原生 UI 写的托盘仪表盘，集中查看三家 Coding Plan 的订阅用量：

| 供应商 | 展示内容 | 用量接口 |
| --- | --- | --- |
| **OpenCode Go** | 5 小时 / 每周 / 每月窗口百分比与重置倒计时 | `GET https://opencode.ai/zen/go/v1/usage` |
| **OpenDesign** | Design Plan 的 5 小时 / 7 天窗口（美元或 credits）、钱包余额、套餐 | `GET /api/v1/workspaces/{id}/billing/preflight`、`GET /api/v1/billing/summary` |
| **Command Code** | 5 小时 / 每周窗口、月度 Credits、额外余额、套餐名 | `GET /v1/billing/credits`、`GET /v1/billing/subscriptions`（旧账号回退 `/alpha/*`） |

查询逻辑参考了以下项目中这三家的实现：

- [yetone/magpie](https://github.com/yetone/magpie) 与 [magpie-community/plugins](https://github.com/magpie-community/plugins) 的 `opendesign`、`commandcode` 插件
- [farion1231/cc-switch](https://github.com/farion1231/cc-switch) 的 `src-tauri/src/services/coding_plan.rs`

## 功能

- 托盘图标：三条进度条分别代表三家用量，颜色随使用率变化（绿 < 75%，黄 75–90%，红 ≥ 90%），Tooltip 显示摘要。
- 左键点击托盘图标显示/隐藏窗口；Linux 右键托盘图标可「打开仪表盘 / 立即刷新 / 退出」。
- 原生界面（无 WebView）：每家一张卡片，显示套餐、进度条、已用百分比、额度明细、重置倒计时与余额。
- **多账号**：三家都支持配置多个账号；同一供应商的多个账号显示在一张卡片里，各自独立显示套餐、进度条、错误与余额。托盘图标、Tooltip 和摘要按该供应商所有账号中最高使用率计算。
- **可折叠卡片**：点击供应商卡片标题即可折叠/展开该供应商，折叠状态保存在 `~/.config/coding-plan-usage/ui-state.json`。
- **三家都支持应用内添加账号**（无需手动运行脚本或编辑配置文件，账号保存在 `~/.config/coding-plan-usage/accounts.json`）：
  - **OpenDesign**：「＋ 登录 OpenDesign 账号」→ 浏览器设备授权（显示确认码）→ 自动保存并刷新。
  - **Command Code**：「＋ 登录 Command Code 账号」→ 打开 Command Code Studio 批准这台设备 → 本地回调接收 API Key → 自动保存并刷新。
  - **OpenCode Go**：「＋ 添加 OpenCode Go 账号」→ 在弹窗里粘贴 OpenCode Go API Key（可一键打开 OpenCode Console）；OpenCode Go 没有自己的 OAuth，用量接口只接受 API Key。
- 自动刷新（默认 300 秒，可配置），也可以点「刷新」或按 `Ctrl/Cmd+R` 手动刷新。
- 缺少凭据、网络失败、登录失效、无订阅或部分接口失败都会在对应卡片上明确提示，不伪造 0 用量。

## 凭据来源

凭据来源规则：

- **应用配置文件**是推荐来源，每个供应商可以配置多个账号（数组）；配置里该供应商有有效账号时，不再自动读取工具自己的登录文件。
- **环境变量**会作为额外账号加入（与其他账号重复的 Key 自动去重）。
- 配置里该供应商没有有效账号时，自动读取各工具的登录文件（可能发现多个账号）。

> 详细的逐步配置方法、多账号示例、各工具登录文件格式、`curl` 验证命令和故障排查见 [docs/credentials.md](docs/credentials.md)。

| 供应商 | 环境变量（追加一个账号） | 配置账号字段 | 自动读取的本机登录文件 |
| --- | --- | --- | --- |
| OpenCode Go | `OPENCODE_GO_API_KEY` | `name`、`apiKey` | `~/.local/share/opencode/auth.json` 中所有带 `opencode` 的 API Key（优先 `opencode-go`） |
| OpenDesign | `OPENDESIGN_CONTROL_KEY`、`OPENDESIGN_WORKSPACE_ID` | `name`、`controlKey`、`workspaceId` | `~/.amr/config.json` 的所有 `profiles`（`prod` 优先，可带 `workspaceId` 与邮箱） |
| Command Code | `COMMANDCODE_API_KEY` | `name`、`apiKey` | `~/.commandcode/auth.json` 的 `apiKey`（`commandcode login` 写入） |

OpenDesign 读取额度需要账号的 **control key**（`vela_ctrl_…`），`sk-amr-…` runtime key 无法查询 Design Plan；如果账号有多个工作区，可在配置文件里指定 `workspaceId`。

### 配置文件

路径：`~/.config/coding-plan-usage/config.json`（也可用 `CODING_PLAN_USAGE_CONFIG` 指定其他路径）。

```json
{
  "refreshSeconds": 300,
  "opencode": [
    { "name": "个人", "apiKey": "sk-..." },
    { "name": "工作", "apiKey": "sk-..." }
  ],
  "opendesign": [
    { "name": "个人", "controlKey": "vela_ctrl_...", "workspaceId": "" },
    { "name": "工作", "controlKey": "vela_ctrl_...", "workspaceId": "your-workspace-id" }
  ],
  "commandcode": [
    { "name": "主号", "apiKey": "..." },
    { "name": "小号", "apiKey": "..." }
  ]
}
```

- 每个供应商是账号数组；`name` 是显示名称（可省略，多账号时会自动标成「账号 1」「账号 2」）。
- 兼容旧版单对象写法，例如 `"opencode": { "apiKey": "sk-..." }` 等价于只有一个账号。
- `refreshSeconds` 会被限制在 30–3600 秒之间；缺失的文件或字段会被忽略。空 `apiKey`/`controlKey` 的条目会被跳过。
- 配置文件模板见 [`config.example.json`](config.example.json)。
- 应用内登录添加的 OpenDesign 账号保存在 `~/.config/coding-plan-usage/accounts.json`，与 `config.json` 和桌面端 `~/.amr/config.json` 的账号自动合并（按 control key 去重）。
- Linux 下默认使用 CPU 渲染器（`MYGO_GPU=0`），避开 MyGo 1.0 beta 的 Vulkan 交换链在连续调整窗口大小后卡死的问题；需要 GPU 加速时可设置 `MYGO_GPU=1` 启动。

## 安装

从 [GitHub Releases](https://github.com/devcxl/coding-plan-usage/releases) 下载对应平台的安装包：

- **Arch Linux / Manjaro**：`sudo pacman -U coding-plan-usage-<version>-1-x86_64.pkg.tar.zst`。也可以下载 `PKGBUILD`、`coding-plan-usage-<version>-linux-amd64.tar.gz` 和两个图标 PNG 到同一目录，执行 `makepkg -si` 自行构建。
- **Debian / Ubuntu**：`sudo apt install ./coding-plan-usage_<version>_amd64.deb`
- **Fedora / RPM**：`sudo dnf install ./coding-plan-usage-<version>-1.x86_64.rpm`
- **其他 Linux**：解压 `coding-plan-usage-<version>-linux-amd64.tar.gz`，运行 `sh install.sh`。
- **macOS / Windows**：分别使用 `.dmg` 和 `-setup-*.exe`。

## 开发与构建

需要 Go 1.27+。项目把 MyGo CLI 固定为 Go tool（`go.mod` 中的 `tool`），无需额外安装：

```sh
go tool mygo dev        # 开发运行（热重载）
go test ./...           # 单元测试 + 原生 UI 测试（不需要显示器）
go test -race ./...     # 竞态检查
go tool mygo vet .      # 原生 UI 静态检查
go tool mygo build      # 打包 deb / rpm / tar.gz / PKGBUILD 等
```

发布产物位于 `build/linux-amd64/`（或对应平台目录）。

### 用自动化调试界面

`automation_e2e.go` 在 `e2e` 构建标签下链接 MyGo 的自动化插件：

```sh
go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation@v1.0.0-beta.14
go build -tags e2e -o /tmp/coding-plan-usage .
MYGO_AUTOMATION=/tmp/cpu.sock /tmp/coding-plan-usage &
MYGO_AUTOMATION=/tmp/cpu.sock mygo-automation open
MYGO_AUTOMATION=/tmp/cpu.sock mygo-automation snapshot
```

## 代码结构

包依赖关系与分层规范见 [`docs/package-dependency-graph.md`](docs/package-dependency-graph.md)，由 `layers_test.go` 自动校验。

| 包 | 文件 | 职责 |
| --- | --- | --- |
| 根包 `main` | `main.go` | 应用入口、托盘应用激活策略 |
| 根包 `main` | `app.go` | 状态信号、刷新调度、托盘图标/Tooltip/菜单、窗口与托盘交互 |
| 根包 `main` | `view.go` | MyGo 原生 UI 视图：标题栏与三张供应商卡片 |
| 根包 `main` | `opendesign_login.go` | 应用内登录弹窗与 OpenDesign 设备授权流程 |
| 根包 `main` | `commandcode_login.go` | Command Code 浏览器登录（本地回调接收 API Key） |
| 根包 `main` | `opencode_login.go` | OpenCode Go API Key 录入与保存 |
| 根包 `main` | `automation_e2e.go` | `e2e` 构建标签下的 MyGo 自动化插件入口 |
| `internal/providers` | `providers.go`、`opauth.go` | 三家用量 HTTP 请求、响应解析、错误处理、OpenDesign 设备授权 HTTP 接口 |
| `internal/config` | `config.go` | 配置文件、`accounts.json`、环境变量、工具登录文件的凭据解析与保存、UI 状态持久化 |
| `internal/model` | `model.go`、`format.go` | 共享数据结构、供应商定义、纯展示格式化辅助 |
| 各包 | `*_test.go` | 解析/请求/配置/格式化测试、`ui.NewTester` 视图测试与分层依赖测试 |

## 说明

- OpenCode Go 的 `/zen/go/v1/usage` 与 Command Code 的 `/alpha` 控制面接口是未公开/半公开接口，响应形态变化时卡片会明确报错而不是展示错误数据；兼容逻辑参考了 cc-switch 和 magpie 插件的解析方式。
- Linux 托盘使用 StatusNotifierItem，面板需要支持它（GNOME 需 AppIndicator 扩展）。没有托盘宿主时窗口仍可正常使用。
