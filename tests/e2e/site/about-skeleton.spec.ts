import { expect, type Page, test } from "@playwright/test";
import { useBriefEntry } from "../support/entry";

// These tests pin content and image loading states plus the geometry around them.
// 这些用例固定正文与图片的加载状态及其周围几何。

const contentQuery = "**/api/documents/about";
const bannerImage =
  '<svg xmlns="http://www.w3.org/2000/svg" width="2172" height="724"><rect width="2172" height="724" fill="gray"/></svg>';

test.beforeEach(async ({ page }) => {
  await useBriefEntry(page);
  await page.route("**/xca-banner-*.webp", (route) =>
    route.fulfill({ contentType: "image/svg+xml", body: bannerImage }),
  );
});

async function delayContentQuery(page: Page, milliseconds: number) {
  await page.route(contentQuery, async (route) => {
    await new Promise((resolve) => setTimeout(resolve, milliseconds));
    await route.fulfill({ response: await route.fetch() });
  });
}

test("navigating to the about page shows a card-shaped skeleton before the content", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("tab", { name: "关于学社", exact: true })).toBeVisible();
  await delayContentQuery(page, 900);

  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  const card = page.locator(".about-card");
  await expect(card).toBeVisible();
  await expect(card).toHaveAttribute("aria-busy", "true");
  await expect(card.locator(".about-card__skeleton-column")).toHaveCount(2);
  await expect(card.locator(".about-card__banner-skeleton")).toBeVisible();
  await expect(card.getByRole("img")).toHaveCount(0);

  const pendingBox = await card.boundingBox();
  if (!pendingBox) throw new Error("Pending card bounding box is missing");

  await expect(card).toHaveAttribute("aria-busy", "false", { timeout: 10_000 });
  await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
  await expect(card.locator(".about-card__skeleton-column")).toHaveCount(0);

  const settledBox = await card.boundingBox();
  if (!settledBox) throw new Error("Settled card bounding box is missing");
  // The skeleton mirrors the block layout, so the swap must not reflow the page.
  // 骨架沿用区块布局，替换内容时不应让页面重排。
  expect(Math.abs(settledBox.height - pendingBox.height)).toBeLessThanOrEqual(240);
});

test("the banner keeps its own skeleton until the selected image loads", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  const { promise: imageGate, resolve: releaseImage } = Promise.withResolvers<void>();
  await page.route("**/xca-banner-light.webp", async (route) => {
    await imageGate;
    await route.fulfill({ contentType: "image/svg+xml", body: bannerImage });
  });

  await page.goto("/about", { waitUntil: "domcontentloaded" });
  const card = page.locator(".about-card");
  const banner = card.locator(".about-card__banner");
  const skeleton = banner.locator(".about-card__banner-skeleton--light");
  try {
    await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
    await expect(card).toHaveAttribute("aria-busy", "false");
    await expect(skeleton).toBeVisible();
    await expect(banner.locator(".about-card__banner-skeleton--dark")).toBeHidden();
    await expect(banner.locator(".about-card__banner-light")).toBeHidden();
  } finally {
    releaseImage();
  }

  await expect(skeleton).toHaveCount(0);
  await expect
    .poll(() =>
      banner
        .locator(".about-card__banner-light")
        .evaluate((image: HTMLImageElement) => image.naturalWidth),
    )
    .toBeGreaterThan(0);
});

test("switching the about locale lands on the new language content without a skeleton", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/about");
  await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
  const card = page.locator(".about-card");
  await expect(card).toHaveAttribute("aria-busy", "false");

  // Both languages arrive with the first query, so a delayed endpoint must not be hit again and
  // the card keeps its content instead of dropping back to the skeleton.
  // 两种语言随首次查询一起返回，被延迟的接口不应再次被请求，卡片保留正文而不退回骨架。
  await delayContentQuery(page, 900);
  await page.getByRole("radio", { name: "English", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "About us" })).toBeVisible();
  await expect(card).toHaveAttribute("aria-busy", "false");
  await expect(card.locator(".about-card__skeleton-column")).toHaveCount(0);
  await expect(card.locator(".about-card__layer")).toHaveCSS("opacity", "1");
});

