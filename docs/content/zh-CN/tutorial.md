---
title: 教程：双设备编码代理工作流
---

[English](../tutorial.md) · 简体中文

你在两台机器上使用 Claude Code、Codex、Cursor 或 Pi 处理同一个源码 Project。某些私有环境说明和代理指令不应进入源码 Git，API 凭据也不应粘贴到代理对话中。CtxFerry 让每个代理发现你编写的上下文，并使用 env 运行命令，其中的 Secret 来自你的保管库；同时由你控制发布、Provider 登录和执行信任。

在本演练中，人工在设备 A 上创建一条共享笔记和一个独立 API 凭据引用。随后，编码代理发现该笔记并运行一个使用令牌的命令，无需接触令牌。私有同步把笔记、env 和凭据引用带到设备 B；人工在设备 B 上完成本地登录和信任审批，然后由代理重复整套工作流。

![两个设备本地的 CtxFerry Workspace 通过私有 Git 仓库同步经过批准的明文记录。Checkout 路径、Provider 会话和执行信任保留在本地；凭据值在每台设备上直接来自外部 Provider。](../assets/tutorial-flow.png)

CtxFerry 同步的是**开发上下文和凭据引用**，而不是凭据值、Provider 会话、Checkout 路径或执行信任。共享 Context 在专用私有同步仓库及其历史中以明文保存。

## 准备工作

