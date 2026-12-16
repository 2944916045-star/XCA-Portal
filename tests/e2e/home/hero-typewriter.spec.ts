import { expect, type Page, test } from "@playwright/test";
import heroSubtitles from "../../../app/data/hero-subtitles.json" with { type: "json" };
import { acknowledgePreview, useBriefEntry } from "../support/entry";

test.beforeEach(acknowledgePreview);

const wordmark = "XCA Portal";
const firstSubtitle = heroSubtitles["zh-CN"][0];
if (firstSubtitle === undefined) throw new Error("Hero subtitles must include a first line");
const firstSubtitleLength = Array.from(firstSubtitle).length;
const firstEnglishSubtitle = heroSubtitles.en[0];
if (firstEnglishSubtitle === undefined) throw new Error("English hero subtitles must exist");
const welcomeZh = "欢迎来到 XCA 计算机学社";
const welcomeEn = "Welcome to XCA Computer Association";

async function openHero(page: Page, random = 0) {
  await page.addInitScript((value) => {
    Math.random = () => value;
  }, random);
  await page.goto("/", { waitUntil: "domcontentloaded" });
  await expect(page.locator(".xca-terminal-hero")).toHaveCount(1);
  await page.waitForFunction(
    () =>
      document.documentElement.dataset.xcaIntro === "running" ||
      (!document.documentElement.dataset.xcaIntro &&
        !document.querySelector(".xca-terminal-hero--intro")),
  );
  const intro = page.locator(".xca-terminal-hero--intro");
  if (await intro.count()) await page.keyboard.press("Escape");
  await expect(intro).toHaveCount(0, { timeout: 30000 });
}

async function settledHeading(page: Page) {
  const heading = page.locator("#xca-terminal-title");
  await expect(heading).toHaveAttribute("data-title-phase", "settled", { timeout: 15000 });
  await expect(heading).toHaveAttribute("aria-label", wordmark);
  return heading;
}

async function recordWelcomeTyping(page: Page) {
  await page.addInitScript(() => {
    const counts: number[] = [];
    Object.assign(window, { xcaWelcomeCounts: counts });
    // The welcome types with the intro brand stage now, so sample it even while the intro
    // overlay is still mounted; the completion check covers both the intro tail and ready page.
    // 欢迎语现在随入场 brand 阶段打字，提示层仍在时也要采样；完整序列覆盖入场尾段与就绪页面。
    new MutationObserver(() => {
      const title = document.querySelector('[data-title-phase="welcome"]');
      if (!title) return;
      const count = title.querySelectorAll(".xca-typewriter__letter--visible").length;
      if (count !== counts.at(-1)) counts.push(count);
    }).observe(document, {
      subtree: true,
      childList: true,
      attributeFilter: ["class", "data-title-phase"],
    });
  });
}

async function expectCompleteTyping(page: Page) {
  const counts = await page.evaluate(() =>
    "xcaWelcomeCounts" in window ? window.xcaWelcomeCounts : null,
  );
  expect(counts).toEqual(Array.from({ length: Array.from(welcomeZh).length + 1 }, (_, i) => i));
}

