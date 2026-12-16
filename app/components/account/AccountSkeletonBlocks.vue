<script setup lang="ts">
import { UiCard, UiSkeleton } from "@neoverse-ui/vue";

export type SkeletonLayout = "line" | "details" | "cards" | "table";
defineProps<{ variant?: SkeletonLayout }>();
const detailWidths = ["36%", "24%", "30%"];
</script>

<template>
  <UiSkeleton v-if="variant === 'line'" class="placeholder-line" :lines="1" />
  <div v-else-if="variant === 'details'" class="placeholder-details">
    <div v-for="width in detailWidths" :key="width" class="placeholder-row">
      <UiSkeleton width="22%" />
      <UiSkeleton :width="width" />
    </div>
  </div>
  <template v-else-if="variant === 'cards'">
    <div class="placeholder-stats">
      <UiCard v-for="item in 4" :key="item" surface="auto" class="placeholder-card">
        <UiSkeleton width="56%" :lines="1" />
        <UiSkeleton variant="rect" width="34%" height="1.5lh" />
      </UiCard>
    </div>
    <UiCard surface="auto" class="placeholder-card">
      <UiSkeleton variant="title" width="32%" />
      <UiSkeleton :lines="2" width="65%" />
    </UiCard>
  </template>
  <div v-else class="placeholder-table">
    <div v-for="row in 4" :key="row" class="placeholder-row">
      <UiSkeleton :width="row % 2 ? '31%' : '25%'" />
      <UiSkeleton width="19%" />
      <UiSkeleton width="16%" />
      <UiSkeleton variant="rect" width="13%" height="var(--neoverse-button-height-sm)" />
    </div>
  </div>
</template>

<style scoped>
.placeholder-line {
  inline-size: 9rem;
  max-inline-size: 100%;
}
.placeholder-details,
.placeholder-card,
.placeholder-stats {
  display: grid;
  gap: var(--neoverse-space-3);
  min-inline-size: 0;
}
.placeholder-row {
  display: flex;
  min-block-size: 1lh;
  justify-content: space-between;
  align-items: center;
}
.placeholder-card {
  padding: var(--neoverse-space-5);
}
.placeholder-stats {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}
.placeholder-table .placeholder-row {
  padding: var(--neoverse-space-3);
}
@media (max-width: 54rem) {
  .placeholder-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
