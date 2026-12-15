import { expect, type Page, test } from "@playwright/test";
import { acknowledgePreview } from "../support/entry";
import { recordTerminal, terminalRecords } from "../support/timing";

test.beforeEach(acknowledgePreview);

type Graphics = "unavailable" | "blocked";

async function setGraphics(page: Page, graphics: Graphics) {
  await page.addInitScript((mode) => {
    const getContext = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, ...args) {
      if (args[0] !== "webgl2") return Reflect.apply(getContext, this, args);
      if (mode === "blocked") throw new Error("WebGL2 is blocked");
      return null;
    } as typeof getContext;
  }, graphics);
}

for (const graphics of ["unavailable", "blocked"] as const) {
  test(`a ${graphics} GPU plays the flat entry and hands over one usable terminal`, async ({
    page,
  }) => {
    await setGraphics(page, graphics);
    await recordTerminal(page);
    const panoramas: string[] = [];
    page.on("request", (request) => {
      if (new URL(request.url()).pathname.startsWith("/intro/")) panoramas.push(request.url());
    });
    await page.goto("/", { waitUntil: "domcontentloaded" });
    await page
      .locator(".xca-terminal-window")
      .evaluate((node) => node.setAttribute("data-original-terminal", "yes"));
    const mark = page.locator('.xca-ca-intro[data-intro-scene="flat"]');
    await expect(mark).toBeVisible({ timeout: 5000 });
    // The flat entry never mounts a projected scene or a canvas.
    await expect(mark.locator("canvas")).toHaveCount(0);
    await expect(mark.locator(".xca-intro-flat__line")).toHaveCount(0);
    await expect(page.locator(".xca-terminal-bootlog__line").first()).toBeVisible({
      timeout: 5000,
    });
    await expect(mark).toHaveCount(0);
    const input = page.locator("#xca-command-input");
    await expect(input).toBeEnabled({ timeout: 30_000 });
    const { sequence } = await terminalRecords(page);
    const ticks = sequence.filter((entry) => entry.progress !== null);
    // The flat scene has no docking wait after the content cue.
    // 二维入场在内容提示后无须等待归位。
    const content = ticks.find((entry) => entry.bootLines >= 5);
    expect(content?.progress).toBeGreaterThanOrEqual(75);
    expect(ticks.find((entry) => entry.progress === 100)?.bootLines).toBe(6);
    await input.fill("echo flat-entry");
    await input.press("Enter");
    await expect(page.locator(".xca-terminal-line").last()).toHaveText("flat-entry");
    await expect(page.locator(".xca-terminal-window")).toHaveAttribute(
      "data-original-terminal",
      "yes",
    );
    expect(panoramas).toEqual([]);
  });
}

test("the prompt and expand control fade and rise into the ready terminal", async ({ page }) => {
  await setGraphics(page, "unavailable");
  await page.goto("/", { waitUntil: "domcontentloaded" });
  await expect(page.locator(".xca-terminal-screen--boot")).toBeVisible();
  const input = page.locator("#xca-command-input");
  const expand = page.getByRole("button", { name: "展开终端", exact: true });
  await expect(input).toBeDisabled();
  await expect(expand).toHaveCount(0);

  const controls = await page.locator(".xca-terminal-window").evaluate(async (terminal) => {
    const { promise, resolve } = Promise.withResolvers<void>();
    const observer = new MutationObserver(check);
    function check() {
      if (terminal.classList.contains("xca-terminal-window--intro")) return;
      observer.disconnect();
      resolve();
    }
    observer.observe(terminal, { attributes: true, attributeFilter: ["class"] });
    check();
    await promise;

    return [".xca-terminal-prompt", '[data-window-action="maximize"]'].map((selector) => {
      const control = terminal.querySelector(selector);
      if (!control) throw new Error(`Ready control missing: ${selector}`);
      const animations = control.getAnimations();
      for (const animation of animations) {
        animation.pause();
        animation.currentTime = Number(animation.effect?.getComputedTiming().duration) / 2;
      }
      const style = getComputedStyle(control);
      const midpoint = {
        opacity: Number(style.opacity),
        offset: new DOMMatrixReadOnly(style.transform).m42,
      };
      for (const animation of animations) animation.finish();
      return midpoint;
    });
  });
  for (const { opacity, offset } of controls) {
    expect(opacity).toBeGreaterThan(0);
    expect(opacity).toBeLessThan(1);
    expect(offset).toBeGreaterThan(0);
  }
  await expect(input).toBeFocused();
  await expand.click();
  await expect(page.getByRole("button", { name: "还原终端大小", exact: true })).toBeVisible();
});

test("skipping the flat entry keeps the welcome screen and its terminal", async ({ page }) => {
  await setGraphics(page, "unavailable");
  await page.goto("/", { waitUntil: "domcontentloaded" });
  await expect(page.locator('.xca-ca-intro[data-intro-scene="flat"]')).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.locator(".xca-ca-intro")).toHaveCount(0, { timeout: 30_000 });
  await expect(page.locator(".xca-terminal-bootlog")).toHaveCount(0);
  const input = page.locator("#xca-command-input");
  await expect(input).toBeEnabled({ timeout: 30_000 });
  await input.fill("echo after-flat-skip");
  await input.press("Enter");
  await expect(page.locator(".xca-terminal-line").last()).toHaveText("after-flat-skip");
});
