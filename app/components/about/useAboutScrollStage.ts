import {
  motionDistances,
  resolveMotionDistance,
  resolveMotionEasing,
  viewTransitionAttribute,
} from "@neoverse-ui/motion";
import { type Ref, ref, watch } from "vue";
import {
  type ChapterMetrics,
  type ChapterMotionFrame,
  evaluateChapterMotion,
  resolveActiveChapterIndex,
  resolveParallaxScale,
  type ScrollMotionConfig,
  snapParallaxOffset,
} from "./about-scroll-math";

type FrameValue = Exclude<keyof ChapterMotionFrame, "phase">;
type PlaneProperty = readonly [FrameValue, string, string, number];

interface BoundPlane {
  element: HTMLElement;
  properties: readonly PlaneProperty[];
  values: string[];
  bottom: number;
  initialOpacity?: number;
}

interface BoundChapter {
  anchor: HTMLElement;
  banner: HTMLElement | null;
  planes: BoundPlane[];
  metrics: ChapterMetrics;
  phase?: ChapterMotionFrame["phase"];
  plateau: number;
}

const stageProperties: readonly PlaneProperty[] = [
  ["stageOpacity", "--about-layer-opacity", "", 3],
  ["stageY", "--about-layer-y", "px", 1],
  ["stageScale", "--about-layer-scale", "", 4],
];
const foregroundProperties: readonly PlaneProperty[] = [
  ["foregroundOpacity", "--about-layer-opacity", "", 3],
  ["foregroundY", "--about-layer-y", "px", 1],
  ["foregroundScale", "--about-layer-scale", "", 4],
];
const numeralProperties = foregroundProperties.slice(0, 2);
const markProperties: readonly PlaneProperty[] = [
  ["foregroundOpacity", "--about-layer-opacity", "", 3],
  ["objectY", "--about-layer-y", "px", 1],
  ["objectTurn", "--about-layer-turn", "deg", 2],
];

const planeSelector = "[data-about-depth]";

function bindPlanes(root: HTMLElement) {
  return Array.from(root.querySelectorAll<HTMLElement>(planeSelector), (element): BoundPlane => {
    const depth = element.dataset.aboutDepth;
    const properties =
      depth === "stage"
        ? stageProperties
        : depth === "foreground"
          ? foregroundProperties
          : element.classList.contains("about-values__mark")
            ? markProperties
            : numeralProperties;
    return { element, properties, values: [], bottom: Infinity };
  });
}

function formatPlaneValue(raw: number, unit: string, digits: number, dpr: number): string {
  const numeric = unit === "px" ? snapParallaxOffset(raw, dpr) : Math.abs(raw) < 0.0005 ? 0 : raw;
  return `${Number(numeric.toFixed(unit === "px" ? 4 : digits))}${unit}`;
}

function applyPlane(plane: BoundPlane, frame: ChapterMotionFrame, blend: number, dpr: number) {
  const { element, properties, values, initialOpacity } = plane;
  let index = 0;
  for (const [key, property, unit, digits] of properties) {
    let raw = frame[key];
    if (blend < 1) {
      const rest = property === "--about-layer-scale" ? 1 : 0;
      const initial = property === "--about-layer-opacity" ? (initialOpacity ?? raw) : rest;
      raw = initial + (raw - initial) * blend;
    }
    const value = formatPlaneValue(raw, unit, digits, dpr);
    // Opacity comes first so a fully transparent plane can defer its other writes until reveal.
    // 先处理不透明度，持续全透明的绘制层等到显现时再更新其余属性。
    if (property === "--about-layer-opacity" && value === "0" && values[index] === "0") return;
    if (values[index] !== value) {
      values[index] = value;
      element.style.setProperty(property, value);
    }
    index += 1;
  }
}

function readChapterMetrics(chapter: BoundChapter, scrollY: number): ChapterMetrics {
  const anchor = chapter.anchor.getBoundingClientRect();
  const top = chapter.banner?.getBoundingClientRect().top ?? anchor.top;
  for (const plane of chapter.planes) {
    const { offsetParent, offsetTop, offsetHeight } = plane.element;
    plane.bottom = offsetParent
      ? offsetParent.getBoundingClientRect().top + scrollY + offsetTop + offsetHeight
      : Infinity;
  }
  const height = Math.max(1, anchor.bottom - top);
  return { top: top + scrollY, height, role: chapter.metrics.role };
}

