import { expect, type Page, test } from "@playwright/test";
import zh from "../../../app/i18n/locales/zh-CN.json" with { type: "json" };
import { acknowledgePreview } from "../support/entry";
import { sampleRegionBrightness } from "../support/paint";
import { setThemePreference } from "../support/preferences";

test.beforeEach(acknowledgePreview);

/**
 * Record every theme capture together with the snapshot scope it chose.
 * 记录每次主题截取以及它选用的快照范围。
 */
function recordThemeTransitions(page: Page) {
  return page.addInitScript(() => {
    const native = document.startViewTransition.bind(document);
    const observations: {
      appearanceMotion: string | null;
      duration: string;
      opacity: number[];
      maskImages: string[];
      revealCenter: string;
      finished: boolean;
      rootName: string;
      contentName: string;
      clip: string;
    }[] = [];
    Object.assign(window, { themeTransitions: observations });
    document.startViewTransition = (update) => {
      const transition = native(update);
      const record = {
        appearanceMotion: null as string | null,
        live: false,
        duration: "",
        opacity: [] as number[],
        maskImages: [] as string[],
        revealCenter: "",
        finished: false,
        rootName: "",
        contentName: "",
        clip: "",
      };
      observations.push(record);
      void transition.ready.then(
        () => {
          record.appearanceMotion = document.documentElement.getAttribute(
            "data-neoverse-appearance-motion",
          );
          record.live = document.documentElement.hasAttribute("data-neoverse-appearance-live");
          record.duration = getComputedStyle(
            document.documentElement,
            "::view-transition-old(root)",
          ).animationDuration;
          record.revealCenter = document.documentElement.style.getPropertyValue(
            "--neoverse-appearance-reveal-center",
          );
          // Appearance changes capture the whole document and switch :root to live view once ready,
          // so the real page updates underneath while ::view-transition-old(root) reveals or fades it.
          // 外观切换截取整页并在就绪后切为实时视图，让真实页面在旧快照下方直接更新。
          record.rootName = getComputedStyle(document.documentElement).viewTransitionName;
          const content = document.querySelector(".site-main");
          record.contentName = content ? getComputedStyle(content).viewTransitionName : "";
          record.clip = getComputedStyle(document.documentElement, "::view-transition").clipPath;
          const sample = () => {
            if (record.finished) return;
            const oldStyle = getComputedStyle(
              document.documentElement,
              "::view-transition-old(root)",
            );
            record.opacity.push(Number(oldStyle.opacity));
            record.maskImages.push(oldStyle.maskImage);
            requestAnimationFrame(sample);
          };
          sample();
        },
        () => undefined,
      );
      void transition.finished.then(
        () => {
          record.finished = true;
        },
        () => {
          record.finished = true;
        },
      );
      return transition;
    };
  });
}

/** How many theme captures the page has started since it loaded. */
function transitionCount(page: Page) {
  return page.evaluate(
    () => (window as unknown as { themeTransitions: unknown[] }).themeTransitions.length,
  );
}

/** The most recent capture, recorded by the init script on the page's window. */
async function latestTransition(page: Page) {
  const latest = await page.evaluate(() => {
    const observedWindow = window as unknown as {
      themeTransitions: {
        appearanceMotion: string | null;
        live: boolean;
        duration: string;
        opacity: number[];
        maskImages: string[];
        revealCenter: string;
        rootName: string;
        contentName: string;
        clip: string;
      }[];
    };
    return observedWindow.themeTransitions.at(-1) ?? null;
  });
  if (latest === null) throw new Error("Theme transition observation is missing");
  return latest;
}

async function openLightPage(page: Page, path = "/") {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await setThemePreference(page, "light");
  await recordThemeTransitions(page);
  await page.goto(path);
  await expect(page.locator(".site-theme-control .ui-segmented-control__slider")).toHaveAttribute(
    "data-ready",
    "true",
  );
  if (path === "/") {
    await page.keyboard.press("Escape");
    await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
  }
  await expect(page.getByRole("radio", { name: "浅色", exact: true })).toBeChecked();
}

