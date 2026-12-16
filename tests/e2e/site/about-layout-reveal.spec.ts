import { expect, type Locator, type Page, test } from "@playwright/test";
import { useBriefEntry } from "../support/entry";

// Pin the about page's four-chapter breakout geometry, bidirectional scroll motion and fallbacks.
// 固定关于学社页面的四章破框几何、双向滚动渐入渐出视差与降级行为。

const bannerImage =
  '<svg xmlns="http://www.w3.org/2000/svg" width="2172" height="724"><rect width="2172" height="724" fill="gray"/></svg>';

test.beforeEach(async ({ page }) => {
  await useBriefEntry(page);
  await page.route("**/xca-banner-*.webp", (route) =>
    route.fulfill({ contentType: "image/svg+xml", body: bannerImage }),
  );
});

test("the banner opens from its own thumbnail and regains focus without a pointer ring", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/about");
  const trigger = page.locator(".about-card__banner-trigger");
  await trigger.focus();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(trigger).toBeFocused();
  await expect(trigger).toHaveCSS("outline-style", "solid");
  await trigger.locator("img:visible").evaluate((image: HTMLImageElement) => image.decode());

  await trigger.click();
  const preview = page.getByRole("dialog");
  await expect(preview).toBeVisible();
  await expect(preview).toHaveAttribute("data-neoverse-image-preview-shared", "");
  await expect(preview.locator(".ui-image-preview__toolbar")).toHaveCSS(
    "backdrop-filter",
    /blur\(/,
  );
  const zoomIn = preview.getByRole("button").nth(1);
  await zoomIn.focus();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(zoomIn).toHaveCSS("outline-style", "solid");
  await zoomIn.click();
  await expect(zoomIn).toHaveCSS("outline-style", "none");
  const image = preview.getByRole("img");
  await expect(image).toHaveCSS("transform", "matrix(1.5, 0, 0, 1.5, 0, 0)");
  const photo = await image.boundingBox();
  if (!photo) throw new Error("The banner must be laid out before dragging");
  const x = photo.x + photo.width / 2;
  const y = photo.y + photo.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 32, y + 24, { steps: 5 });
  await page.mouse.up();
  await expect(image).toHaveCSS("transform", "matrix(1.5, 0, 0, 1.5, 32, 24)");

  await preview.getByRole("button").last().click();
  await expect(preview).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(trigger).toHaveCSS("outline-style", "none");
});

test("closing the banner holds the page still and clips the return below the sticky header", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "no-preference" });
  await page.goto("/about");
  const banner = page.locator(".about-card__banner");
  const trigger = banner.locator(".about-card__banner-trigger");
  await trigger.locator("img:visible").evaluate((image: HTMLImageElement) => image.decode());

  await banner.evaluate((card) =>
    window.scrollTo({ top: scrollY + card.getBoundingClientRect().top - 10, behavior: "instant" }),
  );
  await expect(page.locator(".site-header-wrap")).toHaveClass(/site-header-wrap--floating/);
  const headerBottom = await page
    .locator(".site-header")
    .evaluate((header) => header.getBoundingClientRect().bottom);
  const bannerTopBeforeClick = await banner.evaluate((card) => card.getBoundingClientRect().top);
  const scrollBeforeClick = await page.evaluate(() => window.scrollY);

  await trigger.click({ position: { x: 40, y: 180 } });
  const preview = page.getByRole("dialog");
  await expect(preview).toBeVisible();
  const image = preview.getByRole("img");
  await image.evaluate((element: HTMLElement) => {
    const animate = element.animate.bind(element);
    element.animate = (...args) => {
      const animation = animate(...args);
      animation.pause();
      return animation;
    };
  });

  await preview.getByRole("button").last().click();
  await page.mouse.wheel(0, 550);
  const visibleReturnTop = await image.evaluate(async (element: HTMLElement) => {
    const motion = element
      .getAnimations()
      .find((candidate) => !(candidate instanceof CSSTransition));
    if (!motion) throw new Error("The closing banner preview must animate");
    // Let the browser apply the wheel input while the return is still paused.
    // 在收回动画暂停期间等待浏览器处理滚轮输入。
    const { promise, resolve } = Promise.withResolvers<void>();
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
    await promise;
    motion.currentTime = Number(motion.effect?.getComputedTiming().endTime ?? 0);
    const rect = element.getBoundingClientRect();
    const inset = Number.parseFloat(
      getComputedStyle(element).clipPath.match(/inset\(([\d.-]+)px/)?.[1] ?? "0",
    );
    return rect.top + inset * (rect.height / Math.max(1, element.offsetHeight));
  });
  expect(visibleReturnTop).toBeGreaterThanOrEqual(headerBottom - 1);
  expect(await page.evaluate(() => window.scrollY)).toBe(scrollBeforeClick);

  await image.evaluate((element) => {
    for (const motion of element.getAnimations()) motion.finish();
  });
  await expect(preview).toBeHidden();
  expect(
    Math.abs(
      (await banner.evaluate((card) => card.getBoundingClientRect().top)) - bannerTopBeforeClick,
    ),
  ).toBeLessThan(1.5);

  await page.mouse.wheel(0, 550);
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(scrollBeforeClick);
});

