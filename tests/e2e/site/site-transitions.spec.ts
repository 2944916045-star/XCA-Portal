import { expect, type Page, test } from "@playwright/test";
import { useBriefEntry } from "../support/entry";
import { sampleRegionBrightness } from "../support/paint";
import { setThemePreference } from "../support/preferences";
import { sampleInstantSelection, sampleSelectionMotion } from "../support/selection-motion";

/**
 * Record every View Transition the document starts, including the shared timing that
 * the portal applies to it.
 * 记录文档发起的每次视图过渡，以及门户为它套用的共享节奏。
 */
function recordViewTransitions(page: Page) {
  return page.addInitScript(() => {
    const native = document.startViewTransition?.bind(document);
    const observations: {
      duration: string;
      shared: boolean;
      groupAnimations: number;
      animationDuration: number;
      headerLive: boolean;
      documentCaptured: boolean;
      captured: boolean;
      glassPaused: boolean;
      headerBackdrop: string;
      headerBackground: string;
    }[] = [];
    Object.assign(window, { transitions: observations });
    if (!native) return;
    document.startViewTransition = (update) => {
      const transition = native(update);
      const record = {
        duration: "",
        shared: false,
        groupAnimations: 0,
        animationDuration: 0,
        headerLive: false,
        documentCaptured: false,
        captured: false,
        glassPaused: false,
        headerBackdrop: "",
        headerBackground: "",
      };
      observations.push(record);
      void transition.ready.then(
        () => {
          const root = document.documentElement;
          const appearance = root.hasAttribute("data-neoverse-appearance-motion");
          record.duration = getComputedStyle(
            root,
            appearance ? "::view-transition-old(root)" : "::view-transition-new(root)",
          ).animationDuration;
          record.shared = root.hasAttribute("data-neoverse-view-transitioning");
          const header = document.querySelector(".site-header-wrap");
          const content = document.querySelector(".site-main");
          record.headerLive =
            !!header &&
            !!content &&
            getComputedStyle(root).viewTransitionName === "none" &&
            getComputedStyle(header).viewTransitionName === "none" &&
            getComputedStyle(content).viewTransitionName === "root" &&
            getComputedStyle(root, "::view-transition").clipPath !== "none";
          const clip = getComputedStyle(root, "::view-transition").clipPath;
          const kind = root.getAttribute("data-neoverse-appearance-motion");
          record.documentCaptured =
            appearance &&
            root.hasAttribute("data-neoverse-appearance-live") &&
            getComputedStyle(root).viewTransitionName === "none" &&
            !!content &&
            getComputedStyle(content).viewTransitionName === "none" &&
            (kind?.startsWith("theme-") ? clip === "none" : clip.startsWith("inset("));
          // The root group carries the crossfade; its animation proves the page blends.
          // 根分组承载交叉淡化，该动画证明页面确实在混合。
          const groups = document.getAnimations().filter((animation) => {
            const pseudo = (animation.effect as KeyframeEffect | null)?.pseudoElement;
            return typeof pseudo === "string" && pseudo.startsWith("::view-transition");
          });
          record.groupAnimations = groups.length;
          record.animationDuration = Math.max(
            0,
            ...groups.map((animation) =>
              Number(animation.effect?.getComputedTiming().duration ?? 0),
            ),
          );
          record.glassPaused = root.hasAttribute("data-xca-route-glass-pause");
          const surface = document.querySelector(".site-header");
          record.headerBackdrop = surface ? getComputedStyle(surface).backdropFilter : "";
          record.headerBackground = surface ? getComputedStyle(surface).backgroundColor : "";
          record.captured = true;
        },
        () => {
          record.captured = true;
        },
      );
      return transition;
    };
  });
}

async function latestTransition(page: Page) {
  // The record fills once the snapshots exist; a caller that reads on the language change
  // alone would sample an empty duration on a slow renderer.
  // 记录在快照就绪后才填充；仅在语言变更后读取会在慢速渲染器上拿到空时长。
  await page.waitForFunction(() => {
    const observed = window as unknown as { transitions: { captured: boolean }[] };
    return observed.transitions.at(-1)?.captured === true;
  });
  return page.evaluate(() => {
    const observed = window as unknown as {
      transitions: {
        duration: string;
        shared: boolean;
        groupAnimations: number;
        animationDuration: number;
        headerLive: boolean;
        documentCaptured: boolean;
        glassPaused: boolean;
        headerBackdrop: string;
        headerBackground: string;
      }[];
    };
    const latest = observed.transitions.at(-1);
    if (!latest) throw new Error("The page did not start a View Transition");
    return latest;
  });
}

