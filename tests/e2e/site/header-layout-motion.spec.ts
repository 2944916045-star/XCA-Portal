import { expect, type Page, test } from "@playwright/test";
import { useBriefEntry } from "../support/entry";
import { setThemePreference } from "../support/preferences";

// These tests pin header width interpolation on locale switches and sticky layering above content.
// 这些用例固定语言切换时的页头宽度插值与吸顶层级，不混入整页视图过渡快照断言。

async function skipIntro(page: Page) {
  await page.keyboard.press("Escape");
  await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
}

async function pauseHeaderWidthAnimations(page: Page) {
  await page.evaluate(() => {
    const observed = window as unknown as { headerWidths: Animation[] };
    observed.headerWidths = [];
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (keyframes, options) {
      const animation = animate.call(this, keyframes, options);
      if (
        this.closest(".site-header") &&
        Array.isArray(keyframes) &&
        keyframes.some((frame) => "width" in frame)
      ) {
        animation.pause();
        animation.currentTime = 0;
        observed.headerWidths.push(animation);
      }
      return animation;
    };
  });
}

async function sampleBrandAndNavigationTrajectory(page: Page) {
  return page.evaluate(async () => {
    const observed = window as unknown as { headerWidths: Animation[] };
    const brand = () => {
      const element = document.querySelector(".site-header__brand");
      if (!element) throw new Error("The brand shell is required");
      const rect = element.getBoundingClientRect();
      return { x: rect.x, width: rect.width };
    };
    const navigationCentre = () => {
      const element = document.querySelector(".site-navigation .ui-tabs__list");
      if (!element) throw new Error("The navigation shell is required");
      const rect = element.getBoundingClientRect();
      return rect.x + rect.width / 2;
    };
    const positions = [0, 0.1, 0.25, 0.5, 0.75, 1].map((progress) => {
      for (const animation of observed.headerWidths) {
        animation.currentTime = Number(animation.effect?.getComputedTiming().duration) * progress;
      }
      return { ...brand(), centre: navigationCentre() };
    });
    const finished = observed.headerWidths.map((animation) => animation.finished);
    for (const animation of observed.headerWidths) animation.finish();
    await Promise.all(finished);
    observed.headerWidths = [];
    const header = document.querySelector(".site-header");
    if (!header) throw new Error("The header is required to read its midline");
    const bar = header.getBoundingClientRect();
    return { positions, after: brand(), barCentre: bar.x + bar.width / 2 };
  });
}

test.beforeEach(async ({ page }) => {
  await useBriefEntry(page);
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await setThemePreference(page, "light");
});

test("language changes resize the brand shell without rebounding and keep the navigation centred", async ({
  page,
}) => {
  await page.goto("/about");
  await page.evaluate(() => document.fonts.ready);
  await pauseHeaderWidthAnimations(page);
  const shell = page.locator(".site-header__brand");
  for (const label of ["English", "中文"]) {
    const before = await shell.boundingBox();
    if (!before) throw new Error("The brand shell is required");
    await page.getByRole("radio", { name: label, exact: true }).click();
    await expect
      .poll(() =>
        page.evaluate(() => {
          const observed = window as unknown as { headerWidths: Animation[] };
          return observed.headerWidths.length;
        }),
      )
      .toBeGreaterThan(0);
    const samples = await sampleBrandAndNavigationTrajectory(page);
    const first = samples.positions[0];
    const last = samples.positions.at(-1);
    if (!first || !last) throw new Error("The complete geometry trajectory is required");
    expect(first.x).toBeCloseTo(before.x, 0);
    expect(first.width).toBeCloseTo(before.width, 0);
    expect(last.x).toBeCloseTo(samples.after.x, 0);
    expect(last.width).toBeCloseTo(samples.after.width, 0);
    // The brand shell only travels towards the other language's width, and the navigation keeps
    // its place on the bar's midline for the whole resize instead of being pushed sideways.
    // 标识外壳只朝另一语言的宽度单向变化，导航在整段伸缩中停在顶栏中线上，不被推向一侧。
    expect(Math.abs(last.width - first.width)).toBeGreaterThan(1);
    const direction = Math.sign(last.width - first.width);
    for (const index of samples.positions.keys()) {
      const current = samples.positions[index];
      const previous = samples.positions[index - 1];
      if (!current) throw new Error("A sampled position is required");
      if (!previous) continue;
      expect(current.centre).toBeCloseTo(first.centre, 0);
      expect((current.width - previous.width) * direction).toBeGreaterThanOrEqual(-0.1);
      expect(current.width).toBeGreaterThanOrEqual(Math.min(first.width, last.width) - 0.1);
      expect(current.width).toBeLessThanOrEqual(Math.max(first.width, last.width) + 0.1);
    }
    expect(last.centre).toBeCloseTo(samples.barCentre, 0);
    await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-view-transitioning");
  }
});