test("scrolling the banner leaves no glass rim at its old position", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/about");
  await expect(page.locator("[data-neoverse-glass-chroma-canvas]")).toBeAttached();
  await expect(page.locator("dialog:modal")).toHaveCount(0);

  const banner = page.locator(".about-card__banner");
  const frame = await banner.evaluate(async (card) => {
    const { promise, resolve } = Promise.withResolvers<number>();
    requestAnimationFrame(resolve);
    await promise;
    const canvas = document.querySelector<HTMLCanvasElement>("[data-neoverse-glass-chroma-canvas]");
    const context = canvas?.getContext("2d");
    if (!canvas || !context) throw new Error("Missing light glass edge canvas");
    const { left, top } = card.getBoundingClientRect();
    // Sample the old box in the same frame that scroll moves the surface.
    // 滚动移走卡片的同一帧，读取原位置是否还有残留边缘。
    window.scrollTo({ top: 48, behavior: "instant" });
    const scale = canvas.width / canvas.clientWidth;
    const pixels = context.getImageData(
      Math.round((left + 40) * scale),
      Math.round(top * scale),
      Math.ceil(160 * scale),
      Math.ceil(8 * scale),
    ).data;
    return {
      travel: top - card.getBoundingClientRect().top,
      staleRim: pixels.some((alpha, index) => index % 4 === 3 && alpha > 0),
    };
  });
  expect(frame.travel).toBeGreaterThan(20);
  expect(frame.staleRim).toBe(false);
  expect(await banner.evaluate((card) => getComputedStyle(card, "::before").display)).toBe("block");
});

test("the CA logo's rotated glass rim remains behind the floating header", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await page.goto("/about");
  await expect(page.locator("[data-neoverse-glass-chroma-canvas]")).toBeAttached();
  const mark = page.locator(".about-values__mark");
  await mark.evaluate((card) =>
    window.scrollTo({ top: scrollY + card.getBoundingClientRect().top - 30, behavior: "instant" }),
  );
  await expect(page.locator(".site-header-wrap")).toHaveClass(/site-header-wrap--floating/);

  const overlap = await mark.evaluate(async (card) => {
    const { promise, resolve } = Promise.withResolvers<void>();
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
    await promise;
    const header = document.querySelector(".site-header");
    const canvas = document.querySelector<HTMLCanvasElement>("[data-neoverse-glass-chroma-canvas]");
    const context = canvas?.getContext("2d");
    if (!header || !canvas || !context) {
      throw new Error("Missing header or light glass edge canvas");
    }
    const bounds = header.getBoundingClientRect();
    const markBounds = card.getBoundingClientRect();
    const center = markBounds.left + markBounds.width / 2;
    const scale = canvas.width / canvas.clientWidth;
    // Sample well inside the header, where its own rim cannot contribute pixels.
    // 只读取顶栏内部，避开顶栏自身的玻璃边缘。
    const pixels = context.getImageData(
      Math.round((center - 34) * scale),
      Math.round((bounds.top + 9) * scale),
      Math.ceil(68 * scale),
      Math.ceil((bounds.height - 18) * scale),
    ).data;
    return {
      crossesHeader: markBounds.top < bounds.bottom && markBounds.bottom > bounds.bottom,
      headerOnTop: header.contains(
        document.elementFromPoint(center, bounds.top + bounds.height / 2),
      ),
      overlayRim: pixels.some((alpha, index) => index % 4 === 3 && alpha > 0),
    };
  });

  expect(overlap).toEqual({ crossesHeader: true, headerOnTop: true, overlayRim: false });
  expect(await mark.evaluate((card) => getComputedStyle(card, "::before").display)).toBe("block");
});