async function skipIntro(page: Page) {
  await page.keyboard.press("Escape");
  await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
}

test.beforeEach(async ({ page }) => {
  await useBriefEntry(page);
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await setThemePreference(page, "light");
});

test("the shared language crossfade updates copy and keeps live materials", async ({ page }) => {
  await recordViewTransitions(page);
  await page.goto("/");
  await skipIntro(page);
  const materials = () =>
    page.evaluate(() =>
      [...document.querySelectorAll('.site-main .ui-terminal-surface[data-surface="auto"]')].map(
        (element) => {
          const style = getComputedStyle(element);
          return [style.backdropFilter, style.backgroundColor, style.borderColor].join("|");
        },
      ),
    );
  const before = await materials();
  expect(before.length).toBeGreaterThan(0);
  expect(before.every((material) => material.includes("blur"))).toBe(true);

  await page
    .getByRole("radiogroup", { name: "语言" })
    .getByRole("radio", { name: "English" })
    .click();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  const motion = await latestTransition(page);
  expect(motion.documentCaptured).toBe(true);
  expect(motion.animationDuration).toBeGreaterThan(0);
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-appearance-motion");
  expect(await materials()).toEqual(before);
});

test("navigating between the pages crossfades instead of swapping the content", async ({
  page,
}) => {
  await recordViewTransitions(page);
  await page.goto("/about");
  await page.waitForTimeout(500);

  await page.getByRole("tab", { name: "门户首页", exact: true }).click();
  await expect(page).toHaveURL(/\/$/);

  const transition = await latestTransition(page);
  expect(parseFloat(transition.duration)).toBeGreaterThan(0);
  expect(transition.shared).toBe(true);
  expect(transition.groupAnimations).toBeGreaterThan(0);
  expect(transition.animationDuration).toBeGreaterThan(0);
  expect(transition.headerLive).toBe(true);
  // Ordinary routes keep sampling the live header; only an in-flight header resize pauses it.
  // 普通路由保持实时页头采样；只有进行中的页头尺寸动画才会暂停。
  expect(transition.glassPaused).toBe(false);
  expect(transition.headerBackdrop).toContain("blur");

  // Navigating from home back to about after the quick-reversal window also runs the route transition.
  // 反向窗口结束后从首页切回关于学社同样播放路由过渡，且新快照保持自然高度不被压扁。
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-view-transitioning");
  await page.waitForTimeout(1100);
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await expect(page).toHaveURL(/\/about$/);
  const toAbout = await latestTransition(page);
  expect(parseFloat(toAbout.duration)).toBeGreaterThan(0);
  expect(toAbout.shared).toBe(true);
  expect(toAbout.groupAnimations).toBeGreaterThan(0);
  expect(toAbout.animationDuration).toBeGreaterThan(0);
  expect(toAbout.headerLive).toBe(true);
});

/**
 * Hold a route capture at a chosen phase and record the source and target boxes.
 * 将路由快照暂停在指定阶段，并记录来源和目标的盒模型。
 */
async function pauseRouteCapture(page: Page, phase: "fade" | "handoff" = "fade") {
  await page.evaluate((phase) => {
    const observations = { paused: false, targetTop: 0, sourceTop: 0, sourceHeight: 0 };
    Object.assign(window, { routeSnapshots: observations });
    const native = document.startViewTransition.bind(document);
    document.startViewTransition = (update) => {
      // The capture box is read at the same moment the portal records it.
      // 在与门户记录相同的一刻读取截取盒模型。
      const source = document.querySelector(".site-main");
      if (source) {
        const rect = source.getBoundingClientRect();
        observations.sourceTop = rect.top;
        observations.sourceHeight = rect.height;
      }
      const transition = native(update);
      void transition.ready.then(
        () => {
          const target = document.querySelector(".site-main");
          if (target) observations.targetTop = target.getBoundingClientRect().top;
          for (const animation of document.getAnimations()) {
            const pseudo = (animation.effect as KeyframeEffect | null)?.pseudoElement;
            if (!pseudo?.startsWith("::view-transition")) continue;
            animation.pause();
            animation.currentTime =
              phase === "handoff" ? Number(animation.effect?.getComputedTiming().duration) : 220;
          }
          observations.paused = true;
        },
        () => undefined,
      );
      return transition;
    };
  }, phase);
}

