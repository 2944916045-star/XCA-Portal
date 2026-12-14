<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useSiteTheme } from "~/composables/useSiteTheme";
import {
  createTitleParticles,
  type ParticlePosition,
  particleDuration,
  particlePosition,
  sampleTextTargets,
  type TitleParticle,
} from "./particle-title";

const props = defineProps<{ text: string }>();
const emit = defineEmits<{ complete: [] }>();
const canvas = ref<HTMLCanvasElement | null>(null);
const { theme } = useSiteTheme();
const point: ParticlePosition = { x: 0, y: 0, alpha: 0 };
let context: CanvasRenderingContext2D | null = null;
let particles: TitleParticle[] = [];
let width = 0;
let height = 0;
let bleed = 0;
let pitch = 0;
let total = 0;
let frame = 0;
let startedAt: number | undefined;
let disposed = false;
let observer: ResizeObserver | undefined;

function updateFill() {
  if (context) context.fillStyle = getComputedStyle(context.canvas).color;
}

function step(now: number) {
  if (!context || startedAt === undefined) return;
  const elapsed = (now - startedAt) / 1000;
  if (elapsed >= total) {
    emit("complete");
    return;
  }
  // Merge the short strokes into the live glyphs on the same clock.
  // 短划与实心字形沿用同一时钟完成交接。
  const merge = (elapsed / total - 0.65) / 0.35;
  if (merge > 0) {
    const opacity = merge * merge * (3 - 2 * merge);
    context.canvas.parentElement?.style.setProperty("--xca-wordmark-merge", String(opacity));
  }
  const thickness = pitch * 0.34;
  // Clear the rounded backing store, including fractional CSS edge pixels.
  // 逐帧清空取整后的画布，包含小数 CSS 尺寸外的边缘像素。
  context.save();
  context.setTransform(1, 0, 0, 1, 0, 0);
  context.clearRect(0, 0, context.canvas.width, context.canvas.height);
  context.restore();
  for (const particle of particles) {
    particlePosition(particle, elapsed, point);
    if (point.alpha <= 0) continue;
    context.globalAlpha = point.alpha;
    const length = pitch * (1.15 + particle.phase * 0.11 - point.alpha * 0.43);
    context.fillRect(point.x - length / 2, point.y - thickness / 2, length, thickness);
  }
  context.globalAlpha = 1;
  frame = requestAnimationFrame(step);
}

function resize(host: HTMLElement, node: HTMLCanvasElement, box: DOMRectReadOnly) {
  if (!context || (width === box.width && height === box.height)) return;
  width = box.width;
  height = box.height;
  if (width < 1 || height < 1) {
    emit("complete");
    return;
  }

  const style = getComputedStyle(host);
  pitch = Number.parseFloat(style.getPropertyValue("--xca-wordmark-step"));
  bleed = Number.parseFloat(style.getPropertyValue("--xca-wordmark-bleed"));
  const ratio = Math.min(window.devicePixelRatio || 1, 2);
  node.width = Math.ceil((width + 2 * bleed) * ratio);
  node.height = Math.ceil((height + 2 * bleed) * ratio);
  context.setTransform(ratio, 0, 0, ratio, bleed * ratio, bleed * ratio);
  updateFill();

  const sample = document.createElement("canvas");
  sample.width = Math.ceil(width);
  sample.height = Math.ceil(height);
  const sampleContext = sample.getContext("2d", { willReadFrequently: true });
  if (!sampleContext) {
    emit("complete");
    return;
  }
  sampleContext.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  if ("letterSpacing" in sampleContext) sampleContext.letterSpacing = style.letterSpacing;
  const metrics = sampleContext.measureText(props.text);
  const baseline = (height + metrics.fontBoundingBoxAscent - metrics.fontBoundingBoxDescent) / 2;
  sampleContext.textAlign = "center";
  sampleContext.fillText(props.text, width / 2, baseline);
  const image = sampleContext.getImageData(0, 0, sample.width, sample.height);
  particles = createTitleParticles(
    sampleTextTargets(image.data, sample.width, sample.height, pitch),
    width,
    height,
  );
  if (!particles.length) {
    emit("complete");
    return;
  }
  total = particleDuration(particles);
  startedAt ??= performance.now();
  cancelAnimationFrame(frame);
  frame = requestAnimationFrame(step);
}

watch(theme, updateFill, { flush: "post" });

onMounted(() => {
  const node = canvas.value;
  const host = node?.parentElement;
  context = node?.getContext("2d") ?? null;
  if (!node || !host || !context) {
    emit("complete");
    return;
  }
  void document.fonts.ready.then(() => {
    if (disposed) return;
    observer = new ResizeObserver(([entry]) => {
      if (entry) resize(host, node, entry.contentRect);
    });
    observer.observe(host);
  });
});
onBeforeUnmount(() => {
  disposed = true;
  cancelAnimationFrame(frame);
  observer?.disconnect();
  canvas.value?.parentElement?.style.removeProperty("--xca-wordmark-merge");
});
</script>

<template>
  <canvas ref="canvas" class="xca-terminal-title__particles" aria-hidden="true" />
</template>

<style scoped>
.xca-terminal-title__particles {
  position: absolute;
  inset: calc(-1 * var(--xca-wordmark-bleed));
  display: block;
  width: calc(100% + 2 * var(--xca-wordmark-bleed));
  height: calc(100% + 2 * var(--xca-wordmark-bleed));
  opacity: calc(1 - var(--xca-wordmark-merge, 0));
  pointer-events: none;
}
</style>
