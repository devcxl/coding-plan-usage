# 凭据配置指南（支持多账号）

Coding Plan Usage 支持为 **OpenCode Go、OpenDesign、Command Code** 各配置多个账号。凭据来源规则：

1. **应用内添加账号 / 配置文件**：三张卡片里都有添加账号按钮——OpenDesign 设备授权、Command Code 浏览器授权、OpenCode Go 粘贴 API Key；保存到 `accounts.json` 后与手写的 `config.json` 合并，每个供应商是账号数组，用 `name` 区分。
2. **环境变量**：作为额外账号加入；与其他账号相同的 Key 自动去重。适合临时测试或只用一个账号。
3. **各工具自己的本机登录文件**：只读，不修改原文件。OpenCode Go / Command Code 在应用没有配置任何账号时自动读取；OpenDesign 的 `~/.amr/config.json` profiles 始终与配置合并（按 control key 去重）。

多家供应商、多个账号可以混用不同来源。

> 安全提示：配置文件里是明文密钥，建议 `chmod 600`，不要提交到 Git、不要贴到聊天或日志里。本应用不会在日志、界面错误信息中输出密钥。

---

## 1. 应用配置文件（推荐，多账号）

创建目录并复制示例模板：

```sh
mkdir -p ~/.config/coding-plan-usage
cp config.example.json ~/.config/coding-plan-usage/config.json
chmod 600 ~/.config/coding-plan-usage/config.json
```

每个供应商都是**账号数组**，每个账号一个对象：

```json
{
  "refreshSeconds": 300,
  "opencode": [
    { "name": "个人", "apiKey": "sk-..." },
    { "name": "工作", "apiKey": "sk-..." }
  ],
  "opendesign": [
    { "name": "个人", "controlKey": "vela_ctrl_...", "workspaceId": "" },
    { "name": "工作区 B", "controlKey": "vela_ctrl_...", "workspaceId": "ws-b" }
  ],
  "commandcode": [
    { "name": "主号", "apiKey": "..." },
    { "name": "小号", "apiKey": "..." }
  ]
}
```

字段说明：

| 字段 | 说明 |
| --- | --- |
| `refreshSeconds` | 自动刷新间隔（秒），限制在 30–3600，默认 300 |
| `name` / `label` | 账号显示名称，可省略；同一供应商有多个账号且未命名时自动显示为「账号 1」「账号 2」…… |
| `opencode[].apiKey` | OpenCode Go 的 API Key |
| `opendesign[].controlKey` | OpenDesign 账号的 control key（`vela_ctrl_...`） |
| `opendesign[].workspaceId` | 可选；不填时自动取账号当前活跃工作区 |
| `commandcode[].apiKey` | Command Code 的 API Key |

注意事项：

- 只配置其中一两家也可以，其它数组留空即可；未配置的卡片会显示缺少什么。
- 数组里 `apiKey` / `controlKey` 为空的条目会被跳过，所以直接复制空模板也能运行。
- 兼容旧版单对象写法，例如 `"opencode": { "apiKey": "sk-..." }` 等价于只有一个账号。
- 同一供应商的多个账号会显示在同一张卡片里：卡片右上角显示「N 个账号」，每个账号有独立的小标题、套餐标签、进度条和错误提示。
- 托盘图标与 Tooltip 每个供应商只画一条/显示一个数，取该供应商**所有账号中的最高使用率**。
- 修改配置后不用重启：下一次刷新（或点「刷新」、右键托盘「立即刷新」）会重新读取配置。
- 如需把配置放到别处，可用环境变量 `CODING_PLAN_USAGE_CONFIG=/path/to/config.json` 指定。
- 配置如果写错 JSON 语法，会被当作没有配置文件，继续尝试环境变量和工具登录文件；保存前可用 `python3 -m json.tool ~/.config/coding-plan-usage/config.json` 校验。

> 注意：如果配置文件里某个供应商已经写了至少一个有效账号，该供应商就**不会**再自动追加工具登录文件里的账号。想同时使用两种来源，可把它们都写进数组，或依赖环境变量追加。

---

## 2. OpenCode Go

### 需要什么

每个账号需要一个 **OpenCode Go 订阅** 对应的 API Key。用量接口是：

```
GET https://opencode.ai/zen/go/v1/usage
Authorization: Bearer <API Key>
```

它只接受 `Authorization: Bearer`，不要用别的 Key（例如 OpenCode Zen 按量付费 Key 或其它供应商的 Key）。

### 获取 Key

