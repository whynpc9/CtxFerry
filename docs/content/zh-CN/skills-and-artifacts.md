---
title: Skill 与 Artifact
---

[English](../skills-and-artifacts.md) · 简体中文

Skill 是固定版本的包，会投影到代理的用户级目录。Artifact 是保存在你自己的 Cloudflare R2 存储桶中的不可变文件包（报告、结果、trace 和 fixture），不进入 Git。两者都需要显式选择，也都不会监视源目录。

## 导入并预览 Skill

执行 `ctxferry init` 后，选择一个包含 `SKILL.md` 的本地目录。其 YAML frontmatter 必须声明有效的小写 `name`，该名称会成为安装目录名称：

```yaml
---
name: example
license: MIT
---
```

导入目录并预览安装：

```sh
ctxferry skill add --local ./skills/example --json
ctxferry skill plan example --target agents --json
```

添加结果记录来源、内容摘要、许可证、文件 manifest，以及平台或可执行文件要求。本地快照独立于源目录的后续编辑。导入和安装不会执行 Skill 脚本或安装后钩子。

Plan 显示精确目标路径、复制或符号链接模式、预期写入和阻塞问题，不更改目标或本地包状态。被阻止的 Plan 仍是成功查询，状态为 `status: "blocked"`；检查 `issues` 中的名称冲突、外部编辑、缺失依赖、平台不匹配或恢复冲突。

只应用已经检查过的 Plan：

```sh
ctxferry skill apply example --target agents --json
```

成功结果报告 `status: "installed"`。重复 Apply 是幂等的。CtxFerry 拒绝不属于它的目标和被外部编辑的安装，并按设备记录所有权和内容摘要。如果 Apply 中断，再次运行相同命令可恢复经过验证的暂存安装。

默认使用复制。在 Plan 和 Apply 中都添加 `--symlink`，可链接到经过验证的本地包；操作系统必须允许创建链接。目标包括：

- `agents`：`~/.agents/skills`，供 Codex、Pi、OpenCode、Gemini CLI、Copilot CLI 和 Cursor 读取。这些名称（例如 `codex`）也可以直接使用。
- `claude-code`：`~/.claude/skills`；当 `$CLAUDE_CONFIG_DIR` 设置为绝对路径时，使用 `$CLAUDE_CONFIG_DIR/skills`。

Claude Code 使用 `--target claude-code` 替代 `agents`。

## 固定 Git 来源并管理变更

Git 导入要求完整提交哈希或 `refs/tags/` 下的标签；不接受会移动的分支：

```sh
ctxferry skill add --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example --json
ctxferry skill plan another-example --target claude-code --symlink --json
ctxferry skill apply another-example --target claude-code --symlink --json
```

标签会同时记录名称和解析后的提交。使用 `--license` 覆盖 frontmatter；缺少许可证时记为 `NOASSERTION`。重复 `--platform` 和 `--depends-on <executable>` 声明兼容性要求。

写入前预览更新或回滚。使用返回的确认令牌，重复相同目标、模式和 Git ref：

```sh
ctxferry skill update example --target agents --json
ctxferry skill update example --target agents --confirm <confirmation> --json
ctxferry skill rollback example --target agents --json
ctxferry skill rollback example --target agents --confirm <confirmation> --json
```

确认涵盖精确 pin，以及文件新增、移除、摘要和可执行位。源发生变化时重新预览。先前完整版本保留在本地供回滚。更新和回滚保留复制或符号链接模式，不会改动被外部编辑或不属于它的文件。

### 共享 pin 和选择

共享是独立的批准操作。公共 Skill 使用无需凭据的 HTTPS Git 来源和精确提交；私有 Skill 将最多 1 MiB 的选定文件打包到私有同步存储：

```sh
ctxferry skill add --share public --git https://github.com/example/skills.git \
  --ref refs/tags/v1.2.0 --subdir skills/another-example
ctxferry skill add --share private --local ./skills/private-example
ctxferry skill group set global another-example
ctxferry skill group set project:my-project private-example
ctxferry skill group set capability:review another-example private-example
```

`group set` 替换该组的选择；不传 Skill 名称即可清空。组只能包含共享 pin。通过[私有同步](sync.md)发布或获取后，在接收设备上预览组：