async function settled(page: Page, theme: string) {
  await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-appearance-motion");
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-theme-view-transitioning");
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-theme-transitioning");
  expect(
    (await page.context().cookies()).find((cookie) => cookie.name === "xca-theme")?.value,
  ).toBe(theme);
}

test("header theme changes crossfade the whole page using shared motion", async ({ page }) => {
  await openLightPage(page);
  expect(await transitionCount(page)).toBe(0);
  for (const [label, theme] of [
    ["深色", "dark"],
    ["浅色", "light"],
  ] as const) {
    await page.getByRole("radio", { name: label, exact: true }).click();
    await settled(page, theme);
    const transition = await latestTransition(page);
    expect(transition.appearanceMotion).toBe("theme-reveal");
    expect(transition.live).toBe(true);
    expect(parseFloat(transition.duration)).toBeGreaterThan(0);
    expect(transition.maskImages.some((mask) => mask.includes("radial-gradient"))).toBe(true);
    expect(transition.rootName).toBe("none");
    expect(transition.contentName).toBe("none");
    expect(transition.clip).toBe("none");
  }
});

test("showcase artwork changes palette under the shared theme reveal", async ({ page }) => {
  await openLightPage(page, "/showcase");
  const artwork = page.locator(".vibe-hall__showcase");
  const images = artwork.locator("img:visible");
  await expect(images.first()).toHaveAttribute("src", /pixel-prompt-light\.svg$/);
  await artwork
    .locator("img")
    .evaluateAll((items) => Promise.all(items.map((item) => (item as HTMLImageElement).decode())));
  for (const [label, theme, suffix] of [
    ["深色", "dark", ""],
    ["浅色", "light", "-light"],
  ] as const) {
    await page.getByRole("radio", { name: label, exact: true }).click();
    await settled(page, theme);
    const transition = await latestTransition(page);
    expect(transition.appearanceMotion).toBe("theme-reveal");
    expect(transition.maskImages.some((mask) => mask.includes("radial-gradient"))).toBe(true);
    await expect(images).toHaveCount(2);
    await expect(images.first()).toHaveAttribute(
      "src",
      `/vibe-thumbnails/pixel-prompt${suffix}.svg`,
    );
    await expect(images.last()).toHaveAttribute(
      "src",
      `/vibe-thumbnails/pixel-pointer${suffix}.svg`,
    );
  }
});

async function pinThemeReveal(page: Page) {
  await page.evaluate(() => {
    const start = document.startViewTransition.bind(document);
    document.startViewTransition = (update) => {
      document.startViewTransition = start;
      const transition = start(update);
      void transition.ready.then(() => {
        const frame = document
          .getAnimations()
          .find(
            (candidate) =>
              "animationName" in candidate && candidate.animationName === "nv-theme-reveal",
          );
        if (!frame) return;
        frame.pause();
        frame.currentTime = 0;
      });
      return transition;
    };
  });
}

async function releasePinnedReveal(page: Page) {
  await page.evaluate(() => {
    for (const frame of document.getAnimations()) {
      if (frame.playState === "paused" && frame.currentTime === 0) frame.finish();
    }
  });
}