- 两台 macOS 或 Linux 设备，各自安装 Go 1.27.4 或更新的兼容版本、Git、Python 3 和 POSIX shell。Shell 示例使用 `python3`。
- 一个用于安装 CLI 的 CtxFerry 源码检出目录，以及一种读取 `~/.agents/skills` 或 `~/.claude/skills` 的已安装编码代理：Codex、Claude Code、Cursor 或 Pi。Bootstrap 安装的是 CtxFerry Skill，而不是代理本身。
- 一个名为 `atlas-api` 的一次性 Git 源码 Project，每台设备各有一个检出目录。你将添加下述安全 Python fixture，并通过 Project 的普通源码 Git 工作流分发。该源码仓库与 CtxFerry 同步仓库相互独立。
- 一个 Infisical US Cloud Project，其中包含 `dev` 环境和路径 `/` 下名为 `DEMO_API_TOKEN` 的条目。为它设置非空、URL 安全的**一次性测试值**，不要使用生产凭据。回环 fixture 接受任意此类值。Universal Auth 身份需要读取权限，每台设备还需要可访问的操作系统凭据存储。
- 一个名为 `atlas-context` 的空专用**私有 GitHub 仓库**，以及两台设备上均可用的 Git 和 GitHub 元数据身份验证。身份验证详情见[私有同步](sync.md#启用并验证私有目标)。
- 两台设备上的 TCP 端口 `18080` 均空闲，供回环 fixture 使用。

第 1–2 步和本地注册步骤不需要 Provider 登录。Provider 身份验证、首次发布和设备 B 加入需要网络。将每个 `<angle-bracket>` 值替换为你自己的输出或服务元数据。人工命令使用默认输出。大多数命令输出文本，`sync` 和 `join` 则输出带缩进的 JSON。代理使用 `--json` 获取结构化结果。

## 1. 初始化设备 A 并连接编码代理

**人工：**从 CtxFerry 源码检出目录安装 CLI。然后初始化一个本地 Workspace 并绑定源码检出目录：

```sh
go install ./cmd/ctxferry
ctxferry init
cd /path/to/atlas-api
ctxferry project bind --slug atlas-api --summary "Atlas public API"
```

如果 `PATH` 中找不到 `ctxferry`，请参阅[安装并绑定你的第一个检出目录](getting-started.md)。绑定和绝对 Checkout 路径保留在设备 A 上；此克隆的每个 worktree 都解析到同一个 Project。

接下来，为代理安装内置 CtxFerry Skill。如需先查看写入内容，可加上 `--dry-run`：

```sh
ctxferry skill bootstrap install
```

这会把 Skill 放入 Codex、Cursor 和 Pi 读取的 `~/.agents/skills/ctxferry`，并为 Claude Code 创建指向它的链接 `~/.claude/skills/ctxferry`（`CLAUDE_CONFIG_DIR` 可选择自定义的 Claude Code 目录）。这与 `npx skills add -g` 生成的布局相同，且不会修改你的指令文件：它只会打印一段你可以加入这些文件的简短说明。带 `--instructions` 重新运行会写入这段说明，带 `--hook` 则通过 Claude Code 会话 hook 加载你的[私有 AGENTS.md 叠加层](context.md#私有-agentsmd-叠加层)。安装后启动新的代理会话，以便它发现该 Skill。

**代理：**在 `atlas-api` 检出目录中提问：

```text
Use CtxFerry to inspect this checkout. Tell me which context documents and env entries are available.
```

Skill 会引导代理首先运行：

```sh
ctxferry context show --json
```

此时 Project 已存在，但还没有文档或 env。如果代理找不到 `ctxferry`，请修复其环境中的 `PATH`，而不是把上下文粘贴到对话中。

## 2. 添加私有代理上下文并让代理发现它

公开的构建命令应放在源码 Git 中。本例记录的是私有环境说明和个人代理指令，它们适合放在你的专用私有同步仓库，而不适合放在源码 Project 中。

**人工：**在已绑定的检出目录中写入一篇文档：

```sh
ctxferry context put atlas-handoff \
  --title 'Atlas agent handoff' \
  --summary 'Loopback demo and credential conventions' \
  --body '# Atlas agent handoff

The disposable API fixture listens only on 127.0.0.1:18080.
Run python3 tools/demo_api.py check through ctxferry exec for credentialed checks.
Never print, encode, save or copy DEMO_API_TOKEN.'
```

启用同步后，该文档会同步，其中所有内容对代理可见。不得进入任何 Git 历史的内容，请用 `--local` 保留在此设备上。参见 [Context](context.md)。

**代理：**在检出目录中启动会话并提问：

```text
Read the Atlas agent handoff with CtxFerry. Summarize the local demo and the rules for credentialed checks.
```

在底层，Skill 让代理先读取索引，再按名称只获取所需的文档：

```sh
ctxferry context show --json
ctxferry context get atlas-handoff --json
```

`context show` 返回 Project 摘要和文档索引，不返回文档正文；`context get` 返回正文。

## 3. 让代理使用 API 凭据而不暴露它

本例使用独立凭据：API 令牌不需要 CtxFerry Resource。示例还使用本地 fixture 而不是真实第三方 API，因此演练不会修改生产数据。

### 创建安全测试 fixture

**人工：**将 `tools/demo_api.py` 添加到一次性源码检出目录，并通过普通源码 Git 工作流提交：

```python
import json
import os
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.request import Request, urlopen

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        authorization = self.headers.get("Authorization", "")
        body = json.dumps({"authorization": authorization}).encode()
        self.send_response(200 if authorization.startswith("Bearer ") and authorization[7:] else 401)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

if sys.argv[1:] == ["serve"]:
    HTTPServer(("127.0.0.1", 18080), Handler).serve_forever()
elif sys.argv[1:] == ["check"]:
    request = Request(
        "http://127.0.0.1:18080/check",
        headers={"Authorization": "Bearer " + os.environ["DEMO_API_TOKEN"]},
    )
    with urlopen(request) as response:
        print(response.read().decode())
else:
    raise SystemExit("usage: demo_api.py serve|check")
```

该文件不包含令牌。服务器只监听回环地址，接受任意非空 Bearer 令牌，并刻意回显 Authorization 请求头，以便验证输出脱敏。不要将 fixture 指向外部服务。

在设备 A 的另一个终端中启动服务器并保持运行：

```sh
cd /path/to/atlas-api
python3 tools/demo_api.py serve
```

### 绑定凭据并通过 env 交付

**人工：**在原来的终端中，描述一次 Provider，绑定令牌条目，并把它映射到 Project 的环境中：

```sh
ctxferry provider add team --provider infisical --method universal-auth \
  --backend-project <infisical-project-id> --environment dev
ctxferry secret bind demo-token --from 'infisical://team#DEMO_API_TOKEN'
ctxferry env set DEMO_API_TOKEN '{{secret.demo-token}}'
```

`infisical://team#DEMO_API_TOKEN` 指向 Provider 默认后端项目和环境中路径 `/` 下的键 `DEMO_API_TOKEN`。env 属于 Project，因此每个检出目录和设备都使用它。这些命令只记录引用，不读取条目的值。

**人工：**为此设备进行身份验证，并在不暴露值的情况下检查状态。通过受保护的启动器提供 `INFISICAL_CLIENT_ID` 和 `INFISICAL_CLIENT_SECRET`，切勿放在代理对话或命令行中：

```sh
CTXFERRY_INFISICAL_PROFILE=team ctxferry provider login team
ctxferry secret status
```

状态应报告 `demo-token` 身份验证成功且条目可读取。登录会把 Provider 会话存入设备 A 的操作系统凭据存储，不会同步。

在第一次交付令牌的运行之前，人工在此设备上审查并启用 Project 的 env：

```sh
ctxferry trust preview
ctxferry trust enable --preview <trust-preview-token>
```

检查环境模板、绑定及其 Provider 定位符。使用此设备输出的预览令牌。Provider 身份验证和执行信任有意留给人工负责；Skill 会让代理停下来请求这些交接，而不是自行执行。

**代理：**在 fixture 服务器仍在运行时提问：

```text
Use CtxFerry to run the Atlas demo API check. Report whether the loopback API accepted the request. Do not inspect, print, encode, save or copy DEMO_API_TOKEN.
```

代理通过 `exec` 运行命令：

```sh
ctxferry exec --json -- python3 tools/demo_api.py check
```

fixture 会返回其请求头，转发的子进程输出包含：

```text
{"authorization": "Bearer [REDACTED]"}
```

CtxFerry 自行解析 Provider 条目，并只把 `DEMO_API_TOKEN` 交付到子进程的环境中。代理不需要读取它，也不需要把它放进命令参数。CtxFerry 会把转发的 stdout 和 stderr 中已交付的值替换为 `[REDACTED]`。

脱敏不是操作系统安全边界：子进程可以读取、转换、打印或传输它收到的内容。因此 Skill 禁止有意读取、打印、编码、写入文件、复制 Secret 以及把值作为命令参数传递。只运行你信任的代码，也不要让代理用 `env`、`printenv` 或自定义脚本展示原始值。

## 4. 私有同步并在设备 B 上完成本地设置

**设备 A 上的人工：**准备 Git 和 GitHub 元数据身份验证，然后验证专用私有目标。`sync enable` 不上传任何内容：

```sh
ctxferry sync enable --remote git@github.com:<owner>/atlas-context.git
```

只有当响应显示 `state: "enabled"`、`check.gitReachable: true` 和 `check.privacy: "private"` 时才继续。审查共享源材料以及 `sync preview` 列出的导出内容。把其中的 `previewId` 复制到批准命令中：

```sh
ctxferry sync preview
ctxferry sync init --preview <sync-preview-id>
ctxferry sync status
```

确认结果中有 `state: "synced"` 和 `head`。初始的 `lastSyncAt` 可能为 `null`。

导出内容包括共享 Context 正文、带 env 的 Project、Provider 设置和 SecretBinding 定位符。不包括令牌值、Provider 会话、检出目录绑定和路径以及执行信任。已发布的 Context 是明文，即使之后删除也会保留在仓库历史中。

**设备 B 上的人工：**安装相同的 CLI，并准备它自己的源码检出目录。使用全新的 CtxFerry 数据根目录：不要复制设备 A 的 SQLite catalog、WAL、锁、托管 Git 仓库或凭据存储，也不要先运行 `init`。加入现有 Workspace 并订阅 Project：

```sh
ctxferry join git@github.com:<owner>/atlas-context.git --subscribe atlas-api
cd /path/to/device-b/atlas-api
ctxferry project bind --project atlas-api
ctxferry project list
ctxferry project inspect
```

成功的 `join` 也会显示 `state: "synced"`。`--project atlas-api` 把此检出目录附加到已同步的 Project，而不是创建重复的 Project。`project list` 应只显示一个 `atlas-api`，检查结果应显示设备 B 的本地路径。

为此设备上的代理安装 Skill：

```sh
ctxferry skill bootstrap install
```

然后建立此设备自己的 Provider 会话和信任：

```sh
CTXFERRY_INFISICAL_PROFILE=team ctxferry provider login team
ctxferry secret status
ctxferry trust preview
ctxferry trust enable --preview <device-b-trust-preview-token>
```

即使设备 A 已启用同一个 env，信任预览一开始仍是 `not-enabled`。登录和信任不会同步；每台设备在本地、按仓库克隆分别做出这些决定。

## 5. 让设备 B 上的代理重复整套工作流

**人工：**确认第 3 步的 fixture 已存在于设备 B 的源码检出目录中，然后在另一个终端中启动其回环服务器：

```sh
cd /path/to/device-b/atlas-api
python3 tools/demo_api.py serve
```

**代理：**在设备 B 的检出目录中打开新会话并提问：

```text
Use CtxFerry to read the Atlas agent handoff, then run the demo API check it describes. Report the result without inspecting or printing DEMO_API_TOKEN.
```

代理现在拥有与设备 A 相同的发现和执行路径：

```sh
ctxferry context show --json
ctxferry context get atlas-handoff --json
ctxferry exec --json -- python3 tools/demo_api.py check
```

你应该看到同一条私有笔记，以及另一个带有 `Bearer [REDACTED]` 的成功响应。Project、其 env 和凭据引用与设备 A 一致；Device ID、检出路径、Provider 会话和执行信任是设备 B 本地的。如果代理收到 `authentication-required`、`execution-definition-changed` 或其他交接错误，它必须停下来询问人工，而不是读取令牌或自行修改信任。

之后的共享编辑，请先在编辑设备上运行 `ctxferry sync`，再在另一台设备上运行。同步离线时，本地读取仍然可用。

继续阅读 [Context](context.md)、[凭据与执行信任](credentials.md)、[env、Resource 与 exec](env-and-resources.md)、[私有同步](sync.md)和 [CLI 参考](cli-reference.md)，了解作用域、变体、JSON 自动化和恢复流程。
