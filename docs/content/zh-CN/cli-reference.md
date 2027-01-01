---
title: CLI 参考
---

[English](../cli-reference.md) · 简体中文

本页列出当前 CLI 中的命令和命令专用参数。完整工作流和安全检查请参阅链接的指南。运行 `ctxferry <command> --help` 或 `ctxferry help <command>` 可查看特定命令的帮助文本。

## 调用、输出与选择

```sh
ctxferry [global flags] <command> [arguments] [command flags]
```

下表中，尖括号表示必需的位置参数，方括号表示可选的位置参数。**可重复**参数可以通过重复该参数接受多个值。每个命令还接受以下全局参数：

| 参数 | 含义 |
| --- | --- |
| `--json` | 机器可读输出：一个 JSON 信封，`exec` 和 `trust watch` 则为 JSONL 事件流。 |
| `--project <slug-or-uuid>` | 显式选择 Project。这不会将当前目录绑定到该 Project。 |
| `-h`、`--help` | 输出所选命令的帮助。 |

设置 `CTXFERRY_DATA_DIR` 可使用平台默认值以外的应用数据根目录。使用 `--json` 时，标准输出只包含一个信封，帮助和失败也是如此：

```json
{"schemaVersion":1,"ok":true,"data":{},"error":null}
```

失败时包含 `ok: false`、`data: null`，以及带有稳定 `code`、人类可读 `message` 和可选结构化 `details` 的 `error`；消息也会写入标准错误。`exec --json` 和 `trust watch --json` 改为写入事件，而不是该信封。

一般退出码为：0 表示成功，1 表示应用、存储或执行控制面错误，2 表示用法错误。程序启动后，`exec` 返回子进程的退出码。

作用于 Project 的命令会根据工作目录解析 Project：已绑定的检出目录，或已绑定 Git 克隆的任意 worktree。使用 `--project` 时，若该 Project 在此设备上只有一个检出目录，则使用它。

## Workspace 和 Project

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry init` | — | 创建或复用本地 Workspace 和 Device 身份，无需登录。 |
| `ctxferry project bind [path]` | `--slug <slug>`、`--summary <text>` | 将目录（默认为当前目录）绑定到新 Project，或绑定到 `--project` 选择的 Project。记录检出目录的 Git 远程地址。 |
| `ctxferry project list` | `--all` | 列出已订阅的本地 Project；`--all` 还包括未订阅的 Project。 |
| `ctxferry project inspect [slug-or-uuid]` | — | 检查 Project、它在此设备上的检出目录及其关联。 |
| `ctxferry project summary <text>` | — | 替换 Project 摘要。 |
| `ctxferry project remote add <url>` | — | 添加不含凭据的 Git 远程地址。 |
| `ctxferry project tag add\|remove <tag...>` | — | 添加或移除 Project 标签，标签选择 `tag:<name>` 作用域。 |
| `ctxferry project link add <project>` | `--purpose <text>` | 关联一个相关 Project。 |
| `ctxferry project link remove <project>` | — | 移除关联。 |
| `ctxferry project subscribe <project>` | — | 让此 Device 订阅一个 Project。 |
| `ctxferry project unsubscribe <project>` | — | 移除此 Device 的 Project 订阅，不删除共享 Project。 |
| `ctxferry device list` | — | 列出 Workspace 的设备及其操作系统、架构和标签。 |
| `ctxferry device tag add\|remove <tag...>` | — | 添加或移除此设备的能力标签。操作系统和架构标签是隐式的。 |

## Context 和 env

### `context`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry context put <name>` | `--body <markdown>`、`--file <path\|->`、`--title <title>`、`--summary <text>`、`--scope <project\|tag:<name>\|global\|device>`、`--overlay`、`--if-revision <revision>` | 创建或替换命名文档。`--body` 和 `--file` 必须二选一。替换时保留标题、摘要和叠加层设置，除非再次传入。device 作用域的文档只保留在本机。`--overlay` 将文档加入私有 AGENTS.md 叠加层。 |
| `ctxferry context inject` | `--auto-sync`, `--format <markdown\|gemini-cli\|copilot-cli\|cursor>`、`--dir <path>` | 以 Markdown 打印当前目录的私有 AGENTS.md 叠加层、生效的插件和实时信息，供会话 hook 或 Agent 说明使用。`--format` 针对 Agent 指明的工作区，打印该 Agent 的 hook 所需的 JSON。默认离线只读。本机开启自动同步后，传入该选项可请求刷新，最多等待三秒。 |
| `ctxferry context show` | `--variant <name>`、`--cursor <cursor>`、`--sync` | 8 KiB 以内的 Agent 入口页：Project、环境、拓扑、执行信息、设备，以及 Resource 和文档索引。 |
| `ctxferry context get <name>` | `--scope <scope>`、`--sync` | 按 device、Project、标签、global 的顺序查找文档，也可显式指定作用域。 |
| `ctxferry context search <keywords>` | `--cursor <cursor>`、`--sync` | 用字面关键词搜索文档，每页最多 100 条结果。 |
| `ctxferry context delete <name>` | `--scope <scope>`、`--if-revision <revision>` | 删除文档。 |
| `ctxferry context restore <document-uuid>` | `--from-commit <sha>`、`--if-revision <revision>` | 从必需的祖先提交恢复已同步的删除。 |
| `ctxferry context import <file>` | `--scan`、`--name <name>`、`--title <title>`、`--scope <project\|tag:<name>\|global\|device>`、`--accept-field <field>`（可重复） | 经凭据扫描后导入 Markdown 笔记。`--scan` 只报告发现项。 |