test("a translated navigation item visibly interpolates its own width", async ({ page }) => {
  await page.goto("/about");
  await page.evaluate(() => document.fonts.ready);
  await expect(page.locator(".site-theme-control .ui-segmented-control__slider")).toHaveAttribute(
    "data-ready",
    "true",
  );
  const result = await page.evaluate(async () => {
    const element = document.querySelector('.site-navigation .ui-tabs__tab[aria-selected="true"]');
    const english = document.querySelector<HTMLButtonElement>('button[aria-label="English"]');
    if (!element || !english) {
      throw new Error("The navigation item and language control are required");
    }
    const before = element.getBoundingClientRect().width;
    english.click();
    for (let frame = 0; frame < 90; frame += 1) {
      const animation = element.getAnimations().find((candidate) => {
        const effect = candidate.effect;
        return (
          effect instanceof KeyframeEffect && effect.getKeyframes().some((key) => "width" in key)
        );
      });
      if (animation) {
        animation.pause();
        const duration = Number(animation.effect?.getComputedTiming().duration);
        const [start, middle, end] = [0, 0.5, 1].map((progress) => {
          animation.currentTime = duration * progress;
          return element.getBoundingClientRect().width;
        });
        if (start === undefined || middle === undefined || end === undefined) {
          throw new Error("The width trajectory is incomplete");
        }
        animation.finish();
        return { before, start, middle, end };
      }
      await new Promise(requestAnimationFrame);
    }
    throw new Error("Only the shell changed size; the actual link did not animate");
  });
  expect(result.start).toBeCloseTo(result.before, 0);
  expect(result.middle).toBeGreaterThan(Math.min(result.start, result.end));
  expect(result.middle).toBeLessThan(Math.max(result.start, result.end));
});

test("the sticky header stays above the docked terminal card on short viewports", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 480 });
  await page.goto("/");
  await skipIntro(page);

  const result = await page.evaluate(async () => {
    const scroller = document.scrollingElement;
    if (!scroller) throw new Error("The document scroller is required");
    document.documentElement.style.scrollBehavior = "auto";
    window.scrollTo({ top: scroller.scrollHeight, behavior: "instant" });
    await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    const header = document.querySelector<HTMLElement>(".site-header");
    const card = document.querySelector<HTMLElement>(".xca-terminal-window");
    if (!header || !card) throw new Error("The header and the terminal card are required");
    const headerRect = header.getBoundingClientRect();
    const cardRect = card.getBoundingClientRect();
    const x = Math.round(Math.max(headerRect.left + 30, cardRect.left + 40));
    const y = Math.round(headerRect.top + headerRect.height / 2);
    const hit = document.elementFromPoint(x, y);
    return {
      x,
      y,
      overlapped: cardRect.top < headerRect.bottom,
      headerOnTop: !!hit?.closest(".site-header"),
      cardOnTop: !!hit?.closest(".xca-terminal-window"),
    };
  });

  expect(result.overlapped).toBe(true);
  expect(result.headerOnTop).toBe(true);
  expect(result.cardOnTop).toBe(false);
});
