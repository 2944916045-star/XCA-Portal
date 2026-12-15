import { expect, type Page, test } from "@playwright/test";
import { AUDITORIUM } from "../../../app/features/intro/core/intro-auditorium";
import { acknowledgePreview } from "../support/entry";
import {
  advanceToScreen,
  approachPositions,
  expectCenteredTerminal,
  expectStageGlass,
  freezeApproach,
  recordBannerPrinting,
  resumeScene,
} from "../support/journey";
import { setThemePreference } from "../support/preferences";
import { recordTerminal, SCENE_TIMEOUT, terminalRecords } from "../support/timing";

test.beforeEach(acknowledgePreview);

function observeSceneErrors(page: Page) {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => {
    if (message.type() === "error" && /WebGLProgram|shader/i.test(message.text()))
      errors.push(message.text());
  });
  return errors;
}

async function expectAuditoriumFrame(page: Page, fraction: number, previousWidth: number) {
  const terminal = page.locator(".xca-terminal-window");
  await expect(terminal).toHaveCSS("visibility", "visible");
  await expect(terminal).toHaveCSS("opacity", "1");
  await expect(terminal).toHaveAttribute("inert", "");
  await expect(page.locator(".ui-terminal-surface__header")).toHaveCSS("opacity", "0");
  await expect(page.locator(".xca-terminal-bootlog__line")).toHaveCount(0);
  await expectStageGlass(page);
  if (fraction >= 0.78) return previousWidth;

  const canvas = page.locator("canvas.xca-ca-intro__mesh");
  const coverage = await canvas.evaluate(async (element: HTMLCanvasElement) => {
    // Read the upper wall and ceiling before the compositor clears the drawing buffer.
    // 在合成器清空绘制缓冲区前读取上方墙面与吊顶的覆盖率。
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    const gl = element.getContext("webgl2");
    if (!gl || gl.isContextLost()) throw new Error("Journey WebGL context required");
    const width = gl.drawingBufferWidth;
    const y = Math.floor(gl.drawingBufferHeight * 0.95);
    const pixels = new Uint8Array(width * 4);
    gl.readPixels(0, y, width, 1, gl.RGBA, gl.UNSIGNED_BYTE, pixels);
    let alpha = 0;
    for (let i = 3; i < pixels.length; i += 4) alpha += pixels[i] ?? 0;
    return alpha / (width * 255);
  });
  expect(coverage).toBeGreaterThan(0.99);
  const screen = await terminal.boundingBox();
  const width = screen?.width ?? 0;
  expect(width).toBeGreaterThan(previousWidth);
  return width;
}

test("stage wing lights stay lit during subpixel camera motion @cinematic", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await setThemePreference(page, "dark");
  await page.goto("/", { waitUntil: "domcontentloaded" });
  await expect(page.locator(".xca-ca-intro")).toHaveAttribute("data-journey", "approach", {
    timeout: SCENE_TIMEOUT,
  });
  const [start] = await approachPositions(page, [AUDITORIUM.entrance - 440]);
  if (start === undefined) throw new Error("Missing auditorium camera position");
  const canvas = page.locator("canvas.xca-ca-intro__mesh");
  const rows: number[][] = [];
  for (let step = 0; step < 16; step++) {
    await freezeApproach(page, start + step / 8000);
    rows.push(
      await canvas.evaluate(async (element: HTMLCanvasElement) => {
        await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
        const gl = element.getContext("webgl2");
        if (!gl || gl.isContextLost()) throw new Error("Journey WebGL context required");
        const width = gl.drawingBufferWidth;
        const pixels = new Uint8Array(width * 4);
        gl.readPixels(
          0,
          Math.floor(gl.drawingBufferHeight * 0.68),
          width,
          1,
          gl.RGBA,
          gl.UNSIGNED_BYTE,
          pixels,
        );
        return Array.from(pixels.filter((_, index) => index % 4 === 1));
      }),
    );
  }
  // A moving edge may brighten or darken a pixel, but should not flash and immediately reverse.
  // 移动的边缘可以逐渐变亮或变暗，同一像素不应在一帧内闪亮又熄灭。
  const width = rows[0]?.length ?? 0;
  for (const side of [0, 1]) {
    let reversal = 0;
    let peak = 0;
    for (let x = Math.floor(width * 0.12); x < width * 0.29; x++) {
      const column = side ? width - 1 - x : x;
      for (let i = 1; i < rows.length - 1; i++) {
        const value = rows[i]?.[column] ?? 0;
        const before = value - (rows[i - 1]?.[column] ?? 0);
        const after = value - (rows[i + 1]?.[column] ?? 0);
        peak = Math.max(peak, value);
        if (before * after > 0)
          reversal = Math.max(reversal, Math.min(Math.abs(before), Math.abs(after)));
      }
    }
    expect(peak).toBeGreaterThan(125);
    expect(reversal).toBeLessThan(24);
  }
});