test("the title bar keeps the outgoing palette until the theme reveal reaches it", async ({
  page,
}) => {
  await openLightPage(page, "/about");
  await page.evaluate(() => document.fonts.ready);
  const header = page.locator(".site-header");
  if (!(await header.boundingBox())) throw new Error("The title bar is required");
  // Sample the theme pill itself: a live cutout there would show the incoming
  // palette while the rest of the title bar still holds the outgoing one.
  // 直接采样主题胶囊：若该处被实时抠出，标题栏尚未换色时这里会先露出新配色。
  const controlBox = await page.locator(".site-theme-control").boundingBox();
  if (!controlBox) throw new Error("The theme control is required");
  const clip = {
    x: Math.round(controlBox.x + controlBox.width / 2 - 3),
    y: Math.round(controlBox.y + 4),
    width: 6,
    height: 6,
  };
  const before = await sampleRegionBrightness(page, clip);
  await pinThemeReveal(page);
  await page.getByRole("radio", { name: "深色", exact: true }).click();
  await page.waitForFunction(() =>
    document
      .getAnimations()
      .some((candidate) => candidate.playState === "paused" && candidate.currentTime === 0),
  );
  const early = await sampleRegionBrightness(page, clip);
  await releasePinnedReveal(page);
  await settled(page, "dark");
  const after = await sampleRegionBrightness(page, clip);
  expect(before - after).toBeGreaterThan(60);
  expect(Math.abs(early - before)).toBeLessThan(20);
});

test("a floating title bar keeps the outgoing palette until the reveal reaches it", async ({
  page,
}) => {
  await openLightPage(page, "/about");
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => window.scrollTo({ top: 420, behavior: "instant" }));
  await expect(page.locator(".site-header-wrap")).toHaveClass(/site-header-wrap--floating/);
  const box = await page.locator(".site-header").boundingBox();
  if (!box) throw new Error("The floating title bar is required");
  const clip = {
    x: Math.round(box.x + box.width / 2 - 3),
    y: Math.round(box.y + 10),
    width: 6,
    height: 6,
  };
  const before = await sampleRegionBrightness(page, clip);
  await pinThemeReveal(page);
  await page.getByRole("radio", { name: "深色", exact: true }).click();
  await page.waitForFunction(() =>
    document
      .getAnimations()
      .some((candidate) => candidate.playState === "paused" && candidate.currentTime === 0),
  );
  const early = await sampleRegionBrightness(page, clip);
  await releasePinnedReveal(page);
  await settled(page, "dark");
  const after = await sampleRegionBrightness(page, clip);
  expect(before - after).toBeGreaterThan(60);
  expect(Math.abs(early - before)).toBeLessThan(20);
});

test("the theme segmented control keeps its box across modes", async ({ page }) => {
  await openLightPage(page);
  const control = page.locator(".site-theme-control");
  const initial = await control.boundingBox();
  if (!initial) throw new Error("The theme control must be laid out");

  for (const [label, theme] of [
    ["深色", "dark"],
    ["系统", "system"],
    ["浅色", "light"],
  ] as const) {
    await page.getByRole("radio", { name: label, exact: true }).click();
    await settled(page, theme);
    const box = await control.boundingBox();
    expect(box?.width).toBeCloseTo(initial.width, 1);
    expect(box?.height).toBeCloseTo(initial.height, 1);
  }
});

test("dark and system share a resolved palette without starting a capture", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "no-preference" });
  await setThemePreference(page, "dark");
  await recordThemeTransitions(page);
  await page.goto("/about");
  await expect(page.locator(".site-theme-control .ui-segmented-control__slider")).toHaveAttribute(
    "data-ready",
    "true",
  );
  await expect(page.getByRole("radio", { name: "深色", exact: true })).toBeChecked();
  const before = await transitionCount(page);
  const control = page.locator(".site-theme-control");
  const initial = await control.boundingBox();
  if (!initial) throw new Error("The theme control must be laid out");

  for (const [label, theme] of [
    ["系统", "system"],
    ["深色", "dark"],
    ["系统", "system"],
    ["深色", "dark"],
  ] as const) {
    await page.getByRole("radio", { name: label, exact: true }).click();
    await settled(page, theme);
  }
  expect(await transitionCount(page)).toBe(before);
  const box = await control.boundingBox();
  expect(box?.width).toBeCloseTo(initial.width, 1);
  expect(box?.height).toBeCloseTo(initial.height, 1);
});

