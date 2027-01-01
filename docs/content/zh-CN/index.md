---
title: CtxFerry 使用指南
---

[English](../index.md) · 简体中文

CtxFerry 为每台机器上的编码代理提供你的私有 `AGENTS.md` 叠加层和 Project 上下文，并为它们运行的每个命令提供 env，无需把私有笔记或 Secret 值放入源码 Git 或代理命令行。私有 Git 仓库在机器之间同步共享上下文和凭据引用；每台设备分别保留自己的 Provider 登录和执行信任决定。

## 选择你的目标

### 从这里开始

- [安装并绑定检出目录](getting-started.md)：从源码构建 CLI，初始化本地 Workspace，并在无网络的情况下检查 Project。
- [跟随编码代理教程](tutorial.md)：连接两台机器上的代理，发现私有 Context，并运行使用保管库 Secret 的命令。
- [打开原生桌面应用](desktop.md)：从 Home 跟踪冲突到队列，编辑 Project 的 env、规则和信任，管理插件，或跨 Project 浏览 Artifact。

### 在项目中工作

- [编写和检索 Context](context.md)：在某个作用域编写命名文档，搜索它们，并把私有 AGENTS.md 叠加层交付给 Agent。
- [使用 env 和 Resource 运行命令](env-and-resources.md)：以 URI 注册服务，设置 env 及其分支变体，并用 `exec` 运行命令。
- [使用凭据引用](credentials.md)：添加 Provider，绑定保管库条目，检查 Provider 状态，并在此设备上批准执行。
- [安装 Skill 与管理 Artifact](skills-and-artifacts.md)：预览 Skill 投影，把报告发布到你自己的站点，并在 Cloudflare R2 中记录运行、结果、trace 和 fixture。
- [添加插件](plugins.md)：为 Agent 提供第三方指令（例如如何使用你的 T3OS 机器），并只在有用的地方启用。

### 跨设备工作

- [发布并加入私有同步](sync.md)：检查明文范围，初始化专用仓库，加入第二台设备，并选择前台或后台同步。
- [解决冲突并恢复数据](recovery.md)：比较记录版本，恢复一篇文档，恢复本地设备，或在新 epoch 下恢复共享历史。

### 参考

- [CLI 参考](cli-reference.md)：查询全局参数、输出约定、命令语法和命令专用参数。

### 故障排查

- [诊断本地和同步状态](diagnostics.md)：解读 `doctor`、同步状态、身份验证证据和 Resource 端点，不将未知状态视为成功。

## 了解存储边界

CtxFerry 有三个相互独立的事实来源：

- **本地 catalog** 保存设备路径、未发布工作、缓存数据和仅限本地的记录。它可以离线读取。
- **私有同步仓库**以明文保存显式共享的记录和符合条件的对象。仓库访问权限覆盖整个 Workspace；Project 订阅不是访问控制边界。
- **外部凭据 Provider** 仍是凭据值的事实来源。CtxFerry 同步的是引用，而不是 Provider 会话或 Secret 值。

共享文档、Resource 或 env 模板中的所有内容都会完整发布。发布前请检查共享源材料；绝不能进入私有 Git 历史的内容，请用 `--local` 或 `resource override` 保留在此设备上。