test("opening the banner preview keeps the thumbnail rim behind the sticky header", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await page.goto("/about");
  const banner = page.locator(".about-card__banner");
  const trigger = banner.getByRole("button");
  await trigger.locator("img:visible").evaluate((image: HTMLImageElement) => image.decode());
  const topLayerAtRim = () =>
    banner.evaluate((card) => {
      const { left, top } = card.getBoundingClientRect();
      return document.elementFromPoint(left + 40, top + 4)?.closest("header, dialog")?.localName;
    });
  const rimFilter = () =>
    banner.evaluate((card) => getComputedStyle(card, "::before").backdropFilter);

  await expect.poll(rimFilter).toMatch(/brightness\(/);
  expect(await topLayerAtRim()).toBeUndefined();
  await banner.evaluate((card) =>
    window.scrollTo({ top: scrollY + card.getBoundingClientRect().top - 29, behavior: "instant" }),
  );
  await expect.poll(topLayerAtRim).toBe("header");

  await trigger.click();
  const preview = page.getByRole("dialog");
  await expect(preview).toBeVisible();
  expect(await topLayerAtRim()).toBe("dialog");
  expect(await rimFilter()).toBe("none");

  await page.keyboard.press("Escape");
  await expect(preview).toBeHidden();
  expect(await topLayerAtRim()).toBe("header");
  await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
  await expect.poll(rimFilter).toMatch(/brightness\(/);
  expect(await topLayerAtRim()).toBeUndefined();
});

test("each chapter separates carrier clipping from breakout planes without overflow", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");

  const geometry = await page.evaluate(() => {
    const banner = document.querySelector<HTMLElement>(".about-card__banner");
    const heroCarrier = document.querySelector<HTMLElement>(".about-hero__carrier");
    const heroHeading = document.querySelector<HTMLElement>(".about-hero__content > h1");
    const valuesCarrier = document.querySelector<HTMLElement>(".about-values__carrier");
    const valuesBreakout = document.querySelector<HTMLElement>(".about-values__breakout");
    const valuesMark = document.querySelector<HTMLElement>(".about-values__mark");
    const topicPrimary = document.querySelector<HTMLElement>(".about-topic--primary");
    const topicSecondary = document.querySelector<HTMLElement>(".about-topic--secondary");
    const closeCarrier = document.querySelector<HTMLElement>(".about-participate__carrier");
    const closeDock = document.querySelector<HTMLElement>(".about-participate__dock");
    if (
      !banner ||
      !heroCarrier ||
      !heroHeading ||
      !valuesCarrier ||
      !valuesBreakout ||
      !valuesMark ||
      !topicPrimary ||
      !topicSecondary ||
      !closeCarrier ||
      !closeDock
    ) {
      return null;
    }
    return {
      overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      banner: banner.getBoundingClientRect(),
      heroCarrier: heroCarrier.getBoundingClientRect(),
      heroHeading: heroHeading.getBoundingClientRect(),
      valuesCarrier: valuesCarrier.getBoundingClientRect(),
      valuesBreakout: valuesBreakout.getBoundingClientRect(),
      valuesMark: valuesMark.getBoundingClientRect(),
      topicPrimary: topicPrimary.getBoundingClientRect(),
      topicSecondary: topicSecondary.getBoundingClientRect(),
      closeCarrier: closeCarrier.getBoundingClientRect(),
      closeDock: closeDock.getBoundingClientRect(),
    };
  });

  if (!geometry) throw new Error("All four about chapters and breakout planes are required");
  expect(geometry.overflowX).toBeLessThanOrEqual(1);
  // The banner crosses the hero carrier, but the title stays inside the reading inset.
  // 横幅越过首章承载卡，标题仍留在阅读内边距。
  expect(geometry.banner.top).toBeLessThan(geometry.heroCarrier.top - 8);
  expect(geometry.banner.right).toBeGreaterThan(geometry.heroCarrier.right + 8);
  expect(geometry.heroHeading.left).toBeGreaterThan(geometry.heroCarrier.left + 16);
  expect(geometry.heroHeading.right).toBeLessThan(geometry.heroCarrier.right - 16);
  expect(geometry.valuesBreakout.left).toBeLessThan(geometry.valuesCarrier.left - 8);
  expect(geometry.valuesMark.top).toBeLessThan(geometry.valuesCarrier.top - 8);
  expect(geometry.valuesMark.right).toBeGreaterThan(geometry.valuesCarrier.right + 8);
  expect(geometry.valuesMark.left).toBeGreaterThan(geometry.valuesBreakout.right);
  // Chapter 3: dual topics stagger vertically on desktop.
  // 第三章：双栏主题在桌面端形成纵向高低错落。
  expect(geometry.topicSecondary.top).toBeGreaterThan(geometry.topicPrimary.top + 16);
  // Chapter 4: action dock extends past the bottom-right corner of the closing carrier.
  // 第四章：底部操作底座从收束承载卡右下角探出。
  expect(geometry.closeDock.right).toBeGreaterThan(geometry.closeCarrier.right + 8);
  expect(geometry.closeDock.bottom).toBeGreaterThan(geometry.closeCarrier.bottom + 8);
});

