---
title: 凭据引用与执行信任
---

[English](../credentials.md) · 简体中文

CtxFerry 存储和同步凭据**引用**，而不是凭据值。命名 Provider 描述一个保管库连接；SecretBinding 把一个别名指向一个确切条目。每台设备各自向其 Provider 进行身份验证，并且每台设备都要在 `exec` 交付值之前批准某个仓库中 Project 的 env。

## 添加 Provider

```sh
ctxferry provider add team --provider infisical --method universal-auth \
  --backend-project <infisical-project-id> --environment dev
ctxferry provider add vault --provider bitwarden --method personal
ctxferry provider list
```

Provider 的名称、类型、方法以及可选的默认后端项目和环境是共享的、非 Secret 的 Workspace 配置。会话则不是：参见[为此设备进行身份验证](#为此设备进行身份验证)。

## 绑定条目

`secret bind <alias> --from <reference>` 创建或更新绑定：

```sh
ctxferry secret bind openai --from infisical://team/agents#OPENAI_API_KEY
ctxferry secret bind password --from infisical://team/db#DB_PASSWORD \
  --resource app-db --purpose "Application login"
ctxferry secret bind admin --from infisical://team/db#DB_ADMIN \
  --resource pg --confirm-each-run
ctxferry secret bind deploy --from bitwarden://vault/<item-uuid>
ctxferry secret list
```

| 引用 | 条目 |
| --- | --- |
| `infisical://<provider>/<path>#<key>` | Provider 默认后端项目和环境中，该文件夹下的键。 |
| `infisical://<provider>/<project>/<env>/<path>#<key>` | 同上，用于没有默认值的 Provider。 |
| `bitwarden://<provider>/<item-uuid>` | 该确切登录项的密码。 |

不带 `--resource` 的绑定是**独立**凭据（例如 API 密钥），以 `{{secret.<alias>}}` 引用。带 `--resource <name>` 时，它属于该 [Resource](env-and-resources.md)，以 `{{secret.<resource>:<alias>}}` 引用；一个 Resource 可以带多个别名，例如 `app` 和 `admin`。子 Resource 若没有某个别名的绑定，则使用父 Resource 的。绑定会同步到 Project 的其他设备；值从不离开 Provider。

在 [env 模板](env-and-resources.md#设置-env)中引用绑定即可交付它：

```sh
ctxferry env set OPENAI_API_KEY '{{secret.openai}}'
```

`--confirm-each-run` 标记每次运行都必须批准的绑定，例如管理员登录；参见[执行信任](#执行信任)。

## 导入 env 文件

```sh
ctxferry secret import-env .env --scan-only
ctxferry secret import-env .env --from infisical://team/api --field DATABASE_URL \
  --field OPENAI_API_KEY --set-env
```

`--scan-only` 列出字段名。导入会为每个选定字段（默认为所有字段）在 `--from` 位置下以字段名为键创建一个 Provider 条目，并以小写字段名为别名绑定它（`DATABASE_URL` 变为 `database_url`）。别名会冲突的字段会在创建任何内容之前被拒绝。`--resource` 把绑定附加到某个 Resource，`--set-env` 还会在 Project 的 env 中映射每个字段，或用 `--variant <name>` 映射到某个变体的 env 中。仅在条目不存在时创建。如果一批导入中途失败，错误会在 `error.details.created` 中列出已创建的字段；使用 `--recover <field>` 再次导入，以根据文件校验已有条目并绑定它。

解析器接受 UTF-8 单行 `NAME=value` 赋值、可选的 `export`、注释和成对引号，拒绝重复名称、多行值和 shell 展开。导入需要能创建条目的 Provider，例如使用 Universal Auth 的 Infisical。

## 为此设备进行身份验证

身份验证按 Workspace、Device 和 Provider 分别进行。catalog 同步不需要 Provider 登录。

### Infisical US Cloud

个人会话需先用官方 Infisical CLI 登录，然后让 CtxFerry 采用其当前访问令牌：

```sh
infisical login
ctxferry provider add team --provider infisical --method personal
ctxferry provider login team
```

对于机器身份，通过你现有的受保护启动器提供 `INFISICAL_CLIENT_ID` 和 `INFISICAL_CLIENT_SECRET`，然后运行下面的命令。如果启动器还设置了 `CTXFERRY_INFISICAL_PROFILE`，登录只对该 Provider 使用客户端凭据：

```sh
ctxferry provider login team
```

两种登录方式都需要网络访问，并把得到的访问令牌存入操作系统的凭据存储。CtxFerry 会报告 `credential-storage-unavailable`，而不会写入明文令牌文件。Infisical 令牌过期后重新登录；服务端撤销或限制可能更早生效。

在没有密钥环的无头主机上，受保护启动器可以改为通过 `CTXFERRY_INFISICAL_ACCESS_TOKEN` 向 `secret status` 和 `exec` 提供当前机器令牌。它还必须把 `CTXFERRY_INFISICAL_WORKSPACE_ID`、`CTXFERRY_INFISICAL_DEVICE_ID` 和 `CTXFERRY_INFISICAL_PROFILE` 设为确切的本地 ID 和 Provider 名称。用 `ctxferry init --json` 查找这些 ID。该受限令牌仍由启动器控制，不会传给子进程。

### Bitwarden Password Manager

安装官方 `bw` 可执行文件，在此设备上登录并解锁 Bitwarden，并通过受保护环境提供得到的 `BW_SESSION`。把 Provider 命名为 `default`，或把 `CTXFERRY_BITWARDEN_PROFILE` 设为 Provider 名称。要把解锁密钥采用到操作系统凭据存储中，运行：

```sh
ctxferry provider add default --provider bitwarden --method personal
ctxferry provider login default
```

对于无头状态检查和 `exec`，受保护启动器可以提供 `BW_SESSION`，以及限定到确切本地安装的 `CTXFERRY_BITWARDEN_WORKSPACE_ID`、`CTXFERRY_BITWARDEN_DEVICE_ID` 和 `CTXFERRY_BITWARDEN_PROFILE`。启动器必须独立建立有效的解锁会话；仅用 API 密钥登录通常无法解密保管库。

Bitwarden 分别报告登录、解锁和会话有效性。有效的密钥可以离线读取之前同步过的保管库条目，但这不能证明当前服务器访问权限或数据新鲜度。Infisical 不报告离线读取能力。两个 Provider 的身份验证材料都不会进入同步或子进程环境。

## 在不暴露值的情况下检查状态

```sh
ctxferry secret status --json
ctxferry secret status app-db:password --variant staging --json
```

不带别名时，`secret status` 检查 env 引用的每个绑定，使用此处生效的变体（或 `--variant <name>`）；带别名时只检查该绑定。`secret list` 读取 catalog 元数据，不联系任何 Provider。请分别看待返回的事实：

| 字段 | 它确立的事实 |
| --- | --- |
| `binding` | 引用解析到了此 SecretBinding |
| `endpointStatus` | 绑定所属 Resource 在此设备上是否有端点 |
| `authenticated` | Provider 身份验证检查成功；`null` 表示未知 |
| `entryRetrievable` | 可以读取确切条目；不返回值 |
| `authentication`、`capabilities` | 与方法相关的登录详情，以及离线或执行能力 |

当每个被检查的 Secret 都可用时，`ready` 为 true。单个别名失败时返回其错误，报告位于 `error.details`。`binding-missing`、`binding-conflict`、`provider-not-found`、`authentication-required` 和 `secret-unavailable` 表示不同的情况；参见[诊断](diagnostics.md)。

## 执行信任

只有当此设备信任此仓库中 Project 的 env（连同生效的变体）时，`exec` 才会交付 Secret。先预览定义并检查，然后启用该确切预览：

```sh
ctxferry trust preview --json
ctxferry trust enable --preview <preview>
ctxferry trust enable --variant dameng --preview <preview>
```

信任按设备、Project、变体（基础 env 为空）和仓库区分：同一个 Git 克隆的所有 worktree 共享信任，而同一仓库的另一个克隆需要单独批准。被审查的定义包括生效的 env 模板、Project 子目录，以及该 env 可以交付的每个 SecretBinding 及其 Resource、信任模式、Provider 和定位符。状态为 `not-enabled`、`enabled`、`execution-definition-changed`，或在 env 不交付 Secret 时为 `not-required`。对于已变更的定义，比较 `definition`、`enabled` 和列出的 `changes`。

如果定义在预览后发生变化，`enable` 返回 `preview-stale`。在被审查字段发生同步或本地变更后，`exec` 会以 `execution-definition-changed` 停止，直到此设备重新预览并启用。升级到 schema v16 会改变信任格式，因此每台设备在升级后需要再启用一次信任。信任记录从不同步，也不包含在备份中。

### 每次运行确认

标记为 `--confirm-each-run` 的绑定从不仅凭信任就能交付。在交互式终端上，`exec` 打印命令、Resource 和定位符，并询问 `[y/N]`。没有终端时（例如 Agent），它以 `approval-required` 失败；`error.details.token` 标识该请求，由人来批准：

```sh
ctxferry trust pending --json
ctxferry trust grant                    # 在终端选择并确认
ctxferry trust grant <token>             # 下一次相同的运行
ctxferry trust grant <token> --ttl 30m   # 30 分钟内允许任何命令使用这组绑定（最多 1h）
ctxferry trust deny <token>              # 拒绝请求，也可传入预览 token
ctxferry trust log                       # 本设备最近的审批记录
```

不带 token 时，`trust grant` 只在交互式终端列出最近 10 分钟内的请求。即使只有一条，也必须明确回答 `[y/N]`。单次授权绑定工作目录、程序和完整参数列表，在读取密钥和渲染环境变量成功后才扣减。指定 `--ttl` 会放宽命令和目录限制，授权范围仍限同一仓库、变体、执行定义和绑定。

`trust pending` 列出最近一天内尚未答复的请求。Agent 重试时 `requestId` 保持不变，因此你仍可批准正在查看的请求。脚本可向 `trust grant` 或 `trust deny` 传入 `--request <requestId>`；如果该请求已有答复，命令会以 `approval-stale` 失败。

执行 `trust deny` 后的两分钟内，相同命令会以 `approval-denied` 失败，不再重复询问。如果改变主意，仍可运行 `trust grant <token>` 或 `trust enable`。

`trust log` 列出最近 30 天的审批决定，包括完整命令行和来源：`cli`、`exec-prompt`（`exec` 自身的提示）、`watch`（`trust watch`）、`claude-code-mcp` 或 `codex-mcp`（`ctxferry mcp` 的对话框），或 `pi-ui`（Pi）。代你运行这些命令的工具可通过 `CTXFERRY_APPROVED_VIA` 标明自己的名称。记录只保留在本设备上。

安装 `ctxferry hook install pi` 后，Pi 可在交互会话中显示最近两分钟内的本机请求。核对命令、目录、绑定和定位符后再选择单次、15 分钟或 1 小时。启用持久信任时请检查 env 模板和变更，定义发生变化时默认暂不启用。选择 **Deny** 或 **Not now** 等同于 `trust deny`。按 Esc 不记录任何决定，但 Pi 在两分钟内不再为该请求弹出提示。使用 `/ctxferry-approve` 可随时查看待处理请求。

#### 在 Claude Code 或 Codex 中审批

`ctxferry mcp` 是一个 MCP 服务器，让 Agent 在自己的界面中请求审批。在每个需要它的 Harness 中设置一次：

```sh
claude mcp add --scope user ctxferry -- ctxferry mcp
codex mcp add ctxferry -- ctxferry mcp
```

命令以 `approval-required` 失败时，Agent 会用该 token 调用工具 `request_approval`。对话框显示 Project、Secret、目录和命令，这些内容都读自 CtxFerry 自己的记录，而不是由 Agent 提供。你批准后，Agent 会重新运行该命令。

| | Claude Code | Codex |
| --- | --- | --- |
| 可以批准 | 仅此命令一次，或在 15 分钟或 1 小时内批准使用同一组 Secret 的任何命令。按 `→` 展开选项 | 仅此命令一次 |
| 关闭权限提示后 | 仍会询问你 | Codex 自行批准 |

**由谁答复取决于 Harness。**关闭审批和沙箱的 Codex 会直接接受对话框而不显示它；T3 Code 在完全访问模式下也会这样处理 Codex 的请求。对话因此不会中断，每次这样的批准只覆盖一条命令的一次运行，`trust log` 中记为 `codex-mcp`。如果每次运行都必须等你确认，请不要在该 Harness 中设置此服务器。

- Claude Code 会先询问 Agent 能否使用该工具。选择不再询问，或把 `mcp__ctxferry__request_approval` 加入 `~/.claude/settings.json` 的 `permissions.allow`。
- 对话框不能为 Project 启用 Secret 交付，因为它太小，无法审查完整定义。请使用 `trust watch` 或 `trust enable`。
- 如果你先在 `trust watch` 中或用 `trust grant` 答复，对话框会自动关闭。
- 拒绝对话框不会批准任何内容，但也不会像 `trust deny` 那样阻止该命令。
- 如果 Harness 找不到 `ctxferry`，请使用完整路径。Codex 只传递少量环境变量，因此如果你设置了 `CTXFERRY_DATA_DIR` 或 `XDG_DATA_HOME`，需要再次指定：`codex mcp add ctxferry --env CTXFERRY_DATA_DIR=<dir> -- ctxferry mcp`。

其他 Harness 的对话框尚未经过测试，因此会被拒绝；请在那里使用 `trust watch`。

#### 在另一个窗格中审批

`ctxferry trust watch` 会在请求到达时显示它，按一个键即可答复。请在 Agent 旁边保持运行：可以是另一个终端，也可以通过 SSH 登录 Agent 所在的机器：

```sh
ctxferry trust watch
tmux split-window -v -l 30% 'ctxferry trust watch'
rex run --split=below --ratio 30 --label approvals -- ctxferry trust watch
```

在 Herdr 中，拆分一个窗格并在其中运行 `ctxferry trust watch`。

| 按键 | 含义 |
| --- | --- |
| `1` | 仅批准这条命令运行一次 |
| `2`、`3` | 15 分钟或 1 小时内，批准使用同一组 Secret 的任何命令 |
| `e`，然后 `y` | 为该 Project 启用 Secret 交付 |
| `n` | 拒绝，等同于 `trust deny` |
| `s` | 跳过，请求保持待处理 |
| `q` | 退出 |

watch 运行期间，`exec` 和 shim 最多等待 60 秒，因此获批的命令会直接继续，无需重试。没有 watch 时，它们会立即失败。如果 Agent 的 shell 更早终止了命令，请求仍会保留：批准后让 Agent 重新运行即可。在 Pi 中，对话框要等这段等待结束后才会出现。请求出现之前以及刚出现的瞬间按下的键会被忽略。

watch 会响终端铃声。`--on-request` 还会为每个新请求运行一条 shell 命令，详情位于 `CTXFERRY_REQUEST_SUMMARY`、`_KIND`、`_PROJECT`、`_TOKEN` 和 `_ID`：

```sh
ctxferry trust watch --on-request 'herdr notification show "Approval needed" --body "$CTXFERRY_REQUEST_SUMMARY"'
ctxferry trust watch --on-request 'tmux display-message "CtxFerry: approval needed"'
```

摘要中包含 Agent 的命令行，只应作为带引号的参数传递，切勿交给会解释其内容的程序。例如，`tmux display-message` 会执行文本中的 `#(...)`。

#### 在其他工具中显示请求

编辑器或 Agent 环境可以自行显示请求。`ctxferry trust watch --json` 每行输出一个事件：

| `type` | 含义 |
| --- | --- |
| `request` | 一条待处理请求，位于 `lease` 或 `review` 中，字段与 `trust pending --json` 相同。命令再次请求时会重复出现 |
| `ready` | 在此之前的请求在启动时就已待处理 |
| `resolved` | 具有该 `token` 和 `requestId`（或该 `preview`）的请求不再待处理。`decision` 和 `via` 说明答复方式；如果由另一条命令的授权覆盖，或被更新的定义取代，则没有这两个字段 |
| `ping` | 没有变化。停止读取后，watch 会在下一次 ping 时结束 |
| `error` | 事件流出错并结束 |

请在 Agent 会话之外用 `ctxferry trust grant <token> --request <requestId>`、`ctxferry trust deny` 或 `ctxferry trust enable --preview <token>` 答复，并将 `CTXFERRY_APPROVED_VIA` 设为你的工具名称。请忽略未知的事件类型。

#### 答复之后

Infisical 的 `exec` 先在本机检查令牌，再由实际读取验证权限。临时 GET 故障最多尝试三次。若 `secret-unavailable` 带有 `details.retryable: true`，等待约三秒后重试一次。仍失败时请让用户检查服务和访问权限。

如果 `exec` 已不再等待，Agent 会重复相同的命令。授权只在本设备有效，从不同步。拒绝提示会报告 `approval-denied`。

`trust enable`、`trust grant`、`trust deny` 和不带 `--json` 的 `trust watch` 由人来执行。在编码 Agent 的会话中（通过 Agent 设置的变量识别，例如 `CLAUDECODE` 和 `CODEX_THREAD_ID`），它们都会以 `human-required` 失败，`exec` 也不会提示；请在你自己的终端中运行。这可以防止 Agent 误批准自己的请求（包括通过 `ctxferry exec`），但不是安全边界：Agent 以你的用户身份运行，可以取消设置这些变量。

## 子进程收到什么

`exec` 只解析 env 和 `--use` 引用的绑定。子进程收到中性的基础环境加上渲染后的变量，而不是 Provider 令牌、Git 身份验证或调用者的整个环境。值在本次调用期间保存在内存中，不会缓存。每个值以及包含它的每个渲染变量，在 CtxFerry 转发的输出中都会替换为 `[REDACTED]`。

程序仍然可以读取、编码、打印或外泄它收到的每个值。输出替换不是保证，`exec` 也不是操作系统级隔离。参见 [env、Resource 与 exec](env-and-resources.md)。