1. 在 OpenCode Console 为每个账号订阅 OpenCode Go。
2. 在 Console 中创建 API Key（通常以 `sk-` 开头）。
3. 任选下面一种方式交给本应用。

### 方式 A：应用内添加 API Key（推荐）

OpenCode Go 的用量接口 `/zen/go/v1/usage` 只接受 API Key，**OpenCode Go 没有自己的 OAuth 登录**（OpenCode CLI 里的 Console 登录是 Console 账号流程，也不会直接给 Go 用量查询提供密钥）。所以应用内提供的是简单的 API Key 录入弹窗：

1. 展开 OpenCode Go 卡片，点击 **「＋ 添加 OpenCode Go 账号」**。
2. 点击弹窗里的「打开 Console」（或手动打开 <https://opencode.ai/console>），在 Console 里创建 Go API Key（v2 Console 通常在 Settings → 点击账号名 → Create；Keys 页的 `oc_sk_` workspace key 不适用于 Go）。
3. 把 Key 粘贴到弹窗，账号名称可选，点「保存」。应用会验证并刷新用量，账号保存到 `~/.config/coding-plan-usage/accounts.json`。

多账号重复这一步即可。下面配置文件方式仍然可用，两者会自动合并去重。

### 方式 B：应用配置文件（多账号）

```json
{
  "opencode": [
    { "name": "个人", "apiKey": "sk-..." },
    { "name": "工作", "apiKey": "sk-..." }
  ]
}
```

### 方式 C：环境变量（追加一个账号）

```sh
export OPENCODE_GO_API_KEY="sk-..."
```

环境变量账号显示名为「环境变量」，如果与配置文件里某个账号 Key 相同则不会重复添加。多个账号请用配置文件。

### 方式 D：复用 OpenCode 自己的登录（自动读取）

执行过 `opencode auth login` 并选择 OpenCode Go 后，OpenCode 会把 Key 写入：

```
~/.local/share/opencode/auth.json
```

（如果设置了 `XDG_DATA_HOME`，路径是 `$XDG_DATA_HOME/opencode/auth.json`。）

文件内容是「供应商 ID → 凭据」的映射：

```json
{
  "opencode-go": { "type": "api", "key": "sk-..." },
  "opencode-go-work": { "type": "api", "key": "sk-..." }
}
```

当 `opencode` 配置数组为空时，本应用会读取该文件中**所有**名字包含 `opencode` 且有 Key 的条目，按 `opencode-go` 优先、其次名字含 `opencode` 且含 `go`、再次 `opencode`、最后其它 `opencode` 条目的顺序排列，条目 ID 作为账号名。相同 Key 只保留一次。

### 常见问题（每个账号独立显示）

| 界面提示 | 原因与处理 |
| --- | --- |
| 未配置 API Key / 该账号的 apiKey 为空 | 该供应商没有任何有效账号。检查配置文件路径、环境变量是否在启动应用的 shell 中生效。 |
| API Key 有效，但没有 OpenCode Go 订阅 (HTTP 403) | 该账号 Key 可用但没订阅 Go，或填成了 Zen / 其它 Key；到该账号的 Console 确认订阅并重新创建 Go Key。 |
| API Key 无效或已过期 (HTTP 401) | 该账号 Key 被撤销或填错，重新生成后更新对应条目。 |
| 返回了无法识别的用量数据 | 上游 `/zen/go/v1/usage` 响应格式变化，需要更新应用解析逻辑。 |

多账号时，某一个账号出错只影响它自己的那一段，其他账号照常显示。

### 手动验证（可选）

```sh
curl -sS https://opencode.ai/zen/go/v1/usage \
  -H "Authorization: Bearer $OPENCODE_GO_API_KEY" \
  -H "Accept: application/json"
```

正常会返回 `usage.rolling` / `usage.weekly` / `usage.monthly` 三个窗口的 `percent` 和 `resetsAt`。

---

## 3. OpenDesign

### 需要什么

每个账号需要：

- OpenDesign 账号的 **control key**（以 `vela_ctrl_` 开头），用于读取 Design Plan 额度和账单摘要。
- 可选的工作区 ID（`workspaceId`）：不填时应用会自动读取该 control key 对应账号的当前活跃工作区；多工作区账号想查看指定工作区时填写。

> 注意：**不能**用 `sk-amr-...` 这类 runtime key 查询额度。Runtime key 只用于模型调用，`amr-api` 控制面不接受它。如果你在 magpie 插件里用 API Key 方式登录，是读不到 Design Plan 额度的，需要账号登录的 control key。

