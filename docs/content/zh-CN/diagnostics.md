---
title: 诊断与同步状态
---

[English](../diagnostics.md) · 简体中文

先查看本地证据，再只选择与失败能力对应的网络或 Provider 检查。本地记录、成功 TCP 连接、Provider 登录和成功运行的命令是相互独立的事实。

## 读取 doctor 而不更改 Workspace

从需要诊断的检出目录运行：

```sh
ctxferry doctor --json
```

`doctor` 可离线工作，不会初始化缺失的 catalog、迁移 catalog、连接 Resource，或执行实时 Git/Provider 身份验证。即使个别能力缺失或未知，它也会成功返回报告。因此请检查每一项，不要把退出码 0 当作整体健康结论。诊断绝不会输出完整环境。

报告中的 `data.observedAt`、`os` 和 `arch` 标识此次观察。使用以下字段选择后续步骤：

| 字段 | 报告内容 | 无法证明的内容 |
| --- | --- | --- |
| `cli` | 此 CLI 正在运行 | 任何其他能力都正常 |
| `catalog` | 本地 catalog 已读取、缺失、需要迁移，或使用不支持的 schema | Catalog 已同步 |
| `directoryBinding` | 当前目录是否能通过本地绑定证据解析 | 显式 `--project` 会绑定此目录 |
| `pathResolution` | 当前目录、Git Checkout、本地 Checkout，以及 Checkout 解析选中它的方式 | 命令已成功运行 |
| `gitAuth` | 历史同步状态和安全的本地配置线索 | 实时 Git 身份验证；其状态通常保持 `unknown` |
| `providerAuth` | 每个被引用的 Provider、已存会话元数据和限定范围的无头会话是否存在 | 实时 Provider 身份验证或条目可检索性 |
| `lastSync` | 已记录状态、可用时的待处理数量和最后成功时间戳 | 当前远程可达性 |
| `credentialStorage` | 安全操作系统凭据存储或其安全元数据检查是否可用 | 读取特定业务凭据的权限 |
| `backgroundSync` | 此存储的状态为 `running`、`installed`、`foreground-only` 或 `unavailable` | 刚刚完成了一次成功同步 |
| `dependencies` | `git`、`gh`、`infisical` 和 `bw` 是否能在 `PATH` 中解析 | 可选工具已完成身份验证 |
| `resources` | 每个 Resource 在此设备上的生效端点及其来源（`override`、`resource`、`parent`、`parent-override`），或 `missing` | 服务是否可达；CtxFerry 从不探测 |
| `agentDelivery` | 此设备上的 CtxFerry Skill、每个受支持 Agent 的托管说明和 hook（`harnesses`）、此处上下文的大小（`contextCharacters`），以及 `ctxferry` 是否在 `PATH` 中 | Agent 已运行 `context inject`，或 Codex 已信任其 hook |
| `plugins` | 此处生效的插件及其在 4,096 字符插件预算中的字符数；已启用的插件放不下时报告 `unavailable` | 插件来源是否可达，或其设置是否可用 |

一次成功同步在 24 小时后会在 `lastSync` 中变为 `stale`，与排队变更和已记录同步状态无关。未来时间戳会报告为未知，不会被接受为新鲜。Git 机制线索只报告 SSH agent socket 或元数据令牌环境已配置等事实，不会输出其值。

对于不同 Project，`ctxferry doctor --project <slug-or-uuid> --json` 会改变 Project 相关评估，但 `directoryBinding` 仍描述实际当前目录。这有助于区分显式选择和本地 Checkout 绑定。

## 在本地读取同步状态

配置同步后，运行：

```sh
ctxferry sync status --json
```

此命令读取本地状态，不联系远程。配置前返回 `sync-disabled`；一般本地健康检查使用 `doctor`，配置目标请参阅[私有同步](sync.md)。

重要字段包括：

- `state`：最后观察到的结果，包括 `enabled`、`synced`、`pending`、`conflict`、`offline`、`auth-required`、`unlock-required`、`incomplete`、`unsupported-schema` 或 `history-rewritten`。
- `pending`：具有排队变更的记录数，不是成功远程发布数。
- `head` 和 `epoch`：最后在本地确认的已发布提交和历史代，不是实时远程读取。
- `lastSyncAt`：最后成功同步时间戳，与最近失败尝试不同。
- `conflicts`：活动记录 ID、冲突令牌和观察到的 head。
- `blocked`：因依赖或唯一性原因被阻止的记录。
- `history.rawBytes`：测量时记录的不同可达原始 Git 对象字节估计值。