test("rapid locale reversal preserves the live about article and commits the last language", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/about");
  const card = page.locator(".about-card");
  await expect(card).toHaveAttribute("aria-busy", "false");
  await expect(page.getByRole("radio", { name: "中文" })).toBeChecked();
  await expect(
    page.locator("[data-variant=language] .ui-segmented-control__slider"),
  ).toHaveAttribute("data-ready", "true");
  const languages = page.getByRole("radiogroup", { name: /^(语言|Language)$/ });
  const chinese = languages.getByRole("radio", { name: "中文" });
  const english = languages.getByRole("radio", { name: "English" });
  await english.evaluate((button) => (button as HTMLButtonElement).click());
  await expect(english).toBeChecked();
  await chinese.evaluate((button) => (button as HTMLButtonElement).click());
  await expect(chinese).toBeChecked();
  await english.evaluate((button) => (button as HTMLButtonElement).click());
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-appearance-motion");
  await expect(page.getByRole("heading", { level: 1, name: "About us" })).toBeVisible();
  await expect(card).toHaveAttribute("aria-busy", "false");
  await expect(card.locator(".about-card__layer")).toHaveCount(1);
});

test("the action links resize with their new label instead of snapping", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/about");
  const links = page.locator(".about-actions [data-surface]");
  await expect(links).toHaveCount(2);
  await expect(
    page.locator("[data-variant=language] .ui-segmented-control__slider"),
  ).toHaveAttribute("data-ready", "true");
  await page.evaluate(() => document.fonts.ready);
  const before = await links.evaluateAll((elements) =>
    elements.map((element) => Number.parseFloat(getComputedStyle(element).width)),
  );

  // The links are sampled before the copy swaps, then animate to the width the incoming label
  // needs, so the trailing link travels with the leading one instead of jumping to its offset.
  // 链接在文案替换前采样，再动画到新标签所需的宽度；后一个随前一个移动，而不是直接跳到新位置。
  const runs = await page.evaluate(async () => {
    const elements = [...document.querySelectorAll<HTMLElement>(".about-actions [data-surface]")];
    const widthRuns = () =>
      elements.map((element) =>
        element.getAnimations().find((animation) => {
          const effect = animation.effect;
          return (
            effect instanceof KeyframeEffect &&
            effect.getKeyframes().some((frame) => typeof frame.width === "string")
          );
        }),
      );
    const option = [...document.querySelectorAll<HTMLElement>(".site-header [role=radio]")].find(
      (candidate) => candidate.textContent?.trim() === "EN",
    );
    option?.click();
    const deadline = performance.now() + 3000;
    while (performance.now() < deadline) {
      const animations = widthRuns();
      if (animations.every((animation) => animation !== undefined)) {
        return animations.map((animation) => {
          const effect = animation?.effect;
          if (!(effect instanceof KeyframeEffect)) return null;
          return {
            duration: Number(effect.getComputedTiming().duration),
            widths: effect.getKeyframes().map((frame) => String(frame.width)),
          };
        });
      }
      await new Promise(requestAnimationFrame);
    }
    return null;
  });

  if (!runs) throw new Error("Both action links must run one width animation");
  for (const [index, run] of runs.entries()) {
    if (!run) throw new Error("The width animation must expose its keyframes");
    expect(run.duration).toBeGreaterThan(0);
    expect(run.widths).toHaveLength(2);
    // The run starts where the link stood before the swap, not at the destination width.
    // 动画从替换前的宽度起步，而不是从终点开始。
    expect(Math.abs(Number.parseFloat(run.widths[0] ?? "") - (before[index] ?? 0))).toBeLessThan(1);
    expect(run.widths[1]).not.toBe(run.widths[0]);
  }
  await expect(page.getByRole("heading", { level: 1, name: "About us" })).toBeVisible();
});

