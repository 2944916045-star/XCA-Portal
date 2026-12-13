import type { RouterConfig } from "@nuxt/schema";
import { START_LOCATION } from "vue-router";
import { TERMINAL_ANCHOR } from "~/config/site";

// Interaction handles are not element IDs and must not appear in selector warnings.
// 交互请求标识不是元素 ID，不能出现在选择器警告中。
function scrollAnchor(path: string, hash: string): string {
  if (/^\/auth\/(?:consent|logout)\/?$/i.test(path)) return "";
  if (!hash.startsWith("#oidc=")) return hash;
  return path === "/" ? `#${TERMINAL_ANCHOR}` : "";
}

function hashScrollOffset(hash: string): number {
  const target = document.getElementById(hash.slice(1));
  if (!target) return 0;
  return (
    (Number.parseFloat(getComputedStyle(target).scrollMarginTop) || 0) +
    (Number.parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0)
  );
}

// Cross-page transitions jump to the target scroll offset immediately instead of running a
// smooth scroll across the View Transition while the header is returning to the top.
// 跨页切换立即定位目标滚动位置，避免在视图过渡与顶栏归位期间触发持续数十帧的平滑滚动。
export default {
  scrollBehavior(to, from, savedPosition) {
    const initial = from === START_LOCATION;
    const hash = scrollAnchor(to.path, to.hash);
    // A reload restores the browser's reading position, even if the URL still names a chapter.
    // 刷新由浏览器恢复阅读位置，即使地址仍带有章节锚点也不重新定位。
    if (initial && !savedPosition) {
      if (!hash) return false;
      const [navigation] = performance.getEntriesByType(
        "navigation",
      ) as PerformanceNavigationTiming[];
      if (navigation?.type === "reload") return false;
    }
    if (to.path.replace(/\/$/, "") === from.path.replace(/\/$/, "")) {
      if (!hash && !from.hash) return false;
      if (!hash && savedPosition) return { ...savedPosition, behavior: "instant" };
      const behavior = window.matchMedia("(prefers-reduced-motion: reduce)").matches
        ? "instant"
        : "smooth";
      return hash
        ? { el: hash, top: hashScrollOffset(hash), behavior }
        : { left: 0, top: 0, behavior };
    }
    const scrollToTop =
      typeof to.meta.scrollToTop === "function"
        ? to.meta.scrollToTop(to, from)
        : to.meta.scrollToTop;
    if (scrollToTop === false) return false;

    const destination = () => {
      if (savedPosition) return { ...savedPosition, behavior: "instant" as const };
      if (hash) {
        return { el: hash, top: hashScrollOffset(hash), behavior: "instant" as const };
      }
      return { left: 0, top: 0, behavior: "instant" as const };
    };
    if (initial) return destination();
    const nuxtApp = useNuxtApp();
    const router = useRouter();

    return new Promise((resolve) => {
      const doScroll = () => {
        requestAnimationFrame(() => {
          if (router.currentRoute.value.fullPath !== to.fullPath) {
            resolve(false);
            return;
          }
          resolve(destination());
        });
      };
      nuxtApp.hooks.hookOnce("page:loading:end", () => {
        const pending = (nuxtApp as { "~transitionPromise"?: Promise<unknown> })[
          "~transitionPromise"
        ];
        if (pending) void pending.then(doScroll);
        else doScroll();
      });
    });
  },
} satisfies RouterConfig;