test("rapid dark and system reversals reuse one capture without moving the layout", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await setThemePreference(page, "dark");
  await recordThemeTransitions(page);
  await page.goto("/about");
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator(".site-theme-control .ui-segmented-control__slider")).toHaveAttribute(
    "data-ready",
    "true",
  );
  const result = await page.evaluate(async () => {
    const group = document.querySelector(".site-theme-control");
    const system = group?.querySelector<HTMLButtonElement>('button[aria-label="系统"]');
    const dark = group?.querySelector<HTMLButtonElement>('button[aria-label="深色"]');
    if (!group || !system || !dark) throw new Error("The theme control is required");
    const nodes = [
      group,
      ...group.querySelectorAll("button"),
      ...document.querySelectorAll(".site-header, .about-card"),
    ];
    const measure = () =>
      nodes.flatMap((node) => {
        const { x, y, width, height } = node.getBoundingClientRect();
        return [x, y, width, height];
      });
    const nextFrame = () => {
      const { promise, resolve } = Promise.withResolvers<number>();
      requestAnimationFrame(resolve);
      return promise;
    };
    const liveButtons = [...group.querySelectorAll<HTMLButtonElement>('button[role="radio"]')];
    const measureMirrorDrift = () => {
      const mirrorButtons = [
        ...document.querySelectorAll<HTMLButtonElement>(
          '[data-neoverse-appearance-mirror] button[role="radio"]',
        ),
      ];
      if (mirrorButtons.length !== liveButtons.length) return 0;
      return Math.max(
        ...liveButtons.flatMap((button, index) => {
          const live = button.getBoundingClientRect();
          const cloned = mirrorButtons[index]?.getBoundingClientRect();
          if (!cloned) return [0];
          return [
            Math.abs(cloned.x - live.x),
            Math.abs(cloned.y - live.y),
            Math.abs(cloned.width - live.width),
            Math.abs(cloned.height - live.height),
          ];
        }),
      );
    };
    const before = measure();
    const frames: number[][] = [];
    const mirrorDrifts: number[] = [];
    system.click();
    const root = document.documentElement;
    for (
      let index = 0;
      index < 30 && !root.hasAttribute("data-neoverse-appearance-live");
      index += 1
    ) {
      await nextFrame();
    }
    if (!root.hasAttribute("data-neoverse-appearance-live")) {
      throw new Error("The first palette reveal never became live");
    }
    for (let index = 0; index < 8; index += 1) {
      (index % 2 === 0 ? dark : system).click();
      await nextFrame();
      await nextFrame();
      frames.push(measure());
      mirrorDrifts.push(measureMirrorDrift());
    }
    return { before, frames, maxMirrorDrift: Math.max(0, ...mirrorDrifts) };
  });
  await settled(page, "system");
  expect(await transitionCount(page)).toBe(1);
  expect(result.maxMirrorDrift).toBeLessThan(0.5);
  for (const frame of result.frames) {
    const delta = frame.map((value, index) => Math.abs(value - (result.before[index] ?? 0)));
    expect(Math.max(...delta)).toBeLessThan(0.5);
  }
});