const aboutCardSelectors = [
  ".about-hero__carrier",
  ".about-values__carrier",
  ".about-values__breakout",
  ".about-topic--primary",
  ".about-topic--secondary",
  ".about-participate__carrier",
  ".about-participate__dock",
];

async function observeCardSizeMotion(selectors: readonly string[]) {
  const hasSizeAnimation = (element: HTMLElement | null) =>
    (element?.getAnimations() ?? []).some((animation) => {
      const effect = animation.effect;
      return (
        effect instanceof KeyframeEffect &&
        effect
          .getKeyframes()
          .some((frame) => typeof frame.height === "string" || typeof frame.width === "string")
      );
    });
  const option = [...document.querySelectorAll<HTMLElement>(".site-header [role=radio]")].find(
    (candidate) => candidate.textContent?.trim() === "EN",
  );
  option?.click();
  const seen = new Set<string>();
  const deadline = performance.now() + 3000;
  while (performance.now() < deadline && seen.size < 3) {
    for (const selector of selectors) {
      if (hasSizeAnimation(document.querySelector<HTMLElement>(selector))) seen.add(selector);
    }
    if (seen.size < 3) await new Promise(requestAnimationFrame);
  }
  return [...seen];
}

test("about chapter cards animate smoothly with shared size motion on locale switch", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/");
  await page.keyboard.press("Escape");
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
  await expect(page.locator("[data-about-chapter]")).toHaveCount(4);
  await expect(
    page.locator("[data-variant=language] .ui-segmented-control__slider"),
  ).toHaveAttribute("data-ready", "true");
  await page.evaluate(() => document.fonts.ready);

  // Switching locale after client navigation must animate chapter cards, not only action buttons.
  // 客户端导航后切换语言必须让各章卡片同步播放尺寸动效，而不是只动操作按钮。
  const seen = await page.evaluate(observeCardSizeMotion, aboutCardSelectors);
  await expect(page.getByRole("heading", { level: 1, name: "About us" })).toBeVisible();
  expect(seen.length).toBeGreaterThanOrEqual(3);
});

test("loaded content replaces the skeleton without painting both layers", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/");
  await page.keyboard.press("Escape");
  await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
  const query = Promise.withResolvers<void>();
  await page.route(contentQuery, async (route) => {
    await query.promise;
    await route.fulfill({ response: await route.fetch() });
  });
  const card = page.locator(".about-card");
  const values = card.locator(".about-chapter--values");
  const carrier = values.locator(".about-values__carrier");
  const opacity = () => carrier.evaluate((element) => Number(getComputedStyle(element).opacity));
  let skeletonTop = 0;
  let minHeightDuringHandoff = Number.POSITIVE_INFINITY;
  try {
    await page.getByRole("tab", { name: "关于学社", exact: true }).click();
    await expect(card).toHaveAttribute("aria-busy", "true");
    await expect(card.locator(".about-card__layer:has(h1)")).toHaveCount(0);
    await expect(page.locator("html")).not.toHaveAttribute("data-xca-route-capture");
    await page.evaluate(() => document.fonts.ready.then(() => undefined));
    await expect.poll(opacity).toBeLessThan(0.1);
    skeletonTop = await values.evaluate((element) => element.getBoundingClientRect().top);
    await values.evaluate((element) => element.scrollIntoView({ behavior: "instant" }));
    await expect(carrier).toHaveCSS("opacity", "1");
    await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
    await expect.poll(opacity).toBeLessThan(0.1);
    // Track minimum card height across the skeleton-to-content handoff so MDCRenderer never
    // collapses the article and pulls the footer upward for a frame.
    // 在骨架切入正文期间记录卡片最小高度，确保 MDCRenderer 不会使文章塌陷并把页脚顶上来。
    await page.evaluate(() => {
      const target = document.querySelector<HTMLElement>(".about-card");
      if (!target) return;
      let min = target.getBoundingClientRect().height;
      const sample = () => {
        if (!target.isConnected) return;
        min = Math.min(min, target.getBoundingClientRect().height);
        Object.assign(window, { __aboutMinHeight: min });
        if (target.getAttribute("aria-busy") === "true" || !target.querySelector("h1")) {
          requestAnimationFrame(sample);
        }
      };
      requestAnimationFrame(sample);
    });
  } finally {
    query.resolve();
  }
  await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
  await expect(card).toHaveAttribute("aria-busy", "false");
  await expect(card.locator(".about-card__content--skeleton")).toHaveCount(0);
  await expect(card.locator(".about-card__layer")).toHaveCSS("opacity", "1");
  await expect.poll(opacity).toBeLessThan(0.1);
  const contentTop = await values.evaluate((element) => element.getBoundingClientRect().top);
  expect(Math.abs(contentTop - skeletonTop)).toBeLessThan(8);
  minHeightDuringHandoff = await page.evaluate(
    () => (window as unknown as { __aboutMinHeight?: number }).__aboutMinHeight ?? 0,
  );
  expect(minHeightDuringHandoff).toBeGreaterThan(600);
});

