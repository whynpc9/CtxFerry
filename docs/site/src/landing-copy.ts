// In titles, "|" separates phrases that stay on one line. In step bodies, backticks mark code.
export const landingCopy = {
  en: {
    metaTitle: "CtxFerry: private agent context across your machines",
    metaDescription: "Sync private agent instructions, notes, env and vault references via private GitHub. Logins and approvals stay local; secret values stay in your vault.",
    heroTitle: "Carry your private agent setup between machines",
    heroLead: "CtxFerry moves what you keep out of your source repo: private AGENTS.md instructions, notes, service addresses and vault references. Each machine keeps its own paths, logins and approvals, and reads secrets straight from your vault.",
    ctaPrimary: "Install from source",
    ctaSecondary: "Two-machine tutorial",
    heroAlt: "Aerial view of a ferry carrying file folders on its deck across open water between two piers.",
    agentsLine: "Delivers context to",
    crossing: {
      title: "What crosses, and what stays on each machine",
      intro: "Shared setup travels through a private GitHub repository you dedicate to it. Everything tied to one machine stays there.",
      leftDevice: "Laptop",
      rightDevice: "Workstation",
      centerTitle: "Crosses between machines",
      centerNote: "Synced in plaintext through your own private GitHub repository. Git history keeps everything you publish.",
      items: [
        {
          name: "Private agent instructions",
          detail: "Personal AGENTS.md rules loaded at session start.",
        },
        {
          name: "Notes and runbooks",
          detail: "Markdown reference docs scoped by project, tag or workspace.",
        },
        {
          name: "Env and branch variants",
          detail: "Base variable templates with overrides matched by Git branch.",
        },
        {
          name: "Service addresses",
          detail: "Credential-free URIs for databases, APIs, sockets and files.",
        },
        {
          name: "Credential references",
          detail: "Pointers to Infisical or Bitwarden entries, never values.",
        }
      ],
      localTitle: "Stays on each machine",
      localItems: [
        {
          name: "Checkout path",
          left: "~/code/atlas-api",
          right: "/srv/work/atlas-api",
        },
        {
          name: "Vault login",
          left: "macOS Keychain session",
          right: "Linux Secret Service session",
        },
        {
          name: "Secret delivery approval",
          left: "Approved for this clone",
          right: "Waiting for local review",
        },
        {
          name: "Service address override",
          left: "localhost:13306 via tunnel",
          right: "127.0.0.1:3306 local MySQL",
        }
      ],
      vaultTitle: "Your vault holds the values",
      vaultNote: "Each device reads values from Infisical or Bitwarden when a command runs. CtxFerry holds them in memory for that run and never stores or syncs them.",
    },
    session: {
      title: "One agent session, step by step",
      intro: "From the moment an agent opens your checkout to the report you read on another machine.",
      steps: [
        {
          title: "Private instructions load at startup",
          body: "A session hook or instruction file runs `ctxferry context inject` when work begins. The agent gets your private AGENTS.md rules, the env’s variable names, service addresses and an index of your notes. Nothing is committed to the repo.",
          linkLabel: "Read the context guide",
        },
        {
          title: "Commands get the env and its secrets",
          body: "`ctxferry exec` renders the project’s env, reads secrets from your vault and replaces their values with [REDACTED] in the output it forwards. With a shim on `PATH`, commands that match a rule like `go test` can skip the prefix. Redaction is not a sandbox, so run code you trust.",
          linkLabel: "Env and exec guide",
        },
        {
          title: "Sensitive credentials ask first",
          body: "Require approval for each run. With a watcher running, the command waits for approval before reading the vault. Approve one run, 15 minutes or an hour from a terminal pane, or from the agent’s own dialog where supported. Some agent hosts can auto-accept a one-run dialog.",
          linkLabel: "Credentials and trust",
        },
        {
          title: "Reports land on your own domain",
          body: "An agent publishes a Markdown or HTML report to your Cloudflare R2 bucket and custom domain, so you can read it from another machine. Add `--run` to `exec` to record a command’s exit code, Git revision and results.",
          linkLabel: "Skills and artifacts",
        }
      ],
    },
    desktop: {
      title: "The same workspace in a desktop app",
      body: "Open the CLI's local workspace in a native desktop window. Inspect pending approval requests, copy the exact terminal command to grant or deny them, edit project env and resolve sync conflicts.",
      linkLabel: "Desktop app guide",
      imageAlt: "CtxFerry desktop Approvals screen showing two pending requests. The selected request for go test -run TestSession ./api/... displays its directory, Infisical secret locator, choices for Once, 15 min, 1 hour or Deny, and a terminal command to copy.",
    },
    start: {
      title: "Start local, add sync later",
      body: "Install the CLI from source with Go and bind a folder. Local use needs no account, network or sync. Add private GitHub sync and a vault later.",
      commandsLabel: "Install and bind a project",
    },
    guides: {
      title: "Read the guides",
      groups: [
        {
          label: "Start here",
          links: [
            ["getting-started", "Install and bind a checkout"],
            ["tutorial", "Two-machine agent tutorial"],
            ["desktop", "Native desktop app"],
          ]
        },
        {
          label: "In a project",
          links: [
            ["context", "Private instructions and notes"],
            ["env-and-resources", "Env, service addresses and exec"],
            ["credentials", "Vault references and approvals"],
            ["skills-and-artifacts", "Skills, runs and hosted reports"],
            ["plugins", "Third-party instructions you can switch off"],
          ]
        },
        {
          label: "Across machines",
          links: [
            ["sync", "Private GitHub sync"],
            ["recovery", "Conflicts, backups and recovery"],
          ]
        },
        {
          label: "Reference and checks",
          links: [
            ["cli-reference", "CLI reference"],
            ["diagnostics", "Diagnostics and sync status"],
          ]
        },
      ]
    },
    footerLine: "Private agent context across machines, with secrets kept in your vault.",
  },
  "zh-CN": {
    metaTitle: "CtxFerry：在多台开发机之间携带编码代理的私有上下文",
    metaDescription: "通过专用私有 GitHub 仓库在多台机器间同步私有 AGENTS.md 指令、笔记、环境变量与凭据引用。登录会话与审批留在本机，密钥值始终留在你的保管库。",
    heroTitle: "把编码代理的|私有配置，|带到每台开发机",
    heroLead: "CtxFerry 搬运那些不便提交到源码仓库 的内容：私有 AGENTS.md 指令、笔记、服务地址和保管库引用。每台机器保留自己的路径、登录与审批，并直接从你的保管库读取密钥。",
    ctaPrimary: "从源码安装",
    ctaSecondary: "双机器上手教程",
    heroAlt: "俯视视角：一艘甲板上载着文件夹的渡轮，正驶过两座码头之间的开阔水面。",
    agentsLine: "向以下编码代理交付上下文",
    crossing: {
      title: "什么跨机器同步，|什么留在本机",
      intro: "共享配置通过一个专用的私有 GitHub 仓库同步。与单台机器绑定的内容，只留在那台机器上。",
      leftDevice: "笔记本",
      rightDevice: "工作站",
      centerTitle: "跨机器同步",
      centerNote: "通过你专用的私有 GitHub 仓库以明文同步，Git 历史会保留所有已发布内容。",
      items: [
        {
          name: "编码代理的私有指令",
          detail: "会话启动时自动加载的个人 AGENTS.md 规则。",
        },
        {
          name: "笔记与运行手册",
          detail: "按项目、标签或全局作用域组织的 Markdown 文档。",
        },
        {
          name: "环境变量与分支变体",
          detail: "基础变量模板，并按 Git 分支自动切换变体。",
        },
        {
          name: "服务地址",
          detail: "不含密码的数据库、API、套接字和文件 URI。",
        },
        {
          name: "凭据引用",
          detail: "指向 Infisical 或 Bitwarden 条目的定位符，不含值。",
        }
      ],
      localTitle: "仅保留在各自本机",
      localItems: [
        {
          name: "检出路径",
          left: "~/code/atlas-api",
          right: "/srv/work/atlas-api",
        },
        {
          name: "保管库登录",
          left: "macOS Keychain 会话",
          right: "Linux Secret Service 会话",
        },
        {
          name: "密钥交付审批",
          left: "当前克隆已批准",
          right: "当前克隆待审核",
        },
        {
          name: "本机地址覆盖",
          left: "通过隧道访问 localhost:13306",
          right: "直连本机 127.0.0.1:3306",
        }
      ],
      vaultTitle: "密钥值留在你的保管库",
      vaultNote: "运行命令时，每台设备直接从 Infisical 或 Bitwarden 读取密钥值。CtxFerry 仅在本次调用期间将其保存在内存中，从不落盘或同步。",
    },
    session: {
      title: "一次代理会话的|完整过程",
      intro: "从编码代理打开检出目录，到你在另一台机器上阅读它的报告。",
      steps: [
        {
          title: "会话启动时注入私有指令",
          body: "会话 hook 或用户级指令文件会在开始工作时运行 `ctxferry context inject`。代理会收到你的私有 AGENTS.md 规则、环境变量名、服务地址和笔记索引，无需向代码仓库提交任何文件。",
          linkLabel: "查看 Context 指南",
        },
        {
          title: "命令获得环境变量与密钥",
          body: "`ctxferry exec` 渲染项目环境变量，从保管库读取密钥，并把转发输出中的密钥值替换为 [REDACTED]。在 `PATH` 中启用 shim 后，匹配 `go test` 等规则的命令可以省去前缀。脱敏不是沙箱，请只运行你信任的代码。",
          linkLabel: "查看 env 与 exec",
        },
        {
          title: "敏感凭据先询问，再运行",
          body: "将凭据标记为逐次确认并启动审批监听后，命令会在读取保管库之前等待审批。你可以在终端窗格中，或在受支持的代理弹窗中，批准单次运行、15 分钟或 1 小时。部分代理宿主可能自动接受单次弹窗。",
          linkLabel: "查看凭据与信任",
        },
        {
          title: "报告发布到你自己的域名",
          body: "代理可以把 Markdown 或 HTML 报告发布到你的 Cloudflare R2 存储桶和自定义域名，你在另一台机器上就能阅读。为 `exec` 加上 `--run`，还会记录命令的退出码、Git 修订和结果。",
          linkLabel: "查看 Skill 与 Artifact",
        }
      ],
    },
    desktop: {
      title: "同一个工作区，|也有原生桌面应用",
      body: "桌面应用直接打开与 CLI 相同的本地工作区。你可以在原生窗口中查看待审批请求、复制对应的终端授权或拒绝命令、编辑项目环境变量，以及逐项对比并解决同步冲突。",
      linkLabel: "查看桌面应用指南",
      imageAlt: "CtxFerry 桌面应用 Approvals 界面截图，左侧列出两条待审批请求，右侧选中 go test -run TestSession ./api/...，显示其工作目录、Infisical 密钥定位符、Once、15 min、1 hour 和 Deny 选项，以及可复制的终端授权命令。",
    },
    start: {
      title: "先在本地使用，|同步稍后再配",
      body: "使用 Go 从源码安装 CLI 并绑定项目目录。本地使用无需账号、网络或同步，准备好后再接入私有 GitHub 同步与保管库。",
      commandsLabel: "安装并绑定首个项目",
    },
    guides: {
      title: "阅读使用指南",
      groups: [
        {
          label: "从这里开始",
          links: [
            ["getting-started", "安装并绑定检出目录"],
            ["tutorial", "双机器编码代理教程"],
            ["desktop", "原生桌面应用"],
          ]
        },
        {
          label: "项目内使用",
          links: [
            ["context", "私有指令与 Context 文档"],
            ["env-and-resources", "环境变量、服务地址与 exec"],
            ["credentials", "凭据引用与执行信任"],
            ["skills-and-artifacts", "Skill、运行记录与托管报告"],
            ["plugins", "可随时关闭的第三方指令"],
          ]
        },
        {
          label: "跨机器同步",
          links: [
            ["sync", "私有 GitHub 同步"],
            ["recovery", "冲突解决、备份与恢复"],
          ]
        },
        {
          label: "参考与排查",
          links: [
            ["cli-reference", "CLI 参考"],
            ["diagnostics", "诊断与同步状态"],
          ]
        },
      ]
    },
    footerLine: "在多台机器间携带编码代理的私有上下文，密钥留在你的保管库。",
  }
} as const;

