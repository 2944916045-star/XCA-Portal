<script setup lang="ts">
import { attachLayoutSizeMotion, viewTransitionAttribute } from "@neoverse-ui/motion";
import {
  type TableOfContentsItem,
  UiCard,
  UiImagePreview,
  UiNotice,
  UiSkeleton,
  UiTableOfContents,
} from "@neoverse-ui/vue";
import {
  type Component,
  computed,
  defineComponent,
  h,
  onBeforeUnmount,
  reactive,
  ref,
  shallowRef,
  watch,
} from "vue";
import type { AboutDocument } from "#shared/types/portal-documents";
import "~/assets/css/about.css";
import "~/assets/css/about-responsive.css";
import SiteActionLink from "~/features/about/components/SiteActionLink.vue";
import { ContextMenuHost, type RegionRef, useAboutMenu } from "~/features/context-menu";
import AboutBackdrop from "./AboutBackdrop.vue";
import AboutChapter from "./AboutChapter.global.vue";
import AboutSectionSkeleton from "./AboutSectionSkeleton.vue";
import { useAboutScrollStage } from "./useAboutScrollStage";

// Wrap MDC components with an explicit render hook so they mount synchronously.
// 为 MDC 组件提供显式 render 包装，使章节与按钮同步挂载。
function asSyncContentComponent(component: Component) {
  return defineComponent({
    inheritAttrs: false,
    render() {
      return h(component, this.$attrs, this.$slots);
    },
  });
}

const contentComponents = {
  "about-chapter": asSyncContentComponent(AboutChapter),
  "site-action-link": asSyncContentComponent(SiteActionLink),
};

const chapterOrder = [
  { id: "about-hero", key: "about.rail.hero" },
  { id: "about-values", key: "about.rail.values" },
  { id: "about-topics", key: "about.rail.topics" },
  { id: "about-participate", key: "about.rail.participate" },
] as const;

const props = withDefaults(
  defineProps<{ page: AboutDocument | null; pending?: boolean; errorText?: string }>(),
  { pending: false, errorText: "" },
);
const { t } = useSiteLocale();
const nuxtApp = useNuxtApp();
// Client navigations without a View Transition play the staged entrance; SSR reloads stay settled.
// 无视图过渡快照覆盖的客户端导航播放分层入场，服务端首屏与刷新保持落定态。
const clientEntry =
  import.meta.client &&
  !nuxtApp.isHydrating &&
  !document.documentElement.hasAttribute(viewTransitionAttribute);
const loading = computed(() => props.pending || !props.page);
// Keep the mounted skeleton alive across MDCRenderer's async setup on cold client navigation.
// 冷加载客户端跳转在 MDCRenderer 异步 setup 期间继续保留骨架，避免章节塌陷导致页脚上跳。
const enteredWithSkeleton = loading.value;
const contentReady = ref(!enteredWithSkeleton);
const busy = computed(() => loading.value || !contentReady.value);
function handleContentResolve() {
  if (!loading.value) contentReady.value = true;
}
const pageRoot = ref<HTMLElement>();
const rail = ref<HTMLElement>();
const menu = useAboutMenu(
  () => props.page?.title,
  () => pageRoot.value ?? null,
);
// One element feeds both the menu listeners and the selection lookup.
// 同一个元素同时提供菜单监听与选区查询。
const bindAboutRoot: RegionRef = (element) => {
  pageRoot.value = element instanceof HTMLElement ? element : undefined;
  menu.regionRef(element);
};
const banner = ref<HTMLElement>();
const contentLayer = ref<HTMLElement>();
const loadedBanners = reactive(new Set<string>());
const settledBanners = reactive(new Set<string>());
const bannerTimers = new Map<string, ReturnType<typeof setTimeout>>();
const previewOpen = ref(false);
const previewOrigin = shallowRef<HTMLImageElement | null>(null);
const previewSource = ref("");
const previewAlt = ref("");

const { activeIndex } = useAboutScrollStage(contentLayer, rail);

const tocItems = computed<readonly TableOfContentsItem[]>(() =>
  chapterOrder.map((item) => ({
    id: item.id,
    label: t(item.key),
    level: 1,
  })),
);

const activeChapterId = computed(() => chapterOrder[activeIndex.value]?.id ?? chapterOrder[0].id);

let stopControlMotion: (() => void) | undefined;
let chapterMotionObserver: MutationObserver | undefined;

