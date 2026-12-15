import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { readBuildInfo } from "./scripts/build/build-info";
import { compilePortalDocuments } from "./scripts/build/portal-documents";

const vibeCatalogue = new URL("./content/vibe/catalogue.yml", import.meta.url);

// The footer quotation is the only display copy, so its two faces are requested with the
// characters those strings actually contain: Google Fonts then returns one small file per face.
// 页脚引语是唯一的展示文案，因此只按两份文案实际包含的字符请求字体，Google Fonts 为每款字各返回一个小文件。
const taglineText = ["app/i18n/locales/en.json", "app/i18n/locales/zh-CN.json"]
  .map(
    (path) =>
      (
        JSON.parse(readFileSync(fileURLToPath(new URL(`./${path}`, import.meta.url)), "utf8")) as {
          "footer.tagline": string;
        }
      )["footer.tagline"],
  )
  .join("")
  .replace(/\s/gu, "");
const taglineFontHref = `https://fonts.googleapis.com/css2?family=EB+Garamond:ital,wght@1,400&family=LXGW+WenKai+TC&display=swap&text=${encodeURIComponent(
  [...new Set(taglineText)].sort().join(""),
)}`;

const brandMark = readFileSync(new URL("./public/brand/ca-mark.svg", import.meta.url), "utf8");
const faviconBase = brandMark.replace(/viewBox="[^"]*"/, 'viewBox="176 178 928 928"');
const faviconSvg = faviconBase.replace(
  '<title id="ca-title">CA</title>',
  `<title id="ca-title">CA</title>
  <style>
    path { fill: #161616; }
    @media (prefers-color-scheme: dark) { path { fill: #e9e9e9; } }
  </style>`,
);
// A source rewrite would silently ship an unthemed favicon, so fail loudly instead.
// 源文件改写会静默输出未分主题的图标，因此此处直接失败。
if (faviconBase === brandMark) throw new Error("Favicon viewBox override did not apply");
if (faviconSvg === faviconBase) throw new Error("Favicon theme override did not apply");

export default defineNuxtConfig({
  compatibilityDate: "2025-07-15",
  // The footer links the exact commit that produced this build, not the runtime HEAD; an
  // absent commit is omitted so the footer hides that row instead of inventing one.
  // 页脚链接的是产出本次构建的提交，而不是运行时的 HEAD；无提交信息时省略该值，页脚隐藏该行。
  runtimeConfig: {
    backendApi: "http://127.0.0.1:8080",
    // Shared secret sent to the API reverse proxy when configured; never exposed to clients.
    // 配置后发送给 API 反向代理的共享鉴权密钥，绝不暴露给客户端。
    backendProxySecret: "",
    // Only trust EdgeOne's eo-connecting-ip header when explicitly running behind EdgeOne Makers.
    // 仅在显式部署于 EdgeOne Makers 后方时信任平台注入的 eo-connecting-ip 头。
    trustEdgeoneIp: "false",
    // Emit X-Robots-Tag noindex and disallow robots.txt on Staging previews.
    // 预览环境开启后输出 X-Robots-Tag noindex 并在 robots.txt 禁止抓取。
    siteNoindex: "false",
    // Only this origin's banner files may be relayed for clipboard encoding.
    // 只有该源站的横幅文件可以转发给剪贴板编码。
    assetOrigin: "https://assets.shenshijun.space",
    passkeyQa: "false",
    public: { buildInfo: readBuildInfo() ?? undefined, vibeLocalReview: false },
  },
  modules: ["@nuxtjs/mdc"],
  mdc: { components: { prose: false } },
  // Reload the compiled catalogue when its YAML source changes during development.
  // 开发时监听 YAML 作品目录，以重新编译目录内容。
  watch: [fileURLToPath(vibeCatalogue).replaceAll("\\", "/")],
  nitro: {
    virtual: {
      "#portal-documents": () =>
        compilePortalDocuments(new URL("./content/pages/", import.meta.url), vibeCatalogue),
    },
  },
  devServer: { port: 4100 },
  // Retired links resolve to the renamed showcase paths.
  // 旧链接跳转到改名后的作品展路径。
  routeRules: {
    "/vibe": { redirect: "/showcase" },
    "/vibe/submit": { redirect: "/showcase/submit" },
  },
  // Neoverse-UI CSS is already prefixed; Nuxt Autoprefixer misparses its @supports clause.
  // Neoverse-UI 样式已带前缀；Nuxt 的 Autoprefixer 会误解析其 @supports 子句。
  postcss: { plugins: { autoprefixer: false } },
  // Vue resolves once from the portal manifest; shared UI packages install from npm.
  // Vue 由门户清单统一解析，共享 UI 包从 npm 安装。
  vite: {
    resolve: {
      dedupe: ["vue"],
    },
  },
  // Nuxt 4.7.1 still sets the CSS sourcemap option Vite 8.4 deprecated; move it before Vite reads the config.
  // Nuxt 4.7.1 仍设置 Vite 8.4 已弃用的 CSS sourcemap 选项；在 Vite 读取配置前迁移它。
  hooks: {
    "vite:extendConfig"(config) {
      const vite = config as {
        css?: { devSourcemap?: boolean };
        dev?: { sourcemap?: boolean | { js?: boolean; css?: boolean } };
      };
      const css = vite.css;
      if (!css || css.devSourcemap === undefined) return;
      vite.dev ??= {};
      const dev = vite.dev;
      if (dev.sourcemap && typeof dev.sourcemap === "object") {
        dev.sourcemap.css = css.devSourcemap;
      } else {
        dev.sourcemap = { css: css.devSourcemap };
      }
      delete css.devSourcemap;
    },
  },
  css: [
    "@neoverse-ui/vue/index.css",
    "@neoverse-ui/tailwind/prose.css",
    "~/assets/css/fonts.css",
    "~/assets/css/main.css",
    "~/assets/css/terminal.css",
    "~/assets/css/terminal-intro.css",
    "~/assets/css/terminal-adaptive.css",
  ],
  devtools: { enabled: false },
  typescript: { strict: true },
  // Route changes run as a View Transition crossfade instead of a hard cut between pages.
  // 路由切换以 View Transition 交叉淡化完成，而不是页面之间硬切。
  experimental: { viewTransition: true },
  app: {
    head: {
      bodyAttrs: { class: "scrollbar-immersive" },
      meta: [{ name: "color-scheme", content: "light dark" }],
      script: [{ src: "/intro-gate.js", tagPosition: "head" }],
      // Register cascade order before SSR styles, whose dev order can change across requests.
      // 在 SSR 样式之前声明层叠顺序，避免开发请求间的样式顺序变化影响页面。
      style: [
        {
          key: "xca-cascade-order",
          innerHTML: "@layer properties, theme, base, components, utilities, neoverse;",
          tagPriority: "critical",
        },
      ],
      link: [
        { rel: "preconnect", href: "https://fonts.googleapis.com" },
        { rel: "preconnect", href: "https://fonts.gstatic.com", crossorigin: "" },
        { rel: "stylesheet", href: taglineFontHref },
        {
          rel: "icon",
          type: "image/svg+xml",
          sizes: "any",
          href: `data:image/svg+xml,${encodeURIComponent(faviconSvg)}`,
        },
      ],
    },
  },
});
