---
title: 原生桌面应用
---

[English](../desktop.md) · 简体中文

CtxFerry 桌面应用只使用原生 MyGo 控件，打开与 CLI 相同的本地 Workspace。它有六个目的地。Home 回答哪些事项需要关注。Projects 解释 Project 使用什么，每个关注点一个标签页。Artifacts 汇集跨 Project 的报告、运行记录和 Artifact 存储。Plugins 是你的 Agent 收到的第三方指令。This device 保存只属于本机的内容。Sync 显示哪些内容可以传到另一台设备。

## 启动应用

使用 MyGo Native UI 支持的桌面会话，以及与 `cmd/ctxferry-desktop/go.mod` 兼容的 Go 工具链：

```sh
cd cmd/ctxferry-desktop
go run .
```

窗口以 1280×800 启动，并支持 1024×680 的紧凑布局。紧凑布局使用带有各目的地关注数量的图标栏，并将 env、auto-exec 规则、Conflict 和 Backup 确认保留在滚动页面之外的固定操作栏中。

要检查隔离的 Workspace，请为 CLI 和桌面应用设置相同数据根目录：

```sh
export CTXFERRY_DATA_DIR=/path/to/isolated-ctxferry
ctxferry init
cd /path/to/CtxFerry/cmd/ctxferry-desktop
go run .
```

桌面应用遵循 `CTXFERRY_DATA_DIR`，即 CLI 用来选择数据根目录的同一个变量。应用显示的每个 CLI 交接命令都会显式包含当前数据根目录。

## 打开或创建 Workspace

就绪检查会区分全新数据根目录、需要迁移的 catalog、较新的 schema 和无法读取的 catalog。

- **Create Workspace** 预览目标，并且只在确认后初始化本地 catalog。不会配置远程仓库，也不会上传任何内容。
- **Join a Workspace…** 生成带有可选 Project 订阅的 `ctxferry join` 命令。在终端中运行它并选择 Refresh。之后从 Projects 绑定 Checkout，使用解析到的 Project ID。
- 对于迁移或诊断，使用显示的 CLI 交接命令，然后选择 Refresh。桌面应用不会隐式迁移 catalog，也不会暴露原始数据库诊断。

刷新失败后，最后一次成功快照仍可见，但已过期。写入、Backup 和远程检查会保持锁定，直到成功重新读取。

## Home

Home 的 **Attention** 列表按负责方分组需要决定的事项，每一项都会打开解决它的位置：

- **Sync：** 冲突、阻塞记录和等待发布的记录，分别打开带有相应筛选条件的 Sync → Queue。冲突不会同时计入阻塞或等待。
- **Trust：** 已审核执行定义发生变化（`execution-definition-changed`）的 Checkout，打开该 Project 在该 Checkout 上的 Environment 标签页。
- **Artifacts：** 上传失败的排队 Artifact，以及最近一次隐私检查未通过的报告站点。
- **Plugins：** 已为本机检出的 Project 启用、但其上下文放不下的插件。
- **This device** 按条统计待审批的命令和信任请求，点 **Approvals** 即可查看。这里也会提示已关闭或未在 PATH 中生效的 shim。

本机尚未完成设置时，Attention 上方会出现 **Finish setting up this device**，引导你绑定 Checkout、安装 Agent 所需的文件。Recent reports 显示最多五个报告名称的最新版本。Bound Projects 列出每个 Checkout 的变体和信任状态。This device 分别显示 catalog 兼容性、自动同步和系统同步服务的状态。

![Home 把一个待审批命令和一个待审核的信任定义计为两条请求](../assets/desktop-home-attention.png)

*每个 Attention 事项都标明负责方，并打开解决它的标签页或区域。*

## Projects

Projects 先按订阅状态分组，再按名称分组。未订阅 Project 保留其身份，并提供 `ctxferry project subscribe`；应用绝不会改用另一个可写目标。

Project 页面在七个标签页上方标明其 Checkout、分支和变体。每个标签页都读取所选 Checkout；**Change Checkout** 在 Overview 中切换它。

- **Overview：** 本地 Checkout 及其变体和信任状态、标签、远程仓库和关联 Project。
- **Environment：** 基础 env 和各变体、auto-exec 规则，以及所选 Checkout 的信任。
- **Context：** 按名称和作用域列出的文档，旁边是 `ctxferry context inject` 为此 Checkout 输出的私有 AGENTS.md overlay。
- **Resources：** 每个 Resource 的共享服务 URI、此设备使用的端点及其来源，以及此设备的端点覆盖。应用绝不探测服务。
- **Credentials** 显示每个绑定的凭据条目、Resource、信任模式和使用它的变体。可在本机分别检查身份验证、条目可读性和资源端点。Secret 值绝不会进入草稿、结果或复制的命令。
- **Runs & artifacts：** 此 Project 的运行记录和 Library；尚未采集任何内容时，提供在 Checkout 中运行的 `exec --run` 和 `artifact add` 交接命令。
- **Skills：** Project 的已批准 pin、安装回执，以及带逐文件差异的安装、更新、回滚和恢复预览。漂移会阻止确认，直到完成协调并重新扫描。

