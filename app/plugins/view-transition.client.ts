import type { GlassRenderer } from "@neoverse-ui/glass-runtime";
import { viewTransitionAttribute } from "@neoverse-ui/motion";
import type { RouteLocationNormalized } from "vue-router";
import { SITE } from "~/config/site";

// A reversal inside the spatial transition's lifetime would replay the page just left as the
// incoming snapshot; the short post-settle window covers a tap that lands after the fade ends.
// 在空间过渡时长内反向导航会把刚离开的页面当作进入快照重放；落定后（快照结束起算）的短窗口
// 覆盖淡出刚结束时的点击。
const QUICK_REVERSAL_WINDOW_MS = 1000;
const PAGE_SELECTOR = ".site-main";
const CAPTURE_ATTRIBUTE = "data-xca-route-capture";
const GLASS_PAUSE_ATTRIBUTE = "data-xca-route-glass-pause";
const HEADER_RESIZE_TARGETS =
  ".site-header__brand, .site-navigation [data-neoverse-size-motion], .site-preference-group:first-child [data-neoverse-size-motion]";
type ActiveRouteCapture = {
  transition: ViewTransition;
  navigation: RouteLocationNormalized | undefined;
};
let glassPauses = 0;

// Chrome can resample the live header glass as white while it captures the incoming route
// snapshot; an in-flight language width animation keeps the glass repainting and makes that
// frame likely. Pause only the backdrop sampling before that capture, then restore the live
// sample once the snapshot is painted. The shared fallback keeps the plane opaque meanwhile.
// Chrome 在截取进入路由快照时可能把实时页头玻璃重新采样为一帧白色；语言宽度动画进行中会持续
// 重绘玻璃，使这一帧更容易出现。只在该次截取开始前暂停背景采样，快照绘制完成后恢复实时采样；
// 暂停期间使用共享回退底面保持不透明。
function headerIsResizing(): boolean {
  return [...document.querySelectorAll<HTMLElement>(HEADER_RESIZE_TARGETS)].some((element) =>
    element
      .getAnimations()
      .some(
        (animation) =>
          typeof KeyframeEffect !== "undefined" &&
          animation.effect instanceof KeyframeEffect &&
          animation.effect.getKeyframes().some((frame) => "width" in frame),
      ),
  );
}

function pauseHeaderGlass(force = false): (() => void) | undefined {
  // The width animation may finish before the incoming capture; the resize it started is
  // still the trigger, so the caller decides whether the capture needs the opaque plane.
  // 宽度动画可能在进入截取前结束，但触发它的是同一次尺寸变化；由调用方决定该次截取
  // 是否需要不透明底面。
  if (!force && !headerIsResizing()) return undefined;
  const root = document.documentElement;
  glassPauses += 1;
  root.setAttribute(GLASS_PAUSE_ATTRIBUTE, "");
  let released = false;
  return () => {
    if (released) return;
    released = true;
    glassPauses = Math.max(glassPauses - 1, 0);
    if (glassPauses === 0) root.removeAttribute(GLASS_PAUSE_ATTRIBUTE);
  };
}

// Keep the opaque fallback through the frame that paints the incoming snapshot; sampling
// resumes immediately afterwards, and the navigation itself keeps the live glass.
// 暂停需覆盖进入快照绘制的那一帧；随后立即恢复采样，导航过程保持实时玻璃。
function resumeHeaderGlassAfterPaint(resume: () => void): void {
  requestAnimationFrame(() => requestAnimationFrame(resume));
}

function headerMorphAnimations(): Animation[] {
  const header = document.querySelector<HTMLElement>(".site-header");
  if (!header) return [];
  return header
    .getAnimations()
    .filter(
      (animation) =>
        animation instanceof CSSTransition &&
        (animation.transitionProperty === "width" || animation.transitionProperty === "transform"),
    );
}

