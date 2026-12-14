import { describe, expect, it } from "bun:test";
import {
  type ChapterMetrics,
  evaluateChapterMotion,
  resolveActiveChapterIndex,
  resolveParallaxScale,
  type ScrollMotionConfig,
  snapParallaxOffset,
} from "./about-scroll-math";

const baseConfig: Omit<ScrollMotionConfig, "scrollY"> = {
  viewportHeight: 800,
  anchorInset: 0,
  maxScrollY: 2200,
  midDistance: 16,
  farDistance: 32,
  parallaxScale: 1,
  easing: "linear",
};
const middle: ChapterMetrics = { top: 900, height: 520, role: "middle" };

describe("about scroll motion math", () => {
  it("keeps the first chapter readable at the top and fades it out when leaving", () => {
    const hero: ChapterMetrics = { top: 80, height: 640, role: "first" };
    const read = (scrollY: number) => evaluateChapterMotion(hero, { ...baseConfig, scrollY });
    expect(
      evaluateChapterMotion(hero, { ...baseConfig, viewportHeight: 1000, scrollY: 0 }).foregroundY,
    ).toBe(0);
    for (const y of [0, 260, 440]) {
      expect(read(y)).toMatchObject({ phase: "active", stageOpacity: 1, stageY: 0, stageScale: 1 });
    }
    const leaving = read(580);
    expect(leaving.phase).toBe("exiting");
    expect(leaving.stageOpacity).toBeLessThan(0.75);
    expect(leaving.stageScale).toBeLessThan(0.99);
    expect(leaving.stageY).toBeLessThan(-12);
    expect(leaving.foregroundY).toBeLessThan(leaving.stageY);
  });

  it("reveals middle chapters with opacity, scale, and staggered foreground depth", () => {
    const read = (scrollY: number, chapter = middle) =>
      evaluateChapterMotion(chapter, { ...baseConfig, scrollY });
    const entering = read(240);
    expect(entering.phase).toBe("entering");
    expect(entering.stageOpacity).toBeGreaterThan(0.1);
    expect(entering.stageOpacity).toBeLessThan(0.8);
    expect(entering.foregroundOpacity).toBeLessThan(entering.stageOpacity);
    expect(entering.stageScale).toBeLessThan(0.98);
    expect(entering.stageY).toBeGreaterThan(24);
    expect(entering.foregroundY).toBeGreaterThan(entering.stageY);
    expect(entering.objectY).toBeLessThan(-20);

    const settled = read(580);
    expect(settled).toMatchObject({
      phase: "active",
      stageOpacity: 1,
      foregroundOpacity: 1,
      stageY: 0,
      stageScale: 1,
    });
    expect(read(1380).stageOpacity).toBeLessThan(0.6);
    expect(read(240)).toEqual(entering);
  });

  it("settles the final chapter cleanly at the bottom without fading out", () => {
    const closing: ChapterMetrics = { top: 2700, height: 420, role: "last" };
    const read = (scrollY: number) => evaluateChapterMotion(closing, { ...baseConfig, scrollY });
    expect(read(2050).foregroundOpacity).toBeLessThan(1);
    expect(read(2200)).toMatchObject({
      phase: "active",
      stageOpacity: 1,
      foregroundOpacity: 1,
      stageY: 0,
      foregroundY: 0,
      stageScale: 1,
    });
  });

  it("reduces motion distance on phones and tracks the active chapter for the rail", () => {
    const mobile = resolveParallaxScale(390);
    expect(mobile).toBeGreaterThan(0.5);
    expect(mobile).toBeLessThan(resolveParallaxScale(820));
    expect(resolveParallaxScale(820)).toBeLessThan(resolveParallaxScale(1440));

    const chapters: readonly ChapterMetrics[] = [
      { top: 80, height: 600, role: "first" },
      { top: 920, height: 560, role: "middle" },
      { top: 1700, height: 520, role: "middle" },
      { top: 2450, height: 460, role: "last" },
    ];
    expect(resolveActiveChapterIndex(chapters, 0, 800, 2200)).toBe(0);
    expect(resolveActiveChapterIndex(chapters, 850, 800, 2200)).toBe(1);
    expect(resolveActiveChapterIndex(chapters, 1620, 800, 2200)).toBe(2);
    expect(resolveActiveChapterIndex(chapters, 2200, 800, 2200)).toBe(3);
  });

  it("snaps scroll parallax offsets to the physical device pixel grid", () => {
    expect(snapParallaxOffset(-1.6, 1.5)).toBeCloseTo(-4 / 3, 6);
    expect(snapParallaxOffset(2.3, 1.5)).toBe(2);
    expect(snapParallaxOffset(2.4, 1.5)).toBeCloseTo(8 / 3, 6);
    expect(snapParallaxOffset(1.4, 2)).toBe(1.5);
    expect(snapParallaxOffset(-0.0001, 1.5)).toBe(0);
    expect(Object.is(snapParallaxOffset(-0.0001, 1), -0)).toBe(false);
    expect(snapParallaxOffset(1.6, 0)).toBe(2);
  });
});
