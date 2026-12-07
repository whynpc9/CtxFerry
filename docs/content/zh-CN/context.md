---
title: Context 文档与配置
---

[English](../context.md) · 简体中文

Context 文档保存不属于代码仓库的笔记、约定和运行手册。配置保存偏好设置和普通环境变量。两者都按作用域（scope）解析，读取本地 catalog，可以离线工作，也不需要凭据 Provider。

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
- `environment`：此设备及其标签、操作系统和架构、工作目录、Git 分支，以及当前生效的 Profile 及其来源；
- `topology`：此 Project 在本机的检出目录，以及每个关联 Project 的本地路径、`not-checked-out` 或 `not-subscribed`；
- `preferences`：生效的 `workflow.*` 和 `agent.*` 值及其作用域；
- `profiles`：每个 Profile 的分支模式及其引用的 Resource 和 Secret；
- `resources`（名称、标签、路由状态、用途）和 `documents`（名称、作用域、标题、摘要）索引。

它从不包含文档正文。每页最多 8192 字节（包括信封）。当它报告 `truncated: true` 时，用游标继续读取索引：

```sh
ctxferry context show --cursor <nextCursor> --json
```

页面内容过多时，长文本会被缩短，Profile 只保留名称。如果仍然放不下，`profilesOmitted` 会统计未列出的 Profile 数量；`ctxferry profile list` 会显示全部 Profile。

`--explain` 列出设置每个偏好的所有作用域，`--profile <name>` 在单次调用中把另一个 Profile 显示为生效 Profile。配置同步后，可以给 `show`、`get` 或 `search` 添加 `--sync`，在读取前等待一次成功的同步。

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

## 配置

配置键通过五个作用域解析，后面的作用域覆盖前面的：

**`global` → `tag:<name>` → `project` → `profile:<name>` → `local`**

```sh
ctxferry config set workflow.test "go test ./..."
ctxferry config set agent.review "two reviewers" --scope global
ctxferry config set env.LOG_LEVEL debug --scope profile:dev
ctxferry config set agent.model fast --scope local
ctxferry config set workflow.limits '{"parallel":4}' --json
ctxferry config show --explain
ctxferry config unset agent.model --scope local
```

| 键 | 用途 |
| --- | --- |
| `workflow.*`、`agent.*` | 面向人和 Agent 的偏好；`context show` 会列出它们。 |
| `env.<NAME>` | 由 `exec` 交付的普通环境变量。 |

`--scope` 默认为 `project`。值是字符串；使用 `--json` 时，有效的 JSON 值按 JSON 存储。单个值最多 16 KiB，单个作用域的记录最多 64 KiB。看起来像凭据的值会以 `secret-detected` 失败。当 Project 的两个标签对同一个键设置了不同的值，且没有更高的作用域决定它时，`config show` 报告 `ambiguous-config`。

`config show` 报告每个生效值及其作用域；`--explain` 还会列出它覆盖的较低作用域。global、标签、Project 和 Profile 配置会同步；`local` 作用域只保留在此设备上。Profile 本身、其分支模式和环境模板见 [Profile、Resource 与 exec](profiles-and-resources.md)。

## 后续步骤

继续阅读 [Profile、Resource 与 exec](profiles-and-resources.md)，使用已路由的服务和 Secret 运行命令。当共享 Context 需要到达另一台设备时，使用[私有同步](sync.md)。