// Wait for both the incoming snapshot paint and any floating-header return morph to settle,
// then restore live header glass and its WebGL edge rim without waiting for the full route fade.
// 等待进入快照绘制与悬浮顶栏归位形变都完成后立即恢复实时页头玻璃与 WebGL 边缘，
// 不再拖到整段路由淡出结束。
function waitForHeaderMorph(onSettle: () => void): void {
  const animations = headerMorphAnimations();
  if (animations.length === 0) {
    onSettle();
    return;
  }
  void Promise.all(animations.map((animation) => animation.finished.catch(() => undefined))).then(
    onSettle,
  );
}

function resumeHeaderGlassAfterCapture(
  transition: ViewTransition,
  resume: () => void,
  waitForMorph: boolean,
  onMorphSettled?: () => void,
): void {
  let settled = false;
  const finish = (restoreEdge: boolean) => {
    if (settled) return;
    settled = true;
    resume();
    if (restoreEdge) onMorphSettled?.();
  };
  void transition.ready.then(
    () => {
      resumeHeaderGlassAfterPaint(() => {
        if (waitForMorph) waitForHeaderMorph(() => finish(true));
        else finish(false);
      });
    },
    () => finish(false),
  );
  void transition.finished.then(
    () => finish(false),
    () => finish(false),
  );
}
const SNAPSHOT_PROPERTIES = {
  top: "--xca-route-snapshot-top",
  width: "--xca-route-snapshot-width",
  height: "--xca-route-snapshot-height",
  offset: "--xca-route-snapshot-offset",
} as const;

// The named page is taller than the viewport, so the group's default geometry carries the
// scroll offset and slides both snapshots during the fade. Pin that geometry to the capture
// box and move the incoming snapshot back to its own top; each side then stays still.
// 命名页面高于视口，默认分组几何会携带滚动偏移，使两张快照在淡出期间一起滑动。把分组
// 固定到截取时的盒模型，再把进入快照移回自身顶部，两侧画面便保持静止。
type RouteGlass = Pick<GlassRenderer, "suspend" | "resume"> | undefined;

function keepRouteSnapshotsStill(
  transition: ViewTransition,
  isCurrent: () => boolean,
  onSettle: () => void,
  glass: RouteGlass,
  suspendHeaderGlass: boolean,
): void {
  const root = document.documentElement;
  const page = document.querySelector<HTMLElement>(PAGE_SELECTOR);
  const sourceRect = page?.getBoundingClientRect();
  // Suspend all WebGL edge passes while a floating header morphs back to top so resize ticks
  // do not stall the transition; a stationary header keeps its live edge rim.
  // 悬浮顶栏归位期间暂停整页 WebGL 边缘渲染，避免宽度过渡逐帧重绘卡顿；静止顶栏保留实时边缘。
  if (suspendHeaderGlass) glass?.suspend();
  else glass?.suspend({ exclude: page });
  let syncFrame = 0;
  let listening = false;
  let retired = false;
  const syncOffset = () => {
    syncFrame = 0;
    if (!isCurrent() || !sourceRect) return;
    const target = document.querySelector<HTMLElement>(PAGE_SELECTOR);
    if (!target) return;
    root.style.setProperty(
      SNAPSHOT_PROPERTIES.offset,
      `${target.getBoundingClientRect().top - sourceRect.top}px`,
    );
  };
  const onScroll = () => {
    if (syncFrame === 0) syncFrame = requestAnimationFrame(syncOffset);
  };
  const retire = () => {
    if (retired) return;
    retired = true;
    if (syncFrame !== 0) cancelAnimationFrame(syncFrame);
    syncFrame = 0;
    if (listening) window.removeEventListener("scroll", onScroll);
    listening = false;
    onSettle();
    if (!isCurrent()) return;
    // The snapshot tree can outlive `finished` by a compositor frame. Dropping the pinned
    // geometry or the transition name in that frame snaps the old capture back to the
    // unscrolled page top, so retire the capture only after two settled frames.
    // 快照树可能比 finished 多存活一个合成帧。在该帧移除固定几何或过渡名会把旧快照弹回
    // 未滚动页顶，因此等两个稳定帧后再回收截取。
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        if (!isCurrent()) return;
        root.removeAttribute(viewTransitionAttribute);
        root.removeAttribute(CAPTURE_ATTRIBUTE);
        for (const property of Object.values(SNAPSHOT_PROPERTIES))
          root.style.removeProperty(property);
        glass?.resume();
      });
    });
  };
  if (sourceRect) {
    root.setAttribute(CAPTURE_ATTRIBUTE, "");
    root.style.setProperty(SNAPSHOT_PROPERTIES.top, `${sourceRect.top}px`);
    root.style.setProperty(SNAPSHOT_PROPERTIES.width, `${sourceRect.width}px`);
    root.style.setProperty(SNAPSHOT_PROPERTIES.height, `${sourceRect.height}px`);
    root.style.setProperty(SNAPSHOT_PROPERTIES.offset, "0px");
    // The header settles from its floating to its expanded height after the route commits;
    // follow the live page top so the incoming snapshot never jumps when the capture ends.
    // 路由提交后页头会从悬浮高度回到展开高度；跟随实时页顶，使快照结束时不会突然跳动。
    void transition.ready.then(
      () => {
        if (!isCurrent()) return;
        syncOffset();
        window.addEventListener("scroll", onScroll, { passive: true });
        listening = true;
      },
      () => undefined,
    );
  }
  // A canceled capture can reject ready while its route update never finishes.
  // 已取消的快照可能使 ready 失败，而路由更新始终无法结束。
  void transition.ready.catch(retire);
  void transition.finished.then(retire, retire);
}

