---
title: 教程：双设备编码代理工作流
---

[English](../tutorial.md) · 简体中文

你在两台机器上使用 Pi、Claude Code、Codex、OpenCode、Gemini CLI、Copilot CLI 或 Cursor 处理同一个源码 Project。私有环境说明和个人代理指令不应进入源码 Git，API 凭据也不应粘贴到代理对话中。CtxFerry 会在会话启动时交付这些上下文，使用来自你保管库的 Secret 渲染 env 来运行命令，并支持按设备开启自动同步；同时始终由人工掌握首次发布、Provider 登录和执行信任。

在本演练中，人工在设备 A 上创建一条私有叠加层规则、一篇共享参考笔记和一个独立 API 凭据引用。随后，代理在开场自动遵守该规则，并在不接触令牌的情况下运行带凭据的检查命令。私有同步将上下文、env 和凭据引用带到设备 B；人工在设备 B 上完成本地登录与信任批准后，代理重复整套工作流。示例重点展示 **Pi**（提供会话内原生审批弹窗），并同时说明其他 Harness 的终端审批流程。

![两个设备本地的 CtxFerry Workspace 通过私有 Git 仓库同步经过批准的明文记录。Checkout 路径、Provider 会话和执行信任保留在本地；凭据值在每台设备上直接来自外部 Provider。](../assets/tutorial-flow-zh-CN.svg)

CtxFerry 同步的是**开发上下文和凭据引用**，而不是凭据值、Provider 会话、Checkout 路径或执行信任。共享 Context 在专用私有同步仓库及其历史中以明文保存。

## 准备工作