### `env`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry env set <NAME> <template>` | `--variant <name>`、`--branch <glob>`（可重复） | 设置 Project env 或某个变体的一个条目。`--branch` 替换变体的分支模式；与 `--variant` 一起使用时可以不带名称和模板。 |
| `ctxferry env unset <NAME...>` | `--variant <name>` | 移除条目。带 `--variant` 且不带名称时删除该变体。 |
| `ctxferry env list` | `--variant <name>` | 显示基础 env、各个变体、此处生效的变体、生效的 env 以及自动执行规则。 |
| `ctxferry env auto add <program> [args...]` | | 添加自动执行规则：启用 shim 后，以这些词开头的调用无需 `ctxferry exec` 即可获得 Project 的 env。以 `-` 开头的词前加 `--`。规则受信任审阅。 |
| `ctxferry env auto remove <program> [args...]` | | 移除一条自动执行规则。 |

占位符和变体解析请参阅 [env、Resource 与 exec](env-and-resources.md)。

## Resource、凭据和执行

### `resource`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry resource add <name>` | `--endpoint <uri>`、`--parent <name>`、`--purpose <text>`、`--attr <key=value>`（可重复）、`--local` | 用一个不含凭据的服务 URI（或父 URI 下的路径）创建或更新 Resource。 |
| `ctxferry resource list` | — | 列出 Project 的 Resource。 |
| `ctxferry resource inspect <name>` | — | 显示 Resource、其父 Resource、合并后的属性及其在此设备上的生效端点，不建立连接。 |
| `ctxferry resource override <name> [endpoint]` | `--clear` | 设置或清除此设备上该 Resource 的端点。 |

### `provider` 和 `secret`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry provider add <name>` | `--provider <infisical\|bitwarden>`、`--method <method>`、`--backend-project <id>`、`--environment <name>` | 添加或更新命名 Provider（共享的非 Secret 设置）。 |
| `ctxferry provider list` | — | 列出命名 Provider。 |
| `ctxferry provider login <name>` | — | 在此 Device 上验证命名 Provider 的身份。 |
| `ctxferry secret bind <alias>` | `--from <reference>`、`--resource <name>`、`--purpose <text>`、`--confirm-each-run` | 将别名绑定到确切的 Provider 条目，可以是独立的，也可以属于某个 Resource。 |
| `ctxferry secret list` | — | 列出 SecretBinding，不联系 Provider。 |
| `ctxferry secret status [alias]` | `--variant <name>` | 在此 Device 上检查 env 在此处交付的 Secret，或一个别名（`<alias>` 或 `<resource>:<alias>`），不返回值。 |
| `ctxferry secret import-env <file>` | `--from <reference-without-key>`、`--field <name>`（可重复）、`--resource <name>`、`--set-env`、`--variant <name>`、`--confirm-each-run`、`--recover <field>`（可重复）、`--scan-only` | 根据 env 文件字段创建 Provider 条目并绑定它们。 |

引用格式为 `infisical://<provider>[/<project>/<env>][/<path>]#<key>` 和 `bitwarden://<provider>/<item-uuid>`。Secret 值和 Provider 会话不会同步。

