import { expect, type Page, test } from "@playwright/test";
import { useBriefEntry } from "../support/entry";

test.beforeEach(async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
});

async function waitForPortal(page: Page) {
  await expect(page.locator("html")).toHaveClass(/\bui-scrollbar-target\b/);
}

test("the hall has localized SSR content and no terminal", async ({ request }) => {
  for (const [locale, title, details] of [
    ["zh-CN", "创意大厅", "作品详情"],
    ["en", "Vibe Hall", "Project details"],
  ]) {
    const response = await request.get("/vibe", { headers: { Cookie: `xca-locale=${locale}` } });
    expect(response.ok()).toBe(true);
    const html = await response.text();
    expect(html).toContain(`lang="${locale}"`);
    expect(html).toMatch(new RegExp(`<h1(?:\\s[^>]*)?>${title}</h1>`));
    expect(html).toContain(`Campus Atlas · ${details}`);
    expect(html).not.toContain('id="xca-command-input"');
    expect(html).not.toMatch(/<div[^>]*class="[^"]*\bvibe-hall-skeleton\b/);
  }
});

for (const width of [1440, 390]) {
  test(`pending hall content preserves the first row layout at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await page.goto("/about");
    await waitForPortal(page);
    await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
    const { promise: contentGate, resolve: releaseContent } = Promise.withResolvers<void>();
    await page.route("**/api/documents/vibe", async (route) => {
      await contentGate;
      await route.continue();
    });

    const frame = page.locator(".vibe-hall-frame");
    const skeleton = frame.locator(".vibe-hall-skeleton");
    const catalogue = page.getByRole("region", { name: "作品浏览" });
    const readPositions = () =>
      frame.evaluate((element) =>
        [
          ...element.querySelectorAll(`
          .vibe-hall__submit, .vibe-hall__category, .vibe-hall__search,
          .vibe-hall__grid > :first-child > :first-child
        `),
        ].map((item) => {
          const { x, y, width, height } = item.getBoundingClientRect();
          return [x, y, width, height];
        }),
      );
    let placeholderPositions: number[][];
    try {
      await page.getByRole("tab", { name: "创意大厅" }).click();
      await expect(frame).toHaveAttribute("aria-busy", "true");
      await expect(skeleton.locator(".vibe-hall__intro .ui-skeleton").first()).toBeVisible();
      await expect(skeleton.locator(".vibe-hall__grid > *")).toHaveCount(6);
      await expect(skeleton.locator(".ui-skeleton:not([data-effect='none'])")).toHaveCount(0);
      await expect(skeleton).toHaveAttribute("inert");
      await expect(catalogue).toHaveCount(0);
      await page.evaluate(() => document.fonts.ready);
      placeholderPositions = await readPositions();
      await frame.evaluate((element) => {
        const observer = new MutationObserver(() => {
          if (element.querySelectorAll(".vibe-hall").length > 1) {
            element.setAttribute("data-loading-overlap", "");
          }
          if (!element.querySelector(".vibe-hall-skeleton")) observer.disconnect();
        });
        observer.observe(element, { childList: true });
      });
    } finally {
      releaseContent();
    }
    await expect(frame).toHaveAttribute("aria-busy", "false");
    await expect(skeleton).toHaveCount(0);
    await expect(frame).not.toHaveAttribute("data-loading-overlap");
    await expect(catalogue.getByRole("article")).toHaveCount(6);
    await expect(frame.locator(".vibe-hall")).not.toHaveClass(/\bnv-enter-active\b/);
    await page.evaluate(() => document.fonts.ready);
    const loadedPositions = await readPositions();
    expect(placeholderPositions).toHaveLength(4);
    expect(loadedPositions).toHaveLength(4);
    for (const [index, position] of placeholderPositions.entries()) {
      for (const [coordinate, value] of position.entries()) {
        expect(Math.abs(value - loadedPositions[index][coordinate])).toBeLessThanOrEqual(2);
      }
    }
  });
}

test("returning to the cached hall during a route capture plays the shared rise without a skeleton", async ({
  page,
}) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.addInitScript(() => {
    const start = document.startViewTransition.bind(document);
    document.startViewTransition = (update) => {
      const transition = start(update);
      void transition.ready.then(
        () => {
          for (const animation of document.getAnimations()) {
            const effect = animation.effect;
            if (!(effect instanceof KeyframeEffect)) continue;
            if (!effect.pseudoElement?.startsWith("::view-transition")) continue;
            animation.pause();
          }
          document.documentElement.setAttribute("data-test-route-paused", "");
        },
        () => undefined,
      );
      return transition;
    };
  });
  await page.goto("/vibe");
  await waitForPortal(page);
  await page.getByRole("tab", { name: "关于学社" }).click();
  const root = page.locator("html");
  await expect(root).toHaveAttribute("data-test-route-paused", "");
  await page.evaluate(() => {
    document.addEventListener("transitionrun", (event) => {
      if (!(event.target instanceof HTMLElement) || event.propertyName !== "translate") return;
      if (event.target.matches('.vibe-hall[data-neoverse-motion="rise"]')) {
        document.documentElement.setAttribute("data-test-vibe-rise", "");
      }
    });
    const observer = new MutationObserver((records) => {
      for (const record of records) {
        for (const node of record.addedNodes) {
          if (!(node instanceof Element)) continue;
          if (node.matches(".vibe-hall-skeleton") || node.querySelector(".vibe-hall-skeleton")) {
            document.documentElement.dataset.vibeSkeletonMounted = "true";
            observer.disconnect();
          }
        }
      }
    });
    observer.observe(document.body, { childList: true, subtree: true });
  });
  await page.getByRole("tab", { name: "创意大厅" }).click();
  await expect(page.locator(".vibe-hall-frame")).toHaveAttribute("aria-busy", "false");
  await expect(page.getByRole("heading", { level: 1, name: "创意大厅" })).toBeVisible();
  await expect(page.locator(".vibe-hall-skeleton")).toHaveCount(0);
  await expect(root).not.toHaveAttribute("data-vibe-skeleton-mounted");
  await expect(root).toHaveAttribute("data-test-vibe-rise", "");
  await expect(root).not.toHaveAttribute("data-neoverse-view-transitioning");
});

test("navigation, keyboard filtering and language share the portal shell", async ({ page }) => {
  await page.goto("/about");
  await waitForPortal(page);
  await page.getByRole("tab", { name: "创意大厅" }).click();
  await expect(page).toHaveURL(/\/vibe$/);
  const catalogue = page.getByRole("region", { name: "作品浏览" });
  await expect(catalogue.getByRole("article")).toHaveCount(6);
  const categories = page.getByRole("combobox", { name: "作品分类" });
  await categories.press("Enter");
  await page.getByRole("option", { name: "网站" }).press("Enter");
  await expect(categories).toContainText("网站");
  await expect(catalogue.getByRole("article")).toHaveCount(1);

  const search = page.getByRole("searchbox");
  await search.fill("三明治");
  await expect(catalogue.getByText("没有找到匹配的作品")).toBeVisible();
  await expect(catalogue.getByText(/\d+ 件作品/)).toHaveCount(0);
  await catalogue.getByRole("button", { name: "清空搜索" }).click();
  await expect(search).toBeFocused();
  await expect(search).toHaveValue("");
  await expect(categories).toContainText("网站");
  await expect(catalogue.getByRole("article")).toHaveCount(1);
  await search.fill("三明治");
  await catalogue.getByRole("button", { name: "清除筛选" }).click();
  await expect(search).toBeFocused();
  await expect(catalogue.getByRole("article")).toHaveCount(6);

  const tag = catalogue.getByRole("button", { name: "粒子动画", exact: true });
  await tag.press("Enter");
  await expect(search).toHaveValue("粒子动画");
  await expect(search).toBeFocused();
  await expect(tag).toHaveAttribute("aria-pressed", "true");
  await expect(catalogue.getByRole("article")).toHaveCount(1);
  await tag.press("Space");
  await expect(search).toHaveValue("");
  await expect(tag).toHaveAttribute("aria-pressed", "false");
  await expect(catalogue.getByRole("article")).toHaveCount(6);
  await search.fill("mori");
  await page
    .getByRole("radiogroup", { name: "语言" })
    .getByRole("radio", { name: "English" })
    .click();
  await expect(page).toHaveTitle("Vibe Hall");
  await expect(search).toHaveValue("mori");
  await expect(page.getByRole("button", { name: "Clear search" })).toBeVisible();
  const projects = page.getByRole("region", { name: "Projects" }).getByRole("article");
  await expect(projects).toHaveCount(1);
  await expect(projects.first()).toContainText("BetterMe");
  await expect(page.locator("#xca-command-input")).toHaveCount(0);
});

test("a local submission retains its primary category, tags and thumbnail after reload", async ({
  page,
}) => {
  await page.clock.setFixedTime(new Date(2026, 11, 3, 12));
  await page.goto("/vibe");
  await waitForPortal(page);
  await page.getByRole("link", { name: "提交作品" }).click();
  await expect(page).toHaveURL(/\/vibe\/submit$/);
  await expect(page.getByRole("tab", { name: "创意大厅", selected: true })).toBeVisible();
  const form = page.getByRole("form", { name: "作品信息" });
  const preview = page.getByRole("complementary", { name: "展示预览" });
  await expect(page.locator("#xca-command-input")).toHaveCount(0);
  await form.getByRole("textbox", { name: "作品名称" }).fill("Review project");
  await form.getByRole("textbox", { name: "作者" }).fill("Reviewer");
  await form.getByRole("combobox", { name: "主分类" }).click();
  await page.getByRole("option", { name: "创意实验" }).click();
  const tagInput = form.getByRole("textbox", { name: "自定义标签" });
  const previewTags = preview.getByRole("list", { name: "自定义标签" });
  await tagInput.fill("粒子回放， Grid, grid, 临时标签");
  await expect(previewTags).toHaveCount(0);
  await tagInput.press("Enter");
  await expect(tagInput).toHaveValue("");
  await expect(tagInput).toBeFocused();
  await expect(previewTags.getByText("Grid", { exact: true })).toHaveCount(1);
  await expect(previewTags.getByText("临时标签")).toBeVisible();
  await form.getByRole("button", { name: "移除标签 临时标签" }).click();
  await expect(tagInput).toBeFocused();
  await expect(previewTags.getByText("临时标签")).toHaveCount(0);
  await form.getByRole("textbox", { name: "作品简介" }).fill("A local review example.");
  await form.locator('input[type="file"]').setInputFiles("tests/e2e/support/project-thumbnail.png");
  await expect(preview.getByRole("img", { name: "项目缩略图" })).toBeVisible();
  await expect(preview.getByText("创意实验")).toBeVisible();
  await expect(previewTags.getByText("粒子回放")).toBeVisible();

  await form.getByRole("combobox", { name: "预览途径" }).click();
  await page.getByRole("option", { name: "作者站点" }).click();
  const url = form.getByRole("textbox", { name: "预览链接" });
  await url.fill("invalid URL");
  await form.getByRole("button", { name: "提交作品" }).click();
  await expect(url).toBeFocused();
  await expect(form.getByRole("alert")).toHaveText("请输入有效的 HTTP 或 HTTPS 预览链接。");
  await url.fill("https://review.example");

  const releaseDate = form.getByRole("button", { name: "发布日期" });
  await form.getByRole("button", { name: "提交作品" }).click();
  await expect(releaseDate).toBeFocused();
  await expect(form.getByRole("alert")).toHaveText("请选择发布日期");
  await releaseDate.press("Enter");
  const calendar = page.getByRole("dialog", { name: "2026年12月" });
  await expect(calendar).toBeVisible();
  await calendar.getByRole("button", { name: "今天" }).click();
  await expect(releaseDate).toHaveText("2026年12月3日");
  await releaseDate.click();
  await calendar.getByRole("button", { name: "清除日期" }).click();
  await expect(releaseDate).toHaveText("请选择发布日期");
  await releaseDate.press("Enter");
  await calendar.getByRole("button", { name: /2026年12月3日/ }).click();
  await expect(calendar).toBeHidden();
  await expect(form.getByRole("alert")).toHaveCount(0);
  await form.getByRole("textbox", { name: "当前版本" }).fill("v1.0");
  await form.getByRole("textbox", { name: "更新日志" }).fill("Initial review.");
  await tagInput.fill("WebGL");
  await form.getByRole("button", { name: "提交作品" }).click();
  await expect(page).toHaveURL(/\/vibe$/);
  await expect(page.getByRole("heading", { name: "Review project" })).toBeVisible();

  await page.reload();
  const results = page.getByRole("region", { name: "作品浏览" }).getByRole("article");
  await expect(results.getByRole("heading", { name: "Review project" })).toBeVisible();
  await page.getByRole("searchbox").fill("粒子回放");
  await expect(results).toHaveCount(1);
  await expect(results.first()).toContainText("Review project");
  await expect(results.first()).toContainText("创意实验");
  await expect(results.first().getByRole("button", { name: "WebGL", exact: true })).toBeVisible();
  await expect(results.first().getByRole("button", { name: "临时标签" })).toHaveCount(0);
  await expect(results.first().locator("img")).toHaveAttribute("src", /^blob:/);
  await expect(results.first().locator("img")).toHaveJSProperty("naturalWidth", 16);

  const category = page.getByRole("combobox", { name: "作品分类" });
  await category.click();
  await expect(page.getByRole("option", { name: "粒子回放" })).toHaveCount(0);
  await page.getByRole("option", { name: "创意实验" }).click();
  await expect(results).toHaveCount(1);
  await results.first().getByRole("button", { name: "Review project · 作品详情" }).click();
  const dialog = page.getByRole("dialog", { name: "Review project" });
  await expect(dialog.locator("time")).toHaveAttribute("datetime", "2026-12-03");
  await expect(dialog.getByText("Initial review.")).toBeVisible();
  await expect(dialog.getByRole("link", { name: "review.example" })).toHaveAttribute(
    "href",
    "https://review.example/",
  );
});

test("submission warns at the first missing field and enforces text limits", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 740 });
  await page.goto("/vibe/submit");
  await waitForPortal(page);
  const form = page.getByRole("form", { name: "作品信息" });
  const name = form.getByRole("textbox", { name: "作品名称" });
  const alert = form.getByRole("alert");
  await form.getByRole("button", { name: "提交作品" }).click();
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute("aria-invalid", "true");
  await expect(alert).toHaveText("请填写此字段。");
  await expect(alert).toHaveClass(/neoverse-callout--warning/);
  await expect(name).toHaveAccessibleDescription(/最多 60 个字符.*请填写此字段。/);

  for (const [label, limit] of Object.entries({
    作品名称: 60,
    作者: 40,
    自定义标签: 120,
    作品简介: 300,
    预览链接: 2048,
    最低设备要求: 200,
    推荐配置: 200,
    当前版本: 32,
    更新日志: 2000,
  })) {
    const input = form.getByRole("textbox", { name: label, exact: true });
    await expect(input).toHaveAttribute("maxlength", String(limit));
    await input.fill("a".repeat(limit + 1));
    await expect(input).toHaveValue("a".repeat(limit));
  }
  await expect(alert).toHaveCount(0);
});

test("custom tags fade and reflow when edited", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/vibe/submit");
  await waitForPortal(page);
  const form = page.getByRole("form", { name: "作品信息" });
  const input = form.getByRole("textbox", { name: "自定义标签" });
  const field = form.locator(".vibe-submission__tags");
  const motion = await field.evaluateHandle((element) => {
    const observed = { entered: 0, exited: 0, reflowed: false };
    element.addEventListener("transitionrun", (event) => {
      if (
        !(event instanceof TransitionEvent) ||
        event.propertyName !== "opacity" ||
        !(event.target instanceof HTMLLIElement)
      ) {
        return;
      }
      if (event.target.inert) observed.exited += 1;
      else observed.entered += 1;
    });
    element.addEventListener("neoverse-motion-start", (event) => {
      if (event.target !== element) return;
      observed.reflowed ||= [...element.querySelectorAll("li")].some((tag) =>
        tag
          .getAnimations()
          .some(
            ({ effect }) =>
              effect instanceof KeyframeEffect &&
              effect.getKeyframes().some((frame) => typeof frame.transform === "string"),
          ),
      );
    });
    return observed;
  });

  await input.fill("Alpha,Beta,Gamma");
  await input.press("Enter");
  await expect.poll(() => motion.evaluate(({ entered }) => entered)).toBe(3);
  const middleTag = field.getByRole("listitem").filter({ hasText: "Beta" });
  await expect(middleTag).toHaveCSS("opacity", "1");
  await form.getByRole("button", { name: "移除标签 Beta" }).press("Enter");
  await expect(input).toBeFocused();
  await expect.poll(() => motion.evaluate(({ exited }) => exited)).toBe(1);
  await expect.poll(() => motion.evaluate(({ reflowed }) => reflowed)).toBe(true);
  await expect(field.getByText("Beta", { exact: true })).toHaveCount(0);
});

test("the featured covers overlap the introduction and open the project details", async ({
  page,
}) => {
  await page.goto("/vibe");
  await waitForPortal(page);
  const intro = page.locator(".vibe-hall__intro");
  const showcase = intro.locator(".vibe-hall__showcase");
  const placard = intro.locator(".vibe-hall__placard");
  const covers = showcase.getByRole("button");
  await expect(covers).toHaveCount(2);
  const images = showcase.locator("img");
  await expect(images).toHaveCount(2);
  for (const image of await images.all()) {
    await expect(image).toHaveAttribute("src", /\.svg$/);
    await expect
      .poll(() =>
        image.evaluate((element) =>
          element instanceof HTMLImageElement ? element.naturalWidth : 0,
        ),
      )
      .toBeGreaterThan(0);
  }
  const [coverBox, placardBox] = await Promise.all([showcase.boundingBox(), placard.boundingBox()]);
  expect(coverBox?.y).toBeLessThan(placardBox?.y ?? 0);
  expect(coverBox?.x).toBeLessThan((placardBox?.x ?? 0) + (placardBox?.width ?? 0));

  const orbit = showcase.getByRole("button", { name: "Orbit Foundry · 作品详情" });
  const frame = orbit.locator(".vibe-hall__cover-frame");
  await expect(frame).toHaveCSS("overflow", "hidden");
  const radius = await orbit.evaluate(
    (element) => getComputedStyle(element).borderBottomLeftRadius,
  );
  expect(Number.parseFloat(radius)).toBeGreaterThan(0);
  await expect(frame).toHaveCSS("border-bottom-left-radius", radius);
  await expect(frame).toHaveCSS("border-bottom-right-radius", radius);
  const caption = orbit.locator(".vibe-hall__cover-label");
  const [imageBox, captionBox] = await Promise.all([
    frame.locator("img").boundingBox(),
    caption.boundingBox(),
  ]);
  expect(captionBox?.width).toBe(imageBox?.width);
  expect(captionBox?.y).toBeCloseTo((imageBox?.y ?? 0) + (imageBox?.height ?? 0));
  await orbit.press("Enter");
  const dialog = page.getByRole("dialog", { name: "Orbit Foundry" });
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(orbit).toBeFocused();
});

test("catalogue colors render as surfaces and follow the portal theme", async ({ page }) => {
  await page.goto("/vibe");
  await waitForPortal(page);
  const catalogue = page.getByRole("region", { name: "作品浏览" });
  const thumbnails = catalogue.locator(".project-thumbnail[data-tone]");
  await expect(thumbnails).toHaveCount(6);
  await expect(catalogue.locator("img")).toHaveCount(0);
  const readColors = () =>
    thumbnails.evaluateAll((items) => items.map((item) => getComputedStyle(item).backgroundColor));
  await page.getByRole("radio", { name: "浅色" }).click();
  const light = await readColors();
  expect(new Set(light).size).toBe(6);
  await page.getByRole("radio", { name: "深色" }).click();
  await expect.poll(readColors).not.toEqual(light);
});

test("project details provide demos, downloadable samples and focus restoration", async ({
  page,
}) => {
  await page.goto("/vibe");
  await waitForPortal(page);
  const catalogue = page.getByRole("region", { name: "作品浏览" });
  const dialog = page.getByRole("dialog");
  const atlas = catalogue.getByRole("button", { name: "Campus Atlas · 作品详情" });
  await atlas.press("Enter");
  await expect(dialog).toHaveAccessibleName("Campus Atlas");
  await dialog.getByRole("button", { name: "试用示例" }).click();
  await dialog.getByRole("button", { name: "打印点" }).click();
  await expect(dialog.getByRole("status")).toHaveText("打印与复印 · 09:00–19:00");
  await dialog.getByRole("button", { name: "返回作品详情" }).click();
  await dialog.getByRole("button", { name: "源码片段" }).click();
  await expect(dialog.getByText("nearestLandmark", { exact: false })).toBeVisible();
  const downloaded = page.waitForEvent("download");
  await dialog.getByRole("link", { name: "下载示例源码" }).click();
  expect((await downloaded).suggestedFilename()).toBe("campus-atlas-sample.js");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(atlas).toBeFocused();

  await catalogue.getByRole("button", { name: "BetterMe · 作品详情" }).click();
  await dialog.getByRole("button", { name: "试用示例" }).click();
  await dialog.getByRole("button", { name: "周二" }).click();
  await expect(dialog.getByRole("status")).toHaveText("周二 · 38 分钟 · 11 组");
  await dialog.getByRole("button", { name: "关闭", exact: true }).click();

  await catalogue.getByRole("button", { name: "Focus Room · 作品详情" }).click();
  await dialog.getByRole("button", { name: "试用示例" }).click();
  await page.clock.install();
  await expect(dialog.getByText("25:00", { exact: true })).toBeVisible();
  await dialog.getByRole("button", { name: "开始" }).click();
  await page.clock.fastForward(1100);
  await expect(dialog.getByText("24:59", { exact: true })).toBeVisible();
  await dialog.getByRole("button", { name: "暂停" }).click();
  await dialog.getByRole("button", { name: "重置" }).click();
  await page.clock.fastForward(1000);
  await expect(dialog.getByText("25:00", { exact: true })).toBeVisible();
});

test("the mobile hall fits its viewport and the terminal stays on the home page", async ({
  page,
}) => {
  await useBriefEntry(page);
  await page.setViewportSize({ width: 320, height: 740 });
  await page.goto("/");
  await waitForPortal(page);
  await expect(page.locator("#xca-command-input")).toBeVisible();
  await page.getByRole("tab", { name: "创意大厅" }).click();
  await expect(page.getByRole("heading", { name: "创意大厅", exact: true })).toBeVisible();
  await expect(page.locator("#xca-command-input")).toHaveCount(0);
  const showcase = page.locator(".vibe-hall__showcase");
  await expect(showcase.getByRole("button")).toHaveCount(2);
  const submit = page.getByRole("link", { name: "提交作品" });
  const [showcaseBox, submitBox] = await Promise.all([
    showcase.boundingBox(),
    submit.boundingBox(),
  ]);
  expect(showcaseBox?.y).toBeGreaterThan((submitBox?.y ?? 0) + (submitBox?.height ?? 0));

  await page.getByRole("combobox", { name: "作品分类" }).click();
  await page.getByRole("option", { name: "创意实验" }).click();
  await expect(page.getByRole("region", { name: "作品浏览" }).getByRole("article")).toHaveCount(1);

  await page.getByRole("button", { name: "菜单", exact: true }).click();
  await page.getByRole("radio", { name: "浅色" }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await page.getByRole("radio", { name: "English" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("combobox", { name: "Project categories" })).toContainText(
    "Creative",
  );
  await expect(page.getByRole("region", { name: "Projects" }).getByRole("article")).toHaveCount(1);

  const filters = await page.getByRole("combobox", { name: "Project categories" }).boundingBox();
  expect(filters).not.toBeNull();
  expect(filters && filters.x + filters.width).toBeLessThanOrEqual(320);
  const pageWidth = await page.evaluate(() => document.documentElement.scrollWidth);
  expect(pageWidth).toBe(320);
});