![Project 概览显示 atlas-api 位于 staging/preview 的 Checkout、需要审核信任的 staging 变体和关联的 atlas-web Project](../assets/desktop-project-topology.png)

### Environment、auto-exec 规则和信任

Environment 显示从所选 Checkout 读取的分支，以及 `exec` 在那里应用的变体。条目、分支模式和整个变体的添加、编辑和删除都先审核变更，然后给出 Written / Read back / Published 回执。

**Auto-exec 规则**（ADR 0004）选择 shim 使用 Project env 运行的命令。**Add rule…** 先由核心检查规则：一到八个词，第一个是程序名而不是路径，最多 32 条规则。审核显示哪些命令匹配、哪些不匹配，说明每个变体的定义都会改变、哪些设备在重新启用信任前会停止交付 Secret，以及本机的 shim 状态。保存后，回执单独报告 shim 刷新结果：刷新失败不会撤销规则。shim 始终指向 `ctxferry` CLI，绝不指向桌面应用。

**Trust** 逐字段比较已启用的执行定义和当前定义。在所选 Checkout 中运行 `ctxferry trust preview`，核对后再运行对应的 `ctxferry trust enable --preview <token>`。点 **Approvals** 可查看当前 Project 所有变体的请求。需要逐次确认的绑定在 Credentials 中也有 **Project approvals** 入口。点 **Show all Projects** 可清除项目筛选。

把 Credentials 的 **Provider entry** 与请求或决策中记录的条目逐项核对。对于 Infisical，两处都列出后端项目、环境、路径和键名。若 Provider 已指定默认项目和环境，`CLI --from` 会省略这两项。如果当前配置会把引用解析到其他条目，界面会提示无法生成准确引用。

![Environment 显示 staging 变体、go test 规则，以及信任审查中从 debug 到 trace 的变化](../assets/desktop-environment-trust.png)

![添加 auto-exec 规则 dotnet test 前的审核](../assets/desktop-rule-review.png)

env 和规则与 Project 的每台设备共享。写入会在本地排队，直到确认的同步包含它。

### Context 和 overlay

要创建 overlay，请选择 **New overlay document…**，并在 **Applies to** 下选择作用域。Project、其标签和全局作用域是共享的。**This device only (never synced)** 选择 `device` 作用域，它在此设备上生效，即使不在已绑定 Project 中。选择 **Review change**，然后选择 **Save overlay**。

overlay 卡片还会列出在此 Project 中生效的插件，并提供前往 Plugins 的链接。

![Context 在注入的 AGENTS.md overlay 预览旁列出文档](../assets/desktop-context.png)

![device 作用域中 workstation-rules overlay 的审核，显示仅本机存储](../assets/desktop-device-overlay-review.png)

![Resources 显示 postgres-primary 的服务 URI 和此设备的端点覆盖](../assets/desktop-resource-endpoints.png)

![Credentials 显示 postgres-primary:password 的 Provider 引用、信任模式和使用它的 staging 变体](../assets/desktop-credential-bindings.png)

如果 Provider 暂时无法连接，**Entry readable** 会显示 **Unknown**。查看界面给出的原因和尝试次数，等待约三秒再检查。

## Artifacts

Artifacts 覆盖所有已订阅 Project，或通过 **Project** 筛选器选择的一个 Project。从 Project 标签页进入的链接会带上其 ID，Back 会恢复该标签页。

- **Library** 显示每个名称的最新版本，可按类型、存储和名称筛选，并显示内容、存储和页面结果。打开指向特定版本的链接时，会清除遮住该版本的类型、存储或名称筛选条件。每个版本都可打开其运行记录，也可在浏览器中打开托管页面、打开本地副本、将校验过的包下载到新文件夹，或在审核后删除该版本。删除会显示 `artifact gc --dry-run` 的总数，并将页面状态保持为未确认。
- **Runs：** `exec --run` 记录的运行，含命令、退出码、修订、变体和设备、生成的 Artifact，以及可编辑的摘要。**Open in Library** 按该运行筛选 Library。
- **Uploads：** 排队的版本，以及仅保存在此设备上的版本。仅本机的版本在审核后单独上传，审核会说明哪些内容将变为共享。**Upload all queued** 只覆盖所选 Project 的排队版本。
- **Store** 显示共享的存储配置和报告站点最近一次隐私检查，凭据只显示为 Provider 引用。当本机的 Provider 配置能复现这些引用时，终端交接会提供替换存储配置的命令。
- **Retention：** 每次针对一个 Project 的清理预览及其回执。

