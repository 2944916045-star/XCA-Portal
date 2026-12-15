import { expect, type Page, test } from "@playwright/test";
import { acknowledgePreview, useBriefEntry } from "../support/entry";

test.beforeEach(acknowledgePreview);
test.beforeEach(async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
});

async function waitForPortal(page: Page) {
  await expect(page.locator("html")).toHaveClass(/\bui-scrollbar-target\b/);
}

async function seedSubmissions(page: Page) {
  await page.addInitScript(() => {
    const request = indexedDB.open("xca-vibe-review", 1);
    request.onupgradeneeded = () => {
      const store = request.result.createObjectStore("projects", { keyPath: "project.id" });
      for (const [index, category] of ["web", "creative"].entries()) {
        store.add({
          saved: index,
          project: {
            id: crypto.randomUUID(),
            name: `Submission ${index}`,
            author: `Reviewer ${index}`,
            category,
            description: "Submitted for review.",
            tags: [category],
            preview: { source: "author", url: "https://preview.example/" },
            repository: "https://repo.example/",
            releaseDate: "2026-12-03",
            version: "v1.0",
          },
        });
      }
    };
    request.onsuccess = () => request.result.close();
  });
}

test("the hall has localized SSR content and no terminal", async ({ request }) => {
  for (const [locale, title, subtitle] of [
    ["zh-CN", "创意大厅", "学社成员的创意作品"],
    ["en", "Showcase", "Projects by XCA members"],
  ]) {
    const response = await request.get("/showcase", {
      headers: { Cookie: `xca-locale=${locale}` },
    });
    expect(response.ok()).toBe(true);
    const html = await response.text();
    expect(html).toContain(`lang="${locale}"`);
    expect(html).toMatch(new RegExp(`<h1(?:\\s[^>]*)?>${title}</h1>`));
    expect(html).toContain(subtitle);
    expect(html).not.toContain('class="vibe-project"');
    expect(html).not.toContain('class="vibe-hall__note"');
    expect(html).not.toContain('id="xca-command-input"');
    expect(html).not.toMatch(/<div[^>]*class="[^"]*\bvibe-hall-skeleton\b/);
  }
});

test("retired hall paths redirect to showcase", async ({ request }) => {
  for (const [from, to] of [
    ["/vibe", "/showcase"],
    ["/vibe/submit?from=legacy", "/showcase/submit?from=legacy"],
  ]) {
    const response = await request.get(from, { maxRedirects: 0 });
    expect(response.status()).toBe(307);
    expect(response.headers().location).toBe(to);
  }
});

