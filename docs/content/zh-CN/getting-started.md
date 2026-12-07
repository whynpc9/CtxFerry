---
title: 安装并绑定你的第一个检出目录
---

[English](../getting-started.md) · 简体中文

本指南将创建一个可用的本地 Workspace，无需账户、网络连接、桌面应用或凭据 Provider。绑定目录不要求 Git；但 worktree 解析、远程地址和 Git 同步需要 Git。

## 从源码安装 CLI

你需要 CtxFerry 源码检出目录，以及与 `go.mod` 中版本兼容的 Go 工具链（此源码版本使用 Go 1.27.4）。

从 CtxFerry 源码目录运行：

```sh
go install ./cmd/ctxferry
ctxferry --help
```

`go install` 会将 `ctxferry` 放入 Go 二进制目录。如果第二条命令找不到它，请将该目录加入 `PATH`；`go env GOBIN` 和 `go env GOPATH` 可以显示相关 Go 设置。帮助输出可以确认可执行文件是否可用。

## 初始化本地 Workspace

运行：

```sh
ctxferry init --json
```

成功结果包含 `ok: true`，以及 `data.workspace`、`data.device` 和 `data.created`。CtxFerry 在应用数据根目录中创建一个 Workspace 和一个 Device 身份。重复执行 `init` 会保留这些身份，并报告 `created: false`。

初始化不会联系 GitHub 或 Secret Provider。在决定是否配置同步之前，你可以继续使用所有本地工作流。

## 将检出目录绑定到 Project

进入一个现有项目目录，然后运行：

```sh
cd /path/to/your/checkout
ctxferry project bind --slug my-project --summary "What this Project is" --json
ctxferry project list
ctxferry project inspect --json
```

`project bind` 绑定当前目录，或你传入的路径。将 `my-project` 替换为唯一的小写 slug，或省略 `--slug`，让系统根据目录名生成。结果包含 `data.project` 和 `data.binding`，其中包括规范化本地路径。对于 Git 检出目录，Project 会记录检出目录的远程地址以及它在仓库中所占的子目录。

- `project list` 输出 Project slug 和稳定 UUID。
- `project inspect` 输出 Project、它在本机的检出目录、当前目录的解析方式、可用时的 Git 信息、关联 Project，以及此 Device 的身份。

目录可以是 Git 检出目录、worktree 或非 Git 目录。绑定写入 CtxFerry 应用数据根目录，而不是被绑定目录。重复相同绑定会保留 Project 身份。

命令根据工作目录解析 Project。位于已绑定检出目录内的目录会选中它，同一个 Git 克隆的任何 worktree 也会选中它，无需再次绑定。在包含多个 Project 的 monorepo 中，匹配子目录最长的 Project 胜出。要绑定同一 Project 的另一个独立克隆，请运行：

```sh
ctxferry project bind /path/to/another-clone --project my-project
```

在检出目录之外，`--project <slug-or-uuid>` 可以显式选择 Project。当它在此设备上恰好有一个检出目录时，命令使用该检出目录；有多个时，命令以 `ambiguous-checkout` 失败并列出路径。CtxFerry 无法解析的目录会以 `project-unbound` 失败，远程地址匹配会作为候选项报告，绝不会自动绑定。

## 描述 Project

```sh
ctxferry project summary "Public API for the Atlas product"
ctxferry project tag add dotnet backend
ctxferry project link add atlas-web --purpose "Frontend used for end-to-end checks"
ctxferry project remote add git@gitlab.internal:platform/atlas-api.git
```

摘要位于 Agent 看到的 `context show` 开头。标签选择 `tag:<name>` [文档和配置](context.md)。关联指向相关 Project；在每台设备上，每个关联都会报告其本地检出路径、`not-checked-out` 或 `not-subscribed`。远程地址接受任何不含凭据的 Git URL，包括自托管服务器。

## 选择并保护数据目录

默认应用数据根目录如下：

- Linux 和 WSL：`$XDG_DATA_HOME/ctxferry`，或 `~/.local/share/ctxferry`。
- macOS：`~/Library/Application Support/ctxferry`。
- Windows：`%LOCALAPPDATA%\ctxferry`。

Windows 和 WSL 是独立执行环境，需要分别安装。要隔离测试安装或模拟另一台设备，请设置 `CTXFERRY_DATA_DIR`：

```sh
CTXFERRY_DATA_DIR=/path/to/isolated-ctxferry ctxferry init --json
CTXFERRY_DATA_DIR=/path/to/isolated-ctxferry ctxferry project list --json
```

请将数据根目录放在本地文件系统上，并位于所有已绑定源码目录之外。活动 catalog 位于该根目录下的 `workspaces/default/catalog.sqlite`；它使用 WAL 模式，不是可以在运行中设备之间复制或放入同步文件夹的文件。查询不会创建缺失的存储，损坏或版本过新而不受支持的 catalog 也不会被自动替换。

## 使用机器可读接口约定

每个命令都接受 `--json`。此时标准输出只包含一个对象，帮助和失败也是如此：

```json
{"schemaVersion":1,"ok":true,"data":{"projects":[]},"error":null}
```

失败时包含 `ok: false`、`data: null`，以及具有稳定 `code` 和人类可读 `message` 的 `error`；可选的 `details` 提供结构化证据。消息也会写入标准错误。退出码 0 表示成功，2 表示用法错误，1 表示应用或存储错误。`exec --json` 改为写入 JSONL 流；请参阅 [Profile、Resource 与 exec](profiles-and-resources.md#运行命令)。

## 后续步骤

- [跟随编码代理教程](tutorial.md)，在两台设备上连接 Agent、私有 Context 和 Profile 环境。
- [编写 Context 文档](context.md)并选择其作用域。
- 绑定或路径未按预期解析时，[使用 doctor 检查此设备](diagnostics.md)。
- 只有准备好检查并发布共享明文记录时，才[连接私有同步](sync.md)。
- [打开原生桌面应用](desktop.md)，检查此检出目录、修改其配置或查看等待同步的记录。
