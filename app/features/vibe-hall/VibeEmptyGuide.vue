<script setup lang="ts">
import { UiBadge, UiCard, UiStepFlow } from "@neoverse-ui/vue";
import { computed } from "vue";

const { t } = useSiteLocale();
const steps = computed(() =>
  (["intro", "preview", "publish"] as const).map((id) => ({
    id,
    title: t(`vibe.guide.${id}`),
    description: t(`vibe.guide.${id}Hint`),
  })),
);
</script>

<template>
  <UiCard class="vibe-guide">
    <div class="vibe-guide__intro">
      <UiBadge variant="info">{{ t("vibe.guide.badge") }}</UiBadge>
      <h3>{{ t("vibe.guide.title") }}</h3>
      <p class="vibe-project__secondary">
        {{ t("vibe.guide.question") }}<br>
        {{ t("vibe.guide.invite") }}
      </p>
    </div>
    <UiStepFlow :aria-label="t('vibe.guide.steps')" :items="steps" />
  </UiCard>
</template>

<style scoped>
.vibe-guide {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 2.2fr);
  align-items: center;
  gap: var(--neoverse-space-10);
  padding: var(--neoverse-space-10);
  min-block-size: calc(var(--neoverse-space-20) * 3);
}

.vibe-guide__intro {
  display: grid;
  justify-items: start;
  gap: var(--neoverse-space-3);
  text-wrap: pretty;
}

.vibe-guide__intro h3 {
  font-size: var(--neoverse-font-size-2xl);
  font-weight: var(--neoverse-typography-title-lg-weight);
  line-height: var(--neoverse-typography-title-lg-line-height);
}

@media (max-width: 48rem) {
  .vibe-guide {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--neoverse-space-6);
    padding: var(--neoverse-space-6);
  }
}
</style>
