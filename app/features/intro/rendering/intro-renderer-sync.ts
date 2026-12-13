import { ACESFilmicToneMapping, SRGBColorSpace, WebGLRenderer } from "three";

export type IntroRendererTier = "software" | "integrated" | "discrete";

const DISCRETE_MAX_PIXELS = 8_000_000;
const INTEGRATED_MAX_PIXELS = 780_000;
const SYNC_KEYFRAME = { transform: "translateZ(var(--xca-sync, 0px))" };

/**
 * Classify a WebGL renderer string into software, integrated, or discrete hardware tiers.
 * 将 WebGL 渲染器字符串归类为软件、核显或独显层级。
 */
export function classifyIntroRenderer(info: string): IntroRendererTier {
  if (/swiftshader|llvmpipe|lavapipe|softpipe|software|basic render/i.test(info)) {
    return "software";
  }
  const intelIntegrated = /\bintel\b/i.test(info) && !/\barc(?:\(tm\))?\s+[ab]\d{3}\b/i.test(info);
  const amdIntegrated = /\bradeon(?:\(tm\))?\s+(?:graphics\b|vega\s*\d+\b|\d{3}m\b)/i.test(info);
  const mobileGpu = /\b(?:adreno|mali|powervr|vivante|tegra|immortalis)\b/i.test(info);
  if (intelIntegrated || amdIntegrated || mobileGpu) {
    return "integrated";
  }
  return "discrete";
}

/**
 * Keep the mark at device resolution; apply GPU-tier budgets to the larger scene.
 * 标识沿用设备分辨率；大场景才使用按 GPU 分级的像素预算。
 */
export function computeIntroPixelRatio(
  width: number,
  height: number,
  dpr: number,
  maxTextureSize: number,
  tier: IntroRendererTier,
  shot: "mark" | "scene",
): number {
  const safeWidth = Math.max(1, width);
  const safeHeight = Math.max(1, height);
  const nativeRatio = Math.min(dpr || 1, maxTextureSize / safeWidth, maxTextureSize / safeHeight);
  if (shot === "mark") return nativeRatio;
  const discrete = tier === "discrete";
  const maxPixels = discrete ? DISCRETE_MAX_PIXELS : INTEGRATED_MAX_PIXELS;
  return Math.min(nativeRatio, discrete ? 2 : 1, Math.sqrt(maxPixels / (safeWidth * safeHeight)));
}

// Keep the peak allocation of two samples per pixel at the largest scene size.
// 沿用最大场景每像素两次采样的总预算。
export function computeCitySamples(color: unknown, depth: unknown, width: number, height: number) {
  if (!(color instanceof Int32Array) || !(depth instanceof Int32Array)) return 0;
  const pixels = Math.floor(width) * Math.floor(height);
  for (const count of [4, 2]) {
    if (pixels * count > DISCRETE_MAX_PIXELS * 2) continue;
    if (color.includes(count) && depth.includes(count)) return count;
  }
  return 0;
}

/**
 * Size the main canvas for the mark and return the budget for the city and later shots.
 * 按标识设置主画布尺寸，并返回城市离屏层与后续分镜的像素预算。
 */
export function createRenderer(
  canvas: HTMLCanvasElement,
  context: WebGL2RenderingContext,
  width: number,
  height: number,
) {
  const renderer = new WebGLRenderer({ canvas, context, alpha: true });
  renderer.outputColorSpace = SRGBColorSpace;
  renderer.toneMapping = ACESFilmicToneMapping;
  renderer.toneMappingExposure = 1;
  renderer.autoClear = false;
  renderer.setClearColor(0, 0);
  renderer.shadowMap.enabled = true;
  renderer.shadowMap.autoUpdate = false;
  const gl = renderer.getContext();
  const info = gl.getExtension("WEBGL_debug_renderer_info");
  const rendererString = info ? String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL)) : "";
  const tier = classifyIntroRenderer(rendererString);
  const dpr = window.devicePixelRatio;
  const { maxTextureSize } = renderer.capabilities;
  const markRatio = computeIntroPixelRatio(width, height, dpr, maxTextureSize, tier, "mark");
  const sceneRatio = computeIntroPixelRatio(width, height, dpr, maxTextureSize, tier, "scene");
  // Integrated and software tiers halve transmission pass resolution while keeping original materials.
  // 核显与软件层将透射通道分辨率减半，同时保留全部原始材质。
  if (tier !== "discrete") renderer.transmissionResolutionScale = 0.5;
  renderer.setDrawingBufferSize(width, height, markRatio);
  return { renderer, sceneRatio };
}

/**
 * Keep WAAPI-transformed DOM elements locked to the main-thread WebGL commit cadence.
 * 使 WAAPI 变换的 DOM 元素与主线程 WebGL 提交节拍保持同步。
 */
export function createCompositorSync(targets: readonly (HTMLElement | null)[]) {
  const locks = new Map<HTMLElement, Animation>();
  function sync() {
    for (const target of targets) {
      if (!target) continue;
      const lock = locks.get(target);
      const hasPrimary = target
        .getAnimations()
        .some((animation) => animation !== lock && animation.playState === "running");
      if (hasPrimary && !lock) {
        // An additive var() transform prevents compositor-thread drift without changing the matrix.
        // 叠加使用 var() 的零变换可阻止合成器线程提前走位，同时保持变换矩阵完全不变。
        const nextLock = target.animate([SYNC_KEYFRAME, SYNC_KEYFRAME], {
          duration: 1000,
          iterations: Number.POSITIVE_INFINITY,
          composite: "add",
        });
        locks.set(target, nextLock);
      } else if (!hasPrimary && lock) {
        lock.cancel();
        locks.delete(target);
      }
    }
  }
  function release() {
    for (const lock of locks.values()) lock.cancel();
    locks.clear();
  }
  return { sync, release };
}