// Illustrative sessions with abbreviated output. Commands and output stay in English in every locale.
export const sessionTranscripts = [
  [
    "$ ctxferry context inject",
    "Prefer small pull requests.",
    "Run an independent local review before you push.",
    "",
    "## CtxFerry",
    "- Project: `atlas-api` — Atlas public API",
    "- Resources:",
    "  - `db` → `postgres://app@127.0.0.1:5432/atlas`",
    "- Reference documents:",
    "  - `runbook` (project) — Release runbook",
  ],
  [
    "$ ctxferry env set DATABASE_URL '{{res.db.url}}'",
    "$ ctxferry env set DB_PASSWORD '{{secret.db:password}}'",
    "$ ctxferry env auto add go test",
    "$ ctxferry shim enable",
    "# Apply the printed PATH line, then check routing",
    "$ ctxferry shim status",
    "  go  active  atlas-api: go test",
    "",
    "$ ctxferry exec -- ./scripts/show-login.sh",
    "url=postgres://app@127.0.0.1:5432/atlas",
    "password=[REDACTED]",
  ],
  [
    "$ ctxferry trust watch",
    "atlas-api: run a command with confirm-each-run secrets?",
    "  Command: go test -run TestSession ./api/...",
    "  Directory: ~/code/atlas-api",
    "",
    "[1] this command once",
    "[2] any command with these secrets, 15 min",
    "[3] the same, 1 hour",
    "[n] deny  [s] skip",
  ],
  [
    "$ ctxferry artifact add review.md --summary \"Module depth review\"",
    "Summary: Module depth review",
    "URL: https://reports.example.com/r/<id>/review.html",
    "",
    "$ ctxferry exec --run --label nightly -- go test ./...",
  ],
] as const;

export const startCommands = [
  "# In the CtxFerry source checkout",
  "$ go install ./cmd/ctxferry",
  "$ ctxferry init",
  "",
  "# In your own project",
  "$ ctxferry project bind .",
  "$ ctxferry skill bootstrap install --instructions",
] as const;