function headerIsFloating(): boolean {
  return document.querySelector(".site-header-wrap--floating") !== null;
}

function headerIsMorphing(): boolean {
  return headerMorphAnimations().length > 0;
}

function pauseHeaderForTransition(
  active: ViewTransition | undefined,
  waitForMorph: boolean,
  glass: RouteGlass,
  isCurrent: () => boolean,
): void {
  // Resolve immediately before the incoming snapshot is taken, not after its promise resolves.
  // 在进入快照截取前立即暂停，而不是等其 Promise 解析后才切换。
  const resume = pauseHeaderGlass(true);
  if (!resume) return;
  if (!active) {
    resume();
    return;
  }
  resumeHeaderGlassAfterCapture(active, resume, waitForMorph, () => {
    if (!isCurrent()) return;
    const page = document.querySelector<HTMLElement>(PAGE_SELECTOR);
    if (page) glass?.suspend({ exclude: page });
  });
}

function beginRouteTransition(
  transition: ViewTransition,
  isCurrent: () => boolean,
  origin: string | undefined,
  refreshOrigin: (origin: string) => void,
  onSettle: () => void,
  glass: RouteGlass,
  suspendHeaderGlass: boolean,
): void {
  document.documentElement.setAttribute(viewTransitionAttribute, "");
  watchSettledOrigin(transition, isCurrent, origin, refreshOrigin);
  keepRouteSnapshotsStill(transition, isCurrent, onSettle, glass, suspendHeaderGlass);
}

function watchSettledOrigin(
  transition: ViewTransition,
  isCurrent: () => boolean,
  origin: string | undefined,
  refresh: (origin: string) => void,
): void {
  // The reversal window starts where the fade ends, not at route commit.
  // 反向窗口从淡出结束起算而非路由提交。
  void transition.finished.then(
    () => {
      if (isCurrent() && origin !== undefined) refresh(origin);
    },
    () => undefined,
  );
}

// Keep the mobile shell live on entry to About; a cold fetch can outlive the route capture.
// 移动端切到关于页时保持外壳实时绘制，避免冷加载超出路由截取窗口。
function keepMobileShellLive(from: string, to: string): boolean {
  return (
    from === SITE.routes.home &&
    to === SITE.routes.about &&
    document.querySelector(".site-navigation--dock") !== null
  );
}

function isQuickReversal(last: { from: string; at: number } | undefined, target: string): boolean {
  return (
    last !== undefined &&
    target === last.from &&
    performance.now() - last.at <= QUICK_REVERSAL_WINDOW_MS
  );
}

