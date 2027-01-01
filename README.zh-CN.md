# CtxFerry

[English](README.md) · [简体中文](README.zh-CN.md)

CtxFerry 在设备之间传递不在 Git 中的开发上下文：你的私有 `AGENTS.md` 叠加层、Project 拓扑、笔记、服务 URI，以及对 vault 中 Secret 的引用。它在会话开始时通过 `context inject`、按需通过 `context show` 把上下文交给代理，并通过 `exec` 交给程序：`exec` 会用服务端点和已脱敏的 Secret 渲染 Project 的 env。CtxFerry 离线可用，无需登录，从不存储 Secret 值。

[使用指南](docs/content/zh-CN/index.md) · [开发者文档](docs/README.zh-CN.md)

```sh
go build -o ctxferry ./cmd/ctxferry
ctxferry init
ctxferry project bind . --summary "Public API service"
ctxferry context show
ctxferry exec -- go test ./...
```

## 数据与输出

设置 `CTXFERRY_DATA_DIR` 可以隔离一套安装。Linux/WSL 默认使用 `$XDG_DATA_HOME/ctxferry`（或 `~/.local/share/ctxferry`），macOS 默认使用 `~/Library/Application Support/ctxferry`，Windows 默认使用 `%LOCALAPPDATA%\ctxferry`。Windows 和 WSL 使用相互独立的安装。请将数据根目录放在已绑定目录之外，并位于本地文件系统上：其中包含正在使用的 WAL 模式 SQLite 数据库，不是可共享的同步文件夹。

每个应用数据根目录保存一个 Workspace 和一个 Device，数据库位于 `workspaces/default/catalog.sqlite`。UUID 在重启后保持稳定。不支持的新 schema 和损坏的数据库会直接报错，不会被替换。

每条命令都接受 `--json`，输出一个信封对象（失败和帮助信息也是如此）：

```json
{"schemaVersion":1,"ok":true,"data":{"projects":[]},"error":null}
```

失败时返回 `ok:false`、`data:null`，以及包含 `code` 和 `message` 的错误；错误信息也会写入 stderr。退出码 0 表示成功，2 表示用法错误，1 表示应用错误。`exec --json` 改为输出 JSONL 事件流。文本输出供人阅读；JSON 字段名和 schema 版本构成脚本接口约定。

运行 `ctxferry doctor` 检查此设备。每项检查都有独立的状态和证据，报告可以离线生成。

CLI 只负责解析和渲染；`internal/app` 负责操作和校验，`internal/store` 负责持久化。运行 `go test -count=1 ./...` 和 `go vet ./...`。`internal/testcli` 测试工具使用隔离的数据目录和主目录驱动真实二进制文件。

## 原生桌面应用

在其独立的 Go 模块中运行 MyGo 原生桌面应用：

```sh
cd cmd/ctxferry-desktop
go run .
```

Home、Projects、Artifacts、Plugins、This device 和 Sync 打开与 CLI 相同的本地 Workspace。Home 列出需要关注的事项，并打开解决它们的位置。Project 的标签页涵盖其 env 和变体、auto-exec 规则和信任、Context 和私有 AGENTS.md 叠加层、Resource、凭据、运行记录和 Artifact，以及 Skill。Artifacts 跨 Project 提供 Library、运行记录、上传、Artifact 存储和保留策略。Plugins 管理第三方指令、按作用域开关、本机设置、更新与共享。This device 汇总 shim、Agent 交付、Provider 和本机记录。打开 **Approvals** 可审核待处理请求、复制终端命令或查看决策日志。Sync 分别展示自动同步和系统服务的状态，还可查看仓库、队列与备份范围。参阅[图解桌面指南](docs/content/zh-CN/desktop.md)。

## Project 与拓扑

`project bind [path]` 将目录（默认当前目录）绑定到 Project，目录是新的时会创建 Project。Project 记录 `summary`、Git `remotes`、它在仓库中占据的 `subdir`、`tags` 以及指向相关 Project 的 `links`。绑定 Git 检出目录时会加入其 remote。任何不含凭据的 remote 都能规范化，包括自托管 GitLab 和非标准端口上的 SSH remote。

```sh
ctxferry project bind . --slug api --summary "Public API service"
ctxferry project tag add dotnet gitlab-internal
ctxferry project link add web --purpose "Frontend for end-to-end checks"
ctxferry project remote add git@gitlab.internal:platform/api.git
ctxferry project inspect
```

