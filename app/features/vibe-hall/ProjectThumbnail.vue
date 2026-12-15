<script setup lang="ts">
import { UiSurface } from "@neoverse-ui/vue";

defineProps<{ src?: string; alt?: string; lazy?: boolean }>();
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
  <UiSurface v-else as="span" class="project-thumbnail" surface="subtle" aria-hidden="true" />
</template>

<style scoped>
.project-thumbnail {
  display: block;
  inline-size: 100%;
  aspect-ratio: var(--vibe-catalogue-thumb-ratio, 16 / 9);
  object-fit: cover;
  border-radius: var(--neoverse-radius-md);
}
</style>