### 方式 A：应用内一键登录（推荐，无需脚本）

在应用里展开 OpenDesign 卡片，点击 **「＋ 登录 OpenDesign 账号」**：

1. 应用会向 OpenDesign 申请设备授权，并自动在浏览器打开授权页面（同时显示确认码）。
2. 在浏览器里确认后，应用自动拿到 `controlKey`（`vela_ctrl_...`）和账号邮箱。
3. 账号自动保存到 `~/.config/coding-plan-usage/accounts.json`，界面立即刷新，新账号出现在 OpenDesign 卡片里。

每个账号点一次即可；如果浏览器没有自动打开，弹窗里有「在浏览器中打开」和「复制链接」按钮。想登录另一个账号时，直接再点一次按钮，在浏览器里切换到对应账号确认即可。登录过程不需要手动接触 `vela_ctrl_...`。

> 应用内登录只保存 `controlKey`，不会保存或展示 `runtimeKey`；配置文件权限为 600。

### 方式 B：应用配置文件（多账号 / 多工作区）

```json
{
  "opendesign": [
    { "name": "个人", "controlKey": "vela_ctrl_账号A", "workspaceId": "" },
    { "name": "工作区 B", "controlKey": "vela_ctrl_账号A", "workspaceId": "ws-b" },
    { "name": "另一个账号", "controlKey": "vela_ctrl_账号B", "workspaceId": "" }
  ]
}
```

同一个 controlKey 可以配合不同 `workspaceId` 写多条，分别查看不同工作区的额度。

### 方式 C：环境变量（追加一个账号）

```sh
export OPENDESIGN_CONTROL_KEY="vela_ctrl_..."
export OPENDESIGN_WORKSPACE_ID="..."   # 可选，只给这一个环境变量账号使用
```

如果只设置了 `OPENDESIGN_WORKSPACE_ID` 而没有设置 `OPENDESIGN_CONTROL_KEY`，它会应用到当前第一个 OpenDesign 账号（若该账号还没指定 `workspaceId`）。

### 方式 D：复用 OpenDesign 桌面端登录（自动读取）

先登录 OpenDesign 桌面端，确认本机存在：

```
~/.amr/config.json
```

该文件大致结构：

```json
{
  "profiles": {
    "prod": {
      "controlKey": "vela_ctrl_...",
      "runtimeKey": "sk-amr-...",
      "user": { "email": "you@example.com" },
      "workspace": { "id": "ws-default" }
    }
  }
}
```

本应用只读该文件的**所有 profiles**：`prod` 排在最前，其余按名字排序；每个 profile 有 `controlKey` 就作为一个账号。账号名优先取 `user.email`；`workspaceId` 依次尝试 `workspaceId`、`activeWorkspaceId`、`workspace.id`。

OpenDesign 账号始终**合并**：`config.json` + 应用内登录保存的 `accounts.json` + 桌面端 `~/.amr/config.json` 的 profiles，按 control key 去重（显式配置/应用内登录的账号优先）。因此应用内登录新账号不会丢掉桌面端已有的账号。

另外，设备授权返回里还有一个 `runtimeKey`（`sk-amr-...`），它只用于模型推理，**不能**查询 Design Plan 额度；本应用只使用 `controlKey`（`vela_ctrl_...`）。

### 怎么获取 controlKey

优先用上面的**应用内一键登录**。其他方式：

1. **登录 OpenDesign 桌面端**：桌面端登录后会把机器绑定的凭据写到 `~/.amr/config.json`，应用自动读取：

   ```sh
   jq -r '.profiles.prod.controlKey' ~/.amr/config.json
   ```

   本应用会自动读取这里的 `controlKey`。如果是另一个 OpenDesign 账号，需要切换到该账号重新登录桌面端，或使用下面两种方式。

2. **运行 `vela login`**（OpenDesign CLI）：它走的是设备授权流程，在打开的页面批准即可。如果登录后没有生成 `~/.amr/config.json`，使用第 3 种方式。

3. **命令行设备授权（可选，调试/无图形界面时）**：本仓库自带脚本，走的就是应用内登录 / `vela login` / magpie 插件同款接口（`POST /api/v1/cli/device-authorizations` → 浏览器批准 → 轮询 token，返回 `controlKey` 和 `runtimeKey`）：

   ```sh
   ./scripts/opendesign-control-key.sh
   ```

   脚本会打印授权页面地址（`open-design.ai/cloud/cli/activate?...`）和确认码；在浏览器确认后，终端输出 `controlKey=vela_ctrl_...` 和可选 `workspaceId=...`。只需要 `curl` 和 `jq`。每个 OpenDesign 账号分别跑一次，就能拿到各自的 `controlKey`。

   如果已经用 magpie 插件登录过 opendesign，也可以从 magpie 的登录存储（`plugin-auth.json` 中的 `control` 字段）里找 `vela_ctrl_...`，或者直接再跑一次上面的脚本。