```sh
ctxferry skill plan --group capability:review --target agents --json
```

分别检查并应用每个需要的 Skill。安装目录、链接、回执和更新恢复保留在设备本地。共享 pin 变化不会改写现有安装，直到你预览并确认更新。Pin 冲突需要通过[恢复](recovery.md#解决记录冲突)显式选择。

### 添加全局 CtxFerry 代理入口

内置 bootstrap 以 `npx skills add -g` 相同的布局安装用户级 `ctxferry` Skill：

```sh
ctxferry skill bootstrap install --dry-run --json
ctxferry skill bootstrap install --json
```

| 路径 | 读取方 |
| --- | --- |
| `~/.agents/skills/ctxferry/SKILL.md` | Codex、Cursor、Pi、Gemini CLI、OpenCode 及其他读取 `~/.agents/skills` 的代理 |
| `~/.claude/skills/ctxferry` 或 `$CLAUDE_CONFIG_DIR/skills/ctxferry` | Claude Code；指向上述目录的相对符号链接，无法创建符号链接时为副本 |

安装后请启动新的代理会话。Bootstrap 默认只打印受管指令块。只有加上 `--instructions`，它才会把该块写入代理的用户级指令文件。详见[把叠加层交付给 Agent](context.md#把叠加层交付给-agent)。

升级 CtxFerry 后重新运行安装即可刷新 Skill，使用 `skill bootstrap uninstall` 移除两个入口。Bootstrap 只替换或移除由它安装的 Skill；任一路径已有其他 `ctxferry` Skill 时，会以 `skill-name-collision` 停止，除非使用 `--force`。`npx skills list -g` 会列出已安装的 Skill。

如果其他代理支持读取仓库指令和运行 CLI，可以在项目的 `AGENTS.md` 中说明，需要项目上下文时，从当前检出目录运行 `ctxferry context show --json`。此方式无需配置 MCP。

## Artifact

Artifact 是 Project 中由一个或多个文件组成的不可变文件包：

| 类型 | 用途 | 在浏览器中 |
| --- | --- | --- |
| `report` | 你或代理编写的 Markdown 或 HTML | 渲染并托管 |
| `result` | 验证产生的证据：`*.trx`、JUnit XML、截图 | 文件索引页 |
| `trace` | 日志、trace、实验输出 | 否 |
| `fixture` | 其他运行作为输入使用的样例和数据集 | 否 |

字节保存在你自己的 R2 存储桶中；[私有同步](sync.md)只携带一条小记录（名称、类型、大小、运行、设备）。另一台设备同步后即可看到记录，在 pull 时下载字节。报告以静态页面发布到受 Cloudflare Access 保护的自定义域名，因此无需让任何机器保持在线，就能在任意设备的浏览器中阅读。设计见 [ADR 0005](https://github.com/whynpc9/CtxFerry/blob/main/docs/adr/0005-artifact-store-and-hosted-reports.md)。

### 设置 Cloudflare

你需要一个 Cloudflare 账户，以及一个托管在 Cloudflare 上的域名。CtxFerry 不会创建以下任何资源；请在 Cloudflare 控制台中完成一次。

1. **创建两个 R2 存储桶**，例如保存字节的 `ctx-blobs` 和保存报告页面的 `ctx-site`。两者必须分开：站点的主机名绝不能提供原始 blob。
2. **创建 R2 API 令牌**，对两个存储桶授予 *Object Read & Write*。把它的 access key ID 和 secret access key 保存到你的 Secret Provider（Bitwarden 或 Infisical），就像保存数据库密码一样。
3. **把 `ctx-site` 连接到自定义域名**，例如 `reports.example.com`（存储桶的 *Settings → Custom Domains*），并保持其 `r2.dev` 公共 URL 为禁用状态。
4. **用 Cloudflare Access 保护该域名。** 在 *Zero Trust → Access → Applications* 中为 `reports.example.com` 添加一个 self-hosted 应用，策略只允许你自己访问。
5. **为该主机名添加 Response Header Transform Rule**（*Rules → Transform Rules → Modify Response Header*），设置：

   ```text
   Content-Security-Policy: sandbox allow-scripts allow-popups allow-forms
   X-Content-Type-Options: nosniff
   Referrer-Policy: no-referrer
   ```

   sandbox 让每个报告拥有独立的不透明源，因此代理编写的页面无法读取你的其他报告或 Access 会话。

然后在任意一台设备上为 Workspace 配置一次存储。每台设备通过自己的 Provider 登录读取令牌：

```sh
ctxferry artifact store set --account <32 位十六进制账户 ID> --bucket ctx-blobs \
  --access-key-id-from bitwarden://team/<item-id> \
  --secret-access-key-from bitwarden://team/<other-item-id> \
  --site-bucket ctx-site --site-url https://reports.example.com/
ctxferry artifact store check
```

`check` 在 blob 存储桶中写入、读取并删除一个探测对象，然后不带凭据请求站点上的 canary 文件。只有站点拒绝该请求，或重定向到其他主机上的登录页时，才算 `protected`。CtxFerry 绝不会向 `public` 或 `unverified` 的站点发布：报告仍会存储，可以 pull 或在本地打开。若本机上次通过的检查已超过一天，CtxFerry 会在发布前重新检查。

站点存储桶和 URL 是可选的。没有它们时，Artifact 仍会在设备之间同步，只是没有浏览器 URL。

### 发布报告

```sh
ctxferry artifact add docs/reports/architecture-review.md --summary "模块深度审查"
```

该命令上传文件并打印 URL，例如 `https://reports.example.com/r/<id>/architecture-review.html`。也可以传入目录：其中的 Markdown 文件会被渲染，其他文件（图片、CSS、`index.html`）原样复制，`.md` 之间的链接指向渲染后的页面。Mermaid 图会在浏览器中渲染。

每个版本都有自己的 URL。以下页面始终指向最新内容：

- `https://reports.example.com/p/<project>/latest/<name>.html`：某个名称的最新版本。
- `https://reports.example.com/p/<project>/index.html`：Project 已发布的报告和结果。
- `https://reports.example.com/index.html`：所有 Project。

对于单个 `.md` 或 `.html` 页面（或含有一个这样页面的目录），`--kind` 默认为 `report`，其他情况默认为 `result`。`--name` 设置系列名称，默认是第一个路径去掉扩展名。

Artifact 按原样存储，因此 `artifact add` 会检查捕获的内容：

- 目录中的隐藏文件和目录（例如 `.env`）会被排除，并列在结果中。`--include-hidden` 会存储它们，但 `.git` 除外；你直接指定的隐藏路径始终会被捕获。
- 文本文件中的私钥或 API 令牌，或 env 文件中疑似凭据的字段，会以 `secret-detected` 阻止捕获。请将其移除，或在检查后用 `--accept-file <path>` 传入该文件在文件包中的路径。其他文件中疑似凭据的字段只会列出。

该检查只识别常见格式，不读取二进制文件、归档或 UTF-16 文本，不能代替你对发布内容的审查。

### 用 `exec` 记录运行

用 `--run` 包装命令即可记录这次运行，包括退出码、变体、Git 修订、分支、未提交更改和设备：

```sh
ctxferry exec --run --label ofd-regression --capture-output \
  --collect 'TestResults/**/*.trx' -- dotnet test
```

- `--collect <glob>`（可重复，相对 Project 根目录；`**` 匹配任意层目录）把匹配的文件打包为名为 `<label>-results` 的 `result` Artifact，命令失败时也会收集。通配符不匹配隐藏名称；请写出点号，例如 `.out/*.json`。
- `--capture-output` 把 `exec` 转发的输出保存为名为 `<label>-output` 的 `trace` Artifact，其中已交付的 Secret 已替换为 `[REDACTED]`。
- 子进程会收到 `CTXFERRY_RUN_ID`，因此在其中运行的 `ctxferry artifact add` 会关联到该运行。
- 含有疑似凭据内容的捕获会保留在此设备上并给出警告，而不会上传。检查后运行 `ctxferry artifact push <ref>`。

使用 `--json` 时，最终的 `result` 事件包含 `runId`、已存储的 `artifacts` 和 `warnings`。记录与收集不会改变命令的退出码。用 `ctxferry run list`、`run inspect <id>` 浏览运行，用 `run note <id> --summary "…"` 记录结论。

### 在另一台设备上使用 fixture

```sh
ctxferry artifact add ./samples --kind fixture --name ofd-samples
# 同步后，在任意设备上：
ctxferry exec --artifact samples=ofd-samples -- dotnet test
```

`--artifact <k>=<ref>` 把该名称的最新版本下载并校验到一个临时目录，以 `CTXFERRY_ARTIFACT_<K>` 导出其路径，记录为运行的输入，并在命令结束后删除该目录。

### 查找和获取 Artifact

```sh
ctxferry artifact list --latest            # 每个名称的最新版本
ctxferry artifact list --kind trace --name ofd-regression-output
ctxferry artifact inspect ofd-regression-results
ctxferry artifact pull ofd-regression-results --to ./results
ctxferry artifact open architecture-review
```

引用可以是名称（其最新版本）、`<name>@<id 前缀>` 或完整 ID。`pull` 下载到本地缓存，校验每个 SHA-256，再把文件包写入一个新目录，绝不覆盖。`open` 打印托管 URL；加 `--local`（或对于未发布的报告）时，渲染一份本地副本并打印其路径。

`ctxferry context inject` 在 `## CtxFerry` 块中列出最近的五个 Artifact 名称，让另一台设备上的代理知道从哪里继续。

### 上传、离线工作和本地 Artifact

`artifact add` 和 `exec --run` 会立即上传。如果存储不可达或尚未配置，命令仍然成功：Artifact 以 `queued` 状态留在本地缓存中，命令打印警告。`ctxferry sync` 和 `sync serve` 在每轮同步前上传排队的 Artifact；`artifact push` 立即上传。只有字节存储完成后，记录才会到达其他设备。

`--no-wait` 只排队不上传。`--local` 让 Artifact 只留在本设备；之后可用 `artifact push <ref>` 上传。

本地缓存最多保存 5 GiB，并淘汰最久未使用的文件；设置 `CTXFERRY_ARTIFACT_CACHE_BYTES` 可调整上限。尚未进入存储的 Artifact 永远不会被淘汰。

### 加密 Artifact

若不希望 Cloudflare 能读取 Artifact，请生成 age 密钥对（`age-keygen`），把 `AGE-SECRET-KEY-1…` 身份保存到 Secret Provider，并加入存储配置（`set` 会替换整个配置，请重复其他参数）：

```sh
ctxferry artifact store set … \
  --encryption-recipient age1… --encryption-identity-from bitwarden://team/<item-id> \
  --encrypt-by-default
ctxferry artifact add traces/ --kind trace            # 默认加密
ctxferry artifact add report.md --no-encrypt          # 发布到站点
```

未设置 `--encrypt-by-default` 时，按需为单个 Artifact 传入 `--encrypt`。每个文件和文件清单都会在上传前加密。同步的记录仍会显示 Artifact 的名称、类型、文件数和总大小。加密的报告绝不会发布到站点；请用 `artifact open --local` 或 `pull` 阅读。身份丢失后，其 Artifact 将无法解密。

### 删除并回收存储

```sh
ctxferry artifact delete ofd-regression-output@3f2a91c0
ctxferry artifact prune --kind trace --older-than 30d               # 预览
ctxferry artifact prune --kind trace --older-than 30d --preview <token>
ctxferry artifact gc --dry-run
ctxferry artifact gc
```

`delete` 删除一个版本及其页面。`prune` 只删除其预览中列出的集合。已删除 Artifact 的字节会留在 R2 中，直到 `gc` 删除不再被任何 Artifact 引用且超过 7 天的 blob——另一台设备可能刚为尚未发布的 Artifact 上传了它们。`gc` 会先同步一次，以获知其他设备发布的所有 Artifact；同步失败时它会停止。

### 从早期版本升级

在此设计之前，Artifact 字节存储在同步 Git 仓库中。升级会把本设备上的每个注册转换为带运行记录的本地 Artifact；在你配置存储并运行以下命令之前，不会上传任何内容：

```sh
ctxferry artifact push --all-local
```

旧格式的 Artifact 记录会在升级后的设备首次同步后离开当前同步快照，但 **Git 历史仍保留其字节**。请升级所有设备：旧版 CtxFerry 无法读取新记录。