test("a native scroll jump settles the last chapter and reversing restores the hero", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 700 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "no-preference" });
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  const hero = page.locator(".about-chapter--hero");
  const closeDock = page.locator(".about-participate__dock");
  const railLinks = page.locator(".about-rail a");
  await expect(hero).toHaveAttribute("data-about-phase", "active");
  await expect(railLinks.first()).toHaveAttribute("aria-current", "location");
  await page.evaluate(() =>
    window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "instant" }),
  );
  await expect(hero).toHaveAttribute("data-about-phase", "exiting");
  await expect(closeDock).toHaveCSS("opacity", "1");
  await expect(closeDock).toHaveCSS("translate", "0px");
  await expect(railLinks.last()).toHaveAttribute("aria-current", "location");
  await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
  await expect(hero).toHaveAttribute("data-about-phase", "active");
  await expect(railLinks.first()).toHaveAttribute("aria-current", "location");
});

test("hidden planes stop updating and resume at the same position on reverse scroll", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 720 });
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/about");
  const hero = page.locator("#about-hero");
  const banner = page.locator(".about-card__banner");
  const values = page.locator("#about-values");
  const mark = page.locator(".about-values__mark");
  await expect(hero).toHaveAttribute("data-about-phase", "active");
  await page.evaluate(() => document.fonts.ready);
  await expect(mark).toHaveCSS("opacity", "0");
  const hidden = await mark.getAttribute("style");

  await page.evaluate(() => window.scrollTo({ top: 48, behavior: "instant" }));
  await expect.poll(() => verticalTravel(banner)).toBeLessThan(0);
  await expect(mark).toHaveCSS("opacity", "0");
  expect(await mark.getAttribute("style")).toBe(hidden);
  const visible = await banner.getAttribute("style");

  await moveChapter(values, 0.25);
  await expect(mark).toHaveCSS("opacity", "1");
  await expect(banner).not.toBeInViewport();
  const offscreen = await banner.getAttribute("style");
  const angle = await mark.evaluate((element) => getComputedStyle(element).rotate);
  await moveChapter(values, 0.18);
  await expect(mark).not.toHaveCSS("rotate", angle);
  expect(await banner.getAttribute("style")).toBe(offscreen);

  await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
  await expect(banner).toHaveCSS("translate", "0px");
  await expect(mark).toHaveCSS("opacity", "0");
  await page.evaluate(() => window.scrollTo({ top: 48, behavior: "instant" }));
  await expect.poll(() => banner.getAttribute("style")).toBe(visible);
});