### `exec` 和 `trust`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry exec [--] <program> [args...]` | `--variant <name>`、`--use <k>=<resource>[:<binding>]`（可重复）、`--run`、`--label <name>`、`--capture-output`、`--collect <glob>`（可重复）、`--artifact <k>=<ref>`（可重复） | 在当前检出目录中使用 Project 的 env 和生效的变体运行程序。CtxFerry 选项放在程序名前，程序名后的参数全部传给子进程。`--run` 记录运行；`--capture-output` 和 `--collect` 把已脱敏的输出和匹配的文件存为 Artifact；`--artifact` 以 `CTXFERRY_ARTIFACT_<K>` 导出拉取的 Artifact 目录。 |
| `ctxferry trust preview` | `--variant <name>` | 显示被审查的定义，以及自在此 Device 上启用以来的变化。 |
| `ctxferry trust enable` | `--variant <name>`、`--preview <token>` | 在此 Device 上启用确切的预览定义。在编码 Agent 的会话中会被拒绝。 |
| `ctxferry trust pending` | — | 只读列出本机最近一天内尚未答复的命令和持久信任请求。 |
| `ctxferry trust grant [token]` | `--ttl <duration>`、`--request <id>` | 仅限人工授权。默认绑定一次命令及目录。设定时限后，任何命令均可使用该组绑定，最长 1 小时。不带 token 时在终端选择并确认。`--request` 只接受具有该 `requestId` 的请求。 |
| `ctxferry trust deny <token\|preview>` | `--request <id>` | 拒绝待授权的命令或持久信任请求。两分钟内相同命令会以 `approval-denied` 失败。 |
| `ctxferry trust watch` | `--on-request <command>` | 请求到达时按一个键即可答复。运行期间，`exec` 和 shim 最多等待 60 秒。加上 `--json` 可将请求以事件流提供给其他工具。 |
| `ctxferry trust log` | — | 列出本设备最近 30 天的审批决定及其来源。 |
| `ctxferry mcp` | — | 由 Claude Code 或 Codex 启动的 MCP 服务器，让 Agent 在自己的界面中为一条命令请求审批。设置方法见[凭据](credentials.md#在-claude-code-或-codex-中审批)。 |
| `ctxferry shim enable` | `--profile <file>`、`--dry-run` | 为自动执行规则提到的每个程序创建 shim，并显示 PATH 行；`--profile` 将其写入 shell 配置文件的标记之间。 |
| `ctxferry shim disable` | `--profile <file>`、`--dry-run` | 移除 shim，以及 `--profile` 中的 PATH 行。 |
| `ctxferry shim status` | | 显示 shim 目录、PATH 是否经 shim 解析各程序，以及各 shim 服务的规则。 |

文本输出流式转发子进程输出；`--json` 发出 `start`、`stdout`、`stderr` 和最终的 `result` 事件；使用 `--run` 时，该事件包含 `runId`、`artifacts` 和 `warnings`。转发输出中已交付的值会替换为 `[REDACTED]`，但程序仍能读取、打印、编码或外泄这些值。启用信任前请参阅[凭据](credentials.md#执行信任)。

shim 运行 PATH 中位于 shim 目录之后的真实程序。当工作目录所绑定 Project 的规则匹配时，它像 `exec` 一样运行：工作目录不变，环境为调用者的环境去掉凭据变量。否则，以及在 `exec` 内部，程序原样运行。匹配后的失败会打印 `ctxferry: <code>: <message>` 并以 1 退出，绝不在没有 env 的情况下运行程序。参见 [ADR 0004](https://github.com/whynpc9/CtxFerry/blob/main/docs/adr/0004-auto-exec-rules-and-shims.md)。

## Skill 和 Artifact

### `skill`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry skill add` | `--local <directory>`、`--git <url-or-path>`、`--ref <commit-or-tag>`、`--subdir <path>`、`--license <identifier>`、`--depends-on <executable>`（可重复）、`--platform <os[/arch]>`（可重复）、`--share <public\|private>` | 将一个显式本地目录或固定 Git 树快照为 Skill 包。 |
| `ctxferry skill plan [name]` | `--group <group>`、`--target <agents\|claude-code>`、`--symlink` | 预览投影文件、冲突和要求，不写入文件。可规划单个 Skill 或指定的组选择。 |
| `ctxferry skill apply <name>` | `--target <agents\|claude-code>`、`--symlink` | 在用户级安装或继续安装固定的 Skill。 |
| `ctxferry skill update <name>` | `--ref <commit-or-tag>`、`--license <identifier>`、`--target <agents\|claude-code>`、`--confirm <token>` | 预览显式 pin 变更；只有提供该精确预览的确认信息才会应用。 |
| `ctxferry skill rollback <name>` | `--target <agents\|claude-code>`、`--confirm <token>` | 预览或确认恢复先前安装的 Skill。 |
| `ctxferry skill bootstrap install` | `--dry-run`、`--force`、`--instructions`、`--hook`、`--agent <name>`（可重复） | 在 `~/.agents/skills/ctxferry` 安装或刷新内置 CtxFerry Skill，从 `~/.claude/skills/ctxferry` 链接到它，并打印托管说明。`--instructions` 把说明写入各 Agent 的用户级指令文件；`--hook` 注册它们的会话 hook。两者都覆盖 Claude Code、Codex 和此处找到的其他受支持 Agent，或 `--agent` 指定的 Agent。`--force` 会替换非 bootstrap 安装的 `ctxferry` Skill。 |
| `ctxferry skill bootstrap uninstall` | `--dry-run`、`--force` | 移除 Skill 入口、托管说明和 hook。`--force` 也会移除非 bootstrap 安装的 `ctxferry` Skill。 |
| `ctxferry hook install\|uninstall <agent>` | `--dry-run` | 为 `claude-code`、`codex`、`pi`、`opencode`、`gemini-cli`、`copilot-cli` 或 `cursor` 添加或移除在会话开始时运行 `ctxferry context inject --auto-sync` 的设置；在 `/hooks` 中信任后，Codex 才会运行该 hook。 |
| `ctxferry skill group set <group> [name...]` | — | 替换 `global`、`project:<project>` 或 `capability:<name>` Skill 选择。 |

`--local` 和 `--git` 表示可替代的包来源。Git 引用必须是完整 commit 哈希或 `refs/tags/<release>`。默认 Git 子目录是仓库根目录。投影和确认示例请参阅 [Skill 和 Artifact](skills-and-artifacts.md)。

### `plugin`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry plugin add <git-url\|directory>` | `--subdir <path>`、`--ref <tag-or-commit>`、`--confirm <token>` | 预览插件；只有提供该精确预览的 token 才会保存。添加不会启用它。 |
| `ctxferry plugin update <name>` | `--ref <tag-or-commit>`、`--confirm <token>` | 预览新版本的变更，或保存已预览的版本。 |
| `ctxferry plugin enable\|disable <name>` | `--project <project>`、`--tag <tag>` | 在所有位置，或为一个 Project 或 Project 标签启用或关闭插件。插件已共享时对所有设备生效。 |
| `ctxferry plugin mute\|unmute <name>` | — | 仅在此设备上关闭插件，或撤销关闭。 |
| `ctxferry plugin set <name> <key>=<value>...` | — | 在此设备上设置插件的设置。空值会清除该设置。 |
| `ctxferry plugin list` | — | 列出插件、各插件在此处是否生效及其字符数。 |
| `ctxferry plugin show <name>` | — | 显示插件及其在此处注入的文本。 |
| `ctxferry plugin read <name>/<guide>` | — | 打印插件的指南。在 Project 之外也可使用。 |
| `ctxferry plugin share <name>` | `--confirm <token>` | 预览，然后开始同步插件及其启用位置。请先在每台设备上更新 CtxFerry；Workspace 的第一次共享在 Agent 会话中会被拒绝。 |
| `ctxferry plugin remove <name>` | — | 从此设备删除插件及其设置；如果已共享，也会从其他设备删除。 |

包格式和限制请参阅[插件](plugins.md)。

### `artifact` 和 `run`

`<ref>` 可以是名称（其最新版本）、`<name>@<id 前缀>` 或完整 ID。

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry artifact store set` | `--account <id>`、`--bucket <name>`、`--access-key-id-from <source>`、`--secret-access-key-from <source>`、`--site-bucket <name>`、`--site-url <https-url>`、`--encryption-recipient <age1…>`、`--encryption-identity-from <source>`、`--encrypt-by-default` | 替换 Workspace 的 Cloudflare R2 存储配置。来源格式与 `secret bind --from` 相同。 |
| `ctxferry artifact store show` · `check` | — | 显示配置；探测存储桶，并确认站点拒绝匿名请求。 |
| `ctxferry artifact add <path>...` | `--kind <report\|result\|trace\|fixture>`、`--name <name>`、`--summary <text>`、`--run <id>`、`--local`、`--no-wait`、`--encrypt`、`--no-encrypt`、`--include-hidden`、`--accept-file <path>`（可重复）、`--yes` | 把文件和目录作为一个文件包捕获并上传；报告会发布到站点。目录中的隐藏文件会被排除，疑似凭据的内容会阻止捕获。 |
| `ctxferry artifact list` | `--kind`、`--name`、`--run <id>`、`--latest` | 按从新到旧列出 Project 的 Artifact。 |
| `ctxferry artifact inspect <ref>` | — | 显示 Artifact、其运行和文件。 |
| `ctxferry artifact pull <ref>` | `--to <directory>` | 下载、校验文件包并写入新目录。 |
| `ctxferry artifact open <ref>` | `--local` | 打印报告 URL，或渲染本地副本并打印其路径。 |
| `ctxferry artifact push [<ref>...]` | `--all-local` | 立即上传排队的 Artifact，或指定的本地 Artifact。 |
| `ctxferry artifact delete <ref>` | — | 删除一个版本及其站点页面。 |
| `ctxferry artifact prune` | `--kind <kind>`（默认 `trace`）、`--older-than <age>`（默认 `30d`）、`--preview <token>` | 先预览，再只删除预览中的集合。 |
| `ctxferry artifact gc` | `--dry-run` | 先同步，再删除超过 7 天且未被引用的 blob 和过期站点页面。 |
| `ctxferry run list` · `run inspect <id>` | — | 列出 `exec --run` 记录的运行；显示单个运行及其 Artifact。 |
| `ctxferry run note <id>` | `--summary <text>` | 记录运行的结论。 |

Artifact 字节按原样存储：不要添加包含 Secret 的文件。

## 同步与恢复

### `sync` 和 `join`

同步会以明文将符合条件的共享记录发布到专用私有 Git 仓库。首次发布前请检查[私有同步](sync.md)。

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry sync` | — | 在前台运行一轮有界同步。 |
| `ctxferry sync enable` | `--remote <url>`、`--branch <name>` | 验证 Git 访问、仓库身份和 GitHub 私有可见性，不上传内容。默认分支为 `ctxferry-v1`。 |
| `ctxferry sync preview` | — | 列出首次上传拟包含的精确明文文件、大小和哈希，并返回预览 ID。 |
| `ctxferry sync init` | `--preview <id>` | 根据必需的当前预览，使用 expected-absent lease 创建同步分支；绝不覆盖现有分支。 |
| `ctxferry sync status` | — | 读取最近观察到的同步状态、待处理记录、冲突和已确认 head，不联系远程仓库。 |
| `ctxferry sync check` | — | 重新检查已配置的 Git 可达性和经过身份验证的 GitHub 私有性，不发布内容。 |
| `ctxferry sync conflicts <record-uuid>` | — | 显示一条记录冲突的保留版本和详细信息。 |
| `ctxferry sync resolve <record-uuid>` | `--if-conflict <id>`、`--take <local\|remote>`、`--file <path>` | 使用必需的冲突 ID，并选择显式一方或包含内联正文的严格替换 JSON 来解决冲突。 |
| `ctxferry sync auto [on\|off\|status]` | — | 设置或查看本机自动同步、服务状态、上次同步时间和待处理数量。 |
| `ctxferry sync serve` | — | 在前台运行同步服务。 |
| `ctxferry sync install-service` | — | 为当前用户会话安装后台同步。 |
| `ctxferry sync uninstall-service` | — | 移除当前用户在此数据目录的同步服务。 |
| `ctxferry join <git-remote>` | `--branch <name>`、`--subscribe <slug-or-uuid>`（可重复）、`--all-projects` | 通过现有同步分支加入 Workspace，并创建新的本地 Device 身份。默认分支为 `ctxferry-v1`；可订阅所选 Project、全部 Project，或默认不订阅。 |

### `workspace`

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry workspace backup` | `--to <directory>`、`--include-local-only` | 在新的备份目录中保存明文 catalog 快照和已确认 Git 历史；可选择包含 local-only 内容和 Device 设置。 |
| `ctxferry workspace recover-local` | `--from <directory>` | 将已保存的 Device 恢复到新的应用数据目录。 |
| `ctxferry workspace restore` | `--from <directory>`、`--if-head <commit>`、`--new-epoch` | 在必需的当前已发布 Git head 上，以新 epoch 发布较旧的 Workspace 快照。 |

备份可能包含敏感明文。本地恢复和共享恢复是不同操作；恢复共享历史前请参阅[恢复](recovery.md)。

## 诊断

| 命令 | 命令专用参数 | 用途 |
| --- | --- | --- |
| `ctxferry doctor` | — | 报告本地 Device 能力、catalog 和绑定证据、已记录同步状态、可选依赖，每个 Resource 在此设备上的端点，Agent 的 Skill、说明和 hook，以及生效的插件。 |

`doctor` 可以离线工作，不会初始化或迁移缺失的 catalog、探测 Resource，也不会执行实时 Git 或 Provider 身份验证。命令成功不代表报告的每项能力都健康；请检查[诊断](diagnostics.md)中的各项检查结果。
