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
    skipToContent: "Skip to content",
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
    skipToContent: "跳转到正文",
    browseGuides: "浏览指南",
    useDarkTheme: "使用深色主题",
    useLightTheme: "使用浅色主题",
    languageLabel: "English",
    languageAriaLabel: "阅读此页的英文版本",
  },
} as const;