test("navigating from home keeps the glass TOC rail sticky and synced while scrolling", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/");
  await page.keyboard.press("Escape");
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  await expect(page.locator("body")).toHaveCSS("background-image", "none");
  await expect(page.locator(".about-backdrop")).toHaveCSS("background-image", /radial-gradient/);

  const railPanel = page.locator(".about-rail__panel");
  const railLinks = railPanel.locator("a");
  await expect(railPanel).toHaveAttribute("data-surface", "auto");
  await expect(railLinks.first()).toHaveAttribute("aria-current", "location");

  await page.evaluate(() =>
    window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "instant" }),
  );
  await expect(railLinks.last()).toHaveAttribute("aria-current", "location");
  const stuckTop = await railPanel.evaluate((element) => element.getBoundingClientRect().top);
  expect(stuckTop).toBeGreaterThanOrEqual(60);
  expect(stuckTop).toBeLessThanOrEqual(220);

  await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
  await expect(railLinks.first()).toHaveAttribute("aria-current", "location");
});

test("the rail selection plate stays on its active row after entering from a scrolled home", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/");
  await page.keyboard.press("Escape");
  await page.evaluate(() =>
    window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "instant" }),
  );
  await expect(page.locator(".site-header-wrap")).toHaveClass(/site-header-wrap--floating/);
  // Record the first selected chapter before the router can correct a stale home scroll offset.
  // 在路由归顶前记录首次选中的章节，防止首页滚动位置触发多余的目录动画。
  await page.evaluate(() => {
    const observer = new MutationObserver(() => {
      const first = document.querySelector('.about-rail a[aria-current="location"]');
      if (!first) return;
      Reflect.set(window, "firstAboutChapter", first.getAttribute("href"));
      observer.disconnect();
    });
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["aria-current"],
    });
  });
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
  expect(await page.evaluate(() => Reflect.get(window, "firstAboutChapter"))).toBe("#about-hero");

  // The entrance rises each label; the plate must remain on the stationary row that contains it.
  // 入场只上浮标签，选中底板必须留在承载它的静止行上。
  await page.evaluate(async () => {
    const rail = document.querySelector(".about-rail");
    if (!rail) throw new Error("The chapter rail is required");
    for (let frame = 0; frame < 240; frame += 1) {
      const moving = [...rail.querySelectorAll(".ui-navigation-item__label")].some(
        (label) => label.getAnimations().length > 0,
      );
      if (!moving) return;
      const { promise, resolve } = Promise.withResolvers<void>();
      requestAnimationFrame(() => resolve());
      await promise;
    }
    throw new Error("The rail entrance motion did not settle");
  });

  const offset = await page.evaluate(() => {
    const active = document.querySelector<HTMLElement>(".about-rail .ui-navigation-item--active");
    const plate = document.querySelector<HTMLElement>(".about-rail .ui-navigation-selection");
    if (!active || !plate) {
      throw new Error("The active rail row and its selection plate are required");
    }
    const row = active.getBoundingClientRect();
    const selection = plate.getBoundingClientRect();
    return {
      x: selection.left - row.left,
      y: selection.top - row.top,
      width: selection.width - row.width,
      height: selection.height - row.height,
    };
  });
  expect(Math.abs(offset.x)).toBeLessThan(1);
  expect(Math.abs(offset.y)).toBeLessThan(1);
  expect(Math.abs(offset.width)).toBeLessThan(1);
  expect(Math.abs(offset.height)).toBeLessThan(1);
});

