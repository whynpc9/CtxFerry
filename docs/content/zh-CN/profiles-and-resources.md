---
title: Profile、Resource 与 exec
---

[English](../profiles-and-resources.md) · 简体中文

Resource 描述 Project 使用的服务：其端点、标签和非 Secret 属性。Profile 是一个命名的执行环境：它适用的分支，以及组合 Resource 路由、属性和[凭据引用](credentials.md)的环境变量模板。`ctxferry exec` 使用生效 Profile 的环境运行任意命令。读取 Resource 或 Profile 从不获取凭据，也不打开连接。

从[已绑定检出目录](getting-started.md)运行这些命令，或传递 `--project <slug-or-uuid>`。

## 注册 Resource

```sh
ctxferry resource add pg --purpose "Development PostgreSQL server" \
  --endpoint tcp://db.internal:5432 --requires-tag corp-vpn --tag dev
ctxferry resource add app-db --parent pg --attr database=app \
  --purpose "Application database"
ctxferry resource list
ctxferry resource inspect app-db --json
```

Resource 通过名称寻址。`resource add` 创建 Resource，或更新同名的 Resource。端点是带类型的 URI：

| 端点 | 用途 |
| --- | --- |
| `tcp://host:port` | 其他设备可以访问的服务。裸 `host:port` 含义相同。 |
| `local-tcp://127.0.0.1:port` | 每台设备各自的回环默认值，例如本地容器。 |
| `https://host/path`、`http://…` | 不含凭据的 URL，例如软件包源。 |
| `unix:///path` | 本地套接字。 |
| `file://relative/path` | 检出目录中的文件，例如 SQLite 测试数据。 |
| `file:///absolute/path` | 此设备上的文件，用于仅本设备的 Resource 或路由。在 Windows 上写作 `file:///C:/data/db.sqlite`。 |

端点和属性不得包含用户名、密码或令牌；请把它们绑定为 [SecretBinding](credentials.md)。Resource 会同步到 Project 的其他设备，除非用 `--local` 添加。带有同步子 Resource 或 SecretBinding 的 Resource 必须保持同步。

子 Resource（`--parent`，仅一层）如果没有自己的端点或必需标签，会继承父 Resource 的，以及此设备为父 Resource 设置的路由。属性会合并，子 Resource 优先。因此数据库服务器上的一条路由可以服务其上的所有数据库。

## 在此设备上路由 Resource

共享端点必须在每台设备上都有意义。当此设备以不同方式访问某个服务（例如通过 SSH 隧道）时，为它设置本地路由：

```sh
ctxferry resource route pg tcp://127.0.0.1:15432
ctxferry resource route pg --proxy 127.0.0.1:1080
ctxferry resource route pg --clear
```

路由只保留在此设备上，从不覆盖共享端点。`inspect` 报告生效路由及其 `status` 和 `source`。

`--requires-tag` 把 Resource 限制在具有所有列出标签的设备上。设备带有隐式的操作系统和架构标签（`linux`、`darwin`、`windows/amd64` 等）；用 `ctxferry device tag add corp-vpn` 添加其他标签。在缺少标签的设备上，路由报告 `device-tag-missing`。其他路由状态有 `route-missing`（没有端点）和 `route-ambiguous`（有多个端点但没有路由）。

## 检查可达性

只有 `resource check` 会打开连接：

```sh
ctxferry resource check app-db --json
```

它向解析出的端点（或代理）打开一个 TCP 连接，在此设备上记录一条 Observation，并报告 `reachable` 或 `unreachable`。它不使用服务协议，也不使用凭据；`exec` 从不等待它：过期或失败的检查不会阻止命令。

## 定义 Profile

```sh
ctxferry profile create dev
ctxferry profile branch set main "feature/*" --profile dev
ctxferry profile env set DATABASE_URL \
  'postgres://app:{{secret.app-db:password}}@{{res.app-db.endpoint}}/{{res.app-db.attr.database}}' \
  --profile dev
ctxferry profile env set ASPNETCORE_ENVIRONMENT Development --profile dev
ctxferry profile list
```