function discoverChapters(container: HTMLElement): BoundChapter[] {
  const anchors = [...container.querySelectorAll<HTMLElement>("[data-about-chapter]")];
  const banner = container.querySelector<HTMLElement>(".about-hero-banner-stage");
  return anchors.map((anchor, index) => ({
    planes: [...bindPlanes(anchor), ...(index === 0 && banner ? bindPlanes(banner) : [])],
    plateau: 0,
    anchor,
    banner: index === 0 ? banner : null,
    metrics: {
      top: 0,
      height: 1,
      role: index === 0 ? "first" : index === anchors.length - 1 ? "last" : "middle",
    },
  }));
}

function sameChapterNodes(previous: readonly BoundChapter[], next: readonly BoundChapter[]) {
  return (
    previous.length === next.length &&
    previous.every((chapter, index) => {
      const candidate = next[index];
      return (
        chapter.anchor === candidate?.anchor &&
        chapter.banner === candidate.banner &&
        chapter.planes.length === candidate.planes.length &&
        chapter.planes.every(({ element }, plane) => element === candidate.planes[plane]?.element)
      );
    })
  );
}

function readMotionTokens(container: HTMLElement) {
  return {
    midDistance: resolveMotionDistance(motionDistances.mid, container),
    farDistance: resolveMotionDistance(motionDistances.far, container),
    easing: resolveMotionEasing("--neoverse-motion-easing-symmetric", container),
  };
}

function observeTransitionFinish(onFinish: () => void): (() => void) | undefined {
  const root = document.documentElement;
  if (!root.hasAttribute(viewTransitionAttribute) || typeof MutationObserver === "undefined") {
    return undefined;
  }
  const observer = new MutationObserver(() => {
    if (root.hasAttribute(viewTransitionAttribute)) return;
    observer.disconnect();
    onFinish();
  });
  observer.observe(root, { attributes: true, attributeFilter: [viewTransitionAttribute] });
  return () => observer.disconnect();
}

function settledPlateau({ top, height, role }: ChapterMetrics, config: ScrollMotionConfig) {
  const { viewportHeight, scrollY, maxScrollY } = config;
  // These ranges clamp all chapter ramps and parallax.
  // 这些范围内的章节渐变与视差都已达到终值。
  if (scrollY < Math.min(top, maxScrollY) - 1.5 * viewportHeight) return -1;
  if (role !== "last" && scrollY > top + height + 0.5 * viewportHeight) return 1;
  return 0;
}

function sameChapterMetrics(
  previous: readonly ChapterMetrics[],
  next: readonly ChapterMetrics[],
): boolean {
  return (
    previous.length === next.length &&
    previous.every((metric, index) => {
      const candidate = next[index];
      return (
        candidate !== undefined &&
        metric.role === candidate.role &&
        Math.abs(metric.top - candidate.top) < 0.5 &&
        Math.abs(metric.height - candidate.height) < 0.5
      );
    })
  );
}

type MutableScrollMotionConfig = {
  -readonly [K in keyof ScrollMotionConfig]: ScrollMotionConfig[K];
};

function syncStickyRailInset(
  container: HTMLElement,
  rail: HTMLElement,
  firstAnchor: HTMLElement | undefined,
): number {
  if (getComputedStyle(rail).position !== "sticky") return 0;
  const height = `${rail.offsetHeight}px`;
  if (container.style.getPropertyValue("--about-rail-height") !== height) {
    container.style.setProperty("--about-rail-height", height);
  }
  if (!firstAnchor) return 0;
  const offset = Number.parseFloat(getComputedStyle(firstAnchor).scrollMarginBlockStart);
  return Math.min(window.innerHeight, Math.ceil(offset) + 1);
}

function measureStageChapters(
  chapters: readonly BoundChapter[],
  previousMetrics: readonly ChapterMetrics[],
  anchorInset: number,
  config: MutableScrollMotionConfig,
): ChapterMetrics[] | undefined {
  if (!chapters.length) return undefined;
  const scrollY = window.scrollY;
  const viewportHeight = window.innerHeight;
  const maxScrollY = Math.max(0, document.documentElement.scrollHeight - viewportHeight);
  const parallaxScale = resolveParallaxScale(window.innerWidth);
  const nextMetrics = chapters.map((chapter) => readChapterMetrics(chapter, scrollY));
  if (
    viewportHeight === config.viewportHeight &&
    anchorInset === config.anchorInset &&
    maxScrollY === config.maxScrollY &&
    parallaxScale === config.parallaxScale &&
    sameChapterMetrics(previousMetrics, nextMetrics)
  ) {
    return undefined;
  }
  config.viewportHeight = viewportHeight;
  config.anchorInset = anchorInset;
  config.maxScrollY = maxScrollY;
  config.parallaxScale = parallaxScale;
  return chapters.map((chapter, index) => {
    chapter.plateau = 0;
    chapter.metrics = nextMetrics[index] ?? chapter.metrics;
    return chapter.metrics;
  });
}