test("reduced motion keeps every chapter static and narrow viewports remain free of overflow", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 700 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");

  const result = await page.evaluate(() => {
    const layers = [...document.querySelectorAll<HTMLElement>("[data-about-depth]")];
    return {
      count: layers.length,
      allFullOpacity: layers.every((layer) => Number(getComputedStyle(layer).opacity) === 1),
      allUntransformed: layers.every((layer) => getComputedStyle(layer).translate === "none"),
      overflowX: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    };
  });

  expect(result.count).toBeGreaterThanOrEqual(8);
  expect(result.allFullOpacity).toBe(true);
  expect(result.allUntransformed).toBe(true);
  expect(result.overflowX).toBeLessThanOrEqual(1);
});

function moveChapter(chapter: Locator, fraction: number) {
  return chapter.evaluate((anchor, viewportFraction) => {
    window.scrollTo({
      top:
        window.scrollY + anchor.getBoundingClientRect().top - window.innerHeight * viewportFraction,
      behavior: "instant",
    });
  }, fraction);
}

function verticalTravel(layer: Locator) {
  return layer.evaluate((element) =>
    Number.parseFloat(getComputedStyle(element).translate.split(" ")[1] ?? "0"),
  );
}

function overflowingCopy(page: Page) {
  return page.evaluate(() => {
    const regions = [
      [".about-hero__content", ".about-hero__carrier"],
      [".about-values__head", ".about-values__carrier"],
      [".about-values__body", ".about-values__carrier"],
      [".about-values__breakout-inner", ".about-values__breakout"],
      [".about-topic--primary", ".about-topic--primary"],
      [".about-topic--secondary", ".about-topic--secondary"],
      [".about-participate__body", ".about-participate__carrier"],
      [".about-participate__dock", ".about-participate__dock"],
    ] as const;
    return regions
      .filter(([textSelector, surfaceSelector]) => {
        const copy = document.querySelector(textSelector);
        const surface = document.querySelector(surfaceSelector)?.getBoundingClientRect();
        if (!copy || !surface) return true;
        const walker = document.createTreeWalker(copy, NodeFilter.SHOW_TEXT);
        const range = document.createRange();
        let text = walker.nextNode();
        while (text) {
          if (text.textContent?.trim()) {
            range.selectNodeContents(text);
            if (
              [...range.getClientRects()].some(
                ({ left, right, top, bottom }) =>
                  left < Math.max(surface.left, 0) - 1 ||
                  right > Math.min(surface.right, window.innerWidth) + 1 ||
                  top < surface.top - 1 ||
                  bottom > surface.bottom + 1,
              )
            )
              return true;
          }
          text = walker.nextNode();
        }
        return false;
      })
      .map(([textSelector]) => textSelector);
  });
}