// Nuxt owns the route choreography; the shared attribute hands the capture the shared spatial
// timing instead of the user agent's own crossfade. Only the newest capture removes it, so an
// interrupted navigation cannot strip the marker from the one still on screen.
// 路由编排由 Nuxt 负责，共享属性让快照采用共享空间节奏而不是浏览器默认交叉淡化。只有最新的
// 快照负责移除标记，被中断的导航不会连带清掉仍在播放的那一次。
export default defineNuxtPlugin((nuxtApp) => {
  let active: ActiveRouteCapture | undefined;
  let currentNavigation: RouteLocationNormalized | undefined;
  let currentOrigin: string | undefined;
  let lastRouteChange: { from: string; at: number } | undefined;
  let captureSequence = 0;
  let captureNeedsGlass = false;
  let captureHeaderMorphing = false;
  const suppressed = new WeakSet<RouteLocationNormalized>();
  const router = useRouter();

  const applyHeaderGlassPause = () => {
    if (!captureNeedsGlass) return;
    captureNeedsGlass = false;
    const transition = active?.transition;
    const sequence = captureSequence;
    pauseHeaderForTransition(
      transition,
      captureHeaderMorphing,
      nuxtApp.$glassRenderer as RouteGlass,
      () => active?.transition === transition && sequence === captureSequence,
    );
  };

  router.beforeEach((to, from) => {
    currentNavigation = to;
    currentOrigin = from.fullPath;
    if (to.fullPath === from.fullPath) {
      // Returning to the current route retires the in-flight snapshot.
      // 返回当前路由时回收进行中的快照。
      active?.transition.skipTransition();
      return;
    }
    // A quick reversal must not capture the page it is leaving: that snapshot would fade in
    // over the destination and read as the old page flashing on the new one.
    // 快速反向导航不得截取正在离开的页面：该快照会在目的页上淡入，被看成旧页在新页上闪一下。
    const keepLive = keepMobileShellLive(from.path, to.path);
    if (!active && !keepLive && !isQuickReversal(lastRouteChange, to.fullPath)) {
      captureHeaderMorphing = headerIsFloating() || headerIsMorphing();
      captureNeedsGlass = captureHeaderMorphing || headerIsResizing();
      return;
    }
    captureNeedsGlass = false;
    captureHeaderMorphing = false;
    suppressed.add(to);
    active?.transition.skipTransition();
  });

  router.afterEach((to, from, failure) => {
    if (failure) {
      captureNeedsGlass = false;
      captureHeaderMorphing = false;
    }
    suppressed.delete(to);
    if (failure || from.matched.length === 0 || to.fullPath === from.fullPath) return;
    // Pause floating-header backdrop sampling as soon as the destination commits so no frame
    // paints a transparent glass bar over the clipped View Transition backdrop.
    // 目标路由提交时立即暂停悬浮顶栏背景采样，避免裁剪后的视图过渡背景上出现透明闪烁帧。
    if (captureHeaderMorphing && active) applyHeaderGlassPause();
    // Only settled client navigations set the reversal origin; a canceled one never arrived.
    // 只有落定的客户端导航记录反向起点；被取消的导航从未到达。
    lastRouteChange = { from: from.fullPath, at: performance.now() };
  });

  nuxtApp.hook("page:finish", applyHeaderGlassPause);

  nuxtApp.hook("page:view-transition:start", (transition) => {
    // Commit interrupted or quickly reversed navigations without a snapshot.
    // 被中断或快速折返时直接提交导航。
    if (currentNavigation !== undefined && suppressed.has(currentNavigation)) {
      suppressed.delete(currentNavigation);
      transition.skipTransition();
      return;
    }
    active = { transition, navigation: currentNavigation };
    const sequence = ++captureSequence;
    const origin = currentOrigin;
    const refreshOrigin = (settled: string) => {
      if (lastRouteChange?.from === settled)
        lastRouteChange = { from: settled, at: performance.now() };
    };
    const clearActive = () => {
      if (active?.transition !== transition) return;
      active = undefined;
      captureHeaderMorphing = false;
    };
    beginRouteTransition(
      transition,
      () => sequence === captureSequence,
      origin,
      refreshOrigin,
      clearActive,
      nuxtApp.$glassRenderer as RouteGlass,
      captureHeaderMorphing,
    );
  });
  return {
    provide: { routeHasSnapshot: () => !!active && active.navigation === currentNavigation },
  };
});