function clearControlMotion() {
  chapterMotionObserver?.disconnect();
  chapterMotionObserver = undefined;
  stopControlMotion?.();
  stopControlMotion = undefined;
}

watch(
  [pageRoot, contentLayer, busy],
  ([root, layer, isBusy]) => {
    clearControlMotion();
    if (!root || !layer || isBusy) return;
    // Reuse Neoverse-UI's default size-motion opt-ins so cards, steps, tags and actions glide together.
    // 复用 Neoverse-UI 默认尺寸动效标记，使卡片、步骤流、标签与操作按钮一起平滑伸缩。
    let attachedChapters = 0;
    const syncMotion = () => {
      const count = layer.querySelectorAll("[data-about-chapter]").length;
      if (stopControlMotion && count === attachedChapters) return;
      attachedChapters = count;
      stopControlMotion?.();
      stopControlMotion = attachLayoutSizeMotion(root, {
        attributes: ["data-about-locale"],
        rootAttributesOnly: true,
      });
      if (count >= chapterOrder.length) {
        chapterMotionObserver?.disconnect();
        chapterMotionObserver = undefined;
      }
    };
    syncMotion();
    if (attachedChapters < chapterOrder.length && typeof MutationObserver !== "undefined") {
      // Async MDC chapters mount after client navigation; re-attach once all chapters are present.
      // 客户端导航后异步 MDC 章节延后挂载，待全部章节就位后重新绑定尺寸观察。
      chapterMotionObserver = new MutationObserver(syncMotion);
      chapterMotionObserver.observe(layer, { childList: true, subtree: true });
    }
  },
  { flush: "post", immediate: true },
);

watch(
  () => props.page,
  () => {
    previewOpen.value = false;
  },
);

// Pause inert Light Glass backdrop sampling while the preview scrim is open to avoid stale Chromium tiles.
// 预览遮罩打开期间标记根节点，使浅色极光玻璃背景暂停模糊采样，避免 Chromium 残留割裂图块。
watch(previewOpen, (open) => {
  if (!import.meta.client) return;
  document.documentElement.toggleAttribute("data-about-preview-open", open);
});

onBeforeUnmount(() => {
  clearControlMotion();
  for (const timer of bannerTimers.values()) clearTimeout(timer);
  bannerTimers.clear();
  if (import.meta.client) document.documentElement.removeAttribute("data-about-preview-open");
});

// The visible theme variant supplies the preview source so the dialog never opens the hidden theme.
// 当前主题的可见图提供预览源，对话框不会展示另一套主题的横幅。
function openBannerPreview(event: MouseEvent) {
  const images = (event.currentTarget as HTMLElement).querySelectorAll<HTMLImageElement>("img");
  const image = [...images].find((candidate) => candidate.getClientRects().length > 0);
  if (!image) return;
  previewOrigin.value = image;
  previewSource.value = image.currentSrc || image.src;
  previewAlt.value = image.alt;
  previewOpen.value = true;
}

