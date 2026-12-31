---
title: env、Resource 与 exec
---

[English](../env-and-resources.md) · 简体中文

Resource 描述 Project 使用的服务：一个不含凭据的服务 URI、用途说明，以及少数情况下需要的非 Secret 属性。Project 的 env 是一组模板，组合 Resource 字段和[凭据引用](credentials.md)。`ctxferry exec` 渲染这些 env 后运行任意命令。读取 Resource 或 env 从不获取凭据，也不打开连接。

从[已绑定检出目录](getting-started.md)运行这些命令，或传递 `--project <slug-or-uuid>`。

## 注册 Resource

```sh
ctxferry resource add mysql --endpoint mysql://root@127.0.0.1:3306 \
  --purpose "Local MySQL 8"
ctxferry resource add sakila --parent mysql --endpoint /sakila \
  --purpose "Sakila migration source"
ctxferry resource list
ctxferry resource inspect sakila --json
```

Resource 按名称寻址。`resource add` 创建该名称的 Resource，或更新已有的同名 Resource。端点是一个服务 URI：

| 端点 | 用途 |
| --- | --- |
| `mysql://root@127.0.0.1:3306/sakila`、`postgres://app@db.internal:5432/app`、`dm://SYSDBA@10.0.0.5:5236` | 数据库或其他服务，用户、主机、端口和数据库都写在一个 URI 中。 |
| `https://api.example.com/v1`、`http://…` | 不含凭据的 URL，例如包源。 |
| `tcp://host:port` 或裸 `host:port` | 只关心地址的服务。`local-tcp://` 含义相同。 |
| `unix:///path/to.sock` | 本地套接字。 |
| `sqlite://fixtures/sample.db`、`file://relative/path` | 检出目录内的文件。 |
| `sqlite:///abs/path.db`、`file:///absolute/path` | 此设备上的文件。Windows 上写作 `file:///C:/data/db.sqlite`。 |

允许使用 `127.0.0.1`、`localhost` 等回环主机。URI 不得包含密码（`user:pass@`）、密码或令牌查询参数，也不得包含片段：请改为把凭据绑定为 [SecretBinding](credentials.md)。除非使用 `--local` 添加，Resource 会同步到 Project 的其他设备。拥有已同步子 Resource 或 SecretBinding 的 Resource 保持同步。

子 Resource（`--parent`，只有一层）没有端点时使用父 Resource 的端点。只写路径的子端点（例如 `/sakila`）保留父端点的协议、用户、主机和端口。属性会合并，子 Resource 的值优先。因此一个数据库服务器 Resource 就能服务其上的每个数据库。

## 在此设备上覆盖端点

共享端点应在每台设备上可用。当此设备通过其他地址访问服务时，例如转发端口或位于绝对路径的测试文件，在此设备上覆盖它：

```sh
ctxferry resource override mysql mysql://root@127.0.0.1:13306
ctxferry resource override mysql --clear
```

覆盖只保留在此设备上，从不修改共享端点。继承父端点的子 Resource 也跟随父 Resource 的覆盖。`inspect` 报告生效端点及其 `source`：`override`、`resource`（共享 URI）、`parent` 或 `parent-override`。在此设备上没有端点的 Resource 为 `status: "missing"`；当模板需要它时，`exec` 以 `endpoint-missing` 停止。

CtxFerry 不管理网络。VPN、隧道、代理和 DNS 属于操作系统的职责，CtxFerry 也从不探测服务是否可达。

## 设置 env

```sh
ctxferry env set DATABASE_URL '{{res.sakila.url}}'
ctxferry env set DB_PASSWORD '{{secret.sakila:app}}'
ctxferry env set ASPNETCORE_ENVIRONMENT Development
ctxferry env list
ctxferry env unset ASPNETCORE_ENVIRONMENT
```

env 属于 Project，并随之同步。每个值都是模板；占位符只解析一次：

| 占位符 | 值 |
| --- | --- |
| `{{res.<name>.url}}` | 生效端点 URI，不含凭据。 |
| `{{res.<name>.scheme}}`、`.user`、`.host`、`.port`、`.path` | 其中一部分。`.path` 不含开头的 `/`，因此对数据库 URI 而言就是数据库名。 |
| `{{res.<name>.endpoint}}` | `host:port`，或套接字、文件路径。 |
| `{{res.<name>.attr.<key>}}` | 合并后的属性。 |
| `{{secret.<alias>}}` | 独立 SecretBinding。 |
| `{{secret.<resource>:<alias>}}` | Resource 上的 SecretBinding；缺失时继承父 Resource 的。 |
| `{{use.<k>.…}}` | 运行时用 `--use` 附加的 Resource。 |

设置模板时即进行校验。未知占位符以 `invalid-template` 失败，不存在的 Resource 或 SecretBinding 以 `binding-missing` 失败，看起来像凭据的字面文本以 `secret-detected` 失败。解析后的值不会再次解析，不经过 shell，也不读取你的环境。

Windows 把只有大小写不同的名称视为同一个变量，因此 `env set` 会替换名称只有大小写不同的条目。

## 用于部分分支的变体