test("theme chosen from the context menu reveals from where the menu opened", async ({ page }) => {
  await openLightPage(page);
  await page.evaluate(() => {
    document.addEventListener(
      "contextmenu",
      (event) => {
        Object.assign(window, {
          xcaMenuPoint: { x: event.clientX, y: event.clientY },
        });
      },
      { once: true },
    );
  });
  await page.locator(".xca-terminal-hero__heading").click({ button: "right" });
  const point = await page.evaluate(() => {
    const state = window as unknown as { xcaMenuPoint?: { x: number; y: number } };
    return state.xcaMenuPoint;
  });
  if (!point) throw new Error("The context menu opening point was not recorded");
  const panel = page.locator(".ui-context-menu:visible");
  await expect(panel).toBeVisible();
  await panel.getByRole("menuitem", { name: "切换主题" }).click();
  const submenu = page.locator(".ui-context-menu__submenu");
  await expect(submenu).toBeVisible();
  await submenu.getByRole("menuitemradio", { name: "深色" }).click();
  await settled(page, "dark");
  // The row closes its own panel before the palette changes. The menu's opening point is the
  // surviving origin, so the reveal starts where the visitor pressed instead of the header.
  // 该行先关闭自身面板再更换配色。打开菜单时的指针位置作为存续的原点，
  // 揭示因此从访客按下的位置展开，而不是页头。
  expect(await transitionCount(page)).toBe(1);
  const transition = await latestTransition(page);
  expect(transition.appearanceMotion).toBe("theme-reveal");
  expect(parseFloat(transition.duration)).toBeGreaterThan(0);
  expect(transition.maskImages.some((mask) => mask.includes("radial-gradient"))).toBe(true);
  const [centerX, centerY] = transition.revealCenter
    .split(" ")
    .map((value) => Number.parseFloat(value));
  expect(centerX ?? 0).toBeCloseTo(point.x, 0);
  expect(centerY ?? 0).toBeCloseTo(point.y, 0);
});

test("theme chosen inside the compact menu reveals from its visible segment", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await setThemePreference(page, "light");
  await recordThemeTransitions(page);
  await page.goto("/about", { waitUntil: "domcontentloaded" });
  await page.locator(".site-menu").getByRole("button").click();
  const panel = page.locator(".site-menu .ui-popover__content");
  await expect(panel).toBeVisible();
  const option = panel.getByRole("radio", { name: "深色", exact: true });
  // The popover glides in; measure the segment once its own box is stable so the recorded
  // center belongs to the control the visitor actually pressed.
  // 浮层带入场滑入；待分段自身盒稳定后再测量，记录的中心才对应访客实际按下的控件。
  await option.evaluate(async (element) => {
    let previous: DOMRect | undefined;
    for (let frame = 0; frame < 90; frame += 1) {
      await new Promise(requestAnimationFrame);
      const box = element.getBoundingClientRect();
      if (previous && Math.abs(box.x - previous.x) < 0.5 && Math.abs(box.y - previous.y) < 0.5) {
        return;
      }
      previous = box;
    }
  });
  const box = await option.boundingBox();
  if (!box) throw new Error("The compact menu theme segment must be laid out");
  await option.click();
  await settled(page, "dark");
  // A kept-open top-layer surface still reveals when the chosen control remains visible.
  // 保持打开的顶层表面在所选控件仍可见时照常播放揭示。
  expect(await transitionCount(page)).toBe(1);
  const transition = await latestTransition(page);
  expect(transition.appearanceMotion).toBe("theme-reveal");
  expect(parseFloat(transition.duration)).toBeGreaterThan(0);
  expect(transition.maskImages.some((mask) => mask.includes("radial-gradient"))).toBe(true);
  const [centerX, centerY] = transition.revealCenter
    .split(" ")
    .map((value) => Number.parseFloat(value));
  expect(centerX ?? 0).toBeCloseTo(box.x + box.width / 2, 0);
  expect(centerY ?? 0).toBeCloseTo(box.y + box.height / 2, 0);
  await expect(panel).toBeVisible();
});

test("rapid switches settle on the latest choice and preserve terminal input", async ({ page }) => {
  await openLightPage(page, "/");
  const input = page.locator("#xca-command-input");
  await input.fill("echo keep this draft");
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.evaluate(async () => {
    for (const label of ["深色", "浅色", "深色"]) {
      const control = [
        ...document.querySelectorAll<HTMLElement>(".site-theme-control [role=radio]"),
      ].find((el) => (el.getAttribute("aria-label") ?? el.textContent)?.trim() === label);
      if (!control) throw new Error(`Theme control is missing: ${label}`);
      control.click();
      await new Promise(requestAnimationFrame);
      await new Promise(requestAnimationFrame);
    }
  });
  await settled(page, "dark");
  await expect(page.getByRole("radio", { name: "深色", exact: true })).toBeChecked();
  await expect(input).toHaveValue("echo keep this draft");
  await input.fill("xca theme light");
  await input.press("Enter");
  await settled(page, "light");
  await expect(page.locator(".xca-terminal-line").last()).toHaveText(
    zh["command.themeChanged"].replace("{theme}", zh["theme.light"]),
  );
  expect(errors).toEqual([]);
});