test("about glass keeps its painted background when the route snapshot hands off", async ({
  page,
}) => {
  await page.goto("/");
  await skipIntro(page);
  await pauseRouteCapture(page, "handoff");
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await page.waitForFunction(() => {
    const observed = window as unknown as { routeSnapshots: { paused: boolean } };
    return observed.routeSnapshots.paused;
  });
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  const rail = await page.locator(".about-rail__panel").boundingBox();
  if (!rail) throw new Error("The about chapter rail is required");
  const clip = {
    x: Math.round(rail.x + rail.width - 48),
    y: Math.round(rail.y + 68),
    width: 24,
    height: 24,
  };
  const captured = await sampleRegionBrightness(page, clip);
  await page.evaluate(() => {
    for (const animation of document.getAnimations()) {
      const effect = animation.effect as KeyframeEffect | null;
      if (effect?.pseudoElement?.startsWith("::view-transition")) animation.finish();
    }
  });
  await expect(page.locator("html")).not.toHaveAttribute("data-xca-route-capture");
  const live = await sampleRegionBrightness(page, clip);
  expect(Math.abs(captured - live)).toBeLessThan(3);
});

async function recordGlassPauseWindows(page: Page) {
  await page.addInitScript(() => {
    const events: { at: number; paused: boolean; path: string }[] = [];
    Object.assign(window, { glassPauses: events });
    new MutationObserver(() => {
      events.push({
        at: performance.now(),
        paused: document.documentElement.hasAttribute("data-xca-route-glass-pause"),
        path: location.pathname,
      });
    }).observe(document, {
      attributes: true,
      attributeFilter: ["data-xca-route-glass-pause"],
      subtree: true,
    });
  });
}

/**
 * Keep the header's width animations alive for the whole route so the sampling pause is
 * deterministic on slow renderers instead of depending on the 420ms spatial window.
 * 让页头宽度动画在整个路由期间保持运行，使采样暂停在慢速运行器上也可确定，
 * 而不是依赖 420ms 的空间动画窗口。
 */
async function stretchHeaderWidthAnimations(page: Page) {
  await page.addInitScript(() => {
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (keyframes, options) {
      if (
        this.closest(".site-header") &&
        Array.isArray(keyframes) &&
        keyframes.some((frame) => "width" in frame)
      ) {
        const settings = typeof options === "object" && options !== null ? options : {};
        return animate.call(this, keyframes, { ...settings, duration: 10_000 });
      }
      return animate.call(this, keyframes, options);
    };
  });
}

test("a header width animation pauses glass sampling only for the route capture", async ({
  page,
}) => {
  await stretchHeaderWidthAnimations(page);
  await recordViewTransitions(page);
  await recordGlassPauseWindows(page);
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => window.scrollTo({ top: 600, behavior: "instant" }));
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(500);

  // Start the resize and leave in the same turn, as a reader does after a language tap.
  // 启动尺寸过渡后立刻离开，对应读者点击语言后的快速导航。
  await page.evaluate(() => {
    const radios = [
      ...document.querySelectorAll(
        '.site-controls [role="radiogroup"]:first-of-type [role="radio"]',
      ),
    ];
    (
      radios.find((radio) => radio.textContent?.trim() === "EN") as HTMLElement | undefined
    )?.click();
  });
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect
    .poll(() =>
      page.evaluate(() =>
        (document.querySelector(".site-header__brand")?.getAnimations() ?? []).some(
          (animation) =>
            (animation.effect as KeyframeEffect | null)
              ?.getKeyframes()
              .some((frame) => "width" in frame) ?? false,
        ),
      ),
    )
    .toBe(true);
  await page.evaluate(() =>
    document.querySelectorAll<HTMLElement>(".site-navigation [role=tab]")[0]?.click(),
  );
  await expect(page).toHaveURL(/\/$/);

  const transition = await latestTransition(page);
  expect(transition.headerLive).toBe(true);
  expect(transition.glassPaused).toBe(true);
  expect(transition.headerBackdrop).toBe("none");
  // The paused plane stays opaque instead of letting the page text show through.
  // 暂停期间底面保持不透明，页面文字不会透出。
  expect(transition.headerBackground).not.toMatch(/\/\s*0?\.\d+\)/);
  await expect
    .poll(() =>
      page.evaluate(() => document.documentElement.hasAttribute("data-xca-route-glass-pause")),
    )
    .toBe(false);
  await expect
    .poll(() =>
      page.evaluate(() => {
        const header = document.querySelector(".site-header");
        return header ? getComputedStyle(header).backdropFilter : "";
      }),
    )
    .toContain("blur");
  // Only the incoming snapshot pauses; the outgoing capture and the navigation load keep
  // sampling the live glass, so the header never turns into a long-lived opaque bar.
  // 只有进入快照暂停；退出快照与导航加载保持实时采样，页头不会长时间变成不透明条。
  const pauses = await page.evaluate(() => {
    const events = (window as unknown as { glassPauses: { paused: boolean; path: string }[] })
      .glassPauses;
    return events.filter((event) => event.paused).map((event) => event.path);
  });
  expect(pauses.length).toBeGreaterThanOrEqual(1);
  expect(pauses.every((path) => path === "/")).toBe(true);
});