- 两台 macOS 或 Linux 设备，各自安装 Go 1.27.4 或更新的兼容版本、Git、Python 3 和 POSIX shell。Shell 示例使用 `python3`。
- 一个用于安装 CLI 的 CtxFerry 源码检出目录，以及一种已安装的编码代理（Pi、Claude Code、Codex、OpenCode、Gemini CLI、Copilot CLI 或 Cursor）。Bootstrap 安装的是 CtxFerry Skill 与会话 hook，而不是代理本身。
- 一个名为 `atlas-api` 的一次性 Git 源码 Project，每台设备各有一个检出目录。你将添加下述安全 Python fixture，并通过普通源码 Git 工作流分发。该源码仓库与 CtxFerry 同步仓库相互独立。
- 一个 Infisical US Cloud Project，其中包含 `dev` 环境和路径 `/` 下名为 `DEMO_API_TOKEN` 的条目。为它设置非空、URL 安全的**一次性测试值**，不要使用生产凭据。回环 fixture 接受任意此类值。在两台设备上安装官方 `infisical` CLI 即可使用最轻量的个人登录路径（无头主机或需要使用 `secret import-env` 时可改用 Universal Auth 机器身份）。
- 两台设备上均可访问的操作系统凭据存储（macOS Keychain，或 Linux/WSL2 上已解锁的 Secret Service，如 `gnome-keyring`）。建议尽早运行 `ctxferry doctor` 确认 `Secure credential storage: available`；若在无头 Linux/WSL2 上没有 Secret Service，请参阅 [Infisical US Cloud](credentials.md#infisical-us-cloud)。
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

接下来，安装内置的 CtxFerry Skill 与会话 hook。如需先预览将写入的文件，可先加上 `--dry-run`（仅针对 Pi 可加 `--agent pi`）：

```sh
ctxferry skill bootstrap install --hook
ctxferry doctor
```

这会把 Skill 放入 `~/.agents/skills/ctxferry`（Pi、Codex、OpenCode、Gemini CLI、Copilot CLI、Cursor 等都会读取），为 Claude Code 创建指向它的链接 `~/.claude/skills/ctxferry`，并为本机探测到的受支持代理安装会话 hook：

- **Pi：**写入 `~/.pi/agent/extensions/ctxferry.ts`，在会话启动和上下文压缩（`/compact`）后自动向系统提示词注入 `ctxferry context inject --auto-sync`，并在命令需要 `trust grant` 或 `trust enable` 时直接在 Pi 内部弹出原生审批选择框。
- **其他 Harness：**注册各自的原生会话启动 hook 或插件（Codex 首次安装后需在 Codex 中运行 `/hooks` 信任一次；Cursor 需显式传 `--agent cursor` 或运行 `ctxferry hook install cursor`）。若不想安装 hook，可改用 `--instructions` 写入受管指令块。详见[把叠加层交付给 Agent](context.md#把叠加层交付给-agent)。

检查 `ctxferry doctor` 输出：确认 `Agent delivery` 为 `available`，并在进入第 3 步前确认 `Secure credential storage` 为 `available`。随后启动新的代理会话（或在已打开的 Pi 会话中执行 `/reload`），使 hook 和 Skill 生效。

## 2. 添加私有叠加层与参考笔记

公开的构建命令应放在源码 Git 中。CtxFerry 区分两类私有上下文：

- **`--overlay` 文档**：在会话启动时自动注入，等同于不进入源码 Git 的私有 `AGENTS.md`。
- **参考文档**：只以名称和摘要出现在注入索引中，代理按需通过 `ctxferry context get <name>` 读取正文。

**人工：**在已绑定的检出目录中写入一条简短的叠加层规则和一篇参考笔记：

```sh
ctxferry context put atlas-rules --overlay \
  --body 'Run python3 tools/demo_api.py check through ctxferry exec for credentialed checks.
Never print, encode, save or copy DEMO_API_TOKEN.'

ctxferry context put atlas-handoff \
  --title 'Atlas agent handoff' \
  --summary 'Loopback demo endpoint and check instructions' \
  --body '# Atlas agent handoff

The disposable API fixture listens only on 127.0.0.1:18080.
Run python3 tools/demo_api.py check through ctxferry exec to verify Bearer token delivery and redaction.'
```

启用同步后，这两篇文档都会同步，其中所有内容对代理可见。不得进入任何 Git 历史的内容，请用 `--local` 保留在此设备上。参见 [Context](context.md)。

**代理：**在 `atlas-api` 检出目录中启动新会话并直接提问——**无需提及 CtxFerry**：

```text
我在这个项目里运行 API 检查的本地规范是什么？`atlas-handoff` 笔记里写了什么？
```

由于会话 hook 在开场已自动加载 `ctxferry context inject`（其中包含 `atlas-rules` 叠加层、Project 信息、无密码的有效 Resource 端点、项目独立密钥别名以及参考文档索引），代理已经掌握你的规范，只需按需读取笔记正文：

```sh
ctxferry context get atlas-handoff --json
```

它不再需要重复运行 `context inject` 或 `context show` 来重新发现已经注入的内容。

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

**人工：**在原来的终端中登录 Infisical，配置一次 Provider，绑定令牌条目，并把它映射到 Project 的 env 中：

```sh
infisical login
ctxferry provider add default --provider infisical --method personal \
  --backend-project <infisical-project-id> --environment dev
ctxferry provider login default

ctxferry secret bind demo-token --from 'infisical://default#DEMO_API_TOKEN'
ctxferry env set DEMO_API_TOKEN '{{secret.demo-token}}'
ctxferry secret status
```

将个人 Provider 命名为 `default` 会自动采用当前激活的 `infisical` CLI profile。如果在无头主机、CI 中使用，或需要运行 `secret import-env`，可改为添加 `--method universal-auth` Provider，并通过受保护启动器提供 `INFISICAL_CLIENT_ID` 和 `INFISICAL_CLIENT_SECRET`；参见 [Infisical US Cloud](credentials.md#infisical-us-cloud)。

`infisical://default#DEMO_API_TOKEN` 指向 Provider 默认后端项目和环境中路径 `/` 下的键 `DEMO_API_TOKEN`。`secret status` 应报告已认证且条目可读取，同时不暴露任何值。登录会话保存在设备 A 的操作系统凭据存储中，不会同步。

在第一次交付令牌的运行之前，在设备 A 上审查并启用此检出目录的执行信任：

```sh
ctxferry trust preview
ctxferry trust enable --preview <trust-preview-token>
```

检查环境模板、绑定及其 Provider 定位符。执行信任和按次授权有意留给人工决定：在代理会话内部执行 `trust enable` 或 `trust grant` 会直接被 `human-required` 拒绝。

**代理：**重新启动一个新会话（让注入的上下文包含新增的 `DEMO_API_TOKEN`），在 fixture 服务器保持运行的情况下直接提问：

```text
运行 Atlas demo API 检查，并告诉我回环 API 是否接受了请求。
```

代理会自动遵循 `atlas-rules`，通过 `exec` 执行命令：

```sh
ctxferry exec --json -- python3 tools/demo_api.py check
```

fixture 会回显请求头，转发的子进程输出包含：

```text
{"authorization": "Bearer [REDACTED]"}
```

CtxFerry 自行解析 Provider 条目，并只把 `DEMO_API_TOKEN` 交付到子进程的环境中；转发的 stdout 和 stderr 中已交付的值都会被替换为 `[REDACTED]`。

脱敏不是操作系统安全边界：子进程可以读取、转换、打印或传输它收到的内容。只运行你信任的代码，也不要让代理用 `env`、`printenv` 或自定义脚本展示原始值。

### 可选：体验高危凭据的按次审批（`--confirm-each-run`）

对于数据库管理员口令等高权限凭据，可以为绑定加上 `--confirm-each-run`：

```sh
ctxferry secret bind demo-token --from 'infisical://default#DEMO_API_TOKEN' --confirm-each-run
```

让代理再次运行 demo API 检查。`ctxferry exec` 会在访问保管库之前拦截并返回 `approval-required`：

- **在交互式 Pi 中（已安装 `--hook`）：**CtxFerry 扩展会通过 `ctxferry trust pending --json` 核验待审请求，并在 Pi 内直接弹出原生选择框，列出 Project、仓库、目录、密钥定位符和完整 `argv`。选择 **Approve this command once**（严格绑定该目录与 `argv`）、**15 min**、**1 hour** 或 **Deny**；批准后代理会在同一轮自动重试，无需切换终端。你也可以随时在 Pi 中运行 `/ctxferry-approve` 查看待审请求。
- **在其他 Harness 中：**在自己的终端运行 `ctxferry trust grant`（或 `ctxferry trust grant --ttl 15m`），交互式查看最近的待审请求并按 `y` 确认，无需手动复制 24 位 token。也可以在代理旁边保持 `ctxferry trust watch` 运行：请求出现时按 `1`，等待中的命令会自动继续。Claude Code 和 Codex 还可以在自己的界面中询问，参见[在 Claude Code 或 Codex 中审批](credentials.md#在-claude-code-或-codex-中审批)。

如果希望后续步骤恢复持久信任，重新去掉 `--confirm-each-run` 并启用信任即可：

```sh
ctxferry secret bind demo-token --from 'infisical://default#DEMO_API_TOKEN'
ctxferry trust preview
ctxferry trust enable --preview <trust-preview-token>
```

## 4. 私有同步并在设备 B 上完成本地设置

**设备 A 上的人工：**准备 Git 和 GitHub 元数据身份验证，然后验证专用私有目标。`sync enable` 不上传任何内容：

```sh
ctxferry sync enable --remote git@github.com:<owner>/atlas-context.git
```

只有当响应显示 `state: "enabled"`、`check.gitReachable: true` 和 `check.privacy: "private"` 时才继续。审查共享源材料以及 `sync preview` 列出的导出内容，把其中的 `previewId` 复制到批准命令中：

```sh
ctxferry sync preview
ctxferry sync init --preview <sync-preview-id>
ctxferry sync status
```

确认结果中有 `state: "synced"` 和 `head`。如果希望之后设备 A 上的共享编辑自动在后台推送（且会话 hook 在开场自动刷新），可以在此设备上开启自动同步：

```sh
ctxferry sync auto on
```

`sync auto` 默认关闭，且仅对当前设备生效。参见[按设备启用自动同步](sync.md#按设备启用自动同步)。

导出内容包括共享 Context 正文（`atlas-rules` 和 `atlas-handoff`）、带 env 的 Project、Provider 设置和 SecretBinding 定位符。不包括令牌值、Provider 会话、检出目录绑定和路径以及执行信任。已发布的 Context 是明文，即使之后删除也会保留在仓库历史中。

**设备 B 上的人工：**安装相同的 CLI，并准备它自己的源码检出目录。使用全新的 CtxFerry 数据根目录：不要复制设备 A 的 SQLite catalog、WAL、锁、托管 Git 仓库或凭据存储，也不要先运行 `init`。加入现有 Workspace 并订阅 Project：

```sh
ctxferry join git@github.com:<owner>/atlas-context.git --subscribe atlas-api
cd /path/to/device-b/atlas-api
ctxferry project bind --project atlas-api
ctxferry project list
ctxferry project inspect
```

成功的 `join` 也会显示 `state: "synced"`。`--project atlas-api` 把此检出目录附加到已同步的 Project，而不是创建重复的 Project。

在设备 B 上安装 Skill 和会话 hook，运行 `ctxferry doctor` 确认 `Secure credential storage: available`，按需开启自动同步，并登录此设备自己的 Infisical 会话：

```sh
ctxferry skill bootstrap install --hook
ctxferry doctor
ctxferry sync auto on   # 可选
infisical login
ctxferry provider login default
ctxferry secret status
```

即使设备 A 已启用同一个 env，设备 B 上的执行信任一开始仍是 `not-enabled`。登录和信任永不同步；每台设备按仓库克隆在本地独立审批。这里有两种方式：

- **现在就在终端审批（适用于所有 Harness）：**
  ```sh
  ctxferry trust preview
  ctxferry trust enable --preview <device-b-trust-preview-token>
  ```
- **或在第 5 步中直接在 Pi 内审批：**如果使用带 `--hook` 的交互式 Pi，这里可以先不跑 `trust enable`；第 5 步中 Pi 命中 `trust-required` 时会自动弹出完整的执行定义审查框，在会话内一键启用即可。

## 5. 在设备 B 上重复工作流并验证自动同步

**人工：**确认第 3 步的 `tools/demo_api.py` 已存在于设备 B 的源码检出目录中，然后在另一个终端中启动其回环服务器：

```sh
cd /path/to/device-b/atlas-api
python3 tools/demo_api.py serve
```

**代理：**在设备 B 的检出目录中打开新会话并直接提问：

```text
读取 `atlas-handoff` 笔记，然后运行里面描述的 demo API 检查。
```

代理会读取同步过来的笔记，并通过 `exec` 运行检查：

```sh
ctxferry context get atlas-handoff --json
ctxferry exec --json -- python3 tools/demo_api.py check
```

如果你在设备 B 上跳过了终端 `trust enable` 并使用 Pi，Pi 会弹出展示 env 模板和 Infisical 定位符的确认框；选择 **Enable on this device (persistent)** 后代理会立即重试，并得到同样的 `Bearer [REDACTED]` 响应。

### 验证后续双设备同步

在设备 A 上更新 `atlas-handoff`：

```sh
ctxferry context put atlas-handoff \
  --title 'Atlas agent handoff' \
  --summary 'Loopback demo endpoint and check instructions (updated)' \
  --body '# Atlas agent handoff

The disposable API fixture listens only on 127.0.0.1:18080.
Run python3 tools/demo_api.py check through ctxferry exec.
Synced edit verified from device A.'
```

- **若两台设备都开启了 `ctxferry sync auto on`：**设备 A 会在几秒内通过独立后台进程推送改动，设备 B 下一次启动代理会话时会由 `context inject --auto-sync` 自动拉取（限时 3 秒；离线时仍正常读取本地并附带一条过期提示）。
- **若未开启自动同步：**在设备 A 运行 `ctxferry sync`，再到设备 B 运行 `ctxferry sync`。

继续阅读 [Context](context.md)、[凭据与执行信任](credentials.md)、[env、Resource 与 exec](env-and-resources.md)、[私有同步](sync.md)和 [CLI 参考](cli-reference.md)，了解作用域、变体、Resource 端点覆盖、JSON 自动化和恢复流程。
