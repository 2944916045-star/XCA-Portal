export const TERMINAL_ANCHOR = "xca-terminal";
export const TERMINAL_LOGIN_LINK = `/#${TERMINAL_ANCHOR}`;
// The account route stays out of SITE.routes so the terminal's page list keeps its public pages.
// 个人中心路由不进入 SITE.routes，使终端的页面清单保持只含公开页面。
export const ACCOUNT_ROUTE = "/account";
export const PROFILE_SETUP_ROUTE = `${ACCOUNT_ROUTE}/setup`;

const vibeRoute = "/showcase";

export const SITE = {
  brand: {
    acronym: "XCA",
    name: "XAUFE Computer Association",
    portalName: "XCA Portal",
    mark: "/brand/ca-mark.svg",
    sharedUiMark: "/brand/neoverse-wordmark.svg",
  },
  routes: {
    home: "/",
    about: "/about",
    activities: "/activities",
    vibe: vibeRoute,
    vibeSubmit: `${vibeRoute}/submit`,
  },
  themes: ["light", "dark", "system"],
  vibeArtwork: [
    {
      light: "/vibe-thumbnails/pixel-prompt-light.svg",
      dark: "/vibe-thumbnails/pixel-prompt.svg",
    },
    {
      light: "/vibe-thumbnails/pixel-pointer-light.svg",
      dark: "/vibe-thumbnails/pixel-pointer.svg",
    },
  ],
  navigation: [
    { route: "home", label: "nav.home" },
    { route: "activities", label: "nav.activities" },
    { route: "vibe", label: "nav.vibe" },
    { route: "about", label: "nav.about" },
  ],
  links: {
    privacy: "/privacy",
    terms: "/terms",
    repository: "https://github.com/XAUFE-CA/XCA-Portal",
    license: "https://github.com/XAUFE-CA/XCA-Portal/blob/main/LICENSE",
    contentLicense: "https://creativecommons.org/licenses/by-nc-sa/4.0/",
    contributing: "https://github.com/XAUFE-CA/.github/blob/main/CONTRIBUTING.md",
    organization: "https://github.com/XAUFE-CA",
    author: "https://shenshijun.space",
    sharedUi: "https://github.com/SSJ-ZYJ/Neoverse-UI",
    icpRegistry: "https://beian.miit.gov.cn/",
  },
  // The filing number is issued per domain and reads the same in both site languages.
  // 备案号按域名发放，在两种界面语言下保持原样。
  filing: { icpNumber: "陕ICP备2026036816号-1" },
} as const;