function observeStageResize(
  observer: ResizeObserver,
  container: HTMLElement,
  rail: HTMLElement,
  chapters: readonly BoundChapter[],
) {
  observer.disconnect();
  observer.observe(container);
  observer.observe(rail, { box: "border-box" });
  for (const { anchor, banner } of chapters) {
    observer.observe(anchor);
    if (banner) observer.observe(banner);
  }
}

function observeChapterPlanes(container: HTMLElement, syncChapters: () => void) {
  const selector = `[data-about-chapter], .about-hero-banner-stage, ${planeSelector}`;
  const includesChapter = (nodes: NodeList) => {
    for (const node of nodes) {
      if (node instanceof Element && (node.matches(selector) || node.querySelector(selector))) {
        return true;
      }
    }
    return false;
  };
  const observer = new MutationObserver((records) => {
    if (
      records.some(
        ({ addedNodes, removedNodes }) =>
          includesChapter(addedNodes) || includesChapter(removedNodes),
      )
    ) {
      syncChapters();
    }
  });
  observer.observe(container, { childList: true, subtree: true });
  return observer;
}

function paintStageChapters(
  chapters: readonly BoundChapter[],
  config: MutableScrollMotionConfig,
  reduced: boolean,
  blend: number,
): void {
  // Keep room for parallax, the rotating mark and glass shadows above the viewport.
  // 视口上方为视差、标志牌旋转和玻璃阴影预留空间。
  const skipAbove = config.scrollY - (4 * config.farDistance + config.midDistance);
  const dpr = window.devicePixelRatio;
  for (const chapter of chapters) {
    const plateau = !reduced && blend === 1 ? settledPlateau(chapter.metrics, config) : 0;
    if (plateau !== 0 && plateau === chapter.plateau) continue;
    chapter.plateau = plateau;
    const frame = reduced ? undefined : evaluateChapterMotion(chapter.metrics, config);
    const phase = frame?.phase ?? "active";
    if (chapter.phase !== phase) {
      chapter.phase = phase;
      chapter.anchor.dataset.aboutPhase = phase;
    }
    if (!frame) continue;
    for (const plane of chapter.planes) {
      if (plane.values.length && plane.bottom < skipAbove) continue;
      applyPlane(plane, frame, blend, dpr);
    }
  }
}

function createStagePaint(
  config: MutableScrollMotionConfig,
  hydrating: boolean,
  getChapters: () => readonly BoundChapter[],
) {
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
  const navigation = hydrating ? performance.getEntriesByType("navigation")[0] : undefined;
  const restoring =
    navigation instanceof PerformanceNavigationTiming &&
    (navigation.type === "reload" || navigation.type === "back_forward");
  let waitingForRestore =
    restoring && !reduced.matches && CSS.supports("animation-timeline: view()");
  let origin: number | undefined;
  let frame = 0;

  const paint = () => {
    if (waitingForRestore && !reduced.matches) return;
    const blend =
      origin === undefined
        ? 1
        : Math.min(
            1,
            Math.abs(config.scrollY - origin) / (config.farDistance + config.midDistance),
          );
    if (blend === 1 || reduced.matches) origin = undefined;
    paintStageChapters(getChapters(), config, reduced.matches, blend);
  };

  const settle = () => {
    // Sample the restored CSS frame before replacing it with the live scroll stage.
    // 先读取恢复后的 CSS 绘制帧，再交给实时滚动阶段。
    frame = requestAnimationFrame(() => {
      frame = requestAnimationFrame(() => {
        waitingForRestore = false;
        config.scrollY = window.scrollY;
        if (config.scrollY > 0 && !reduced.matches) {
          origin = config.scrollY;
          for (const chapter of getChapters()) {
            for (const plane of chapter.planes) {
              plane.initialOpacity = Number(
                getComputedStyle(plane.element).getPropertyValue("--about-layer-opacity"),
              );
            }
          }
        }
        paint();
      });
    });
  };

  if (waitingForRestore) {
    if (document.readyState === "complete") settle();
    else window.addEventListener("load", settle, { once: true });
  }
  reduced.addEventListener("change", paint);
  return {
    paint,
    dispose() {
      cancelAnimationFrame(frame);
      window.removeEventListener("load", settle);
      reduced.removeEventListener("change", paint);
    },
  };
}