test("reduced motion switches immediately without a view transition", async ({ page }) => {
  await openLightPage(page);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.getByRole("radio", { name: "深色", exact: true }).click();
  await settled(page, "dark");
  expect(await transitionCount(page)).toBe(0);
});

test("without View Transitions the shared semantic colors interpolate", async ({ page }) => {
  await page.addInitScript(() =>
    Object.defineProperty(document, "startViewTransition", {
      value: undefined,
      configurable: true,
    }),
  );
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await setThemePreference(page, "light");
  await page.goto("/");
  await expect(page.locator(".site-theme-control .ui-segmented-control__slider")).toHaveAttribute(
    "data-ready",
    "true",
  );
  await page.keyboard.press("Escape");
  await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
  await expect(page.getByRole("radio", { name: "浅色", exact: true })).toBeChecked();
  // Step the shared color transitions by time instead of sampling frames: a software-rendered
  // runner delivers too few frames to observe the interpolation window. The transition runs on
  // the semantic tokens, so measure the token the page canvas resolves.
  // 按时间推进共享颜色过渡，而不是逐帧采样：软件渲染运行器给出的帧不足以观察插值窗口。
  // 过渡发生在语义 token 上，因此测量页面画布所使用的那个 token。
  const colors = await page.evaluate(async () => {
    const canvas = () =>
      getComputedStyle(document.documentElement)
        .getPropertyValue("--neoverse-color-surface-canvas")
        .trim();
    const result = [canvas()];
    const dark = [
      ...document.querySelectorAll<HTMLElement>(".site-theme-control [role=radio]"),
    ].find((el) => (el.getAttribute("aria-label") ?? el.textContent)?.trim() === "深色");
    if (!dark) throw new Error("Dark theme control is missing");
    dark.click();
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    // Only token transitions take part in the stepping: ambient animations such as the
    // shared caret breathe would otherwise stretch the span past the colour window.
    // 只有 token 过渡参与步进：否则共享光标呼吸等环境动画会把采样式跨度拉长到颜色窗口之外。
    const animations = document
      .getAnimations()
      .filter((animation): animation is CSSTransition => animation instanceof CSSTransition);
    if (!animations.length) throw new Error("The theme change must animate its colors");
    const span = Math.max(
      ...animations.map((animation) => Number(animation.effect?.getComputedTiming().duration ?? 0)),
    );
    if (!(span > 0)) throw new Error("Theme color transitions need a finite duration");
    for (const animation of animations) animation.pause();
    for (const share of [0.2, 0.4, 0.6, 0.8, 1]) {
      for (const animation of animations) animation.currentTime = span * share;
      result.push(canvas());
    }
    for (const animation of animations) animation.play();
    return result;
  });
  expect(colors.at(-1)).not.toBe(colors[0]);
  expect(new Set(colors).size).toBeGreaterThan(3);
  await settled(page, "dark");
});

test("system mode resolves correctly and restoration does not animate", async ({ page }) => {
  await openLightPage(page);
  await page.getByRole("radio", { name: "深色", exact: true }).click();
  await settled(page, "dark");
  await page.getByRole("radio", { name: "系统", exact: true }).click();
  await settled(page, "system");
  const background = await page
    .locator(".site-shell")
    .evaluate((el) => getComputedStyle(el).backgroundColor);
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "system");
  expect(await transitionCount(page)).toBe(0);
  expect(
    await page.locator(".site-shell").evaluate((el) => getComputedStyle(el).backgroundColor),
  ).toBe(background);
});