for (const [width, phase] of [
  [1440, "welcome"],
  [390, "forming"],
] as const) {
  test(`clicking the terminal during ${phase} preserves the title at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await recordWelcomeTyping(page);
    await openHero(page);
    const heading = page.locator("#xca-terminal-title");
    await expect(heading).toHaveAttribute("aria-label", welcomeZh);
    await expect(page.locator(".xca-terminal-hero__subtitle")).toHaveClass(/--waiting/);
    const welcomeBox = await heading.boundingBox();
    const canvas = page.locator(".xca-terminal-title__particles");
    const screen = await page.locator(".xca-terminal-screen").boundingBox();
    if (!screen) throw new Error("The ready terminal must be visible");
    // Typing starts with the intro brand stage, so the narrow page reaches forming after the
    // intro overlay has left; wait for the named stage instead of racing the intro tail.
    // 打字随入场 brand 阶段开始，窄屏在提示层离开后才进入 forming；先等到目标阶段再交互。
    await expect(heading).toHaveAttribute("data-title-phase", phase);
    await page.mouse.click(screen.x + 30, screen.y + 140);
    await expect(heading).toHaveAttribute("data-title-phase", phase);
    await expect(canvas).toBeVisible();
    await settledHeading(page);
    await expectCompleteTyping(page);
    expect(await heading.boundingBox()).toEqual(welcomeBox);
    const ink = heading.locator(".xca-terminal-title__wordmark-ink");
    await expect(ink).toBeVisible();
    await expect(ink).toHaveText(wordmark);
    await expect(canvas).toHaveCount(0);
    await expect(page.locator(".xca-terminal-hero__subtitle")).not.toHaveClass(/--waiting/);
    const subtitle = page.locator(".xca-terminal-subtitle");
    const visible = subtitle.locator(".xca-typewriter__letter--visible");
    await expect.poll(() => visible.count()).toBeGreaterThan(0);
    expect(await visible.count()).toBeLessThan(firstSubtitleLength);
    await expect(visible).toHaveCount(firstSubtitleLength);
    await expect(subtitle.locator(".xca-typewriter__caret")).toBeHidden();
  });
}

test("refresh and client navigation show the finished wordmark without the welcome flash", async ({
  page,
}) => {
  await useBriefEntry(page);
  await page.addInitScript(() => {
    const labels: string[] = [];
    Object.assign(window, { xcaTitleLabels: labels });
    new MutationObserver(() => {
      const label = document.querySelector("#xca-terminal-title")?.getAttribute("aria-label");
      if (label && label !== labels.at(-1)) labels.push(label);
    }).observe(document, { subtree: true, childList: true, attributeFilter: ["aria-label"] });
  });

  async function expectOnlyWordmark() {
    const heading = await settledHeading(page);
    await expect(heading.locator(".xca-terminal-title__wordmark-ink")).toBeVisible();
    await expect(page.locator(".xca-terminal-title__particles")).toHaveCount(0);
    const labels = await page.evaluate(() =>
      "xcaTitleLabels" in window ? window.xcaTitleLabels : null,
    );
    expect(labels).toEqual([wordmark]);
  }

  await page.goto("/", { waitUntil: "domcontentloaded" });
  await expectOnlyWordmark();
  await page.reload({ waitUntil: "domcontentloaded" });
  await expectOnlyWordmark();
  await page.getByRole("tab", { name: "关于学社", exact: true }).click();
  await page.waitForURL(/\/about$/);
  await page.evaluate(() => {
    if ("xcaTitleLabels" in window && Array.isArray(window.xcaTitleLabels)) {
      window.xcaTitleLabels.length = 0;
    }
  });
  await page.getByRole("tab", { name: "门户首页", exact: true }).click();
  await page.waitForURL(/\/$/);
  await expectOnlyWordmark();
});

test("explicit intro replay types the welcome after a short entry", async ({ page }) => {
  await useBriefEntry(page);
  await recordWelcomeTyping(page);
  await page.goto("/", { waitUntil: "domcontentloaded" });
  await settledHeading(page);
  const input = page.locator("#xca-command-input");
  await input.fill("xca intro");
  await input.press("Enter");
  await expect(page.locator("html")).toHaveAttribute("data-xca-intro", "running");
  await page.keyboard.press("Escape");
  await expect(page.locator(".xca-terminal-hero--intro")).toHaveCount(0);
  await expect(page.locator(".xca-terminal-title__particles")).toBeVisible();
  await settledHeading(page);
  await expectCompleteTyping(page);
});

test("the subtitle types the page line, deletes it and advances @cinematic", async ({ page }) => {
  await openHero(page);
  await settledHeading(page);
  const visible = page.locator(".xca-terminal-subtitle .xca-typewriter__letter--visible");
  const accessible = page.locator(".xca-terminal-subtitle .xca-terminal-sr-only");
  await expect(accessible).toHaveText(firstSubtitle);
  await expect.poll(() => visible.count(), { timeout: 5000, intervals: [50] }).toBeGreaterThan(1);
  const glide = await page
    .locator(".xca-terminal-subtitle .xca-typewriter__caret")
    .evaluate((node) => Number.parseFloat(getComputedStyle(node).transitionDuration));
  expect(glide).toBeGreaterThan(0);
  await expect(visible).toHaveCount(firstSubtitleLength, { timeout: 20000 });
  await expect.poll(() => visible.count(), { timeout: 15000 }).toBeLessThan(firstSubtitleLength);
  await expect(accessible).not.toHaveText(firstSubtitle, { timeout: 25000 });
});

for (const [locale, copy] of [
  ["zh-CN", firstSubtitle],
  ["en", firstEnglishSubtitle],
] as const) {
  test(`the ${locale} subtitle pauses between words and clauses`, async ({
    page,
    context,
    baseURL,
  }) => {
    if (baseURL === undefined) throw new Error("A base URL is required to set the locale cookie");
    await context.addCookies([{ name: "xca-locale", value: locale, url: baseURL }]);
    await useBriefEntry(page);
    await page.clock.install({ time: new Date("2026-01-01T00:00:00Z") });
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await expect(page.locator(".xca-terminal-hero__subtitle")).not.toHaveClass(/--waiting/);
    // Jump once before sampling so a busy runner cannot overtake the pause target.
    // 采样前一次跳到预设时刻，避免运行器繁忙时错过暂停时间。
    await page.clock.pauseAt(new Date("2026-01-01T01:00:00Z"));

    const subtitle = page.locator(".xca-terminal-subtitle");
    const visible = subtitle.locator(".xca-typewriter__letter--visible");
    const accessible = subtitle.locator(".xca-terminal-sr-only");
    const length = Array.from(copy).length;
    await expect(accessible).toHaveText(copy);
    await subtitle.evaluate((root, length) => {
      const pauses = { letter: false, word: false, clause: false, finished: false };
      Object.assign(window, { xcaSubtitlePauses: pauses });
      let previous = { count: 0, glyph: "", at: 0 };
      const observer = new MutationObserver(() => {
        const letters = root.querySelectorAll(".xca-typewriter__letter--visible");
        const count = letters.length;
        if (count === previous.count) return;
        const at = performance.now();
        const delay = at - previous.at;
        if (previous.count > 0 && count === previous.count + 1) {
          if (previous.glyph === " ") pauses.word ||= delay >= 80;
          else if (/[，;]/u.test(previous.glyph)) pauses.clause ||= delay >= 190;
          else pauses.letter ||= delay >= 42 && delay < 80;
        }
        previous = { count, glyph: letters[count - 1]?.textContent ?? "", at };
        if (count === length) {
          pauses.finished = true;
          observer.disconnect();
        }
      });
      observer.observe(root, { subtree: true, attributes: true, attributeFilter: ["class"] });
    }, length);
    await page.clock.runFor(500);
    const printed = await visible.count();
    expect(printed).toBeGreaterThan(4);
    expect(printed).toBeLessThan(length);
    const glide = await subtitle.locator(".xca-typewriter__caret").evaluate((node) => {
      const style = getComputedStyle(node);
      const raw = style.getPropertyValue("--neoverse-motion-caret-glide-duration").trim();
      const parsed = Number.parseFloat(raw);
      const cap =
        Number.isFinite(parsed) && parsed > 0 ? (raw.endsWith("ms") ? parsed : parsed * 1000) : 200;
      const duration = style.transitionDuration;
      return {
        duration: Number.parseFloat(duration) * (duration.endsWith("ms") ? 1 : 1000),
        cap,
      };
    });
    expect(glide.duration).toBeGreaterThan(0);
    // The subtitle's short letter rhythm overlaps consecutive caret moves; the glide still
    // stays within the shared caret cap instead of lagging behind the printed line.
    // 副标题字距短，相邻光标移动会重叠；滑动仍不超过共享光标上限，不会拖在打印行之后。
    expect(glide.duration).toBeLessThanOrEqual(glide.cap);

    await page.clock.runFor(6200);
    const pauses = await page.evaluate(() =>
      "xcaSubtitlePauses" in window ? window.xcaSubtitlePauses : null,
    );
    expect(pauses).toEqual({ letter: true, word: true, clause: true, finished: true });
  });
}

test("the subtitle caret keeps its shared length and follows its glyph onto a wrapped line", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 900 });
  await openHero(page);
  await settledHeading(page);
  await expect(page.locator(".xca-terminal-subtitle .xca-typewriter__letter--visible")).toHaveCount(
    firstSubtitleLength,
    {
      timeout: 20000,
    },
  );
  const geometry = await page.evaluate(() => {
    const letters = [
      ...document.querySelectorAll<HTMLElement>(".xca-terminal-subtitle .xca-typewriter__letter"),
    ];
    const cursor = document.querySelector<HTMLElement>(
      ".xca-terminal-subtitle .xca-typewriter__letter--cursor",
    );
    const caret = document.querySelector<HTMLElement>(
      ".xca-terminal-subtitle .xca-typewriter__caret",
    );
    const first = letters[0];
    if (!first || !cursor || !caret) throw new Error("A wrapped subtitle needs a cursor and caret");
    caret.style.transition = "none";
    const style = getComputedStyle(cursor);
    const cursorBox = cursor.getBoundingClientRect();
    const caretBox = caret.getBoundingClientRect();
    return {
      lines: new Set(letters.map((node) => Math.round(node.getBoundingClientRect().top))).size,
      firstTop: first.getBoundingClientRect().top,
      cursorTop: cursorBox.top,
      offset: Math.abs(caretBox.top + caretBox.height / 2 - (cursorBox.top + cursorBox.height / 2)),
      height: caretBox.height,
      expectedHeight: Number.parseFloat(style.fontSize),
      fontSize: Number.parseFloat(style.fontSize),
    };
  });
  expect(geometry.lines).toBeGreaterThan(1);
  expect(geometry.cursorTop).toBeGreaterThan(geometry.firstTop);
  expect(geometry.offset).toBeLessThanOrEqual(geometry.fontSize * 0.04);
  // Every glyph uses the shared 1em bar instead of its own ink box.
  // 每个字形都使用共享的 1em 光标条，而不是自身的墨迹盒。
  expect(Math.abs(geometry.height - geometry.expectedHeight)).toBeLessThanOrEqual(0.5);
});

test("reduced motion shows the complete subtitle without a caret", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await openHero(page);
  await settledHeading(page);
  await expect(page.locator(".xca-terminal-subtitle .xca-typewriter__letter--visible")).toHaveCount(
    firstSubtitleLength,
  );
  await expect(page.locator(".xca-terminal-subtitle .xca-typewriter__caret")).toBeHidden();
});

test("terminal interaction finishes the subtitle and freezes its caret", async ({ page }) => {
  await openHero(page);
  await settledHeading(page);
  const visible = page.locator(".xca-terminal-subtitle .xca-typewriter__letter--visible");
  await expect.poll(() => visible.count(), { timeout: 20000 }).toBeGreaterThan(0);
  const before = await visible.count();
  expect(before).toBeLessThan(firstSubtitleLength);
  await page.locator(".xca-terminal-screen").click({ position: { x: 30, y: 140 } });
  expect(await visible.count()).toBeLessThan(firstSubtitleLength);
  await expect(visible).toHaveCount(firstSubtitleLength, { timeout: 10000 });
  await expect(page.locator(".xca-terminal-subtitle .xca-typewriter__caret")).toBeHidden();
  await page.waitForTimeout(4000);
  await expect(visible).toHaveCount(firstSubtitleLength);
});

test("the hero welcome and subtitle are localized", async ({ page, context, baseURL }) => {
  if (baseURL === undefined) throw new Error("A base URL is required to set the locale cookie");
  await context.addCookies([{ name: "xca-locale", value: "en", url: baseURL }]);
  await page.setViewportSize({ width: 320, height: 760 });
  await openHero(page);
  const heading = page.locator("#xca-terminal-title");
  await expect(heading).toHaveAttribute("aria-label", welcomeEn);
  const welcome = heading.locator(".xca-terminal-title__welcome-sizing");
  const bounds = await welcome.evaluate((node) => {
    const box = node.getBoundingClientRect();
    return {
      left: box.left,
      right: box.right,
      lines: box.height / Number.parseFloat(getComputedStyle(node).lineHeight),
    };
  });
  expect(bounds.left).toBeGreaterThan(0);
  expect(bounds.right).toBeLessThan(320);
  expect(bounds.lines).toBeCloseTo(1);
  await settledHeading(page);
  await expect(page.locator(".xca-terminal-subtitle .xca-terminal-sr-only")).toHaveText(
    firstEnglishSubtitle,
  );
});

test("hero copy no longer carries accent markers", () => {
  for (const lines of Object.values(heroSubtitles)) {
    for (const line of lines) expect(line).not.toContain("**");
  }
});

test.describe("fractional wordmark canvas", () => {
  test.use({ deviceScaleFactor: 1.25 });

  test("clears the physical canvas edges before drawing the assembling wordmark", async ({
    page,
  }) => {
    await page.addInitScript(() => {
      const prototype = CanvasRenderingContext2D.prototype;
      const original = prototype.clearRect;
      prototype.clearRect = function (x, y, width, height) {
        if (!this.canvas.classList.contains("xca-terminal-title__particles")) {
          original.call(this, x, y, width, height);
          return;
        }

        // Seed both rounded edges so a partial clear fails without waiting for a random streak.
        // 先在取整后的两条边缘写入像素，不依赖粒子恰好经过边缘就能检出清屏缺口。
        const { width: physicalWidth, height: physicalHeight } = this.canvas;
        this.save();
        this.setTransform(1, 0, 0, 1, 0, 0);
        this.fillStyle = "#000";
        this.globalAlpha = 1;
        this.fillRect(0, physicalHeight - 1, physicalWidth, 1);
        this.fillRect(physicalWidth - 1, 0, 1, physicalHeight);
        this.restore();

        original.call(this, x, y, width, height);
        const bottom = this.getImageData(0, physicalHeight - 1, physicalWidth, 1).data;
        const right = this.getImageData(physicalWidth - 1, 0, 1, physicalHeight).data;
        const clean = [bottom, right].every((edge) =>
          edge.every((value, index) => index % 4 !== 3 || value === 0),
        );
        Object.assign(window, { xcaWordmarkEdgesClear: clean });
        prototype.clearRect = original;
      };
    });
    await openHero(page);
    await settledHeading(page);
    expect(
      await page.evaluate(() =>
        "xcaWordmarkEdgesClear" in window ? window.xcaWordmarkEdgesClear : undefined,
      ),
    ).toBe(true);
    await expect(page.locator(".xca-terminal-title__particles")).toHaveCount(0);
  });
});