占位符只解析一次：

| 占位符 | 值 |
| --- | --- |
| `{{res.<name>.endpoint}}` | 路由后的地址（`host:port`，或套接字、文件路径）。 |
| `{{res.<name>.host}}`、`.port`、`.url` | 路由后端点的某一部分。 |
| `{{res.<name>.attr.<key>}}` | 合并后的属性。 |
| `{{secret.<alias>}}` | 独立 SecretBinding。 |
| `{{secret.<resource>:<alias>}}` | Resource 上的 SecretBinding；若不存在则继承父 Resource 的。 |
| `{{use.<k>.…}}` | 运行时通过 `--use` 附加的 Resource。 |

设置模板时会进行校验：未知占位符以 `invalid-template` 失败，看起来像凭据的字面文本以 `secret-detected` 失败。解析后的值不会被再次解析，不经过 shell，也不读取你的环境变量。

普通的 `env.<NAME>` [配置](context.md#配置)值也会到达 `exec`；同名的 Profile 环境变量条目优先。在 Windows 上，仅大小写不同的名称是同一个变量：较高作用域优先，同一作用域中的两个此类名称会以 `ambiguous-config` 失败。在所有平台上，Profile 环境变量名都必须不止大小写不同。

## 选择 Profile

生效 Profile 是以下各项中的第一个：

1. 命令上的 `--profile <name>`；
2. 此检出目录的选择，用 `ctxferry profile select <name>` 设置，用 `ctxferry profile clear` 清除；
3. 分支模式匹配当前 Git 分支的唯一 Profile（多个匹配时以 `ambiguous-profile` 失败）；
4. 名为 `default` 的 Profile。

`context show` 报告生效 Profile 及其来源。

## 运行命令

```sh
ctxferry exec -- dotnet test
ctxferry exec --profile staging -- ./scripts/smoke.sh --fast
ctxferry exec --json -- go test ./...
```

`exec` 根据工作目录解析检出目录，渲染 Profile，并使用中性的基础环境（`PATH`、`HOME`、临时目录、区域设置和终端变量）加上生效的 `env.*` 值和渲染后的 Profile 环境运行程序。程序可以是绝对路径、相对于工作目录的路径或 `PATH` 中的名称；参数是数组，从不是 shell 字符串。工作目录位于检出目录内时使用当前目录，否则使用 Project 根目录。

用 `--use` 为单次运行附加另一个 Resource：

```sh
ctxferry exec --use src=mysql-fixture:app --use dst=app-db:password -- ./migrate
```

每个 `--use k=<resource>[:<binding>]` 会导出 `CTXFERRY_USE_<K>_ENDPOINT`、`_HOST`、`_PORT`、`_URL`、`_ATTR_<KEY>`，带绑定时还导出 `_SECRET`，并填充 `{{use.<k>.…}}` 占位符。`<KEY>` 是大写的属性名，其中 `-` 变为 `_`。如果两个导出会得到同一个名称（例如属性 `max-conns` 和 `max_conns`），`exec` 会在启动程序之前以 `usage` 失败。

使用 `--json` 时，`exec` 输出 JSONL：一个 `start` 事件、`stdout` 和 `stderr` 事件（块不是 UTF-8 时使用 base64），以及包含退出码的最终 `result`。每个事件最多 8 KiB，整个流最多 64 KiB，超出后输出标记为 `truncated`。程序启动前的失败是带有 `origin: "control-plane"` 和错误码的 `result`。

每个 Secret 值，以及包含它的每个渲染变量，在 CtxFerry 转发的输出中都会替换为 `[REDACTED]`。程序本身仍可以读取、打印或发送它收到的内容；脱敏不是隔离。交付 Secret 还需要[执行信任](credentials.md#执行信任)。
