# 包依赖图与分层

本项目的 Go 包按单向分层组织。**依赖只能从高层指向低层**，同层之间不互相依赖，低层不得导入高层。新增或调整包时，必须同步更新本文档与 `layers_test.go` 中的分层表，否则测试会失败。

## 分层总览

| 层级 | 包 | 职责 | 允许依赖 |
| --- | --- | --- | --- |
| L2 应用/界面层 | `github.com/devcxl/coding-plan-usage`（`package main`） | 应用状态与调度、托盘与窗口、MyGo 原生视图、应用内登录弹窗、程序入口 | L1、L0、标准库、第三方库 |
| L1 适配层 | `internal/providers` | 三家供应商的 HTTP 用量请求、响应解析、错误处理；OpenDesign 设备授权 HTTP 接口 | L0、标准库 |
| L1 适配层 | `internal/config` | `config.json`、`accounts.json`、环境变量、工具登录文件的凭据解析与保存；UI 折叠状态持久化 | L0、标准库 |
| L0 领域模型层 | `internal/model` | 供应商/账号/窗口/配置数据结构、供应商固定顺序、百分比/重置时间格式化 | 仅标准库 |

## 依赖关系图

```mermaid
graph TD
    APP["L2 应用/界面层<br/>github.com/devcxl/coding-plan-usage (package main)"]
    PROV["L1 适配层<br/>internal/providers"]
    CONF["L1 适配层<br/>internal/config"]
    MODEL["L0 领域模型层<br/>internal/model"]

    APP --> PROV
    APP --> CONF
    APP --> MODEL
    PROV --> MODEL
    CONF --> MODEL
```

依赖方向自上而下，禁止出现指向上一层或同层的箭头：

```text
L2 (main) ──> L1 (providers, config) ──> L0 (model)
```

## 各包内容

### L2 `github.com/devcxl/coding-plan-usage`（`package main`）

| 文件 | 内容 |
| --- | --- |
| `main.go` | 程序入口、MyGo 应用初始化、状态文件路径接入 |
| `app.go` | 状态信号、刷新调度、托盘图标/Tooltip/菜单、窗口与折叠状态 |
| `view.go` | MyGo 原生 UI 视图与供应商卡片 |
| `opendesign_login.go` | OpenDesign 设备授权登录弹窗与轮询流程 |
| `commandcode_login.go` | Command Code 浏览器回调登录流程 |
| `opencode_login.go` | OpenCode Go API Key 录入与保存 |
| `automation_e2e.go` | `e2e` 构建标签下的自动化插件入口 |
| `*_test.go` | 视图、登录流程与分层约束测试 |

允许导入 `internal/config`、`internal/providers`、`internal/model` 及外部库。

### L1 `internal/providers`

| 文件 | 内容 |
| --- | --- |
| `providers.go` | `UsageClient`、三家供应商用量抓取与解析、账号标签与公共 HTTP/JSON 辅助 |
| `opauth.go` | OpenDesign 设备授权与令牌轮询接口 |
| `providers_test.go` | 用量解析、请求、错误处理与多账号测试 |

只允许导入 `internal/model` 与标准库。

### L1 `internal/config`

| 文件 | 内容 |
| --- | --- |
| `config.go` | 配置文件解析、环境变量、工具登录文件读取、托管账号 `accounts.json`、UI 状态读写 |
| `config_test.go` | 多账号、旧格式兼容、自动发现、刷新间隔钳制、托管账号合并测试 |

只允许导入 `internal/model` 与标准库。与 `internal/providers` 同层，二者不得互相导入。

### L0 `internal/model`

| 文件 | 内容 |
| --- | --- |
| `model.go` | `Config`、账号与状态数据结构、供应商定义与顺序、`FirstNonEmpty` |
| `format.go` | `PercentText`、`ResetText`、`MaxUsed` 等纯展示辅助 |
| `format_test.go` | 格式化测试 |

只允许导入标准库，不得导入本项目其他包。

## 约束与验证

`layers_test.go` 中的 `TestPackageDependencyLayers` 会执行 `go list -json ./...` 并检查：

1. 模块内每个包都必须在分层表中登记，新包未登记即失败。
2. 包导入的每个模块内包也必须已登记。
3. 模块内导入必须满足 `来源层 > 目标层`，禁止同层依赖、反向依赖和跨层环。
4. 分层表不允许指向不存在的包，避免文档与代码漂移。

验证命令：

```sh
go test ./...
go test -run TestPackageDependencyLayers -v .
```