命令根据工作目录解析 Project：位于已绑定检出目录内，或同一克隆的另一个 worktree 内，即选中该目录；在 monorepo 中，最长匹配的 `subdir` 优先。`--project <slug-or-uuid>` 显式选择 Project；该 Project 在此设备上恰好有一个检出目录时，命令使用它。否则命令以 `ambiguous-checkout` 失败并列出已绑定路径。每个 `(remote, subdir)` 组合只属于一个 Project。

`project inspect` 和 `context show` 把每个 link 报告为 `bound`（附本地路径）、`not-checked-out` 或 `not-subscribed`。link 从不阻塞同步。

## Context 与私有 AGENTS.md 叠加层

Context 文档是在 `project`（默认）、`tag:<name>`、`global` 或 `device` 作用域内按名称查找的 Markdown。`context get` 按 device、Project、Project 的标签、global 的顺序查找。device 作用域的文档仅保存在本机。文档中的所有内容对 Agent 可见。Secret 请放入 SecretBinding。

```sh
ctxferry context put runbook --title "Release runbook" --file runbook.md
ctxferry context put style --scope global --body "Prefer small pull requests."
ctxferry context put scratch --scope device --body "Device-only note"
ctxferry context get runbook
ctxferry context search "release"
ctxferry context import ./notes.md --scan
```

标记为 `--overlay` 的文档是私有 `AGENTS.md` 的一部分。Agent 会遵循其中的约定，无需在仓库中保存文件。`ctxferry context inject` 依次打印 global、标签、Project 和 device 叠加层，接着输出生效的插件，再打印生效的 env 和 Resource 绑定别名等实时信息。在已绑定 Project 之外，它会打印 global 和 device 叠加层以及在所有位置启用的插件。

```sh
ctxferry context put review --overlay --scope tag:gitlab-internal \
  --body "No review bot here: run an independent local review before pushing."
ctxferry context put subscriptions --overlay --scope device \
  --body "This workstation has no macOS GUI; hand visual checks to the MacBook."
ctxferry context inject
```

代理以你选择的两种方式之一收到叠加层。`ctxferry skill bootstrap install --instructions` 在此设备上每个代理的用户级指令文件中写入一段简短的托管说明，告诉代理在开始工作时运行 `context inject`。`ctxferry hook install <agent>` 则通过 hook、扩展或插件，让代理在每个会话中自行运行它。支持的代理为 `claude-code`、`codex`、`pi`、`opencode`、`gemini-cli`、`copilot-cli` 和 `cursor`，参见[各代理支持的交付方式](docs/content/zh-CN/context.md)。CtxFerry 从不在未经请求时安装 hook。

[插件](docs/content/zh-CN/plugins.md)向这份上下文加入第三方指令，例如如何使用你的 T3OS 机器。每个插件都可以在所有位置、按 Project 或按标签启用，关闭时不增加任何内容。插件在运行 `plugin share` 之前只保存在本机；设置和 `mute` 始终保留在各自本机。

`context show` 是代理的入口页。它在 8 KiB 内报告 Project、此设备及其标签、当前分支和生效的 env 变体、拓扑、env 和变体、其他设备，以及分页的 Resource 和文档索引。参阅 [Context 指南](docs/content/zh-CN/context.md)。

## Resource

Resource 是 Project 使用的服务，用一个不含凭据的服务 URI 描述：`mysql://root@127.0.0.1:3306/sakila`、`postgres://app@db.internal/app`、`dm://SYSDBA@10.0.0.5:5236`、`https://…`、`tcp://host:port`、`unix:///path`，或相对检出目录的 `sqlite://`、`file://` 路径。密码绝不写入 URI，请把它们绑定为 Secret。子 Resource（`--parent`）没有端点时使用父级的端点；只写路径的子端点（例如 `/sakila`）保留父级的协议、用户、主机和端口。

```sh
ctxferry resource add mysql --endpoint mysql://root@127.0.0.1:3306 --purpose "Local MySQL"
ctxferry resource add sakila --parent mysql --endpoint /sakila
ctxferry resource override mysql mysql://root@127.0.0.1:13306
ctxferry resource inspect sakila
```

当此设备通过其他地址（例如转发端口）访问服务时，`resource override` 设置此设备的端点；它从不同步，继承该端点的子 Resource 也会跟随。Resource 默认同步，使用 `--local` 添加时除外。CtxFerry 从不管理网络或探测服务：VPN、隧道和 DNS 属于操作系统的职责。

## Provider 与 Secret

