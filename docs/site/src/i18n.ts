export const locales = ["en", "zh-CN"] as const;
export type Locale = (typeof locales)[number];
export const defaultLocale: Locale = "en";

export function otherLocale(locale: Locale): Locale {
  return locale === "en" ? "zh-CN" : "en";
}

export function localeFromDocId(id: string): Locale {
  return id.startsWith("zh-CN/") ? "zh-CN" : "en";
}

export function localizedDocId(id: string, locale: Locale): string {
  if (locale === "zh-CN") {
    return id === "docs" ? "zh-CN/docs" : id.replace(/^docs\//, "zh-CN/docs/");
  }
  return id === "zh-CN/docs" ? "docs" : id.replace(/^zh-CN\/docs\//, "docs/");
}

export function localeUrl(base: string, locale: Locale, path = ""): string {
  return base + (locale === defaultLocale ? "" : locale + "/") + path;
}

export function docUrl(base: string, id: string): string {
  return base + id + "/";
}

export const ui = {
  en: {
    docs: "Docs",
    mainNavigation: "Main",
    footerNavigation: "Footer",
    documentation: "Documentation",
    homeLabel: "CtxFerry home",
    skipToGuide: "Skip to guide",
    browseGuides: "Browse guides",
    useDarkTheme: "Use dark theme",
    useLightTheme: "Use light theme",
    languageLabel: "中文",
    languageAriaLabel: "Read this page in Simplified Chinese",
  },
  "zh-CN": {
    docs: "文档",
    mainNavigation: "主导航",
    footerNavigation: "页脚导航",
    documentation: "文档导航",
    homeLabel: "CtxFerry 首页",
    skipToGuide: "跳转到指南正文",
    browseGuides: "浏览指南",
    useDarkTheme: "使用深色主题",
    useLightTheme: "使用浅色主题",
    languageLabel: "English",
    languageAriaLabel: "阅读此页的英文版本",
  },
} as const;

export const landingCopy = {
  en: {
    title: "CtxFerry — Coding-agent context across machines",
    description:
      "Give coding agents on every machine project context and Profile environments with routed services and vault secrets. Private Git sync carries references, not credential values.",
    eyebrow: "Local-first · CLI, agent Skill and native desktop",
    heroTitle: "Coding agents,",
    heroAccent: "one private workflow.",
    lead: "Give agents on each machine project context kept outside source Git and a Profile environment for every command they run. CtxFerry synchronizes context and credential references through your private GitHub repo—not secret values, provider sessions or execution trust.",
    getStarted: "Get started",
    browseGuides: "Browse the guides",
    policyTitle: "One note, one decision.",
    policyDescription:
      "Everything in a note is agent-visible. Choose where it applies: sync sends it to your dedicated private GitHub repository, or --local keeps it on this device.",
    guidesTitle: "Find your guide.",
    guidesDescription:
      "Connect your agent, add private context and a Profile environment, then repeat the workflow on another device.",
    firstRun: {
      imageAlt:
        "A ferry carries three file folders across a teal harbor toward a lighthouse.",
      title: "First run",
      note: "Run the installed CLI in your project folder.",
      commandsLabel: "Shell commands",
      resultLabel: "Expected result",
      result: "Folder bound. Your Project is ready for private agent context.",
    },
    notePolicy: {
      example: "Example note",
      title: "Private agent handoff",
      summaryTitle: "Agents read it by name",
      summary: "ctxferry context get api-notes",
      summaryNote: "Project notes override tag and global notes with the same name.",
      sharedTitle: "Sync publishes the full note in plaintext",
      body: "Use demo-api-check for the disposable API. Never print its token.",
      sharedNote: "Your private repo carries this note and the credential reference—not the token, which exec delivers from your vault.",
      localTitle: "Keep other notes on this device",
      localNote: "Local notes, routes, provider sessions and execution trust never sync.",
    },
    guideGroups: [
      {
        label: "Start here",
        links: [
          ["getting-started", "Install and bind a checkout"],
          ["tutorial", "Tutorial: agents on two machines"],
          ["desktop", "Open the native desktop"],
        ],
      },
      {
        label: "Work in a project",
        links: [
          ["context", "Write and retrieve Context"],
          ["profiles-and-resources", "Run commands with Profiles and Resources"],
          ["credentials", "Use credential references"],
          ["skills-and-artifacts", "Install Skills and file Artifacts"],
        ],
      },
      {
        label: "Work across devices",
        links: [
          ["sync", "Publish and join private sync"],
          ["recovery", "Resolve conflicts and recover data"],
        ],
      },
      {
        label: "Troubleshooting",
        links: [["diagnostics", "Diagnose local and sync state"]],
      },
    ],
  },
  "zh-CN": {
    title: "CtxFerry — 跨机器编码代理上下文",
    description: "为每台机器上的编码代理提供 Project 上下文，以及带已路由服务和 vault Secret 的 Profile 环境。私有 Git 同步携带引用，而不是凭据值。",
    eyebrow: "本地优先 · CLI、代理 Skill 与原生桌面应用",
    heroTitle: "编码代理，",
    heroAccent: "共用一套私有工作流。",
    lead: "让每台机器上的代理使用保存在源码 Git 之外的 Project 上下文，并为它运行的每条命令提供 Profile 环境。CtxFerry 通过你的私有 GitHub 仓库同步上下文和凭据引用，而不是 Secret 值、Provider 会话或执行信任。",
    getStarted: "快速开始",
    browseGuides: "浏览使用指南",
    policyTitle: "一条笔记，一个决定。",
    policyDescription: "笔记中的一切对代理可见。只需决定它的适用范围：同步会将它发送到你专用的私有 GitHub 仓库，--local 则将它保留在此设备上。",
    guidesTitle: "找到所需指南。",
    guidesDescription: "连接代理，添加私有上下文和 Profile 环境，然后在另一台设备上重复整套工作流。",
    firstRun: {
      imageAlt: "一艘渡轮载着三个文件夹，穿过青绿色的港湾驶向灯塔。",
      title: "首次运行",
      note: "在项目文件夹中运行已安装的 CLI。",
      commandsLabel: "Shell 命令",
      resultLabel: "预期结果",
      result: "文件夹已绑定。Project 已准备好接入私有代理上下文。",
    },
    notePolicy: {
      example: "示例笔记",
      title: "私有代理交接",
      summaryTitle: "代理按名称读取",
      summary: "ctxferry context get api-notes",
      summaryNote: "同名的 Project 笔记会覆盖 tag 和 global 笔记。",
      sharedTitle: "同步以明文发布完整笔记",
      body: "一次性 API 使用 demo-api-check。不得打印其令牌。",
      sharedNote: "私有仓库携带此笔记和凭据引用，而不是令牌；令牌由 exec 从 vault 交付。",
      localTitle: "将其他笔记保留在此设备上",
      localNote: "本地笔记、路由、Provider 会话和执行信任绝不同步。",
    },
    guideGroups: [
      {
        label: "从这里开始",
        links: [
          ["getting-started", "安装并绑定一个检出目录"],
          ["tutorial", "教程：双设备编码代理工作流"],
          ["desktop", "打开原生桌面应用"],
        ],
      },
      {
        label: "在项目中工作",
        links: [
          ["context", "编写和检索 Context"],
          ["profiles-and-resources", "使用 Profile 和 Resource 运行命令"],
          ["credentials", "使用凭据引用"],
          ["skills-and-artifacts", "安装 Skill 和归档 Artifact"],
        ],
      },
      {
        label: "跨设备工作",
        links: [
          ["sync", "发布并加入私有同步"],
          ["recovery", "解决冲突并恢复数据"],
        ],
      },
      {
        label: "故障排查",
        links: [["diagnostics", "诊断本地和同步状态"]],
      },
    ],
  },
} as const;
