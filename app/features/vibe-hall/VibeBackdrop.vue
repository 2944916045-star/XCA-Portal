<script setup lang="ts">
const columns = 19;
const rows = 20;

// Fixed seeds keep the edge pattern identical during SSR, hydration and navigation.
// 固定种子让两侧像素在服务端渲染、客户端接管和页面切换时保持一致。
function makePixels(seed: number) {
  let state = seed;
  function random() {
    state = (state * 16807) % 2147483647;
    return (state - 1) / 2147483646;
  }

  const pixels = [];
  for (let y = 0; y < rows; y++) {
    for (let x = 0; x < columns; x++) {
      const distance = Math.abs(y - 9 + x * 0.29) / (rows / 2);
      const weight = 1 - (x / columns) ** 1.1 - distance ** 1.8;
      if (random() >= 0.63 * weight) continue;
      pixels.push({
        area: `${y + 1} / ${x + 1}`,
        alternate: random() < 0.24,
        opacity: ((0.05 + 0.22 * random()) * weight).toFixed(3),
      });
    }
  }
  return pixels;
}

const edges = { left: makePixels(7307), right: makePixels(6441) };
</script>

<template>
  <div class="vibe-backdrop" aria-hidden="true">
    <div
      v-for="(pixels, side) in edges"
      :key="side"
      class="vibe-backdrop__edge"
      :class="`vibe-backdrop__edge--${side}`"
    >
      <span
        v-for="pixel in pixels"
        :key="pixel.area"
        :class="{ 'vibe-backdrop__alternate': pixel.alternate }"
        :style="{ gridArea: pixel.area, opacity: pixel.opacity }"
      />
    </div>
  </div>
</template>

<style scoped>
.vibe-backdrop {
  position: fixed;
  inset: 0;
  z-index: -1;
  overflow: clip;
  pointer-events: none;
  --blue: var(--neoverse-color-accent-primary);
  --mint: var(--neoverse-color-accent-secondary);
  --canvas: var(--neoverse-color-surface-canvas);
  background-color: light-dark(
    color-mix(in srgb, var(--neoverse-color-neutral-200) 74%, var(--neoverse-color-neutral-300)),
    color-mix(in srgb, var(--neoverse-color-neutral-900) 11%, var(--canvas))
  );
  background-image:
    radial-gradient(
      ellipse 32% 46% at 95% 30%,
      light-dark(
        color-mix(in srgb, var(--mint) 19%, transparent),
        color-mix(in srgb, var(--mint) 12%, transparent)
      ),
      transparent 76%
    ),
    radial-gradient(
      ellipse 47% 44% at 67% 8%,
      light-dark(
        color-mix(in srgb, var(--blue) 11%, transparent),
        color-mix(in srgb, var(--blue) 7%, transparent)
      ),
      transparent 76%
    ),
    radial-gradient(
      ellipse 40% 43% at 6% 65%,
      light-dark(
        color-mix(in srgb, var(--blue) 18%, transparent),
        color-mix(in srgb, var(--blue) 12%, transparent)
      ),
      transparent 76%
    ),
    radial-gradient(
      ellipse 60% 52% at 47% 80%,
      light-dark(
        color-mix(in srgb, var(--mint) 7%, transparent),
        color-mix(in srgb, var(--mint) 3%, transparent)
      ),
      transparent 76%
    ),
    radial-gradient(
      ellipse 36% 42% at 52% 48%,
      light-dark(
        color-mix(in srgb, var(--canvas) 42%, transparent),
        color-mix(in srgb, var(--canvas) 23%, transparent)
      ),
      transparent 76%
    );
}

.vibe-backdrop__edge {
  --pixel: clamp(var(--neoverse-space-2), 1.125vw, var(--neoverse-space-5));
  position: absolute;
  display: grid;
  grid-template-columns: repeat(v-bind(columns), var(--pixel));
  grid-auto-rows: var(--pixel);
  gap: var(--neoverse-space-1);
}

.vibe-backdrop__edge--left {
  left: 0;
  top: 39%;
  color: var(--blue);
  --alternate: var(--mint);
}

.vibe-backdrop__edge--right {
  right: 0;
  top: 9%;
  transform: scaleX(-1);
  color: var(--mint);
  --alternate: var(--blue);
}

.vibe-backdrop__edge span {
  border-radius: var(--neoverse-radius-xs);
  background-color: currentColor;
}

.vibe-backdrop__alternate {
  color: var(--alternate);
}

@media (max-width: 52rem) {
  .vibe-backdrop__edge {
    opacity: 0.45;
    mask-image: linear-gradient(to right, currentColor, transparent 30vw);
  }
}
</style>
