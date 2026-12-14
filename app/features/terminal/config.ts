/**
 * Product configuration. Shared styles and typography remain Neoverse-UI variables.
 * 产品配置。共享样式与排版仍使用 Neoverse-UI 变量。
 */
import { SITE } from "../../config/site";
import type { MessageKey } from "../../i18n";

export const TERMINAL = {
  brand: SITE.brand,
  identity: {
    user: "guest",
    host: "xca",
    home: "/home/guest",
    shell: "xca-sh",
    platform: "XCA Browser/Linux",
  },
  limits: {
    history: 80,
    output: 300,
    commandTimeout: 30_000,
    loginTimeout: 12 * 60_000,
    otpInputTimeout: 8 * 60_000,
  },
  welcome: ["terminal.welcomeHint"] satisfies MessageKey[],
  routes: { home: SITE.routes.home, about: SITE.routes.about, activities: SITE.routes.activities },
  layout: {
    initialSize: { columns: 80, rows: 24 },
    minColumns: 8,
    minRows: 2,
  },
} as const;