拿到后填入 `~/.config/coding-plan-usage/config.json`：

```json
{
  "opendesign": [
    { "name": "账号 A", "controlKey": "vela_ctrl_...", "workspaceId": "" }
  ]
}
```

> 注意区分：设备授权返回里还有一个 `runtimeKey`（`sk-amr-...`），它只用于模型推理，**不能**查询 Design Plan 额度。只取 `controlKey`（`vela_ctrl_...`）。

### 怎么获取 workspaceId

普通单工作区账号可以不填，应用会自动调用 `/api/v1/workspaces/current` 取当前工作区。多工作区账号可以用 control key 查询：

```sh
curl -sS https://amr-api.open-design.ai/api/v1/workspaces/current \
  -H "Authorization: Bearer $OPENDESIGN_CONTROL_KEY" \
  -H "Accept: application/json"
```

返回中的 `activeWorkspaceId` 或 `workspaceId` 就是可用值；也可以调用 `/api/v1/workspaces` 列出该账号的所有工作区。

### 常见问题（每个账号独立显示）

| 界面提示 | 原因与处理 |
| --- | --- |
| 未找到 OpenDesign 登录 / 该账号的 controlKey 为空 | 没有 `~/.amr/config.json`，也没有在配置/环境变量里填 `opendesign.controlKey`。 |
| 需要账号登录的 controlKey (vela_ctrl_…)，API Key 无法读取 | 填的是 `sk-amr-...` 之类的 Key，换成账号登录得到的 `vela_ctrl_...`。 |
| 登录已失效，请重新登录 (HTTP 401/403) | 该账号的 control key 失效或无权限，重新登录桌面端或重新获取 control key。 |
| 账号没有可用工作区 | 该 control key 对应账号没有工作区，检查账号或手动指定 `workspaceId`。 |
| 当前账号没有 Design Plan 额度，请求走钱包余额 | 读取成功，但该账号/工作区没有 Design Plan 订阅；仍会显示钱包余额。 |
| 账单摘要读取失败（警告） | preflight 已成功，只是 `/billing/summary` 失败（套餐名或 creditsPerUsd 可能缺失），额度窗口仍按 credits 显示。 |

### 手动验证（可选）

```sh
# 1. 取工作区 ID（若未手动填写）
WS=$(curl -sS https://amr-api.open-design.ai/api/v1/workspaces/current \
  -H "Authorization: Bearer $OPENDESIGN_CONTROL_KEY" | sed -n 's/.*"activeWorkspaceId":"\([^"]*\)".*/\1/p')

# 2. 查询 Design Plan 额度
curl -sS "https://amr-api.open-design.ai/api/v1/workspaces/$WS/billing/preflight" \
  -H "Authorization: Bearer $OPENDESIGN_CONTROL_KEY" \
  -H "x-vela-workspace-id: $WS" \
  -H "Accept: application/json"

# 3. 查询套餐与汇率
curl -sS https://amr-api.open-design.ai/api/v1/billing/summary \
  -H "Authorization: Bearer $OPENDESIGN_CONTROL_KEY" \
  -H "x-vela-workspace-id: $WS" \
  -H "Accept: application/json"
```

---

## 4. Command Code

### 需要什么

每个账号一个 Command Code API Key。用量接口（当前版本）：

```
GET https://api.commandcode.ai/v1/billing/credits
GET https://api.commandcode.ai/v1/billing/subscriptions
Authorization: Bearer <API Key>
```

旧账号或旧接口会自动回退到 `/alpha/whoami`、`/alpha/billing/credits`、`/alpha/billing/subscriptions`、`/alpha/usage/summary`，不需要手动配置。

### 获取 Key