**Hosted page live** 表示该版本有托管报告页面。详情显示最近一次站点隐私检查，**Sync → Queue** 显示 Artifact 记录是否已发布到共享 Git 历史。

![Library 覆盖已订阅 Project，latency-review 有托管报告页面](../assets/desktop-library.png)

![Runs 显示失败的 latency-bench 运行、其来源信息和采集结果](../assets/desktop-runs.png)

## Plugins

除了编写插件，Plugins 可以完成 [`ctxferry plugin`](plugins.md) 的全部操作。

在 **Seen from** 中选择一个已订阅的 Project，或 **Outside any Project**。列表显示每个插件在那里的状态，以及生效的插件在 4,096 个字符中占用了多少。选中一个插件，可以看到 Agent 是否收到它、原因，以及确切的文本。

- **Settings** 排在最前（如果插件有设置）。设置只保存在本机。没有值的设置会标出，并说明哪些文本在等待它。
- **Where it is on** 为所有位置、当前 Project，以及其他每个 Project 或标签各提供一个开关。开关立即保存，对新会话生效。与 `plugin disable` 不同，它只关闭对应的那一处。对于共享的插件，更改会在下次同步后作用于每台设备。
- **Mute on this device** 让本机上的所有 Agent 都收不到该插件，无论它在哪里启用。静音状态不会同步。
- 放不下的插件会说明它需要多少字符，并链接到关闭后能腾出空间的插件。
- **Add plugin…** 和 **Check for an update** 会读取来源，并在保存任何内容之前显示全部文本或其中的变更。
- **Share with your devices…** 和 **Remove…** 会先说明其他设备上会发生什么。Workspace 首次共享时，需要你确认所有设备上的 CtxFerry 都是最新版本；由 Agent 启动的桌面应用会拒绝首次共享。

![从 atlas-api 查看 Plugins：两个插件生效，一个已静音，browser-checks 只在 atlas-web 中启用](../assets/desktop-plugins.png)

## This device

This device 保存永不同步的内容：

- **Identity：** 名称、平台和标签；更改标签前先审核。
- **Shims** 显示 shim 是否启用、是否位于桌面应用的 PATH 中，以及每个程序及其规则。未路由到 shim 的程序会在其下方显示 PATH 修复方法和 `ctxferry shim status`。PATH 在桌面应用的环境中读取，可能与终端不同。**Turn shims off…** 打开终端交接，其中会指明要清理的 shell 配置文件。
- **Agent delivery** 按 Agent 列出指令文件和会话 hook。更新过期 hook 前，先在终端执行带 `--dry-run` 的命令预览改动。在 Codex 中用 `/hooks` 检查信任状态，更新 Pi 扩展后重新加载。
- **Approvals** 汇总待处理请求、本机决策记录，以及从终端或 Agent 应答的方式。
- **Providers：** 命名 Provider；采用 Provider 会话前先审核。
- **Device context** 和 **Endpoint overrides** 显示 `device` 作用域文档、旧版仅本机文档，以及此设备在已订阅 Project 中的端点覆盖。没有本机 Checkout 的已订阅 Project 也会纳入。
- **Device Skills** 和 **Artifact cache** 显示设备级 Skill 目录，以及 Artifact 缓存的大小和 pin。

![shim 已启用但不在 PATH 中，界面显示 go 路由的修复方法及展开的关闭命令，命令中带有 shell 配置文件路径](../assets/desktop-device-shims.png)

### 审核请求

命令请求授权后，打开 **This device → Approvals → Pending**，点 **Refresh** 查看最近 24 小时仍未答复的请求。选择选项或复制命令都不会提交决定。请在 Agent 会话之外的独立终端执行命令，然后刷新。

- **Once** 仅允许以所示参数和工作目录运行一次。**15 min** 和 **1 hour** 的授权范围更大，在相同绑定、仓库、变体和执行定义下，可在**任意目录运行任意命令**。命令授权和拒绝操作都带上请求 ID。若原请求已失效，请重新核对新请求。
- **Persistent trust** 展示 Checkout、实际生效的环境、规则和绑定来源。先核对终端预览与所示定义，再启用信任。需要逐次确认的绑定仍需审批。
- **Deny** 会在两分钟内拒绝相同请求。关闭页面不会记录任何决定。

![待审批命令的参数、工作目录、绑定来源及带请求 ID 的终端命令](../assets/desktop-approvals.png)

**Decision log** 展示本机近 30 天最新的 100 条决定。来源记录应答工具，宿主也可能自动应答。日志可能包含命令参数，不参与同步或备份。