每个 vault 连接只需配置一次命名 Provider，然后用简洁的 `--from` 引用把别名绑定到条目。绑定在 Resource 上（`--resource`）时以 `<resource>:<alias>` 引用；不绑定 Resource 的是独立凭据，例如 API key。

```sh
ctxferry provider add team --provider infisical --method universal-auth \
  --backend-project <infisical-project-id> --environment dev
ctxferry provider login team
ctxferry secret bind app --from infisical://team/db#DB_PASSWORD --resource sakila
ctxferry secret bind admin --from infisical://team/db#DB_ADMIN --resource mysql --confirm-each-run
ctxferry secret bind openai --from infisical://team/agents#OPENAI_API_KEY
ctxferry secret bind deploy --from bitwarden://vault/<item-uuid>
ctxferry secret list
ctxferry secret status
```

Infisical 引用为 `infisical://<provider>[/<project>/<env>][/<path>]#<key>`；Provider 设置了 project 和环境时可省略。Bitwarden 引用为 `bitwarden://<provider>/<item-uuid>`。子 Resource 没有某别名的绑定时继承父级的绑定。`secret status` 检查 env 在此处交付的 Secret（`--variant` 可选择其他变体）或单个别名的身份验证和条目可读性，不显示值；未知事实为 `null`。

`secret import-env <file> --from <不含 key 的 uri>` 为 env 文件中选定的字段创建 Provider 条目并逐一绑定；`--set-env` 还会把这些字段映射到 Project 的 env，或用 `--variant` 映射到某个变体的 env。`--scan-only` 只列出字段名，不导入。批量导入失败时会列出已创建的字段；`--recover <field>` 将已有条目与文件核对后再绑定。

### Infisical US Cloud

- **个人身份**（`--method personal`）。对使用 `--method personal` 添加的 Provider，先通过 `infisical login` 交互登录，再运行 `ctxferry provider login <name>`。Provider 名称应与 Infisical CLI 命名 Profile 一致，或使用 `default` 采用其当前 Profile。适配器使用现有 CLI 会话获取访问令牌。令牌过期后，重新运行 CtxFerry 登录。
- **机器身份**（`--method universal-auth`）。通过现有受保护启动器提供 `INFISICAL_CLIENT_ID` 和 `INFISICAL_CLIENT_SECRET`。将 `CTXFERRY_INFISICAL_PROFILE` 设置为 Provider 名称，然后运行 `ctxferry provider login <name>`。此流程需要网络，但不需要浏览器或终端。

两种登录方法都将访问令牌存入操作系统凭据存储（Secret Service、Keychain 或 Credential Manager）。无法访问存储时，登录报告 `credential-storage-unavailable`。在没有 keyring 的无头主机上，受保护启动器可以改为通过 `CTXFERRY_INFISICAL_ACCESS_TOKEN` 为 `secret status` 和 `exec` 提供当前机器令牌。将 `CTXFERRY_INFISICAL_WORKSPACE_ID`、`CTXFERRY_INFISICAL_DEVICE_ID` 和 `CTXFERRY_INFISICAL_PROFILE` 设置为精确的本地 Workspace、Device 和 Provider 名称。使用 `ctxferry init --json` 查询 Workspace 和 Device ID。匹配令牌只用于该次调用，并始终由启动器控制。两种来源都没有时，`secret status` 和 `exec` 报告 `authentication-required`。这些变量绝不会传给子进程。

会话检查和读取需要网络连接。两种方法都会报告令牌过期，Infisical 也可能提前撤销或限制访问。指定稳定 Secret ID 时，读取会使用该 ID。按名称读取需要显式的 Infisical Project ID、环境 slug、文件夹和精确共享键。适配器会禁用导入 Secret 和引用展开。适配器不声明离线读取、原生执行或文件交付能力。Catalog 同步与 Provider 登录互不影响。

### Bitwarden Password Manager