for (const mode of [
  { width: 1440, height: 900, theme: "dark", dpr: 1 },
  { width: 1440, height: 900, theme: "light", dpr: 1 },
  { width: 390, height: 844, theme: "dark", dpr: 2 },
]) {
  test.describe(`journey ${mode.theme} ${mode.width}px DPR ${mode.dpr}`, () => {
    test.use({ viewport: mode, deviceScaleFactor: mode.dpr });
    test("the stage glass appears after CA without exposing terminal chrome @cinematic", async ({
      page,
    }) => {
      const errors = observeSceneErrors(page);
      await setThemePreference(page, mode.theme);
      await page.goto("/", { waitUntil: "domcontentloaded" });
      const scene = page.locator(".xca-ca-intro");
      await expect(scene).toHaveAttribute("data-journey", "approach", { timeout: SCENE_TIMEOUT });
      await expect(scene).toHaveAttribute("data-render-engine", "three");
      let screenWidth = 0;
      for (const fraction of [0, 0.24, 0.43, 0.57, 0.65, 0.68, 0.72, 0.78, 0.8]) {
        await freezeApproach(page, fraction);
        if (fraction >= 0.65)
          screenWidth = await expectAuditoriumFrame(page, fraction, screenWidth);
        else await expect(page.locator(".xca-terminal-window")).toHaveCSS("visibility", "hidden");
        await page.screenshot({ path: test.info().outputPath(`camera-${fraction}.png`) });
      }
      expect(errors).toEqual([]);
    });

    test("the stage glass becomes the single readable terminal through boot and docking @cinematic", async ({
      page,
    }) => {
      const errors = observeSceneErrors(page);
      await setThemePreference(page, mode.theme);
      // Record boot progression per DOM batch; frame sampling cannot keep up on CI runners.
      // 按 DOM 批次记录开机进度；CI 运行器上逐帧采样跟不上。
      await recordTerminal(page);
      await page.goto("/", { waitUntil: "domcontentloaded" });
      const scene = page.locator(".xca-ca-intro");
      await expect(scene).toHaveAttribute("data-journey", "approach", { timeout: SCENE_TIMEOUT });
      const terminal = page.locator(".xca-terminal-window");
      await terminal.evaluate((node) => node.setAttribute("data-journey-persistent", "yes"));
      await freezeApproach(page, 0.8);
      await resumeScene(page);
      await advanceToScreen(page, "boot");
      await expect(page.locator(".xca-terminal-screen")).toHaveClass(/xca-terminal-screen--boot/, {
        timeout: SCENE_TIMEOUT,
      });
      await recordBannerPrinting(page);
      await expect(terminal).toHaveAttribute("data-journey-persistent", "yes");
      await expectCenteredTerminal(page, mode);
      await advanceToScreen(page, "ready");
      await expect(page.locator(".xca-terminal-screen")).toHaveClass(/xca-terminal-screen--ready/, {
        timeout: SCENE_TIMEOUT,
      });
      await expect(page.locator(".xca-terminal-hero__heading")).not.toHaveCSS("opacity", "0");
      await expect(scene).toHaveCount(0);
      await expect(terminal).toHaveAttribute("data-journey-persistent", "yes");
      // Boot lines print one at a time; the records prove it without racing live counts.
      // 开机日志逐行打印；记录足以证明，无需与实时行数赛跑。
      const { sequence } = await terminalRecords(page);
      // Assert transient stages from the DOM recorder, not from a later live render.
      // 通过 DOM 记录断言瞬时阶段，不依赖随后读取的实时画面。
      const cruise = sequence.findIndex((entry) => entry.stage === "cruise");
      const retreat = sequence.findIndex((entry) => entry.stage === "retreat");
      expect(cruise).toBeGreaterThanOrEqual(0);
      expect(retreat).toBeGreaterThan(cruise);
      expect(sequence.some((entry) => entry.screen.includes("brand"))).toBe(true);
      const cruiseLines = sequence
        .filter((entry) => entry.stage === "cruise")
        .map((entry) => entry.bootLines);
      expect(Math.max(0, ...cruiseLines)).toBeLessThan(5);
      expect(cruiseLines.some((count) => count > 0)).toBe(true);
      // The boot log unmounts once the terminal is ready, so only its printed prefix is monotonic.
      // 终端就绪后开机日志会卸载，因此只有已打印的前缀需要单调。
      const printedRecords = sequence.filter((entry) => entry.bootLines > 0);
      expect(Math.max(0, ...printedRecords.map((entry) => entry.bootLines))).toBe(6);
      for (let index = 1; index < printedRecords.length; index++) {
        const current = printedRecords[index];
        const previous = printedRecords[index - 1];
        if (!current || !previous) throw new Error("Boot records must be consecutive");
        expect(current.bootLines - previous.bootLines).toBeGreaterThanOrEqual(0);
        expect(current.bootLines - previous.bootLines).toBeLessThanOrEqual(1);
      }
      const printed: number[] = await page
        .locator(".xca-terminal-screen")
        .evaluate((node) => JSON.parse((node as HTMLElement).dataset.printedBannerRows ?? "[]"));
      expect(printed).toContain(1);
      for (let index = 1; index < printed.length; index++) {
        expect((printed[index] ?? 0) - (printed[index - 1] ?? 0)).toBeLessThanOrEqual(1);
      }
      await expect(terminal).toHaveCount(1);
      await page.locator("#xca-command-input").fill("echo journey-ready");
      await page.locator("#xca-command-input").press("Enter");
      await expect(page.locator(".xca-terminal-line").last()).toHaveText("journey-ready");
      expect(errors).toEqual([]);
    });
  });
}