**Ways to approve** 提供终端监听器 `ctxferry trust watch`、Pi 扩展及 Claude Code 和 Codex 的可选 MCP 对话框。打开桌面应用不会启动监听器。监听器运行时，`exec` 和 shim 最多等待 60 秒。Codex 在完全访问模式下可能跳过对话框并自动批准一次执行。启用前请阅读[凭据与审批说明](credentials.md)。

![终端监听器、Pi 扩展和各 Agent 的审批方式](../assets/desktop-approval-methods.png)

## Sync 和发布恢复

Sync 有三个区域：

- **Repository** 显示远程仓库、分支、已确认提交、上次同步成功时间、历史大小，以及最近的可达性和隐私检查结果。**Sync once** 提供单次同步命令。
- **Queue** 按稳定记录 ID 筛选 All、Conflicts、Blocked 和 Waiting 记录。检查修订证据、阻塞原因以及 Written / Read back / Published 状态。Conflicts 打开比较视图。
- **Backup** 在写入前检查来源/预检证据、新的绝对目标路径、固定数据范围、可选的本地数据、明文暴露和确认声明。

首次发布确认后，**Auto-sync** 会提供本机的 `ctxferry sync auto on` 或 `off` 命令。开启后，CLI 对共享记录的修改可触发后台同步，当前版本的托管 hook 最多等待三秒刷新过期上下文。桌面端的修改会排队等待下一次同步。**Refresh** 和普通的 `context inject` 只读本机数据。**OS sync service** 独立轮询，关闭自动同步不会卸载或停用系统服务。

![私有仓库已确认发布，自动同步已开启，系统同步服务尚未安装](../assets/desktop-auto-sync.png)

首次发布前，检查远程仓库可达且为私有，然后选择 **Review export…**。应用调用核心的真实预览操作，并显示其路径、大小和 SHA-256 摘要。另外检查原始共享文档，排除粘贴进去的 Secret。最终 `ctxferry sync init --preview <id>` 交接命令只在分支不存在时创建配置分支；已推送历史无法召回。

如果首次发布丢失确认，Repository 会复用原始预览 ID。对于结果不确定的常规推送，它提供 `ctxferry sync` 一次性协调。Backup 和 Conflict 会保持锁定，直到 Refresh 确认日志已清除并重新读取已确认提交。

### 检查队列

从 Home 选择 **Queue · Conflicts** 打开筛选后的列表。选择记录，检查其修订证据并比较变更。

冲突解决会比较 base、local 和 remote 证据。可以保留完整一方、应用删除，或替换符合条件的 Context 内容。确认会说明后果并检查当前冲突令牌。过期比较必须重新加载并重新选择。回执标识新的本地修订，而不是已发布结果。

![原生 Sync 队列选中了发生冲突的 Deployment runbook](../assets/desktop-publication-queue.png)

*在 Queue 中选择冲突记录，先检查其修订，再选择解决方案。*

## Backup 内容和恢复

每个备份都包含 Workspace 和共享 catalog 记录、共享 Context 和 Project env、Skill pin 和来源、共享的插件、队列状态，以及存在时的已确认 Git 历史。选择 local-only 选项后，还会包含 `device` 作用域及其他仅限本机的 Context、Checkout 绑定、端点覆盖、订阅、未共享的插件、插件设置，以及尚未进入 Artifact 存储的 Artifact。

Provider 持有的凭据值、Provider 会话、Git 身份验证和执行信任绝不包含在内。Skill 安装回执和已安装 Skill 文件也被排除。

备份是明文。Context、env 模板、Skill 来源和 Git 历史可能包含嵌入的 Secret，因此请检查原始内容，而不是只依赖 manifest。回执标识目标、`manifest.json`、catalog SHA-256、包含范围和源快照。[恢复](recovery.md)提供恢复命令和必需参数。

## 验证和原生截图

运行仓库和桌面测试套件：

```sh
go test ./...
cd cmd/ctxferry-desktop
go test ./...
go test -tags ctxferry_test ./...
```

原生截图场景通过真实 CLI/核心操作创建隔离数据，并在两种支持的尺寸下驱动运行中的 MyGo 窗口。请使用 `/tmp` 下尚未创建的输出目录。

```sh
python3 capture_redesign.py /tmp/ctxferry-desktop-capture
python3 -B capture_approvals.py /tmp/ctxferry-approvals --revision "$(git rev-parse HEAD:cmd/ctxferry-desktop)"
python3 -B capture_plugins.py /tmp/ctxferry-plugins --revision "$(git rev-parse HEAD)"
```

后两条命令适用于工作区与当前提交一致的情况。第二条使用合成数据和本地 Git 远端，采集 Home、Approvals、Agent delivery、Sync 及 Project 入口；第三条采集 Plugins。详见[插件评审](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-plugins.md)、[审批和同步评审](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-approvals.md)和此前的[桌面改版评审](https://github.com/whynpc9/CtxFerry/blob/main/docs/development/desktop/review-reform.md)。
