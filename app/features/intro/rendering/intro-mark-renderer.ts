import { Fog, MathUtils, Vector3, type WebGLRenderer } from "three";
import { tokenLength } from "~/utils/cssTokens";
import {
  ARRIVAL_ENTRY,
  arrivalOpacity,
  entryGrowth,
  JOURNEY,
  journeyPerspective,
  roadGrowth,
  sceneryOpacity,
  skylineOpacity,
} from "../core/intro-geometry";
import { AUDITORIUM_MESH } from "./auditorium/intro-auditorium-mesh";
import { type AuditoriumPass, createAuditoriumPass } from "./auditorium/intro-auditorium-pass";
import { type CityLayer, createCityLayer } from "./city/intro-city-layer";
import { createIntroLighting, type IntroLighting } from "./environment/intro-scene-lighting";
import { createIntroPalette, type IntroPalette } from "./environment/intro-scene-palette";
import { createIntroSky, type IntroSky } from "./environment/intro-sky";
import { createCompositorSync, createRenderer } from "./intro-renderer-sync";
import { createMarkMesh } from "./scene/intro-mark-mesh";
import {
  createIntroCamera,
  createIntroScene,
  INTRO_LAYERS,
  type IntroCamera,
  type IntroScene,
} from "./scene/intro-scene";
import {
  createIntroMaterials,
  type IntroFrame,
  type IntroMaterials,
} from "./scene/intro-scene-materials";

const SLOW_FRAME_MS = 1000 / 30;
const SLOW_FRAME_STREAK = 4;
const RESOLUTION_STEP = 0.65;
const MAX_RESOLUTION_DROPS = 2;

interface Pipeline {
  renderer: WebGLRenderer;
  sceneRatio: number;
  frame: IntroFrame;
  materials: IntroMaterials;
  scene: IntroScene;
  lighting: IntroLighting;
  city: CityLayer;
  sky: IntroSky;
  view: IntroCamera;
  auditorium: AuditoriumPass;
  palette: IntroPalette;
  fog: Fog;
  dispose(): void;
}

function createPipeline(
  root: HTMLElement,
  canvas: HTMLCanvasElement,
  context: WebGL2RenderingContext,
  paths: SVGPathElement[],
): Pipeline {
  const width = Math.max(1, root.clientWidth);
  const height = Math.max(1, root.clientHeight);
  const { renderer, sceneRatio } = createRenderer(canvas, context, width, height);
  const releases: (() => void)[] = [
    () => {
      renderer.dispose();
      renderer.forceContextLoss();
    },
  ];
  try {
    const frame: IntroFrame = {
      fill: { value: 0 },
      growth: { value: 0 },
      entry: { value: 0 },
      arrival: { value: 0 },
      travel: { value: 0 },
      eye: { value: new Vector3() },
    };
    const materials = createIntroMaterials(renderer, frame);
    releases.unshift(() => materials.dispose());
    const radius = width <= 767 ? 0 : tokenLength(root, "--neoverse-radius-lg");
    const scene = createIntroScene(createMarkMesh(paths, radius), materials, AUDITORIUM_MESH);
    releases.unshift(() => scene.dispose());
    const sky = createIntroSky(renderer);
    releases.unshift(() => sky.dispose());
    const lighting = createIntroLighting(scene.scene, renderer, sky);
    releases.unshift(() => lighting.dispose());
    const city = createCityLayer(renderer, width * sceneRatio, height * sceneRatio);
    releases.unshift(() => city.dispose());
    const view = createIntroCamera(width, height, journeyPerspective(width));
    const palette = createIntroPalette(canvas);
    sky.update(palette);
    const fog = new Fog(palette.haze, 9000, 65000);
    scene.scene.fog = fog;
    return {
      renderer,
      sceneRatio,
      frame,
      materials,
      scene,
      lighting,
      city,
      sky,
      view,
      auditorium: createAuditoriumPass(renderer, view.camera),
      palette,
      fog,
      dispose() {
        for (const release of releases) release();
      },
    };
  } catch (error) {
    for (const release of releases) release();
    throw error;
  }
}

interface SignState {
  element: HTMLElement;
  depth: number;
  opacity: string;
}