function mountScrollStage(
  container: HTMLElement,
  rail: HTMLElement,
  hydrating: boolean,
  onActiveChange: (index: number) => void,
) {
  let chapters: BoundChapter[] = [];
  let chapterMetrics: ChapterMetrics[] = [];
  let frameId = 0;
  let sourceY = 0;
  const config = {
    ...readMotionTokens(container),
    scrollY: 0,
    maxScrollY: 0,
    viewportHeight: 0,
    anchorInset: 0,
    parallaxScale: 1,
  };
  const stage = createStagePaint(config, hydrating, () => chapters);

  const paint = () => {
    if (!chapters.length) return;
    // The incoming snapshot starts at the top while the router still holds the previous offset.
    // 进入快照从页顶开始绘制，此时路由可能仍保留来源页的滚动位置。
    const y = window.scrollY;
    if (sourceY && sourceY !== y) sourceY = 0;
    config.scrollY = sourceY ? 0 : y;
    stage.paint();
    onActiveChange(
      resolveActiveChapterIndex(
        chapterMetrics,
        config.scrollY,
        config.viewportHeight,
        config.maxScrollY,
        config.anchorInset,
      ),
    );
  };
  const measureAndPaint = () => {
    const anchorInset = syncStickyRailInset(container, rail, chapters[0]?.anchor);
    const next = measureStageChapters(chapters, chapterMetrics, anchorInset, config);
    if (next) chapterMetrics = next;
    paint();
  };
  const scheduleMeasure = () => {
    if (frameId !== 0) return;
    frameId = window.requestAnimationFrame(() => {
      frameId = 0;
      // Include scrolls received while this measurement was pending.
      // 测量完成后同步处理等待期间的滚动。
      measureAndPaint();
    });
  };
  // Apply parallax in the scroll event so the surface and its local rim move in the same frame.
  // 在滚动事件中更新视差，使表面和本地玻璃边缘在同一帧移动。
  const handleScroll = () => {
    if (frameId === 0) paint();
  };
  const handleResize = () => {
    Object.assign(config, readMotionTokens(container));
    scheduleMeasure();
  };
  const resizeObserver = new ResizeObserver(scheduleMeasure);
  const syncChapters = () => {
    const discovered = discoverChapters(container);
    if (sameChapterNodes(chapters, discovered)) return;
    // Paint the replacement stage before its first frame, not a frame after the skeleton leaves.
    // 骨架被替换时立即绘制正文章节的首帧，不等到下一帧。
    const replacesChapter = chapters.some(({ anchor }) => !container.contains(anchor));
    chapters = discovered;
    observeStageResize(resizeObserver, container, rail, chapters);
    if (replacesChapter || chapterMetrics.length === 0) {
      if (frameId !== 0) window.cancelAnimationFrame(frameId);
      frameId = 0;
      measureAndPaint();
    } else scheduleMeasure();
  };

  window.addEventListener("scroll", handleScroll, { passive: true });
  window.addEventListener("resize", handleResize, { passive: true });
  const chapterObserver = observeChapterPlanes(container, syncChapters);
  const stopTransitionWatch = observeTransitionFinish(() => {
    sourceY = 0;
    scheduleMeasure();
  });
  if (stopTransitionWatch && !hydrating) sourceY = window.scrollY;
  syncChapters();

  return () => {
    if (frameId !== 0) window.cancelAnimationFrame(frameId);
    window.removeEventListener("scroll", handleScroll);
    window.removeEventListener("resize", handleResize);
    stage.dispose();
    resizeObserver.disconnect();
    container.style.removeProperty("--about-rail-height");
    chapterObserver.disconnect();
    stopTransitionWatch?.();
  };
}

// One coalesced paint loop tracks async MDC chapters and keeps the TOC rail synced on scroll.
// 统一合并帧循环追踪异步挂载的 MDC 章节，并在滚动时同步右侧目录与各章景深状态。
export function useAboutScrollStage(
  root: Ref<HTMLElement | undefined>,
  outline: Ref<HTMLElement | undefined>,
) {
  const hydrating = useNuxtApp().isHydrating === true;
  const activeIndex = ref(0);
  watch(
    [root, outline],
    ([container, rail], _, onCleanup) => {
      if (!container || !rail) return;
      const stop = mountScrollStage(container, rail, hydrating, (index) => {
        activeIndex.value = index;
      });
      onCleanup(stop);
    },
    { flush: "post", immediate: true },
  );
  return { activeIndex };
}
