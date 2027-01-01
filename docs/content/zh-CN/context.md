---
title: Context 文档与私有 AGENTS.md 叠加层
---

[English](../context.md) · 简体中文

Context 文档保存不属于代码仓库的笔记、约定和运行手册。叠加层（overlay）文档是你的私有 `AGENTS.md`：Agent 在每次会话开始时都会收到的个人工作约定，而无需提交到仓库。文档按作用域（scope）解析，读取本地 catalog，可以离线工作，也不需要凭据 Provider。

## 编写文档

首先[初始化并绑定一个检出目录](getting-started.md)。从该检出目录运行这些命令，或添加 `--project <slug-or-uuid>`。`put`、`get` 和 `delete` 显式指定 `global`、`tag:<name>` 或 `device` 作用域时无需 Project。

```sh
ctxferry context put workflow --title "Development workflow" \
  --summary "Build and test conventions" --file notes.md
ctxferry context put release --body "Tag from main after CI passes."
ctxferry context put style --scope global --body "Prefer small pull requests."
ctxferry context put dotnet --scope tag:dotnet --file dotnet-conventions.md
ctxferry context put scratch --scope device --body "Only on this laptop."
```

文档通过名称寻址。名称是小写 slug，在其作用域内唯一。文档 ID 也可以寻址文档，因此名称不能是 UUID：