function readCamera({ view, frame }: Pipeline, camera: HTMLElement) {
  // WAAPI remains the only camera clock, including pauses, replay and interruption.
  // WAAPI 仍是唯一相机时钟，涵盖暂停、重播与中断。
  view.update(new DOMMatrixReadOnly(getComputedStyle(camera).transform));
  const elements = view.camera.matrixWorld.elements;
  frame.eye.value.set(elements[12] ?? 0, -(elements[13] ?? 0), elements[14] ?? 0);
}

function draw(state: Pipeline, { front, travel, signs, aura }: RenderElements, warm = false) {
  const { renderer, frame, scene, view, city, sky } = state;
  const movement = new DOMMatrixReadOnly(getComputedStyle(travel).transform).m43;
  const changed = frame.travel.value !== movement;
  frame.travel.value = movement;
  frame.fill.value = Math.max(
    0,
    Math.min(1, Number.parseFloat(getComputedStyle(front).fillOpacity)),
  );
  frame.growth.value = roadGrowth(frame.eye.value.z);
  frame.entry.value = entryGrowth(frame.eye.value.z);
  frame.arrival.value = arrivalOpacity(frame.eye.value.z);
  scene.mark.scale.z = Math.max(0.00001, frame.fill.value);
  scene.mark.visible = warm || frame.fill.value > 0;
  scene.world.position.z = movement;
  if (changed) {
    state.lighting.move(movement);
  }
  // Keep the warm-up and shadow updates even when all exterior color is occluded.
  // 即使室外画面完全被遮挡，仍保留预热与阴影更新。
  const shadows = renderer.shadowMap.needsUpdate;
  if (warm || shadows || frame.growth.value > 0)
    scene.selectRoad(view.camera, frame.growth.value, warm || shadows);
  const outside = warm || shadows || !state.auditorium.coversViewport(movement, frame.growth.value);
  const cityOpacity = outside ? skylineOpacity(frame.eye.value.z) : 0;
  if (outside) state.lighting.useExterior();
  if (warm || shadows || cityOpacity > 0) {
    view.camera.layers.set(INTRO_LAYERS.city);
    state.fog.near = 9000;
    state.fog.far = 65000;
    renderer.setRenderTarget(city.target);
    renderer.clear();
    renderer.render(scene.scene, view.camera);
    renderer.setRenderTarget(null);
  }
  renderer.shadowMap.needsUpdate = false;
  renderer.clear();
  if (outside) {
    // Daylight enters later; night retains its existing reveal cadence.
    // 日景延后显现，夜景保留原有的显现节奏。
    const auraOpacity = Number.parseFloat(getComputedStyle(aura).opacity || "0");
    const reveal =
      state.palette.daylight >= 0.5
        ? MathUtils.smoothstep(auraOpacity, 0.18, 0.92)
        : Math.min(1, auraOpacity / 0.58);
    if (warm || reveal > 0) sky.draw(view.camera, reveal);
    if (warm || cityOpacity > 0) city.composite(cityOpacity, state.palette.daylight);
    const worldVisible = warm || frame.growth.value > 0 || frame.arrival.value > 0;
    if (worldVisible || scene.mark.visible) {
      // Skip geometry that the road and arrival shaders would discard during the mark orbit.
      // 绕行标识期间不提交尚未显现的道路与到达段几何。
      scene.world.visible = worldVisible;
      view.camera.layers.set(INTRO_LAYERS.exterior);
      state.fog.near = 6000;
      state.fog.far = 30000;
      renderer.render(scene.scene, view.camera);
      scene.world.visible = true;
    }
  }
  view.camera.layers.set(INTRO_LAYERS.auditorium);
  state.lighting.useAuditorium();
  renderer.shadowMap.needsUpdate = shadows;
  state.auditorium.draw(scene, frame.entry.value, ARRIVAL_ENTRY.front + movement, warm || shadows);
  for (const sign of signs) {
    const opacity = String(sceneryOpacity(frame.growth.value, sign.depth));
    if (sign.opacity !== opacity) {
      sign.element.style.opacity = opacity;
      sign.opacity = opacity;
    }
  }
}

interface RenderElements {
  root: HTMLElement;
  canvas: HTMLCanvasElement;
  camera: HTMLElement;
  front: SVGPathElement;
  travel: HTMLElement;
  signs: SignState[];
  aura: HTMLElement;
}