for (const width of [1440, 390]) {
  test(`pending hall content preserves the first row layout at ${width}px`, async ({ page }) => {
    await seedSubmissions(page);
    await page.setViewportSize({ width, height: 900 });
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
    await expect(catalogue.getByRole("article")).toHaveCount(2);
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
  await page.goto("/showcase");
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
  await seedSubmissions(page);
  await page.goto("/about");
  await waitForPortal(page);
  const backdrop = page.locator(".vibe-backdrop");
  await expect(backdrop).toHaveCount(0);
  await page.getByRole("tab", { name: "创意大厅" }).click();
  await expect(page).toHaveURL(/\/showcase$/);
  await expect(backdrop).toBeVisible();
  await expect(page.locator(".about-backdrop")).toHaveCount(0);
  const catalogue = page.getByRole("region", { name: "作品浏览" });
  await expect(catalogue.getByRole("article")).toHaveCount(2);
  const categories = page.getByRole("combobox", { name: "作品分类" });
  await categories.press("Enter");
  await page.getByRole("option", { name: "网站" }).press("Enter");
  await expect(categories).toContainText("网站");
  await expect(catalogue.getByRole("article")).toHaveCount(1);

  const search = page.getByRole("searchbox");
  await search.fill("三明治");
  await expect(catalogue.getByText("没有找到匹配的作品")).toBeVisible();
  await expect(catalogue.getByRole("list", { name: "投稿流程" })).toHaveCount(0);
  await expect(catalogue.getByText(/\d+ 件作品/)).toHaveCount(0);
  await catalogue.getByRole("button", { name: "清空搜索" }).click();
  await expect(search).toBeFocused();
  await expect(search).toHaveValue("");
  await expect(categories).toContainText("网站");
  await expect(catalogue.getByRole("article")).toHaveCount(1);
  await search.fill("三明治");
  await catalogue.getByRole("button", { name: "清除筛选" }).click();
  await expect(search).toBeFocused();
  await expect(catalogue.getByRole("article")).toHaveCount(2);

  const tag = catalogue.getByRole("button", { name: "creative", exact: true });
  await tag.press("Enter");
  await expect(search).toHaveValue("creative");
  await expect(search).toBeFocused();
  await expect(tag).toHaveAttribute("aria-pressed", "true");
  await expect(catalogue.getByRole("article")).toHaveCount(1);
  await tag.press("Space");
  await expect(search).toHaveValue("");
  await expect(tag).toHaveAttribute("aria-pressed", "false");
  await expect(catalogue.getByRole("article")).toHaveCount(2);
  await search.fill("reviewer 1");
  await page
    .getByRole("radiogroup", { name: "语言" })
    .getByRole("radio", { name: "English" })
    .click();
  await expect(page).toHaveTitle("Showcase");
  await expect(search).toHaveValue("reviewer 1");
  await expect(page.getByRole("button", { name: "Clear search" })).toBeVisible();
  const projects = page.getByRole("region", { name: "Projects" }).getByRole("article");
  await expect(projects).toHaveCount(1);
  await expect(projects.first()).toContainText("Submission 1");
  await expect(page.locator("#xca-command-input")).toHaveCount(0);
});

test("a local submission retains its primary category, tags and thumbnail after reload", async ({
  page,
}) => {
  await page.clock.install({ time: new Date(2026, 11, 3, 12) });
  await page.goto("/showcase");
  await waitForPortal(page);
  await page.getByRole("link", { name: "提交作品" }).click();
  await expect(page).toHaveURL(/\/showcase\/submit$/);
  await expect(page.locator(".vibe-backdrop")).toBeVisible();
  await expect(page.getByRole("tab", { name: "创意大厅", selected: true })).toBeVisible();
  const form = page.getByRole("form", { name: "作品信息" });
  await expect(form).toHaveAttribute("data-surface", "glass-elevated");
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
  await expect(page).toHaveURL(/\/showcase$/);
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
  const cover = results.first().getByRole("button", { name: "查看 Review project 的作品详情" });
  await cover.locator("img").click();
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
  await page.goto("/showcase/submit");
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
  await page.goto("/showcase/submit");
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

test("pixel artwork avoids backdrop sampling on header hover", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "no-preference" });
  await page.goto("/showcase");
  await waitForPortal(page);
  const showcase = page.locator(".vibe-hall__showcase");
  const frames = showcase.locator(".vibe-hall__cover, .vibe-hall__cover-frame");
  await expect(frames).toHaveCount(4);
  await expect(
    page.locator('[data-neoverse-glass-occlusion="surfaces"] .vibe-hall__placard'),
  ).toHaveCount(0);
  for (const control of [
    page.getByRole("radio", { name: "浅色" }),
    page.getByRole("radio", { name: "系统" }),
    page.getByRole("tab", { name: "关于学社", exact: true }),
  ]) {
    await control.hover();
    await expect(showcase).toHaveCSS("backdrop-filter", "none");
    for (const frame of await frames.all()) {
      await expect(frame).toHaveCSS("backdrop-filter", "none");
    }
  }
});