test("a floating header uses the opaque route capture fallback even without a resize", async ({
  page,
}) => {
  await recordViewTransitions(page);
  await recordGlassPauseWindows(page);
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  await page.evaluate(() => window.scrollTo({ top: 600, behavior: "instant" }));
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(500);
  await expect(page.locator(".site-header-wrap")).toHaveClass(/floating/);

  await page.getByRole("tab", { name: "门户首页", exact: true }).click();
  await expect(page).toHaveURL(/\/$/);
  // A floating header returns to the top immediately in parallel with the route transition
  // while keeping an opaque fallback plane so its background never flashes transparent.
  // 悬浮顶栏在路由过渡开始时立即并行归回顶部，同时保持不透明回退底面，背景不会突然变透明。
  await expect(page.locator(".site-header-wrap")).not.toHaveClass(/floating/);
  const transition = await latestTransition(page);
  expect(transition.glassPaused).toBe(true);
  expect(transition.headerBackdrop).toBe("none");
  expect(transition.headerBackground).not.toMatch(/\/\s*0?\.\d+\)/);
  await expect
    .poll(() =>
      page.evaluate(() => document.documentElement.hasAttribute("data-xca-route-glass-pause")),
    )
    .toBe(false);
  await expect
    .poll(() =>
      page.evaluate(() => {
        const header = document.querySelector(".site-header");
        return header ? getComputedStyle(header).backdropFilter : "";
      }),
    )
    .toContain("blur");
});

