import { expect, test } from "@playwright/test";
import { useBriefEntry } from "../support/entry";
import { SETTLE_TIMEOUT } from "../support/timing";

test.beforeEach(async ({ page }) => {
  await useBriefEntry(page);
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/", { waitUntil: "domcontentloaded" });
  await expect(
    page.locator("[data-variant=language] .ui-segmented-control__slider"),
  ).toHaveAttribute("data-ready", "true");
});

test("language switching preserves the terminal and persists through SSR and reload", async ({
  page,
  request,
}) => {
  const input = page.locator("#xca-command-input");
  await input.fill("cd /community");
  await input.press("Enter");
  await expect(input).not.toHaveAttribute("readonly");
  await input.fill("echo pending");
  await page
    .getByRole("radiogroup", { name: "语言" })
    .getByRole("radio", { name: "English" })
    .click();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page).toHaveTitle("XCA · Computer Association");
  await expect(input).toHaveValue("echo pending");
  await expect(page.locator(".xca-terminal-history")).toContainText(
    "Type help for commands, or use xca explore to get started.",
  );
  await input.fill("pwd");
  await input.press("Enter");
  await expect(page.locator(".xca-terminal-line").last()).toHaveText("/community");
  await input.fill("help");
  await input.press("Enter");
  await expect(page.locator(".xca-terminal-history")).toContainText("List available commands");
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page).toHaveTitle("XCA · Computer Association");
  // Read raw HTML separately from the hydrated page to prove locale-aware SSR.
  // 单独读取原始 HTML 与水合后的页面，以证明 SSR 具备语言感知。
  const response = await request.get("/", { headers: { Cookie: "xca-locale=en" } });
  expect(response.ok()).toBe(true);
  const html = await response.text();
  expect(html).toContain('lang="en"');
  expect(html).toContain("XCA · Computer Association");
  await expect(
    page.locator("[data-variant=language] .ui-segmented-control__slider"),
  ).toHaveAttribute("data-ready", "true");
  await page
    .getByRole("radiogroup", { name: "Language" })
    .getByRole("radio", { name: "中文" })
    .click();
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN");
  await expect(page.getByRole("tab", { name: "门户首页", exact: true })).toBeVisible();
});

test("an unsupported cookie falls back to Chinese", async ({ page, context, baseURL }) => {
  if (baseURL === undefined) throw new Error("A base URL is required to set the locale cookie");
  await context.addCookies([{ name: "xca-locale", value: "unsupported", url: baseURL }]);
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN");
  await expect(page.getByRole("radio", { name: "中文" })).toHaveAttribute("aria-checked", "true");
});