`enabled` 表示已配置目标，但还没有已确认 head。`pending` 可能表示本地编辑已排队，或发布结果需要协调。即使后续尝试离线，活动冲突仍保持可见；更基础的身份验证、历史或 catalog 失败可能仍是顶层状态。

## 选择主动检查

使用能够提供新证据的最小范围检查：

| 需要 | 命令 | 副作用和结果 |
| --- | --- | --- |
| 重新检查配置的 Git 可达性和经过身份验证的 GitHub 隐私 | `ctxferry sync check --json` | 只进行网络读取；返回 `check.gitReachable`、`check.privacy`、可用时的稳定身份和 `failure` |
| 获取并发布共享变更 | `ctxferry sync --json` | 一个有界同步周期；失败时保留本地工作 |
| 检查 env 在此处交付的 Secret，或其中一个 | `ctxferry secret status [alias] [--variant <name>] --json` | 解析每个绑定，并检查此设备的 Provider 会话和精确条目；不返回值 |
| 查看 Resource 在此设备上的端点 | `ctxferry resource inspect <name> --json` | 读取共享 URI 和此设备的覆盖；不建立连接 |

对于 `sync check`，`gitReachable: true` 和 `privacy: "private"` 是独立要求。仅 SSH 或 HTTPS 检查成功不能证明隐私。`privacy: "unknown"` 或 `failure: "auth-required"` 表示需要经过身份验证的 GitHub 元数据访问；不要在未经验证的目标上初始化。

## 将状态对应到下一步操作