| 作用域 | 适用于 |
| --- | --- |
| `project`（默认） | 当前 Project |
| `tag:<name>` | 带有该[标签](getting-started.md#描述-project)的所有 Project |
| `global` | 整个 Workspace，包括已绑定 Project 之外的目录 |
| `device` | 本机，包括已绑定 Project 之外的目录 |

`put` 创建文档或替换其正文。替换时保留标题和摘要，除非再次传入。`--file -` 从标准输入读取正文。正文必须是有效的 UTF-8 Markdown，最大 1 MiB。

`device` 作用域的文档只保留在本机，不会同步。其他作用域为共享作用域。编辑旧版仅限本机的文档时，会保留原来的存储方式。文档中的所有内容对 Agent 可见。Secret 应保存在 [SecretBinding](credentials.md) 中。

## 读取、搜索与分页

```sh
ctxferry context show --json
ctxferry context get workflow --json
ctxferry context get style --scope global
ctxferry context search "build test" --json
```

在已绑定的 Project 内，`get` 按 device、Project、Project 的标签、global 的顺序查找名称。在已绑定 Project 之外，需显式指定 `--scope device`、`--scope global` 或 `--scope tag:<name>`。`search` 把每个词作为字面量，在名称、标题、摘要和正文中匹配。输入最多 1024 字节，结果最多 100 条，更多结果通过游标获取。

`show` 是 Agent 的入口页。第 1 页报告：

- `project`：ID、slug、摘要和标签；
- `environment`：此设备及其标签、操作系统和架构、工作目录、Git 分支，以及生效的 env 变体及其原因；
- `topology`：此 Project 在本机的检出目录，以及每个关联 Project 的本地路径、`not-checked-out` 或 `not-subscribed`；
- `execution`：基础 env 条目的名称，以及每个变体的分支模式及其引用的 Resource 和 Secret；
- `devices`：Workspace 中的其他设备及其标签、操作系统和架构，用于此设备无法完成的工作；
- `resources`（名称、父 Resource、此设备上的端点、用途、生效的 SecretBinding 别名，包括继承的绑定和逐次确认要求）和 `documents`（名称、作用域、标题、摘要，以及是否为叠加层）索引。

它从不包含文档正文。每页最多 8192 字节（包括信封）。当它报告 `truncated: true` 时，用游标继续读取索引：

```sh
ctxferry context show --cursor <nextCursor> --json
```

页面内容过多时，长文本会被缩短，变体只保留名称。如果仍然放不下，`variantsOmitted` 会统计未列出的变体数量，随后 `envOmitted` 统计未列出的基础 env 名称；`ctxferry env list` 会显示全部内容。

`--variant <name>` 在单次调用中把另一个变体显示为生效变体。配置同步后，可以给 `show`、`get` 或 `search` 添加 `--sync`，在读取前等待一次成功的同步。

## 安全地替换或删除

```sh
ctxferry context put workflow --if-revision <revision> --file notes.md
ctxferry context delete workflow --if-revision <revision>
```

`--if-revision` 是可选的。使用它时，如果存在并发修改，命令会以 `revision-conflict` 失败，而不会覆盖另一处编辑；读取当前版本后重试。关于墓碑和恢复早期共享版本，请参阅[恢复](recovery.md#删除或恢复一篇共享文档)。

## 导入笔记

```sh
ctxferry context import ./private-notes.md --scan
ctxferry context import ./private-notes.md --name team-notes --title "Team notes"
```

`--scan` 按字段名和类型报告疑似凭据的内容，不执行导入。导入会重新扫描要保存的字节，若存在发现项则拒绝导入，除非用 `--accept-field <name>` 逐个接受字段。名称默认取自文件名。

## 私有 AGENTS.md 叠加层

用 `--overlay` 标记文档后，Agent 会在每次会话开始时收到它的完整正文，就像它是仓库 `AGENTS.md` 的一部分：

```sh
ctxferry context put t3-workflow --overlay --scope global --file ~/notes/t3-workflow.md
ctxferry context put gitlab-review --overlay --scope tag:gitlab-internal \
  --body "No review bot here: run an independent local review before pushing."
ctxferry context put visual-verify --overlay \
  --body "Verify rendering changes on macOS with computer use."
ctxferry context put subscriptions --overlay --scope device \
  --body "This workstation has no macOS GUI; hand visual checks to the MacBook."
```

叠加层适合个人习惯、模型与审查偏好，以及你不会提交的 Project 事实。较长的资料保留为不带 `--overlay` 的参考文档；Agent 通过 `context get` 按名称找到它们。替换时保留叠加层设置，除非再次传入；`--overlay=false` 把文档改回参考文档。

`ctxferry context inject` 打印当前目录的叠加层：

1. 先输出 global 叠加层，再按排序后的标签依次输出各标签的叠加层，接着输出 Project，最后输出 device。同一作用域内，同步文档在旧版仅限本机的文档之前，各自按名称排序。
2. 此处有生效的[插件](plugins.md)时，按名称顺序输出 `## Plugins` 块，最多 4,096 个字符：包含每个插件匹配的片段，以及每篇指南的一行说明（`ctxferry plugin read <plugin>/<guide>`）。放不下的插件会整体略去，并附上提示指向 `ctxferry plugin list`。
3. 一个简短的 `## CtxFerry` 实时信息块，包含检出目录和分支、设备、应用生效变体后的 env 变量名、关联 Project、各 Resource 生效的 SecretBinding 别名，以及参考文档名称。

在已绑定 Project 之外，命令会打印 global 和 device 叠加层，以及在所有位置启用的插件。没有可打印的内容时输出为空。命令只读取本地 catalog，不发起网络调用。catalog 需要升级时返回 `migration-required`。

实时信息块最多 8 KiB，列出本机生效的无凭据端点（包括父级继承和本机覆盖）、独立的 Project 密钥别名及逐次确认标记。已载入这些信息后，无需重复查询。

托管 hook 传入 `--auto-sync`。仅在本机启用 `ctxferry sync auto on` 后，才会在上次成功同步距今至少 30 秒时请求刷新。最多等待三秒，超时、离线、暂停或冲突时保留本地内容并提示检查 `ctxferry sync status`。

## 把叠加层交付给 Agent

CtxFerry 从不在未经请求时安装 hook。请在两种模式中选择一种：

- **说明（默认）。** `ctxferry skill bootstrap install` 安装 `ctxferry` Skill，并打印一段简短的托管说明，告诉 Agent 在任何仓库中开始工作时运行 `ctxferry context inject`。添加 `--instructions` 会把这段说明写入各 Agent 的用户级指令文件，位于 `<!-- ctxferry:begin -->` 与 `<!-- ctxferry:end -->` 标记之间。文件中的其他内容保持不变。
- **会话 hook。** `ctxferry hook install <agent>` 让 Agent 在每个会话中自行运行 `ctxferry context inject --auto-sync`。`--dry-run` 先展示确切的条目或文件，`ctxferry hook uninstall <agent>` 将其移除。在与其他设置共用的文件中，其余内容的值和顺序保持不变。`skill bootstrap install --hook` 会随 Skill 一起注册这些 hook。

`skill bootstrap install` 覆盖 Claude Code、Codex，以及下表中配置目录已存在的其他 Agent。`--agent <name>`（可重复）改为指定 Agent。

| Agent | 指令文件 | 会话 hook |
| --- | --- | --- |
| `claude-code` | `~/.claude/CLAUDE.md` | `~/.claude/settings.json` 中的 `SessionStart` |
| `codex` | `~/.codex/AGENTS.md` | `~/.codex/hooks.json` 中的 `SessionStart` |
| `pi` | `~/.pi/agent/AGENTS.md` | 扩展 `~/.pi/agent/extensions/ctxferry.ts` |
| `opencode` | `~/.claude/CLAUDE.md`；已有 `~/.config/opencode/AGENTS.md` 时使用后者 | 插件 `~/.config/opencode/plugins/ctxferry.js` |
| `gemini-cli` | `~/.gemini/GEMINI.md`，或 `context.fileName` 中的名称 | `~/.gemini/settings.json` 中的 `SessionStart` |
| `copilot-cli` | `~/.copilot/copilot-instructions.md` | `~/.copilot/hooks/ctxferry.json` |
| `cursor` | 无；Cursor 把用户规则保存在自己的设置中 | `~/.cursor/hooks.json` 中的 `sessionStart` |

`CLAUDE_CONFIG_DIR`、`CODEX_HOME`、`PI_CODING_AGENT_DIR`、`OPENCODE_CONFIG_DIR`、`XDG_CONFIG_HOME`、`GEMINI_CLI_HOME` 和 `COPILOT_HOME` 会改变这些文件的位置。对于 Codex 和 Pi，如果它们实际读取的是 `AGENTS.override.md`，说明会写入该文件。

部分 Agent 还有额外要求：

- **Codex** 会跳过新的 hook，直到你批准它：在 Codex 中运行 `/hooks` 并信任该条目。该条目把 `additionalContextLimit` 设为 0，因为 Codex 默认会把超过约 2500 个 token 的 hook 输出缩短为预览。
- **Claude Code** 会把超过 10,000 个字符的 hook 输出替换为简短预览。请保持叠加层精简，把其余内容移到参考文档；当前目录的上下文过长时，`ctxferry doctor` 会给出提示。过长的上下文还会在首尾注明，让只收到一部分的 Agent 知道要读取其余内容。
- **Gemini CLI** 压缩会话后不会再次运行该 hook。如果它的 `settings.json` 含有注释，CtxFerry 不会改动该文件，而是打印需要你手动添加的条目。
- **OpenCode** 首次发现插件时会下载自己的插件包。
- **Cursor** 的某些版本会丢弃 hook 返回的上下文，因此除非传入 `--agent cursor`，`skill bootstrap install --hook` 不会包含它。请启动一个会话，确认它能看到上下文。

两种模式使用同一套本地渲染逻辑，因此已绑定克隆的新 worktree 同样会收到叠加层，且不会向仓库写入任何文件。`ctxferry skill bootstrap uninstall` 会移除 Skill、托管说明和所有 hook。`ctxferry doctor` 会报告此设备上有哪些。

## 后续步骤

继续阅读 [env、Resource 与 exec](env-and-resources.md)，使用服务和 Secret 运行命令。当共享 Context 需要到达另一台设备时，使用[私有同步](sync.md)。
