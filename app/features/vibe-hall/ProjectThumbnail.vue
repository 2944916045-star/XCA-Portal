<script setup lang="ts">
import { UiSurface } from "@neoverse-ui/vue";
import type { VibeThumbnailTone } from "#shared/types/portal-documents";

defineProps<{ src?: string; alt?: string; lazy?: boolean; tone?: VibeThumbnailTone }>();
</script>

<template>
  <img
    v-if="src"
    class="project-thumbnail"
    :src="src"
    :alt="alt ?? ''"
    :loading="lazy ? 'lazy' : 'eager'"
    width="16"
    height="9"
  >
  <UiSurface
    v-else
    class="project-thumbnail"
    surface="subtle"
    :data-tone="tone"
    aria-hidden="true"
  />
</template>

<style scoped>
.project-thumbnail {
  display: block;
  inline-size: 100%;
  aspect-ratio: var(--vibe-catalogue-thumb-ratio, 16 / 9);
  object-fit: cover;
  border-radius: var(--neoverse-radius-md);
}

.project-thumbnail[data-tone] {
  background: color-mix(in oklab, var(--thumbnail-tint) 26%, var(--neoverse-color-surface-canvas));
}

[data-tone="blue"] {
  --thumbnail-tint: var(--neoverse-color-accent-primary);
}
[data-tone="mint"] {
  --thumbnail-tint: var(--neoverse-color-accent-secondary);
}
[data-tone="rose"] {
  --thumbnail-tint: color-mix(
    in oklab,
    var(--neoverse-color-red-300),
    var(--neoverse-color-violet-300)
  );
}
[data-tone="violet"] {
  --thumbnail-tint: var(--neoverse-color-accent-tertiary);
}
[data-tone="cyan"] {
  --thumbnail-tint: var(--neoverse-color-cyan-300);
}
[data-tone="amber"] {
  --thumbnail-tint: var(--neoverse-color-status-warning);
}
</style>