在 PATH 中安装官方 `bw` 可执行文件。在此设备上登录并解锁 Bitwarden，通过受保护环境提供生成的 `BW_SESSION`。使用 `--provider bitwarden --method personal` 添加 Provider，并以 `--from bitwarden://<provider>/<item-uuid>` 绑定。绑定解析该精确登录条目的密码。从 Bitwarden 复制其 UUID。条目缺失、访问被拒绝或没有密码时返回 `secret-unavailable`。
[Bitwarden CLI 文档](https://bitwarden.com/help/cli/)

将 Provider 命名为 `default`，或将 `CTXFERRY_BITWARDEN_PROFILE` 设置为正在使用的 Provider 名称。如果使用独立的 Bitwarden CLI 账户目录，请在解锁和运行 CtxFerry 命令时都将 `BITWARDENCLI_APPDATA_DIR` 设置为同一个绝对路径。要将密钥纳入此设备的操作系统凭据存储，请运行：

```sh
ctxferry provider login default
```

无头使用时，受保护启动器可以为 `secret status` 和 `exec` 提供 `BW_SESSION`。还必须将 `CTXFERRY_BITWARDEN_WORKSPACE_ID`、`CTXFERRY_BITWARDEN_DEVICE_ID` 和 `CTXFERRY_BITWARDEN_PROFILE` 设置为精确的本地 ID 和 Provider 名称。使用 `ctxferry init --json` 获取 ID。这条路径无需操作系统 keyring。启动器必须独立建立有效的解锁会话。Bitwarden 个人 API key 可以无头登录，但 vault 解密通常仍需单独解锁。没有可用密钥时，即使 vault 已登录，也会报告 `authentication-required` 并附带解锁诊断。
[Bitwarden API key 身份验证](https://bitwarden.com/help/personal-api-key/)

`secret status` 分别报告 `loggedIn`、`unlocked` 和 `sessionValidity`。有效性反映选定的本地 `bw` 缓存和限定范围的密钥。Bitwarden 在锁定或注销时使密钥失效，CtxFerry 不报告定时过期。有效密钥允许从本地 vault 离线读取先前同步的条目。内容新鲜度、当前服务端访问权和特定条目的可用性仍是独立事实。登录和获取更新需要网络连接。
[Bitwarden 离线行为](https://bitwarden.com/help/using-bitwarden-offline/)

## env 与 exec

Project 的 env 是一组模板，`exec` 把它们渲染进命令的环境。大多数 Project 只需要基础 env；当某些分支需要为相同名称使用不同值时，用变体覆盖它：

```sh
ctxferry env set DATABASE_URL '{{res.sakila.url}}'
ctxferry env set DB_PASSWORD '{{secret.sakila:app}}'
ctxferry env set OPENAI_API_KEY '{{secret.openai}}'
ctxferry env set --variant dameng --branch 'dameng/*' DATABASE_URL '{{res.dameng-biz.url}}'
ctxferry env list
ctxferry exec -- dotnet test
ctxferry exec --json --use src=mysql-fixture:app -- ./migrate
```

生效的变体依次为：`--variant`；分支模式唯一匹配当前分支的变体；否则没有变体，只使用基础 env。多个模式同时匹配时以 `ambiguous-variant` 失败。

占位符包括 `{{res.<name>.url|scheme|user|host|port|path|endpoint|attr.<key>}}`、`{{secret.<alias>}}`、`{{secret.<resource>:<alias>}}` 和 `{{use.<k>.…}}`，写入时即校验。解析后的值不会再次解析、不会进入 shell，也不会读取调用方环境。`--use k=<resource>[:<binding>]` 为单次调用附加另一个 Resource，导出 `CTXFERRY_USE_<K>_URL`、`_SCHEME`、`_USER`、`_HOST`、`_PORT`、`_PATH`、`_ENDPOINT`、`_ATTR_<KEY>`，带绑定时还有 `_SECRET`。

子进程获得中性的基础环境（`PATH`、`HOME`、临时目录、区域和终端变量）以及渲染后的 env。参数以数组传递，从不经过 shell 字符串。每个 Secret 值以及包含它的每个渲染变量，在转发输出中都会替换为 `[REDACTED]`，结束后从内存清除。程序仍能读取、打印或外传收到的内容：脱敏不等于隔离。

`exec` 要求它渲染的每个 Resource 在此设备上都有端点（否则为 `endpoint-missing`）、此设备上的 Provider 登录（`authentication-required`）以及执行信任。

## 执行信任

每台设备自行决定 Project 的 env 是否可以在哪个仓库中交付 Secret。信任以设备、Project、变体和仓库为键：同一克隆的所有 worktree 共享信任，另一个克隆需要单独批准。审核的定义包括生效的 env 模板、Project 子目录，以及该 env 可交付的每个 SecretBinding 及其 Provider 和定位信息。

```sh
ctxferry trust preview
ctxferry trust enable --preview <token>
ctxferry trust enable --variant dameng --preview <token>
```

任何已审核字段因同步或本地修改而变化后，Secret 交付会以 `execution-definition-changed` 停止，直到此设备重新预览并启用。标记为 `--confirm-each-run` 的绑定不会仅凭信任放行。在交互式终端上，`exec` 显示命令、Resource 和定位信息并询问 `[y/N]`；在其他场景中，它以 `approval-required` 失败，并给出供人工使用的令牌：

```sh
ctxferry trust pending --json
ctxferry trust grant                    # 在终端选择并确认
ctxferry trust grant <token>            # 单次运行
ctxferry trust grant <token> --ttl 30m  # 30 分钟内允许任何命令使用这组绑定（最长 1h）
ctxferry trust watch                    # 在 Agent 旁保持打开，按一个键即可答复
ctxferry trust deny <token>             # 拒绝请求，相同命令 2 分钟内不再询问
ctxferry trust log                      # 最近的审批决定及其来源
```

信任记录和授权只保留在此设备上，从不同步或备份。

单次授权仅限相同工作目录、程序和参数。安装 Pi 扩展后，可以在弹窗或 `/ctxferry-approve` 中查看待处理的命令和持久信任请求。[设置 `ctxferry mcp`](docs/content/zh-CN/credentials.md#在-claude-code-或-codex-中审批) 后，Claude Code 和 Codex 可以在自己的界面中询问。

## 同步

`sync enable --remote <private-repo>`、`sync preview` 和 `sync init --preview <id>` 将 Workspace 发布到私有 Git 仓库；`join <remote>` 加入另一台设备。共享记录、文档正文、Project env、共享插件和 SecretBinding 引用以明文同步；检出目录、端点覆盖、本地文档、未共享插件、插件设置、Provider 会话和信任从不离开设备。参阅[私有同步指南](docs/content/zh-CN/sync.md)。

在完成首次发布或加入后，可以在本机运行 `ctxferry sync auto on`。CLI 保存共享更改后会在后台同步，托管 hook 会用 `context inject --auto-sync` 刷新上下文，最多等待 3 秒。普通 `context inject` 始终离线。用 `ctxferry sync auto off` 关闭，已安装的系统服务需另行运行 `ctxferry sync uninstall-service` 移除。

## Artifact 与 Skill

### Artifact

报告、验证结果、trace 和 fixture 保存在你自己的 Cloudflare R2 存储桶中，不进入 Git；同步只携带小记录。报告会被渲染，并通过受 Cloudflare Access 保护的自定义域名提供，因此可以在任意设备的浏览器中阅读。Artifact 可选使用 age 加密。

```sh
ctxferry artifact store set --account <account-id> --bucket ctx-blobs \
  --access-key-id-from bitwarden://team/<item> --secret-access-key-from bitwarden://team/<item> \
  --site-bucket ctx-site --site-url https://reports.example.com/
ctxferry artifact store check
ctxferry artifact add docs/reports/review.md          # 打印报告 URL
ctxferry exec --run --capture-output --collect 'TestResults/**/*.trx' -- dotnet test
ctxferry artifact list --latest
ctxferry artifact pull <name> --to ./results           # 在另一台设备上
ctxferry exec --artifact samples=ofd-samples -- dotnet test
```

`exec --run` 记录命令、退出码、变体、修订和设备，并把 `--collect` 匹配的文件打包为 result Artifact，即使命令失败也会收集。Cloudflare 设置、加密和保留策略见 [Skill 与 Artifact](docs/content/zh-CN/skills-and-artifacts.md#artifact)。

### Skill

执行 `ctxferry init` 后，可以导入一个包含 `SKILL.md` 的目录，其 YAML front matter 必须声明 `name`。该名称会成为安装目录名称。

```sh
ctxferry skill add --local ./skills/example
ctxferry skill add --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example
ctxferry skill plan example --target agents --json
ctxferry skill apply example --target agents
ctxferry skill plan another-example --target claude-code --symlink
ctxferry skill apply another-example --target claude-code --symlink
```

Git 导入接受完整提交哈希或 `refs/tags/` 下的标签。标签会同时记录其名称和解析后的提交。本地导入捕获内容摘要，并保留独立于后续源编辑的快照。使用 `--license` 覆盖 front matter 中的许可证。未知许可证显示为 `NOASSERTION`。使用可重复的 `--platform <os[/arch]>` 和 `--depends-on <executable>` 声明要求。可执行文件元数据会捕获到 manifest 中，并在 Unix 上生效。导入和安装不会执行 Skill 脚本。

Codex 使用 `~/.agents/skills`。Claude Code 使用 `~/.claude/skills`，配置后则使用 `$CLAUDE_CONFIG_DIR/skills`。默认使用复制。`--symlink` 链接到经过验证的本地包，并要求操作系统允许创建链接。Plan 在不更改目标或本地状态的情况下报告预期写入和阻塞问题。被阻止的 Plan 仍是成功查询，并报告 `status: "blocked"`。Apply 拒绝不属于它的目标或被外部编辑的安装。如果 Apply 中断，再次运行相同命令即可恢复经过验证的暂存安装。安装文件、本地包缓存、回执和恢复记录都留在各自设备上。

要共享 Skill，请显式批准 pin 并将其名称加入组：

```sh
ctxferry skill add --share public --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example
ctxferry skill add --share private --local ./skills/private-example
ctxferry skill group set global another-example
ctxferry skill group set project:my-project private-example
ctxferry skill group set capability:review another-example private-example
ctxferry sync
```

`group set` 替换指定组的选择。不传 Skill 名称即可清空。组只能包含共享 pin。Project 组可以在订阅其 Project 的设备上规划。Capability 组需要在每台设备上显式选择。例如，加入同一 Workspace 后：

```sh
ctxferry skill plan --group capability:review --target agents --json
ctxferry skill apply another-example --target agents
```

组 Plan 列出每个成员的本地投影。检查后，逐个 Apply 需要安装的 Skill。公共 Skill 从经过批准的 HTTPS 来源按记录提交获取，并验证文件 manifest。私有 Skill 通过 Workspace 的私有同步存储分发最多 1 MiB 的选定文件，同步后可以离线安装。共享前请检查这些文件。并发 pin 编辑需要通过 `sync conflicts` 和 `sync resolve` 显式选择。共享 pin 变更不会改动现有安装，直到你预览并确认本地更新。对于共享安装，使用带目标的 `skill update` 预览已批准 pin。使用 `skill add --share` 批准不同的共享 pin。

对于已安装 Skill，请先预览更新再应用。本地更新读取记录的源目录。Git 更新需要完整提交哈希或标签，并显示精确解析后的提交。

```sh
ctxferry skill update example --target agents
ctxferry skill update example --target agents --confirm <confirmation-from-preview>
ctxferry skill rollback example --target agents
ctxferry skill rollback example --target agents --confirm <confirmation-from-preview>
```

确认时重复相同参数。Git 更新两次都要包含相同的 `--ref`。确认涵盖预览中的精确 pin、安装条目，以及文件新增、移除、内容摘要和可执行位。如果源在此期间变化，请重新预览。更新和回滚保留目标的复制或符号链接模式，并操作该目标的本地回执。存在外部编辑或不属于它的文件时，操作会被阻止且文件保持原样。两个命令都不会执行 Skill 脚本。

先前完整版本仍可离线用于回滚。如果替换中断，使用目标及其安装模式重新运行 `skill apply`，即可恢复最近提交的版本。恢复暂存目录和本地版本缓存会保留被替换的数据。

### 全局代理入口

以用户级方式安装内置的 `ctxferry` Skill，与 `npx skills add -g` 的安装方式相同：

```sh
ctxferry skill bootstrap install --dry-run   # 查看变更
ctxferry skill bootstrap install
```

Skill 安装在 `~/.agents/skills/ctxferry`，Codex、Cursor、Pi、Gemini CLI、OpenCode 等代理都会读取该目录。`~/.claude/skills/ctxferry`（或 `$CLAUDE_CONFIG_DIR/skills/ctxferry`）是指向它的相对符号链接，供 Claude Code 使用；无法创建符号链接时改为复制。Bootstrap 会打印一段用于各代理用户级指令文件的简短托管说明，告诉代理在开始工作时运行 `ctxferry context inject`；只有带 `--instructions` 时才写入，只有带 `--hook` 时才注册会话 hook。两者都覆盖 Claude Code、Codex 以及此设备上找到的其他受支持代理，也可以用 `--agent <name>` 指定。它不需要先运行 `ctxferry init`。

如果其他代理支持读取仓库指令，可以在项目的 `AGENTS.md` 中说明，需要项目上下文时，从当前检出目录运行 `ctxferry context show --json`。代理只需能通过终端运行 CLI，无需配置 MCP 服务。

升级 CtxFerry 后重新运行安装即可刷新 Skill；已是最新时报告 `unchanged`。`skill bootstrap uninstall` 会移除 Skill 入口、托管说明和 hook。Bootstrap 只替换或移除由它安装的 Skill。若任一路径已存在其他 `ctxferry` Skill，会以 `skill-name-collision` 停止；请移开该 Skill 或使用 `--force`。
