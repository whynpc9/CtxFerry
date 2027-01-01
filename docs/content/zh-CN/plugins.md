---
title: 插件
---

[English](../plugins.md) · 简体中文

插件会向 Agent 从 [`context inject`](context.md) 收到的内容中加入第三方指令：每个会话开始时的几行文字，以及 Agent 需要时才读取的指南。你决定在哪里启用它。关闭时，上下文与添加插件之前完全相同。[桌面应用](desktop.md#plugins)的 Plugins 页面提供同样的操作。

插件只包含文本。CtxFerry 不保存也不运行其中的脚本、hook 或 MCP 服务器，也不会向 Agent 自己的目录写入任何内容。带脚本的流程请使用 [Skill](skills-and-artifacts.md)。

## 添加插件

先预览。预览会打印全部文本，包括不适用于此设备的部分，以及它最多会给一个会话增加多少字符：

```sh
ctxferry plugin add https://github.com/whynpc9/CtxFerry --subdir plugins/t3os
```

带上预览给出的 token 再次运行，即可保存与预览完全一致的文本：

```sh
ctxferry plugin add https://github.com/whynpc9/CtxFerry --subdir plugins/t3os --confirm <token>
```

来源可以是 Git URL 或本地目录。Git 来源会固定到一个 commit：默认分支当前的 commit，或用 `--ref` 指定的标签或完整 commit 哈希。

## 启用与关闭

添加并不等于启用。选择在哪里启用：

```sh
ctxferry plugin enable t3os                       # 所有位置
ctxferry plugin enable t3os --project my-project
ctxferry plugin enable t3os --tag web             # 带有此标签的 Project
ctxferry plugin disable t3os                      # 全部关闭
ctxferry plugin mute t3os                         # 仅在此设备上关闭；用 unmute 恢复
```

作用域只会叠加。若要让某个 Project 不使用插件，请按 Project 或标签为其他 Project 启用，而不是在所有位置启用。更改对新会话生效。

有些插件带有设置，设置只保存在此设备上。它们会进入 Agent 的上下文，因此不要填入 Secret：

```sh
ctxferry plugin set t3os hosts="my-box, my-other-box"
```

## 查看开销

```sh
ctxferry plugin list          # 此处的状态和字符数
ctxferry plugin show t3os     # 在此处注入的确切文本
```

单个插件最多增加 1,500 个字符，所有插件合计最多 4,096 个。放不下的插件会整体略去，上下文、`plugin list` 和 `doctor` 都会说明。

## 更新或移除

`plugin update` 会显示变更，并与 `add` 一样需要该预览的 token。用 `--ref` 固定的插件需要提供新的 `--ref`。插件不会自动更新。

```sh
ctxferry plugin update t3os
ctxferry plugin remove t3os
```

## 与其他设备共享

在你共享之前，插件只保存在此设备上。共享使用你的私有[同步](sync.md)仓库，因此其他设备从不访问插件的来源。

**请先在每台设备上更新 CtxFerry，包括桌面应用。** Workspace 一旦共享过插件，没有 `plugin share` 命令的版本就会停止同步并报告 `unsupported-schema`，直到更新为止。它的本地工作会保留。

```sh
ctxferry plugin share t3os                      # 预览
ctxferry plugin share t3os --confirm <token>
ctxferry sync
```

Workspace 的第一次共享需要你在自己的终端中运行：Agent 会话会拒绝执行。之后 Agent 也可以共享插件。

共享之后：

- 插件的文本和启用位置在每台设备上都相同。`enable`、`disable`、`update` 和 `remove` 在同步后对所有设备生效。
- 设置和 `mute` 保留在各自的设备上。请在每台设备上重新设置 `hosts`。
- 已有该插件的设备会改用共享的文本和启用位置，并保留自己的设置和 mute 状态。
- 其他设备无需再次审阅即可注入文本，因为你在添加或更新时已经审阅过。
- 来自本地目录或 SSH 地址的插件，只能在知道来源的设备上更新；来源不会共享。
- 共享的插件可以移除，但不能取消共享。

如果两台设备把插件更新到不同版本，同步会报告[冲突](recovery.md)并显示两份文本。

## 让所有 Agent 使用 T3OS 机器

[T3OS](https://github.com/pingdotgg/t3os) 把一台闲置的 x86-64 PC 变成供 Agent 使用的无显示器 Ubuntu 机器。启用 `t3os` 插件后，其他机器上的 Agent 可以像使用共享打印机一样使用它：通过 SSH 发送代码，在那里构建或测试，再取回结果。T3OS 机器不需要 CtxFerry，也不需要登录 GitHub。

在每台需要使用它的机器上，先确认 `ssh <name>` 无需输入密码即可连接。然后按上文添加插件，并运行：

```sh
ctxferry plugin set t3os hosts=<name>
ctxferry plugin enable t3os
```

如果你[共享了插件](#与其他设备共享)，其他机器只需确认 SSH 并运行 `plugin set`。

如果有多台 T3OS 机器，请全部列出。简短的备注有助于 Agent 选择；没有响应的机器会被跳过：

```sh
ctxferry plugin set t3os hosts="t3os-1 (32 GB RAM), t3os-2 (GPU)"
```

## 编写插件

```text
plugin.json              清单
context/<name>.md        每个会话都会收到的文本
skills/<name>/SKILL.md   指南：一个 Markdown 文件，front matter 中包含 name 和 description
```

`plugin.json` 遵循可移植的 [Agent Plugins](https://agent-plugins.org) 格式。CtxFerry 的部分位于 `extensions` 下：

```json
{
  "$schema": "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json",
  "name": "my-plugin",
  "version": "1.0.0",
  "description": "What it is for",
  "extensions": {
    "io.github.whynpc9.ctxferry": {
      "settings": { "host": { "description": "SSH name of the machine" } },
      "context": [
        { "file": "context/use.md", "when": { "settings": ["host"] } },
        { "file": "context/mac.md", "when": { "deviceTags": ["darwin"] } }
      ]
    }
  }
}
```

- 只有清单列出的 `context/` 文件才会使用。`when` 中的条件必须全部成立：`deviceTags` 是设备的标签，包括 `<os>` 和 `<os>/<arch>`；`settings` 中的设置必须有值。
- `{{host}}` 会插入设置的值。该文件必须在 `when` 中要求这个设置。每次使用按 200 个字符（设置的最大长度）计入 1,500 的上限。
- 指南必须在一个文件内写完整，`name` 必须与目录名一致。Agent 根据 description 决定是否读取。
- 保存的文本最多 256 KiB。含有隐藏字符的文本会被拒绝。

## 后续步骤

- [把上下文交付给 Agent](context.md)
- [CLI 参考](cli-reference.md)