function measureHeaderIssues() {
  function overlappingGroups(groups: DOMRect[]) {
    const issues: string[] = [];
    for (const [index, a] of groups.entries()) {
      for (let next = index + 1; next < groups.length; next++) {
        const b = groups[next];
        if (!b) throw new Error(`Header group ${next} is missing`);
        if (!(a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top))
          issues.push("overlapping header groups");
      }
    }
    return issues;
  }
  const header = document.querySelector<HTMLElement>(".site-header");
  if (!header) throw new Error("The header is required to measure localized navigation");
  const issues: string[] = [];
  const rowControls = [
    ...header.querySelectorAll<HTMLElement>(
      ".site-logo, :scope > .site-navigation [role=tab], :scope > .site-controls [role=radiogroup], .site-menu > button",
    ),
  ].map((element) => element.getBoundingClientRect());
  const rowCenters = rowControls.map((rect) => rect.top + rect.height / 2);
  if (Math.max(...rowCenters) - Math.min(...rowCenters) > 1) issues.push("misaligned header row");
  for (const control of header.querySelectorAll<HTMLElement>("a, button")) {
    const rect = control.getBoundingClientRect();
    if (rect.left < 0 || rect.right > window.innerWidth) issues.push("offscreen control");
  }
  const selectors = [".site-header__brand", ".site-controls"];
  const docked = window.matchMedia("(max-width: 38rem)").matches;
  if (!docked) selectors.push(".site-navigation");
  else {
    const list = document.querySelector(".site-navigation--dock .ui-tabs__list");
    if (!list) throw new Error("The mobile navigation dock is missing");
    const box = list.getBoundingClientRect();
    if (Math.abs(box.left + box.width / 2 - window.innerWidth / 2) > 1)
      issues.push("off-centre dock");
  }
  const groups = selectors.map((selector) => {
    const group = header.querySelector(selector);
    if (!group) throw new Error(`Header group is missing: ${selector}`);
    return group.getBoundingClientRect();
  });
  issues.push(...overlappingGroups(groups));
  // The bar centres the navigation on its own midline, not on the space left between the
  // brand and the settings, so unequal localized widths never shift it sideways.
  // 顶栏以自身中线居中导航，而不是以标识与设置之间的剩余空间居中，两侧宽度不等也不会偏移。
  const surface = header.querySelector<HTMLElement>(":scope > .site-navigation .ui-tabs__list");
  if (surface) {
    const bar = header.getBoundingClientRect();
    const anchor = surface.getBoundingClientRect();
    if (Math.abs(anchor.left + anchor.width / 2 - (bar.left + bar.width / 2)) > 1)
      issues.push("off-centre navigation");
  }
  return issues;
}
test("header navigation stays centred and settings remain reachable without overlap in both languages", async ({
  page,
}) => {
  for (const width of [320, 390, 610, 900, 1121, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    // The header swaps to its compact layout from a media query; wait for the rendered
    // markup to follow the viewport before looking for the menu trigger.
    // 页头按媒体查询切换到紧凑布局；先等渲染结果跟随新视口，再查找菜单触发按钮。
    await page.waitForFunction(() => {
      const compact = window.matchMedia("(max-width: 70rem)").matches;
      return compact === Boolean(document.querySelector(".site-menu"));
    });
    const mobileMenu = page.locator(".site-menu > button");
    if ((await mobileMenu.count()) > 0) {
      if ((await mobileMenu.getAttribute("aria-expanded")) !== "true") await mobileMenu.click();
      // The panel must report itself open before its controls can be clicked.
      // 面板必须先报告已展开，其控件才可以点击。
      await expect(mobileMenu).toHaveAttribute("aria-expanded", "true");
      await expect(page.locator(".site-controls")).toBeVisible();
    }
    for (const language of ["English", "中文"]) {
      await page
        .locator(".site-controls")
        .getByRole("radio", { name: language, exact: true })
        .click({ timeout: SETTLE_TIMEOUT });
      // Measure the language the click asked for, not the one still painted from the previous pass.
      // 测量点击目标语言，而不是上一轮仍绘制的语言。
      await expect(page.locator("html")).toHaveAttribute(
        "lang",
        language === "English" ? "en" : "zh-CN",
      );
      const differences = await page.evaluate(measureHeaderIssues);
      expect(differences, `${language}, ${width}px`).toEqual([]);
    }
  }
});

test("locale switching keeps the header glass backdrop without chrome view-transition isolation", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "no-preference" });
  await page.goto("/about", { waitUntil: "domcontentloaded" });
  await expect(page.getByRole("heading", { level: 1, name: "关于我们" })).toBeVisible();
  await expect(page.locator(".site-header-wrap")).not.toHaveAttribute(
    "data-neoverse-appearance-chrome",
  );
  await expect(
    page.locator("[data-variant=language] .ui-segmented-control__slider"),
  ).toHaveAttribute("data-ready", "true");

  await page.getByRole("radio", { name: "English", exact: true }).click();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page.locator("html")).not.toHaveAttribute("data-neoverse-appearance-motion");

  // Header blur and background tint must stay intact rather than disappearing on locale swap.
  // 切换语言后页头的背景模糊与底色必须保持完整，不能消失。
  const headerSurface = await page.evaluate(() => {
    const wrap = document.querySelector<HTMLElement>(".site-header-wrap");
    const header = document.querySelector<HTMLElement>(".site-header");
    if (!wrap || !header) return null;
    const style = getComputedStyle(header);
    return {
      wrapHasChromeAttr: wrap.hasAttribute("data-neoverse-appearance-chrome"),
      wrapViewTransitionName: getComputedStyle(wrap).viewTransitionName,
      backdropFilter: style.backdropFilter,
      backgroundColor: style.backgroundColor,
    };
  });

  expect(headerSurface).not.toBeNull();
  expect(headerSurface?.wrapHasChromeAttr).toBe(false);
  expect(headerSurface?.wrapViewTransitionName).toBe("none");
  expect(headerSurface?.backdropFilter).toContain("blur(");
  expect(headerSurface?.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");
});