test("the banner is hidden until it replaces the skeleton", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  const image = Promise.withResolvers<void>();
  await page.route("**/xca-banner-light.webp", async (route) => {
    await image.promise;
    await route.fulfill({ contentType: "image/svg+xml", body: bannerImage });
  });
  const skeleton = page.locator(".about-card__banner-skeleton--light");
  try {
    await page.goto("/about", { waitUntil: "domcontentloaded" });
    await expect(skeleton).toBeVisible();
    await expect(page.locator(".about-card__banner-light")).toBeHidden();
  } finally {
    image.resolve();
  }
  await expect(page.locator(".about-card__banner-light")).toBeVisible();
  await expect(skeleton).toHaveCount(0);
});

test("banner loading settles independently when the theme changes", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  const light = Promise.withResolvers<void>();
  const dark = Promise.withResolvers<void>();
  await page.route("**/xca-banner-*.webp", async (route) => {
    await (route.request().url().includes("-dark.webp") ? dark.promise : light.promise);
    await route.fulfill({ contentType: "image/svg+xml", body: bannerImage });
  });
  try {
    await page.goto("/about", { waitUntil: "domcontentloaded" });
    const banner = page.locator(".about-card__banner");
    const lightSkeleton = banner.locator(".about-card__banner-skeleton--light");
    const darkSkeleton = banner.locator(".about-card__banner-skeleton--dark");
    await expect(lightSkeleton).toBeVisible();
    await page.getByRole("radio", { name: "深色", exact: true }).click();
    await expect(darkSkeleton).toBeVisible();
    await expect(lightSkeleton).toBeHidden();
    light.resolve();
    await expect(lightSkeleton).toHaveCount(0);
    await expect(darkSkeleton).toBeVisible();
    dark.resolve();
    await expect(darkSkeleton).toHaveCount(0);
  } finally {
    light.resolve();
    dark.resolve();
  }
});

test("a failed banner removes its loading skeleton", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await page.route("**/xca-banner-light.webp", (route) => route.abort());
  await page.goto("/about", { waitUntil: "domcontentloaded" });
  await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
  await expect(page.locator(".about-card__banner-skeleton--light")).toHaveCount(0);
});

test("a failed content query replaces the skeleton with an error page", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/");
  await page.route(contentQuery, (route) =>
    route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({ statusCode: 503, statusMessage: "Content unavailable" }),
    }),
  );
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await expect(page.locator(".about-card")).toHaveCount(0);
  await expect(page.locator("body")).toContainText("503");
  // The shell keeps navigation so a failed query never traps the visitor on an error page.
  // 站点外壳保留导航，查询失败不会把访客困在错误页上。
  await expect(page.getByRole("tab", { name: "门户首页", exact: true })).toBeVisible();
});