test("the pixel illustrations overlap without acting as project links", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "no-preference" });
  await page.goto("/showcase");
  await waitForPortal(page);
  const intro = page.locator(".vibe-hall__intro");
  const showcase = intro.locator(".vibe-hall__showcase");
  const placard = intro.locator(".vibe-hall__placard");
  await expect(showcase.locator('.vibe-hall__cover[data-neoverse-reveal="visible"]')).toHaveCount(
    2,
  );
  await page.evaluate(() => document.fonts.ready);
  await expect(showcase).toHaveAttribute("aria-hidden", "true");
  await expect(showcase.locator("button, a, [tabindex]")).toHaveCount(0);
  await expect(showcase).toHaveText("");
  const images = showcase.locator("img:visible");
  await expect(images).toHaveCount(2);
  await expect(images.first()).toHaveAttribute("src", /pixel-prompt\.svg$/);
  await expect(images.last()).toHaveAttribute("src", /pixel-pointer\.svg$/);
  for (const image of await images.all()) {
    await expect(image).toHaveAttribute("alt", "");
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

  const [prompt, pointer] = await showcase.locator(".vibe-hall__cover").evaluateAll((cards) =>
    cards.map((card) => {
      const { left, right, top, bottom } = card.getBoundingClientRect();
      return { left, right, top, bottom, tilt: new DOMMatrix(getComputedStyle(card).transform).b };
    }),
  );
  expect(prompt.tilt).toBeLessThan(0);
  expect(pointer.tilt).toBeGreaterThan(0);
  expect(prompt.right).toBeGreaterThan(pointer.left);
  expect(prompt.top).toBeGreaterThan(pointer.top);
  expect(prompt.bottom).toBeLessThan(
    await intro.evaluate((element) => element.getBoundingClientRect().bottom),
  );
});

test("each pixel illustration zooms within its frame only while hovered", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/showcase");
  await waitForPortal(page);
  const images = page.locator(".vibe-hall__showcase img:visible");
  const first = images.first();
  const second = images.last();
  const heading = page.getByRole("heading", { level: 1, name: "创意大厅" });
  const hoverScale = await first.evaluate(
    (el) => 1 / Number(getComputedStyle(el).getPropertyValue("--neoverse-motion-scale-near")),
  );
  for (const [image, other] of [
    [first, second],
    [second, first],
  ]) {
    await image.hover();
    await expect
      .poll(() => image.evaluate((el) => Number(getComputedStyle(el).scale)))
      .toBeCloseTo(hoverScale, 3);
    await expect(other).toHaveCSS("scale", "none");
    await heading.hover();
    await expect(image).toHaveCSS("scale", "none");
  }
  await page.emulateMedia({ reducedMotion: "reduce" });
  const bounds = await first.boundingBox();
  if (!bounds) throw new Error("The first artwork must be visible");
  await page.mouse.move(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2);
  await expect(first).toHaveCSS("scale", "none");
  await expect(first).toHaveCSS("pointer-events", "none");
});

test("an empty hall shows only the localized submission guide and no filters", async ({ page }) => {
  await page.goto("/showcase");
  await waitForPortal(page);
  const catalogue = page.getByRole("region", { name: "作品浏览" });
  const steps = catalogue.getByRole("list", { name: "投稿流程" });
  await expect(catalogue.getByRole("heading", { name: "这里还没有作品" })).toBeVisible();
  await expect(steps.getByRole("listitem")).toHaveText([/介绍作品/, /添加预览/, /公开展示/]);
  await expect(catalogue.locator("img, article")).toHaveCount(0);
  await expect(catalogue.getByRole("searchbox")).toHaveCount(0);
  await expect(catalogue.getByRole("combobox")).toHaveCount(0);
  await expect(page.locator(".vibe-hall footer")).toHaveCount(0);
  await expect(page.getByRole("link", { name: "提交作品" })).toHaveAttribute(
    "href",
    "/showcase/submit",
  );
  await page.getByRole("radio", { name: "浅色" }).click();
  await expect(steps).toBeVisible();
  await page.getByRole("radio", { name: "深色" }).click();
  await expect(steps).toBeVisible();
  await page.setViewportSize({ width: 320, height: 740 });
  await page.getByRole("button", { name: "菜单", exact: true }).click();
  await page.getByRole("radio", { name: "English" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("heading", { name: "No projects yet" })).toBeVisible();
  const guide = page.getByRole("list", { name: "How to submit a project" });
  await expect(guide.getByRole("listitem")).toHaveCount(3);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
});

test("a failed project read offers a retry before showing the guide", async ({ page }) => {
  await page.addInitScript(() => {
    const open = indexedDB.open.bind(indexedDB);
    indexedDB.open = (name, version) => {
      if (name !== "xca-vibe-review") return open(name, version);
      indexedDB.open = open;
      throw new DOMException("Storage unavailable", "SecurityError");
    };
  });
  await page.goto("/showcase");
  await waitForPortal(page);
  await expect(page.getByText("无法读取当前浏览器中的审核作品。")).toBeVisible();
  await expect(page.getByText("这里还没有作品")).toHaveCount(0);
  await page.getByRole("button", { name: "重试" }).click();
  await expect(page.getByText("这里还没有作品")).toBeVisible();
  await expect(page.getByRole("button", { name: "重试" })).toHaveCount(0);
});

test("pixel artwork follows the system palette with reduced motion", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/showcase");
  await waitForPortal(page);
  const images = page.locator(".vibe-hall__showcase img:visible");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "system");
  await expect(images).toHaveCount(2);
  await expect(images.first()).toHaveAttribute("src", /pixel-prompt-light\.svg$/);
  await expect(images.last()).toHaveAttribute("src", /pixel-pointer-light\.svg$/);
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(images).toHaveCount(2);
  await expect(images.first()).toHaveAttribute("src", /pixel-prompt\.svg$/);
  await expect(images.last()).toHaveAttribute("src", /pixel-pointer\.svg$/);
});

