<script setup lang="ts">
import { attachLayoutSizeMotion } from "@neoverse-ui/motion";
import { UiBadge, UiPopover, UiSurface } from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useAuthStatus } from "~/composables/useAuthStatus";
import { tokenLength } from "~/utils/cssTokens";
import { useMobileDock } from "./mobile-dock";
import SiteHeaderNavigation from "./SiteHeaderNavigation.vue";
import SiteHeaderPreferences from "./SiteHeaderPreferences.vue";
import SiteIcon from "./SiteIcon.vue";
import SiteLogo from "./SiteLogo.vue";

const route = useRoute();
const router = useRouter();
const nuxtApp = useNuxtApp();
const { locale, t } = useSiteLocale();
const { authenticated } = useAuthStatus();
const compactHeader = ref(false);
const mounted = ref(false);
const { docked, keyboardOpen } = useMobileDock();
let headerQuery: MediaQueryList | undefined;
function updateResponsiveLayout() {
  compactHeader.value = headerQuery?.matches ?? false;
  mobileMenuOpen.value = false;
}
const floating = ref(false);
const headerAnimated = ref(false);
const mobileMenuOpen = ref(false);
const headerWrap = ref<HTMLElement | null>(null);
let stopControlMotion: (() => void) | undefined;
watch(
  [headerWrap, compactHeader, mobileMenuOpen],
  ([root]) => {
    stopControlMotion?.();
    stopControlMotion = root
      ? attachLayoutSizeMotion(root, {
          targets:
            ".site-header__brand, .site-header .site-navigation [data-neoverse-size-motion], .site-preference-group:first-child [data-neoverse-size-motion]",
          // The account attribute lets the navigation tabs resize when the account tab joins
          // or leaves the list, so the surviving tabs slide instead of jumping.
          // 账号属性让导航标签在个人中心标签加入或离开时改变尺寸，使既有标签滑动而不是跳变。
          attributes: ["data-xca-locale", "data-xca-account"],
          rootAttributesOnly: true,
        })
      : undefined;
  },
  { flush: "post" },
);
watch(
  () => route.path,
  () => {
    mobileMenuOpen.value = false;
  },
);
let headerObserver: ResizeObserver | undefined;
let lastHeaderHeight = 0;
let threshold = 0;
let scrollFrame = 0;
let animateFrame = 0;
let releaseFrame = 0;
let unfloatLocked = false;
let unfloatToken = 0;
let stopBeforeEach: (() => void) | undefined;
let stopAfterEach: (() => void) | undefined;
let stopRouteError: (() => void) | undefined;
let stopPageLoadEnd: (() => void) | undefined;
function updatePosition() {
  // A hidden document can receive a transient scroll event while Chrome restores tab state;
  // applying it would expand the bar and let page content paint into its settled area.
  // 隐藏文档在 Chrome 恢复标签页状态时可能收到瞬态滚动事件；若直接应用，页头会先展开，
  // 页面内容随即画进它本应覆盖的区域。
  if (document.visibilityState === "hidden" || unfloatLocked) return;
  floating.value = window.scrollY > threshold;
}
function unlockRouteUnfloat() {
  if (!unfloatLocked) return;
  unfloatLocked = false;
  cancelAnimationFrame(releaseFrame);
  releaseFrame = 0;
  updatePosition();
}
function onScroll() {
  if (scrollFrame !== 0) return;
  scrollFrame = requestAnimationFrame(() => {
    scrollFrame = 0;
    updatePosition();
  });
}
function enableHeaderMotion() {
  // Let native restoration paint before handing the header off from the scroll timeline.
  // 等浏览器绘制恢复后的滚动位置，再由脚本接管顶栏。
  animateFrame = requestAnimationFrame(() => {
    animateFrame = requestAnimationFrame(() => {
      updatePosition();
      headerAnimated.value = true;
    });
  });
}
onMounted(() => {
  headerQuery = window.matchMedia("(max-width: 70rem)");
  updateResponsiveLayout();
  mounted.value = true;
  headerQuery.addEventListener("change", updateResponsiveLayout);
  if (headerWrap.value) {
    headerObserver = new ResizeObserver(() => {
      const height = headerWrap.value?.offsetHeight ?? 0;
      if (!height || height === lastHeaderHeight) return;
      lastHeaderHeight = height;
      document.documentElement.style.setProperty("--xca-site-header-height", `${height}px`);
    });
    headerObserver.observe(headerWrap.value);
  }
  threshold = tokenLength(document.documentElement, "--neoverse-space-4");
  updatePosition();
  if (document.readyState === "complete") enableHeaderMotion();
  else window.addEventListener("load", enableHeaderMotion, { once: true });
  // Return a floating header to the top as soon as a cross-page navigation starts in parallel.
  // 跨页导航开始时立即将悬浮顶栏归回顶部，与页面过渡同步进行。
  stopBeforeEach = router.beforeEach((to, from) => {
    if (to.path === from.path || !floating.value) return;
    floating.value = false;
    unfloatLocked = true;
    unfloatToken += 1;
    cancelAnimationFrame(releaseFrame);
    releaseFrame = 0;
  });
  stopAfterEach = router.afterEach((_, __, failure) => {
    if (failure) unlockRouteUnfloat();
  });
  stopRouteError = router.onError(unlockRouteUnfloat);
  stopPageLoadEnd = nuxtApp.hook("page:loading:end", () => {
    if (!unfloatLocked) return;
    const token = unfloatToken;
    cancelAnimationFrame(releaseFrame);
    releaseFrame = requestAnimationFrame(() => {
      releaseFrame = requestAnimationFrame(() => {
        if (token === unfloatToken) unlockRouteUnfloat();
      });
    });
  });
  window.addEventListener("scroll", onScroll, { passive: true });
  window.addEventListener("wheel", unlockRouteUnfloat, { passive: true });
  window.addEventListener("touchmove", unlockRouteUnfloat, { passive: true });
  document.addEventListener("visibilitychange", updatePosition);
});
onBeforeUnmount(() => {
  headerQuery?.removeEventListener("change", updateResponsiveLayout);
  stopControlMotion?.();
  stopBeforeEach?.();
  stopAfterEach?.();
  stopRouteError?.();
  stopPageLoadEnd?.();
  headerObserver?.disconnect();
  document.documentElement.style.removeProperty("--xca-site-header-height");
  window.removeEventListener("scroll", onScroll);
  window.removeEventListener("load", enableHeaderMotion);
  window.removeEventListener("wheel", unlockRouteUnfloat);
  window.removeEventListener("touchmove", unlockRouteUnfloat);
  document.removeEventListener("visibilitychange", updatePosition);
  cancelAnimationFrame(scrollFrame);
  cancelAnimationFrame(animateFrame);
  cancelAnimationFrame(releaseFrame);
});
</script>

