---
title: Context 文档与私有 AGENTS.md 叠加层
---

[English](../context.md) · 简体中文

Context 文档保存不属于代码仓库的笔记、约定和运行手册。叠加层（overlay）文档是你的私有 `AGENTS.md`：Agent 在每次会话开始时都会收到的个人工作约定，而无需提交到仓库。文档按作用域（scope）解析，读取本地 catalog，可以离线工作，也不需要凭据 Provider。

## 编写文档

首先[初始化并绑定一个检出目录](getting-started.md)。从该检出目录运行这些命令，或添加 `--project <slug-or-uuid>`。带 `--scope global` 或 `--scope tag:<name>` 的 `put`、`get` 和 `delete` 不需要 Project。

```sh
ctxferry context put workflow --title "Development workflow" \
  --summary "Build and test conventions" --file notes.md
ctxferry context put release --body "Tag from main after CI passes."
ctxferry context put style --scope global --body "Prefer small pull requests."
ctxferry context put dotnet --scope tag:dotnet --file dotnet-conventions.md
ctxferry context put scratch --local --body "Only on this laptop."
```

文档通过名称寻址。名称是小写 slug，在其作用域内唯一。文档 ID 也可以寻址文档，因此名称不能是 UUID：

| 作用域 | 适用于 |
| --- | --- |
| `project`（默认） | 当前 Project |
| `tag:<name>` | 带有该[标签](getting-started.md#描述-project)的所有 Project |
| `global` | Workspace 中的所有 Project |

`put` 创建文档或替换其正文。替换时保留标题和摘要，除非再次传入。`--file -` 从标准输入读取正文。正文必须是有效的 UTF-8 Markdown，最大 1 MiB。

文档会同步到你的其他设备；`--local` 让文档只保留在此设备上。文档中的所有内容对 Agent 可见，不存在隐藏的披露模式。Secret 应保存在 [SecretBinding](credentials.md) 中，切勿写入文档。

## 读取、搜索与分页

```sh
ctxferry context show --json
ctxferry context get workflow --json
ctxferry context get style --scope global
ctxferry context search "build test" --json
```

`get` 依次在 Project 作用域、Project 的各个标签和 global 中查找名称，因此同名的 Project 文档会覆盖标签或 global 文档。`--scope` 只读取一个作用域。`search` 把每个词作为字面量，在名称、标题、摘要和正文中匹配；输入最多 1024 字节，结果最多 100 条，更多结果通过游标获取。

`show` 是 Agent 的入口页。第 1 页报告：

- `project`：ID、slug、摘要和标签；
- `environment`：此设备及其标签、操作系统和架构、工作目录、Git 分支，以及生效的 env 变体及其原因；
- `topology`：此 Project 在本机的检出目录，以及每个关联 Project 的本地路径、`not-checked-out` 或 `not-subscribed`；
- `execution`：基础 env 条目的名称，以及每个变体的分支模式及其引用的 Resource 和 Secret；
- `devices`：Workspace 中的其他设备及其标签、操作系统和架构，用于此设备无法完成的工作；
- `resources`（名称、父 Resource、此设备上的端点、用途）和 `documents`（名称、作用域、标题、摘要，以及是否为叠加层）索引。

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
ctxferry context put subscriptions --overlay --scope global --local \
  --body "This workstation has no macOS GUI; hand visual checks to the MacBook."
```

叠加层适合个人习惯、模型与审查偏好，以及你不会提交的 Project 事实。较长的资料保留为不带 `--overlay` 的参考文档；Agent 通过 `context get` 按名称找到它们。替换时保留叠加层设置，除非再次传入；`--overlay=false` 把文档改回参考文档。

`ctxferry context inject` 打印当前目录的叠加层：

1. 先是 global 作用域的叠加层文档，然后依次是 Project 的各个标签，最后是 Project。同一作用域内，同步文档在 `--local` 文档之前，按名称排序；
2. 一个简短的 `## CtxFerry` 实时信息块：检出目录和分支、此设备和其他设备、`exec` 交付的 env 和变体、关联 Project、Resource，以及参考文档的名称。

在已绑定的 Project 之外，它只打印 global 叠加层；没有可打印的内容时输出为空。它只读取本地 catalog：不发起网络调用，不写入任何内容，遇到需要升级的 catalog 时以 `migration-required` 失败而不是执行升级。

## 把叠加层交付给 Agent

CtxFerry 从不在未经请求时安装 hook。请在两种模式中选择一种：

- **说明（默认）。** `ctxferry skill bootstrap install` 安装 `ctxferry` Skill，并打印一段简短的托管说明，告诉 Agent 在任何仓库中开始工作时运行 `ctxferry context inject`。添加 `--instructions` 会把这段说明写入 `~/.codex/AGENTS.md`（或 `$CODEX_HOME/AGENTS.md`）和 `~/.claude/CLAUDE.md`（或 `$CLAUDE_CONFIG_DIR/CLAUDE.md`），位于 `<!-- ctxferry:begin -->` 与 `<!-- ctxferry:end -->` 标记之间。文件中的其他内容保持不变。
- **会话 hook。** `ctxferry hook install claude-code` 把 `ctxferry context inject` 添加为 Claude Code `settings.json` 中的 `SessionStart` hook，保留其他所有设置及其顺序。`--dry-run` 先展示变更，`ctxferry hook uninstall claude-code` 将其移除。`skill bootstrap install --hook` 的效果相同。

两种模式运行同一个命令，因此已绑定克隆的新 worktree 同样会收到叠加层，且不会向仓库写入任何文件。`ctxferry skill bootstrap uninstall` 会移除 Skill、托管说明和 hook。

## 后续步骤

继续阅读 [env、Resource 与 exec](env-and-resources.md)，使用服务和 Secret 运行命令。当共享 Context 需要到达另一台设备时，使用[私有同步](sync.md)。