test("a scrolled source page keeps both route snapshots at their own viewport tops @cinematic", async ({
  page,
}) => {
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  await page.evaluate(() => window.scrollTo({ top: 600, behavior: "instant" }));
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(500);

  await pauseRouteCapture(page);
  await page.getByRole("tab", { name: "门户首页", exact: true }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect
    .poll(() =>
      page.evaluate(() => {
        const observed = window as unknown as { routeSnapshots: { paused: boolean } };
        return observed.routeSnapshots.paused;
      }),
    )
    .toBe(true);

  const snapshots = await page.evaluate(() => {
    const root = document.documentElement;
    const observed = window as unknown as {
      routeSnapshots: { targetTop: number; sourceTop: number; sourceHeight: number };
    };
    const style = (pseudo: string) => getComputedStyle(root, pseudo);
    const translate = (value: string) => (value === "none" ? 0 : new DOMMatrixReadOnly(value).m42);
    const group = style("::view-transition-group(root)");
    const oldSnapshot = style("::view-transition-old(root)");
    const newSnapshot = style("::view-transition-new(root)");
    return {
      groupTop: translate(group.transform),
      groupHeight: Number.parseFloat(group.height),
      oldTop: translate(oldSnapshot.transform),
      oldHeight: Number.parseFloat(oldSnapshot.height),
      newOffset: translate(newSnapshot.transform),
      targetTop: observed.routeSnapshots.targetTop,
      sourceTop: observed.routeSnapshots.sourceTop,
      sourceHeight: observed.routeSnapshots.sourceHeight,
    };
  });

  // The group stays on the source page's capture box instead of sliding to the new one.
  // 分组停留在来源页的截取盒模型上，不再滑向新页。
  expect(snapshots.sourceTop).toBeLessThan(-400);
  expect(snapshots.groupTop).toBeCloseTo(snapshots.sourceTop, 0);
  expect(snapshots.groupHeight).toBeCloseTo(snapshots.sourceHeight, 0);
  expect(snapshots.oldTop).toBeCloseTo(0, 0);
  expect(snapshots.oldHeight).toBeCloseTo(snapshots.sourceHeight, 0);
  // The footer extends the home document, so scroll position and header shape settle across
  // frames after the capture; compare the final geometry rather than one early sample.
  // 首页页脚加长了文档，截取后滚动位置与页头形态会跨帧落定；比较最终几何而不是早期单帧。
  await expect
    .poll(() =>
      page.evaluate(() => {
        const root = document.documentElement;
        const translate = (value: string) =>
          value === "none" ? 0 : new DOMMatrixReadOnly(value).m42;
        const groupTop = translate(
          getComputedStyle(root, "::view-transition-group(root)").transform,
        );
        const newOffset = translate(
          getComputedStyle(root, "::view-transition-new(root)").transform,
        );
        const target = document.querySelector(".site-main");
        return Math.abs(groupTop + newOffset - (target?.getBoundingClientRect().top ?? 0));
      }),
    )
    .toBeLessThanOrEqual(1);

  const end = await page.evaluate(() => {
    const root = document.documentElement;
    for (const animation of document.getAnimations()) {
      const effect = animation.effect;
      if (
        !(effect instanceof KeyframeEffect) ||
        !effect.pseudoElement?.startsWith("::view-transition")
      )
        continue;
      animation.pause();
      animation.currentTime = Number(effect.getComputedTiming().duration);
    }
    return {
      oldOpacity: Number.parseFloat(getComputedStyle(root, "::view-transition-old(root)").opacity),
      newOpacity: Number.parseFloat(getComputedStyle(root, "::view-transition-new(root)").opacity),
    };
  });
  // The outgoing snapshot must not return to full opacity in its final frame.
  // 旧快照不得在结束帧恢复为完全不透明。
  expect(end.oldOpacity).toBe(0);
  expect(end.newOpacity).toBe(1);
});

test("reduced motion switches the language without a View Transition", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await recordViewTransitions(page);
  await page.goto("/about");
  await page.waitForTimeout(500);

  await page
    .getByRole("radiogroup", { name: "语言" })
    .getByRole("radio", { name: "English" })
    .click();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");

  const started = await page.evaluate(
    () => (window as unknown as { transitions: unknown[] }).transitions.length,
  );
  expect(started).toBe(0);
});

for (const choice of [
  {
    name: "language",
    mode: "slide",
    selector: ".site-preference-group:first-child .ui-segmented-control__slider",
    label: "English",
  },
  {
    name: "theme",
    mode: "instant",
    selector: ".site-theme-control .ui-segmented-control__slider",
    label: "深色",
  },
  {
    name: "navigation",
    mode: "slide",
    selector: ".site-navigation .ui-tabs__indicator",
    label: "门户首页",
  },
] as const) {
  test(`${choice.name} selection follows the page update without exposing the previous position`, async ({
    page,
  }) => {
    await recordViewTransitions(page);
    await page.goto("/about");
    await page.evaluate(() => document.fonts.ready);
    await expect(page.locator(choice.selector)).toHaveAttribute("data-ready", "true");
    let previousLabel: string | undefined;
    for (const label of choice.name === "navigation" ? ["门户首页", "关于学社"] : [choice.label]) {
      if (previousLabel !== undefined && choice.name === "navigation") {
        // Rapid reversals commit without a snapshot; let the reversal window expire first.
        // 快速反向导航直接提交、不截取快照；先让反向窗口过期。
        await page.waitForTimeout(1100);
      }
      previousLabel = label;
      if (choice.mode === "instant") {
        const result = await sampleInstantSelection(page, { selector: choice.selector, label });
        expect(result.instant).toBe(true);
        expect(result.aligned).toBe(true);
      } else {
        const result = await sampleSelectionMotion(page, { selector: choice.selector, label });
        expect(result.end).not.toBeCloseTo(result.start, 0);
        expect(result.middle).toBeGreaterThan(Math.min(result.start, result.end));
        expect(result.middle).toBeLessThan(Math.max(result.start, result.end));
      }
      if (choice.name === "theme") {
        await expect.poll(async () => (await latestTransition(page)).documentCaptured).toBe(true);
      } else if (choice.name === "navigation") {
        await expect.poll(async () => (await latestTransition(page)).headerLive).toBe(true);
      } else {
        expect((await latestTransition(page)).documentCaptured).toBe(true);
      }
      await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-view-transitioning");
      await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-appearance-motion");
    }
  });
}