async function warmPipeline(state: Pipeline, elements: RenderElements, signal: AbortSignal) {
  await state.sky.prepare(signal);
  signal.throwIfAborted();
  state.materials.update(state.palette);
  state.sky.update(state.palette);
  state.materials.setEnvironment(state.lighting.update(state.palette, state.frame.travel.value));
  state.lighting.useExterior();
  state.renderer.shadowMap.needsUpdate = true;
  // Precompile each layer against its actual render target and light set before SVG strokes begin.
  // 在 SVG 描边开始前，按各层实际的渲染目标与灯光集预编译着色器。
  state.renderer.setRenderTarget(state.city.target);
  state.view.camera.layers.set(INTRO_LAYERS.city);
  await state.renderer.compileAsync(state.scene.scene, state.view.camera);
  signal.throwIfAborted();
  state.renderer.setRenderTarget(null);
  state.view.camera.layers.set(INTRO_LAYERS.exterior);
  await state.renderer.compileAsync(state.scene.scene, state.view.camera);
  signal.throwIfAborted();
  state.lighting.useAuditorium();
  state.view.camera.layers.set(INTRO_LAYERS.auditorium);
  await state.renderer.compileAsync(state.scene.scene, state.view.camera);
  signal.throwIfAborted();
  readCamera(state, elements.camera);
  draw(state, elements, true);
}

class MarkRenderer {
  private frame = 0;
  private disposed = false;
  private themeDirty = false;
  private pastMark = false;
  private previousFrameTime: number | undefined;
  private slowFrames = 0;
  private resolutionDrops = 0;
  private compositorSync: ReturnType<typeof createCompositorSync>;
  private journeyObserver = new MutationObserver(() => this.syncPlayback());
  private themeObserver = new MutationObserver(() => this.syncTheme());
  private colorScheme = window.matchMedia("(prefers-color-scheme: dark)");