| 错误或证据 | 含义 | 具体的下一项检查或操作 |
| --- | --- | --- |
| 新安装上的 `not-initialized` 或 catalog 不可用 | 选定数据根目录没有本地 Workspace | 验证 `CTXFERRY_DATA_DIR`；只对真正的新数据根目录运行 `ctxferry init` |
| Catalog 需要迁移或具有较新 schema | 此查看器或 CLI 无法安全使用当前 catalog 版本 | 使用匹配的当前 CLI；不要删除或替换 catalog |
| `project-unbound` 或 `directoryBinding` 不可用 | 没有唯一的本地绑定匹配 | 运行 `project inspect --json` 查看候选项，再有意运行 `project bind --project <slug>` |
| `ambiguous-checkout` | 显式 `--project` 在此设备上有多个检出目录 | 在目标检出目录或 worktree 内运行命令 |
| `ambiguous-variant` | 多个变体的分支模式匹配当前分支 | 传入 `--variant <name>`，或用 `env set --variant <name> --branch …` 收窄模式 |
| `variant-not-found` | `--variant` 指定的变体在 Project 中不存在 | 选择 `env list` 列出的变体 |
| `migration-required` | catalog 或某条同步记录需要此 CLI 无法完成的升级，例如包含 `{{` 的字面 `env.*` 值，两个标签对同一变量设置了不同的值，或某条配置或 Resource 记录存在未解决的同步冲突 | 阅读消息，按其说明用旧版 CLI（或手动）修正该值或解决冲突后重新运行；或者升级发布该记录的设备 |
| `sync-disabled` | 未配置同步目标 | 继续本地使用，或按照[私有同步](sync.md)配置 |
| `enabled` 但没有已确认 head | 首次发布尚未完成 | 检查 `sync preview`，再显式运行 `sync init --preview <id>` |
| `pending` | 本地工作或不确定的发布等待协调 | 运行 `ctxferry sync`；重试会检查已接受候选是否已存在 |
| `offline` 或 `git-error` | 传输或 Git 操作失败；本地工作仍保留 | 验证网络和系统 Git 访问，运行 `sync check`，再重试 `sync` |
| 同步的 `auth-required` 或 `unlock-required` | Git/助手访问需要身份验证或解锁 | 恢复此设备的 Git、SSH agent、凭据助手或 GitHub 元数据身份验证，再运行 `sync check` |
| 凭据的 `authentication-required` | 此精确设备/Provider 没有可用会话 | 按照[凭据](credentials.md)中 Provider 特定流程登录，再重新运行 `secret status` |
| `secret-unavailable` | 精确后端条目缺失、访问被拒绝或没有可用值 | 验证定位器和 Provider 权限；不要替换为相似条目 |
| `provider-deleted` | `provider add` 指定的 Provider 已从 Workspace 中删除，例如被 Workspace 恢复删除 | 以其他名称添加，然后在 `secret bind` 的 `--from` 中使用该名称重新绑定其 Secret |
| `binding-missing` 或 `binding-conflict` | 模板引用的 SecretBinding 不存在，或其记录处于冲突中 | 用 `secret bind` 绑定别名，或在 Sync 中解决冲突；参见[凭据](credentials.md) |
| `invalid-template` | env 占位符未知，或指向 Resource 端点缺少的字段 | 用 `env set` 修正模板，或给 Resource 一个包含该字段的 URI |
| `endpoint-missing` | 被渲染的 Resource 在此设备上没有端点 | 用 `resource add <name> --endpoint <uri>` 设置，或用 `resource override <name> <uri>` 设置此设备的端点 |
| `execution-definition-changed` | env 的某个被审查字段发生变化，或升级改变了信任格式 | 运行 `trust preview`，比较列出的变化，并在此设备上启用确切的新预览 |
| `approval-required` | 命令使用了每次运行确认的 Secret，且没有终端可以询问 | 由人运行 `trust grant <token>`，然后重复相同命令。打开 `trust watch` 时，`exec` 会等待答复。设置 [`ctxferry mcp`](credentials.md#在-claude-code-或-codex-中审批) 后，Agent 会在自己的界面中询问 |
| 工具 `request_approval` 返回 `dialog-unavailable` | `ctxferry mcp` 尚未在此 Harness 中测试过，或该 Harness 无法显示表单 | 用 `trust watch` 或 `trust grant <token>` 批准 |
| `approval-denied` | 有人拒绝了该命令或持久信任请求：在 `exec` 的提示中拒绝，或在最近两分钟内运行了 `trust deny` | 不要重试。如需批准，由人运行 `trust grant <token>` 或 `trust enable` |
| `approval-stale` | `--request` 指定的请求已被批准或拒绝 | 用 `trust pending` 查看当前请求 |
| `human-required` | 在编码 Agent 的会话中运行了 `trust enable`、`trust grant`、`trust deny` 或 `trust watch`，或 Workspace 的第一次 `plugin share` | 在 Agent 之外、你自己的终端中运行 |
| `artifact add` 或 `plugin set` 的 `secret-detected` | 某个文件包含令牌、私钥或 env 文件中的凭据字段，或者插件设置的值疑似凭据 | 移除 Secret（或对已检查的 Artifact 文件传入 `--accept-file <path>`）；不要在插件设置中填入 Secret |
| `plugin-still-enabled` | 带 `--project` 或 `--tag` 的 `plugin disable` 无法使其关闭，因为更宽的作用域（所有位置或标签）仍会使它生效 | 关闭更宽的作用域并只为需要的 Project 或标签启用，或在此设备上运行 `plugin mute` |
| `plugin-source-unknown` | 对已共享插件运行了 `plugin update`，但其本地目录或 SSH 来源仅共享该插件的设备知道 | 在共享该插件的设备上运行 `plugin update`，再运行 `ctxferry sync` |
| `plugin-changed` | 插件的来源内容或共享状态自上次预览后发生了变化 | 不带 `--confirm` 重新运行命令（或在桌面应用中重新打开审核），检查新预览后再确认 |
| `conflict` | 一条或多条记录具有保留的 base/local/remote 版本 | 按照[解决记录冲突](recovery.md#解决记录冲突)处理 |
| `branch-exists` | 首次初始化发现同步分支已存在 | 检查并验证该 Workspace；要加入它，使用全新数据根目录，不要覆盖分支 |
| `missing-branch` | 常规同步或加入找不到配置的分支 | 验证仓库和分支并恢复访问；常规同步和加入绝不会初始化缺失分支 |
| `incomplete` | 远程记录或对象缺失、不完整、损坏或未通过验证 | 保留最后确认的本地数据；检查并修复远程 catalog 后重试 |
| `unsupported-schema` | 此客户端不理解本地或远程记录 schema（例如旧版本遇到已共享插件的 Workspace） | 升级到兼容的 CLI 和桌面应用；不要强制发布，以免丢弃未知字段 |
| `history-rewritten` | 远程 head 不再延续已确认历史 | 停止自动发布，保留本地工作并检查远程历史；不要强制发布，也不要认为恢复可以绕过祖先检查 |
| `store-busy` 或 `sync-busy` | 另一个本地写入方或同步所有者正在活动 | 重试，或使用显式 `sync` 等待现有驱动；不要为同一存储运行第二个服务 |

[原生桌面应用](desktop.md)在 Home 显示本地证据。选择 **Sync → Repository → Check remote** 检查 Git 可达性和仓库隐私。
其刷新按钮不会执行上述任何主动检查。快照不可用时，`doctor` 是下一项本地诊断。