for (const { width, height, locale } of [
  { width: 320, height: 700, locale: "en" },
  { width: 1440, height: 900, locale: "zh-CN" },
]) {
  test(`reading stays within the surfaces during a visible entrance at ${width}px (${locale})`, async ({
    page,
    baseURL,
  }) => {
    await page.setViewportSize({ width, height });
    await page.emulateMedia({
      colorScheme: locale === "en" ? "dark" : "light",
      reducedMotion: "no-preference",
    });
    await page
      .context()
      .addCookies([{ name: "xca-locale", value: locale, url: baseURL ?? "http://localhost" }]);
    await page.goto("/about");
    await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");
    await page.evaluate(() => document.fonts.ready.then(() => undefined));

    const topics = page.locator('[data-about-chapter="topics"]');
    const primary = topics.locator(".about-topic--primary");
    await moveChapter(topics, 0.85);
    await expect.poll(() => verticalTravel(primary)).toBeGreaterThan(20);
    await expect
      .poll(() => primary.evaluate((element) => Number(getComputedStyle(element).opacity)))
      .toBeLessThan(0.85);

    if (width > 1000) {
      const values = page.locator('[data-about-chapter="values"]');
      const mark = values.locator(".about-values__mark");
      await moveChapter(values, 0.85);
      await expect.poll(() => verticalTravel(mark)).toBeLessThan(-20);
      await expect
        .poll(() => verticalTravel(values.locator(".about-values__carrier")))
        .toBeGreaterThan(20);
      await moveChapter(values, 0.38);
      await expect(values.locator(".about-values__carrier")).toHaveCSS("opacity", "1");
      await expect(values.locator(".about-values__carrier")).toHaveCSS("translate", "0px");
    }
    await moveChapter(topics, 0.38);
    await expect(primary).toHaveCSS("opacity", "1");
    await expect(primary).toHaveCSS("translate", "0px");
    expect(
      await page.evaluate(() => {
        const card = document.querySelector<HTMLElement>(".about-card");
        const headerWrap = document.querySelector<HTMLElement>(".site-header-wrap");
        const surfaces = [
          ...document.querySelectorAll<HTMLElement>(
            ".about-card [data-surface='auto'], .site-header",
          ),
        ].filter((surface) => surface.getClientRects().length);
        return (
          card?.getAttribute("data-neoverse-material") === null &&
          headerWrap?.getAttribute("data-neoverse-material") === null &&
          surfaces.length > 0
        );
      }),
    ).toBe(true);

    expect(await overflowingCopy(page)).toEqual([]);

    await moveChapter(topics, 0.85);
    await expect(topics).toHaveAttribute("data-about-phase", "entering");
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect(primary).toHaveCSS("opacity", "1");
    await expect(primary).toHaveCSS("translate", "none");
  });
}

test("light Aurora Glass avoids nested rail blur, pauses inert blur behind preview, and pixel-snaps parallax", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/about");
  await expect(page.locator(".about-card")).toHaveAttribute("aria-busy", "false");

  const railPanel = page.locator(".about-rail__panel");
  const railSelection = railPanel.locator(".ui-navigation-selection");
  await expect(railSelection).toHaveAttribute("data-ready", "true");
  await expect(railPanel).toHaveCSS("backdrop-filter", /blur\(/);
  await expect(railSelection).toHaveCSS("backdrop-filter", "none");
  await expect(railSelection).toHaveCSS("box-shadow", "none");

  const breakout = page.locator(".about-values__breakout");
  await moveChapter(page.locator('[data-about-chapter="values"]'), 0.45);
  const pixelError = await breakout.evaluate((element) => {
    const raw = Number.parseFloat(element.style.getPropertyValue("--about-layer-y") || "0");
    const physical = raw * window.devicePixelRatio;
    return Math.abs(physical - Math.round(physical));
  });
  expect(pixelError).toBeLessThan(0.01);

  await page.evaluate(() => window.scrollTo({ top: 0, behavior: "instant" }));
  const trigger = page.locator(".about-card__banner-trigger");
  await trigger.locator("img:visible").evaluate((image: HTMLImageElement) => image.decode());
  await trigger.click();
  const preview = page.getByRole("dialog");
  await expect(preview).toBeVisible();
  await expect(page.locator(".site-header")).toHaveCSS("backdrop-filter", "none");
  await expect(railPanel).toHaveCSS("backdrop-filter", "none");
  await expect(breakout).toHaveCSS("backdrop-filter", "none");
  await expect(preview.locator(".ui-image-preview__toolbar")).toHaveCSS(
    "backdrop-filter",
    /blur\(/,
  );

  await preview.getByRole("button").last().click();
  await expect(preview).toBeHidden();
  await expect(page.locator(".site-header")).toHaveCSS("backdrop-filter", /blur\(/);
  await expect(railPanel).toHaveCSS("backdrop-filter", /blur\(/);
  await expect(breakout).toHaveCSS("backdrop-filter", /blur\(/);
});