  constructor(
    private state: Pipeline,
    private elements: RenderElements,
    private unavailable: () => void,
    private signal: AbortSignal,
  ) {
    const terminal =
      elements.root
        .closest(".xca-terminal-hero")
        ?.querySelector<HTMLElement>(".xca-terminal-window") ?? null;
    this.compositorSync = createCompositorSync([elements.camera, elements.travel, terminal]);
    this.journeyObserver.observe(elements.root, {
      attributes: true,
      attributeFilter: ["data-journey"],
    });
    this.themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-theme"],
    });
    this.colorScheme.addEventListener("change", this.syncTheme);
    elements.canvas.addEventListener("webglcontextlost", this.lost);
    document.addEventListener("visibilitychange", this.syncPlayback);
    signal.addEventListener("abort", this.dispose, { once: true });
  }

  async prepare() {
    try {
      await warmPipeline(this.state, this.elements, this.signal);
      if (this.disposed) return null;
      this.signal.removeEventListener("abort", this.dispose);
      this.elements.root.dataset.markRenderer = "mesh";
      this.elements.root.dataset.renderEngine = "three";
      this.syncPlayback();
      return this.dispose;
    } catch {
      this.dispose();
      if (!this.signal.aborted) this.unavailable();
      return null;
    }
  }

  private adaptResolution(now: number | undefined, camera: HTMLElement, travel: HTMLElement) {
    const { renderer, frame, sceneRatio, city } = this.state;
    if (!this.pastMark) {
      // The road begins behind the extruded mark, after the camera has passed through A.
      // 道路起点在挤出标识后方，此时镜头已穿过 A。
      if (frame.eye.value.z > JOURNEY.roadStart) return;
      this.pastMark = true;
      if (renderer.getPixelRatio() > sceneRatio) renderer.setPixelRatio(sceneRatio);
      return;
    }
    if (now === undefined) return;
    const previous = this.previousFrameTime;
    this.previousFrameTime = now;
    if (previous === undefined || this.resolutionDrops >= MAX_RESOLUTION_DROPS) return;
    if (now - previous <= SLOW_FRAME_MS) {
      this.slowFrames = 0;
      return;
    }
    if (++this.slowFrames < SLOW_FRAME_STREAK) return;
    this.slowFrames = 0;
    const moving =
      camera.getAnimations().some((animation) => animation.playState === "running") ||
      travel.getAnimations().some((animation) => animation.playState === "running");
    if (!moving) return;

    // Change the drawing buffer only; the CSS viewport and all passes stay in place.
    // 只缩小绘制缓冲；CSS 视口和所有可见绘制通道保持不变。
    renderer.setPixelRatio(renderer.getPixelRatio() * RESOLUTION_STEP);
    city.resize(renderer.domElement.width, renderer.domElement.height);
    this.resolutionDrops++;
    this.previousFrameTime = undefined;
  }

  private paint = (now?: number) => {
    const { root, canvas, camera, travel } = this.elements;
    // The remaining terminal work must not redraw an already faded canvas.
    // 终端继续加载时，不再重绘已完全淡出的画布。
    if (root.dataset.journey === "retreat" && Number(getComputedStyle(canvas).opacity) === 0) {
      this.compositorSync.release();
      return;
    }
    try {
      const retreat = root.dataset.journey === "retreat";
      if (!retreat) this.compositorSync.sync();
      readCamera(this.state, camera);
      if (!retreat) this.adaptResolution(now, camera, travel);
      draw(this.state, this.elements);
      this.frame = requestAnimationFrame(this.paint);
    } catch {
      this.dispose();
      this.unavailable();
    }
  };

  private isPlaying() {
    const { root } = this.elements;
    return (
      !this.disposed &&
      root.dataset.markRenderer === "mesh" &&
      !document.hidden &&
      ["approach", "cruise", "retreat"].includes(root.dataset.journey ?? "")
    );
  }

  private applyTheme() {
    this.themeDirty = false;
    this.state.palette = createIntroPalette(this.elements.canvas);
    this.state.fog.color.copy(this.state.palette.haze);
    this.state.materials.update(this.state.palette);
    this.state.sky.update(this.state.palette);
    this.state.materials.setEnvironment(
      this.state.lighting.update(this.state.palette, this.state.frame.travel.value),
    );
    this.state.renderer.shadowMap.needsUpdate = true;
  }

  private syncTheme = () => {
    this.themeDirty = true;
    if (this.isPlaying()) this.applyTheme();
  };

  private syncPlayback = () => {
    cancelAnimationFrame(this.frame);
    this.previousFrameTime = undefined;
    this.slowFrames = 0;
    const { root, signs } = this.elements;
    if (root.dataset.journey === "draw") {
      for (const sign of signs) {
        sign.element.style.removeProperty("opacity");
        sign.opacity = "";
      }
    }
    if (!this.isPlaying()) {
      this.compositorSync.release();
      return;
    }
    if (this.themeDirty) this.applyTheme();
    this.compositorSync.sync();
    this.paint();
  };

  private lost = (event: Event) => {
    event.preventDefault();
    this.dispose();
    this.unavailable();
  };

  private dispose = () => {
    if (this.disposed) return;
    this.disposed = true;
    cancelAnimationFrame(this.frame);
    this.compositorSync.release();
    this.journeyObserver.disconnect();
    this.themeObserver.disconnect();
    document.removeEventListener("visibilitychange", this.syncPlayback);
    this.colorScheme.removeEventListener("change", this.syncTheme);
    this.elements.canvas.removeEventListener("webglcontextlost", this.lost);
    this.signal.removeEventListener("abort", this.dispose);
    delete this.elements.root.dataset.markRenderer;
    delete this.elements.root.dataset.renderEngine;
    this.state.dispose();
  };
}

/**
 * Three.js prepares before drawing; WAAPI still owns all visible motion.
 * Three.js 在描边前完成准备，所有可见运动仍由 WAAPI 驱动。
 */
export async function mountMarkRenderer(
  root: HTMLElement,
  canvas: HTMLCanvasElement,
  context: WebGL2RenderingContext,
  paths: SVGPathElement[],
  unavailable: () => void,
  signal: AbortSignal,
): Promise<(() => void) | null> {
  if (signal.aborted || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return null;
  const camera = root.querySelector<HTMLElement>(".xca-ca-intro__camera");
  const front = root.querySelector<SVGPathElement>(".xca-ca-intro__front path");
  const travel = root.querySelector<HTMLElement>(".xca-ca-intro__travel");
  const aura = root.querySelector<HTMLElement>(".xca-ca-intro__aura");
  if (!camera || !front || !travel || !aura) return null;
  try {
    const state = createPipeline(root, canvas, context, paths);
    const elements = {
      root,
      canvas,
      camera,
      front,
      travel,
      aura,
      signs: [...root.querySelectorAll<HTMLElement>(".xca-ca-intro__rib")].map((element) => ({
        element,
        depth: Number(element.dataset.depth),
        opacity: element.style.opacity,
      })),
    };
    return await new MarkRenderer(state, elements, unavailable, signal).prepare();
  } catch {
    return null;
  }
}