function prefersReducedMotion() {
  return (
    typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}

function finishBannerSkeleton(source: string) {
  const timer = bannerTimers.get(source);
  if (timer !== undefined) {
    clearTimeout(timer);
    bannerTimers.delete(source);
  }
  settledBanners.add(source);
}

function markBannerLoaded(image: HTMLImageElement, instant: boolean) {
  const source = image.getAttribute("src");
  if (!source) return;
  loadedBanners.add(source);
  if (instant || prefersReducedMotion()) {
    finishBannerSkeleton(source);
    return;
  }
  if (settledBanners.has(source) || bannerTimers.has(source)) return;
  // Unmount the underlying skeleton even if a backgrounded tab skips animationend.
  // 即使标签页切到后台未触发 animationend，兜底定时仍会移除横幅骨架。
  bannerTimers.set(
    source,
    setTimeout(() => finishBannerSkeleton(source), 360),
  );
}

function handleBannerLoad(event: Event) {
  if (event.currentTarget instanceof HTMLImageElement) markBannerLoaded(event.currentTarget, false);
}

function handleBannerError(event: Event) {
  const source =
    event.currentTarget instanceof HTMLImageElement
      ? event.currentTarget.getAttribute("src")
      : null;
  if (source) finishBannerSkeleton(source);
}

function handleBannerAnimationEnd(event: Event) {
  const source =
    event.currentTarget instanceof HTMLImageElement
      ? event.currentTarget.getAttribute("src")
      : null;
  if (source && loadedBanners.has(source)) finishBannerSkeleton(source);
}

// Cached images may finish before hydration or mount after lazy content resolves.
// 缓存图片可能在水合前完成，也可能随懒加载正文挂载。
watch(
  banner,
  (element) => {
    for (const image of element?.querySelectorAll("img") ?? []) {
      if (image.complete) markBannerLoaded(image, true);
    }
  },
  { flush: "post" },
);
</script>

<template>
  <div v-if="errorText" class="about-page page-container">
    <UiNotice as="div" variant="danger" role="alert">
      <p>{{ errorText }}</p>
    </UiNotice>
  </div>
  <div
    v-else
    :ref="bindAboutRoot"
    class="about-page page-container"
    :data-about-locale="page?.locale"
    :data-about-enter="clientEntry || undefined"
    :data-about-from-skeleton="enteredWithSkeleton || undefined"
    data-neoverse-glass-occlusion="surfaces"
  >
    <AboutBackdrop />
    <ContextMenuHost :menu="menu" />
    <aside ref="rail" class="about-rail">
      <UiCard
        as="div"
        surface="auto"
        class="about-rail__panel"
        :aria-hidden="busy || undefined"
        :inert="busy || undefined"
      >
        <UiTableOfContents
          v-if="page && !busy"
          :items="tocItems"
          :active-id="activeChapterId"
          :ariaLabel="t('about.rail.label')"
          appearance="rail"
        />
        <div v-else class="about-rail__skeleton">
          <UiSkeleton
            v-for="item in chapterOrder"
            :key="item.id"
            variant="text"
            class="about-rail__skeleton-item"
          />
        </div>
      </UiCard>
    </aside>
    <article class="about-card" :aria-label="page?.title ?? t('about.loading')" :aria-busy="busy">
      <div class="about-card__stage">
        <div ref="contentLayer" class="about-card__layer">
          <div class="about-hero-banner-stage">
            <UiCard
              as="div"
              surface="auto"
              class="about-card__banner"
              data-about-depth="foreground"
            >
              <div v-if="page && !busy" ref="banner" class="about-card__banner-media">
                <button
                  type="button"
                  class="about-card__banner-trigger"
                  :title="t('about.bannerPreview')"
                  :aria-label="page.banner.alt"
                  @click="openBannerPreview"
                >
                  <img
                    class="about-card__banner-light"
                    :data-ready="loadedBanners.has(page.banner.light) || undefined"
                    :data-instant="settledBanners.has(page.banner.light) || undefined"
                    :src="page.banner.light"
                    :alt="page.banner.alt"
                    :width="page.banner.width"
                    :height="page.banner.height"
                    loading="lazy"
                    decoding="async"
                    @load="handleBannerLoad"
                    @error="handleBannerError"
                    @animationend="handleBannerAnimationEnd"
                  >
                  <img
                    class="about-card__banner-dark"
                    :data-ready="loadedBanners.has(page.banner.dark) || undefined"
                    :data-instant="settledBanners.has(page.banner.dark) || undefined"
                    :src="page.banner.dark"
                    :alt="page.banner.alt"
                    :width="page.banner.width"
                    :height="page.banner.height"
                    loading="lazy"
                    decoding="async"
                    @load="handleBannerLoad"
                    @error="handleBannerError"
                    @animationend="handleBannerAnimationEnd"
                  >
                </button>
                <UiSkeleton
                  v-if="!settledBanners.has(page.banner.light)"
                  variant="rect"
                  class="about-card__banner-skeleton about-card__banner-skeleton--light"
                  radius="calc(var(--neoverse-radius-panel) - var(--neoverse-space-2))"
                />
                <UiSkeleton
                  v-if="!settledBanners.has(page.banner.dark)"
                  variant="rect"
                  class="about-card__banner-skeleton about-card__banner-skeleton--dark"
                  radius="calc(var(--neoverse-radius-panel) - var(--neoverse-space-2))"
                />
              </div>
              <UiSkeleton
                v-else
                variant="rect"
                class="about-card__banner-skeleton"
                radius="calc(var(--neoverse-radius-panel) - var(--neoverse-space-2))"
              />
            </UiCard>
          </div>
          <Suspense v-if="enteredWithSkeleton" @resolve="handleContentResolve">
            <MDCRenderer
              v-if="page && !loading"
              :body="page.body"
              :data="page"
              :prose="false"
              :components="contentComponents"
              class="about-card__content"
            />
            <AboutSectionSkeleton v-else />
            <template #fallback>
              <AboutSectionSkeleton />
            </template>
          </Suspense>
          <MDCRenderer
            v-else-if="page && !loading"
            :body="page.body"
            :data="page"
            :prose="false"
            :components="contentComponents"
            class="about-card__content"
          />
          <AboutSectionSkeleton v-else />
        </div>
      </div>
    </article>
    <!-- A native modal excludes the page from hit testing; register its full-viewport occlusion.
         原生模态框会让背景页面退出命中检测，因此显式登记全屏遮挡。 -->
    <UiImagePreview
      v-if="previewSource"
      v-model:open="previewOpen"
      class="about-banner-preview"
      :src="previewSource"
      :origin="previewOrigin"
      :alt="previewAlt"
      data-neoverse-glass-occluder="topmost"
      :close-label="t('about.previewClose')"
      :zoom-in-label="t('about.previewZoomIn')"
      :zoom-out-label="t('about.previewZoomOut')"
      :reset-label="t('about.previewReset')"
    />
  </div>
</template>

<style scoped>
@media (prefers-reduced-motion: no-preference) {
  .about-rail__panel :deep(.ui-navigation-selection) {
    --neoverse-motion-spatial-duration: var(--neoverse-motion-state-duration);
    --neoverse-motion-spatial-easing: var(--neoverse-motion-easing-spring-soft);
  }
}

/* The modal outlives the open model while the image returns to its measured thumbnail position.
   预览状态关闭后，图片仍在返回测得的缩略图位置，直到模态框退出才恢复页面滚动。 */
:global(:root:has(.about-banner-preview:modal)) {
  overflow: hidden;
}

/* Chromium can leave stale blurred strips across Light Aurora Glass planes under a translucent
   modal scrim. Stop sampling the inert header, rail and chapters while the preview stays open;
   the top-layer preview dialog keeps its own toolbar blur.
   浅色极光玻璃在半透明模态遮罩下同时采样多个背景模糊平面时，Chromium 可能残留割裂条带；
   预览打开期间暂停静态顶栏、目录与章节的模糊采样，顶层预览工具栏仍保留自身模糊。 */
:global(
  :root[data-about-preview-open]:where(
      :not([data-neoverse-material]),
      [data-neoverse-material="glass"]
    )[data-theme="light"]
    :is(.site-header, .site-header *, .about-rail, .about-rail *, .about-card, .about-card *)
),
:global(
  :root[data-about-preview-open]:where(
      :not([data-neoverse-material]),
      [data-neoverse-material="glass"]
    )[data-theme="light"]
    :is(
      .site-header,
      .site-header *,
      .about-rail,
      .about-rail *,
      .about-card,
      .about-card *
    )::before
),
:global(
  :root[data-about-preview-open]:where(
      :not([data-neoverse-material]),
      [data-neoverse-material="glass"]
    )[data-theme="light"]
    :is(.site-header, .site-header *, .about-rail, .about-rail *, .about-card, .about-card *)::after
) {
  -webkit-backdrop-filter: none;
  backdrop-filter: none;
}

@media (prefers-color-scheme: light) {
  :global(
    :root[data-about-preview-open]:where(
        :not([data-neoverse-material]),
        [data-neoverse-material="glass"]
      ):not([data-theme="light"], [data-theme="dark"])
      :is(.site-header, .site-header *, .about-rail, .about-rail *, .about-card, .about-card *)
  ),
  :global(
    :root[data-about-preview-open]:where(
        :not([data-neoverse-material]),
        [data-neoverse-material="glass"]
      ):not([data-theme="light"], [data-theme="dark"])
      :is(
        .site-header,
        .site-header *,
        .about-rail,
        .about-rail *,
        .about-card,
        .about-card *
      )::before
  ),
  :global(
    :root[data-about-preview-open]:where(
        :not([data-neoverse-material]),
        [data-neoverse-material="glass"]
      ):not([data-theme="light"], [data-theme="dark"])
      :is(
        .site-header,
        .site-header *,
        .about-rail,
        .about-rail *,
        .about-card,
        .about-card *
      )::after
  ) {
    -webkit-backdrop-filter: none;
    backdrop-filter: none;
  }
}
</style>