大多数 Project 只需要基础 env。当某些分支需要为相同的名称使用不同的值时，添加一个变体（variant）：

```sh
ctxferry env set --variant dameng --branch dameng --branch 'dameng/*' \
  ConnectionStrings__Biz 'Server={{res.dameng-biz.host}};Port={{res.dameng-biz.port}};Database={{res.dameng-biz.path}};User Id={{res.dameng-biz.user}};Password={{secret.dameng-biz:app}}'
ctxferry env list --variant dameng
ctxferry env unset --variant dameng ConnectionStrings__Biz
ctxferry env unset --variant dameng
```

变体的条目替换基础 env 中的同名条目；其余基础条目仍然生效。`--branch` 替换变体的分支模式；只传 `--branch` 而不带名称和模板，即可只修改模式。`env unset --variant <name>` 不带名称时删除该变体。

`exec`、`secret status` 和 `trust` 按以下顺序选择变体：

1. 命令上的 `--variant <name>`；
2. 分支模式匹配当前 Git 分支的唯一变体。多个匹配以 `ambiguous-variant` 失败，分离 HEAD 不匹配任何变体；
3. 否则只使用基础 env。

`context show` 和 `env list` 会报告生效的变体及其原因。

## 运行命令

```sh
ctxferry exec dotnet test
ctxferry exec --variant dameng ./scripts/smoke.sh --fast
ctxferry exec --json -- go test ./...
```

`exec` 根据工作目录解析检出目录，渲染 env，并以中性的基础环境（`PATH`、`HOME`、临时目录、区域设置和终端变量）加上渲染后的 env 运行程序。程序是绝对路径、相对于工作目录的路径或 `PATH` 上的名称；参数是数组，从不是 shell 字符串。当前目录位于检出目录内时作为工作目录，否则使用 Project 根目录。

程序名前的 `--` 分隔符可以省略。CtxFerry 选项放在程序名前。`ctxferry exec mytool --json` 将 `--json` 传给 `mytool`，`ctxferry exec --json mytool` 则启用 CtxFerry 的 JSONL 输出。

用 `--use` 为一次运行附加另一个 Resource：

```sh
ctxferry exec --use src=mysql-fixture:app --use dst=sakila:app -- ./migrate
```

每个 `--use k=<resource>[:<binding>]` 导出 `CTXFERRY_USE_<K>_URL`、`_SCHEME`、`_USER`、`_HOST`、`_PORT`、`_PATH`、`_ENDPOINT`、`_ATTR_<KEY>`，带绑定时还导出 `_SECRET`，并填充 `{{use.<k>.…}}` 占位符。端点缺少的字段不会导出。`<KEY>` 是大写的属性名，`-` 写作 `_`。如果两个导出会同名，例如属性 `max-conns` 和 `max_conns`，`exec` 会在启动程序前以 `usage` 失败。

使用 `--json` 时，`exec` 写出 JSONL：一个 `start` 事件、`stdout` 和 `stderr` 事件（块不是 UTF-8 时使用 base64），以及带退出码的最终 `result`。每个事件最多 8 KiB，整个流最多 64 KiB，之后的输出标记为 `truncated`。程序启动前的失败是带有 `origin: "control-plane"` 和错误码的 `result`。

在 CtxFerry 转发的输出中，每个 Secret 值以及包含 Secret 的每个渲染变量都会替换为 `[REDACTED]`。程序本身仍可读取、打印或发送它收到的内容；替换不是隔离。交付 Secret 还需要[执行信任](credentials.md#执行信任)，它按设备、Project 和变体分别启用。

## 直接运行 go test，省去 exec 前缀

在已绑定的检出目录中，为 Project 添加一条**自动执行规则**，然后在本机启用 **shim**。Shim 是一个小型启动器，Shell 会在 `PATH` 中先找到它，再找到真正的程序。

```sh
ctxferry env auto add go test
ctxferry shim enable
```

在当前 Shell 中执行命令输出的那行 `PATH` 设置。要让新会话也生效，把这一行加入 Shell 配置文件，并重启使用该配置的代理。在运行测试的 Shell 中执行 `ctxferry shim status`，确认输出中有 `go  active` 和当前 Project 的 `go test` 规则。

规则随 Project 同步，shim 需要在每台设备上单独启用。添加或移除规则会改变所有变体的信任审批内容。要继续交付 Secret，请在每台设备上为用到的变体[重新审核并启用执行信任](credentials.md#执行信任)。

现在可以直接运行 `go test ./...`。Shim 按程序名和开头的参数匹配，所以 `go test -run TestSession ./...` 也会命中。只有这条规则时，`go build` 以及在已绑定检出目录之外运行的命令都照常执行。

命中规则时，shim 使用当前分支的 env，审批和输出脱敏机制与 `exec` 相同。它保留当前工作目录，过滤已知的凭据变量后继承 Shell 环境。需要中性的基础环境时，仍可显式使用 `ctxferry exec`。

运行 `ctxferry env auto remove go test` 可移除当前 Project 的这条规则。要在本机为所有 Project 停用 shim，请运行 `ctxferry shim disable`，并删除手动加入 Shell 配置文件的那一行。