<template>
  <div
    ref="headerWrap"
    class="site-header-wrap"
    :class="{
      'site-header-wrap--floating': floating,
      'site-header-wrap--animated': headerAnimated,
    }"
    :data-xca-locale="locale"
    :data-xca-account="authenticated ? 'member' : 'guest'"
  >
    <a class="skip-link" href="#main-content">{{ t("nav.skip") }}</a>
    <!-- Fallback popovers stay inside this layout surface instead of the native top layer.
         回退弹层保留在此布局层内，而非原生顶层。 -->
    <!-- The bar follows the document material and, under Aurora Glass, asks the shared UI
         for the painted stroke that refraction cannot supply without backdrop light.
         顶栏跟随文档材质；在极光玻璃下，折射在背后没有内容时无法成边，因此启用共享 UI 的绘制描边。 -->
    <UiSurface
      as="header"
      surface="auto"
      content-overflow="visible"
      id="xca-header-surface"
      class="site-header"
      data-neoverse-glass-edge-stroke
    >
      <div class="site-header__brand">
        <SiteLogo />
        <UiBadge size="sm" variant="info" class="site-brand-tag">
          {{ t("brand.beta") }}
        </UiBadge>
      </div>

      <UiPopover
        v-if="compactHeader"
        v-model:open="mobileMenuOpen"
        class="site-menu"
        placement="bottom-end"
        :aria-label="t('nav.menu')"
        trigger-variant="ghost"
      >
        <template #trigger>
          <span class="site-menu-trigger" data-xca-theme-anchor>
            <SiteIcon :name="mobileMenuOpen ? 'close' : 'menu'" class="site-menu-icon" />
            <span class="site-menu-label">{{ t("nav.menu") }}</span>
          </span>
        </template>
        <div class="site-menu-content">
          <SiteHeaderPreferences class="site-menu-preferences" labelled />
        </div>
      </UiPopover>
      <SiteHeaderPreferences v-else />
    </UiSurface>
    <!-- The mobile Dock stays outside the glass containing block from the first paint.
         移动端 Dock 从首帧起就留在玻璃定位容器之外。 -->
    <Teleport to="#xca-header-surface" :disabled="!mounted || docked">
      <SiteHeaderNavigation
        :account="authenticated"
        :docked="docked"
        :keyboard-open="keyboardOpen"
        @navigate="mobileMenuOpen = false"
      />
    </Teleport>
  </div>
</template>