1. **网页获取**：登录 [Command Code](https://commandcode.ai)，在 `Settings → Keys` 页面为每个账号创建 API Key。
2. **CLI 登录**：执行 `commandcode login`，CLI 会把当前账号的 Key 写入 `~/.commandcode/auth.json`，本应用会自动读取其中的 `apiKey`。
3. **手动填写**：把 Key 填到应用配置文件或环境变量。

### 方式 A：应用内浏览器登录（推荐）

Command Code 有和 CLI 一样的浏览器授权登录流程，应用已内置：

1. 展开 Command Code 卡片，点击 **「＋ 登录 Command Code 账号」**。
2. 应用会在本机 `127.0.0.1` 启动一次性回调服务，并自动打开 `commandcode.ai/studio/auth/cli` 授权页。
3. 在浏览器里批准这台设备的 Key 后，Command Code 会把新 Key 回调给应用，应用自动保存到 `~/.config/coding-plan-usage/accounts.json` 并刷新用量。

不需要安装 Command Code CLI，也不需要手动复制 Key。多账号重复点击即可，每次在浏览器里选择/登录对应账号。

### 方式 B：应用配置文件（多账号）

```json
{
  "commandcode": [
    { "name": "主号", "apiKey": "key-..." },
    { "name": "小号", "apiKey": "key-..." }
  ]
}
```

### 方式 C：环境变量（追加一个账号）

```sh
export COMMANDCODE_API_KEY="..."
```

### 方式 D：复用 Command Code CLI 登录（自动读取）

```sh
commandcode login
cat ~/.commandcode/auth.json   # 确认其中包含 apiKey 字段（注意不要泄露到公开场合）
```

当 `commandcode` 配置数组为空时，本应用读取该文件的 `apiKey`（或 `key`），显示名为「CLI 登录」。CLI 一次只能登录一个账号；多账号请用配置文件或网页 Key。

### 常见问题（每个账号独立显示）

| 界面提示 | 原因与处理 |
| --- | --- |
| 未配置 API Key / 该账号的 apiKey 为空 | 没有 `~/.commandcode/auth.json`，也没有在配置/环境变量里提供 Key。 |
| API Key 无效或已过期 (HTTP 401) | 该账号 Key 填错或被撤销，重新生成或重新 `commandcode login`。 |
| 没有访问权限或未订阅对应套餐 (HTTP 403) | Key 被拒绝访问账单接口，确认 Key 属于有效账号，或在 Studio 重新登录。 |
| 订阅已取消，到期后不再续费（警告） | 读取成功，只是订阅设置了 `cancelAtPeriodEnd`，到期后额度会停止。 |
| 返回了无法识别的额度数据 | 上游响应格式变化，需要更新解析逻辑。 |

### 套餐与窗口说明

- 应用会显示 `5 小时`、`每周` 窗口（如果套餐启用了窗口限制且 `windowLimits.limited` 为 true）。
- 月度额度显示在 `Credits` 窗口中：Go / GOAT / Pro 等套餐按 credits 计数；Ultra / Max 等按美元额度显示；另有购买的 credits 或赠送 credits 时，额外额度会显示在「余额」行。
- 套餐名按 `planId` 映射：`individual-go` → Go、`individual-goat` → GOAT、`individual-pro` / `individual-pro-v1` → Pro、`individual-max` → Max、`individual-ultra` → Ultra、`teams-pro` → Teams Pro、`individual-provider` → Provider。

### 手动验证（可选）

```sh
curl -sS https://api.commandcode.ai/v1/billing/credits \
  -H "Authorization: Bearer $COMMANDCODE_API_KEY" \
  -H "Accept: application/json"

curl -sS https://api.commandcode.ai/v1/billing/subscriptions \
  -H "Authorization: Bearer $COMMANDCODE_API_KEY" \
  -H "Accept: application/json"
```

---

## 5. 配置完成后如何确认

1. 启动应用（或点窗口右上角「刷新」），看对应卡片是否显示套餐、进度条和重置时间。
2. 多账号时，卡片标题右侧显示「N 个账号」，每个账号显示自己的名称/套餐/用量/错误。
3. 托盘 Tooltip 会更新为类似 `OpenCode Go 66% · OpenDesign 75% · Command Code 45%`（每个供应商取所有账号中的最高使用率）；未配置或全部出错的供应商显示 `—`。
4. 如果卡片仍显示未配置：
   - 确认应用进程能读到环境变量（从桌面启动器启动时，shell 里的 `export` 可能不生效，优先用配置文件）。
   - 确认配置文件路径是 `~/.config/coding-plan-usage/config.json`，或 `CODING_PLAN_USAGE_CONFIG` 指向正确。
   - 用上面对应供应商的 `curl` 命令确认每个 Key 本身可用。
5. 新增或删除账号后，下一次刷新会自动更新卡片；账号顺序与配置文件数组顺序一致。