test("the project cover zooms in place and opens details from the edge or keyboard", async ({
  page,
}) => {
  await seedSubmissions(page);
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto("/showcase");
  await waitForPortal(page);
  const cover = page.getByRole("button", { name: "查看 Submission 0 的作品详情" });
  const thumbnail = cover.locator(".project-thumbnail");
  const dialog = page.getByRole("dialog", { name: "Submission 0" });
  const title = page.getByRole("heading", { name: "Submission 0", level: 3 });
  await cover.scrollIntoViewIfNeeded();
  await title.hover();
  const bounds = await cover.boundingBox();
  const width = () => thumbnail.evaluate((element) => element.getBoundingClientRect().width);
  const initial = await width();
  expect(initial).toBe(bounds?.width);
  await cover.hover();
  await expect.poll(width).toBeGreaterThan(initial);
  expect(await cover.boundingBox()).toEqual(bounds);
  await title.hover();
  await expect.poll(width).toBe(initial);

  await cover.click({ position: { x: 2, y: 20 } });
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(cover).toBeFocused();
  await title.hover();
  await expect.poll(width).toBe(initial);

  await page.emulateMedia({ reducedMotion: "reduce" });
  await cover.hover();
  await expect(thumbnail).toHaveCSS("scale", "none");
  await cover.press("Enter");
  await expect(dialog).toBeVisible();
});

test("submission details preserve preview and repository links and restore focus", async ({
  page,
}) => {
  await seedSubmissions(page);
  await page.goto("/showcase");
  await waitForPortal(page);
  const details = page.getByRole("button", { name: "Submission 0 · 作品详情" });
  await details.press("Enter");
  const dialog = page.getByRole("dialog", { name: "Submission 0" });
  await expect(dialog.getByText("Submitted for review.")).toBeVisible();
  for (const host of ["preview.example", "repo.example"]) {
    await expect(dialog.getByRole("link", { name: host })).toHaveAttribute(
      "href",
      `https://${host}/`,
    );
  }
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(details).toBeFocused();
});

test("the mobile hall fits its viewport and the terminal stays on the home page", async ({
  page,
}) => {
  await seedSubmissions(page);
  await useBriefEntry(page);
  await page.setViewportSize({ width: 320, height: 740 });
  await page.goto("/");
  await waitForPortal(page);
  await expect(page.locator(".vibe-backdrop")).toHaveCount(0);
  await expect(page.locator("#xca-command-input")).toBeVisible();
  await page.getByRole("tab", { name: "创意大厅" }).click();
  await expect(page.getByRole("heading", { name: "创意大厅", exact: true })).toBeVisible();
  await expect(page.locator("#xca-command-input")).toHaveCount(0);
  const showcase = page.locator(".vibe-hall__showcase");
  await expect(showcase.locator("img:visible")).toHaveCount(2);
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
