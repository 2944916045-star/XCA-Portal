<script setup lang="ts">
import { UiCard, UiSkeleton } from "@neoverse-ui/vue";
import VibeHallHero from "./VibeHallHero.vue";

const { t } = useSiteLocale();
const fallbackCardCount = 6;
</script>

<template>
  <div
    class="page-container vibe-hall vibe-hall-skeleton"
    data-neoverse-material="solid"
    aria-hidden="true"
    inert
  >
    <VibeHallHero />

    <div class="vibe-hall__catalogue">
      <div class="vibe-hall__toolbar">
        <div class="vibe-hall__browse">
          <h2>{{ t("vibe.projects") }}</h2>
          <div class="vibe-hall__category">
            <UiSkeleton
              variant="rect"
              height="var(--neoverse-form-control-min-height)"
              radius="var(--neoverse-form-control-radius)"
              effect="none"
            />
          </div>
        </div>
        <div class="vibe-hall__search">
          <UiSkeleton
            variant="rect"
            height="var(--neoverse-form-control-min-height)"
            radius="var(--neoverse-form-control-radius)"
            effect="none"
          />
        </div>
      </div>
      <div class="vibe-hall__grid">
        <UiCard v-for="slot in fallbackCardCount" :key="slot" class="vibe-project">
          <UiSkeleton
            class="vibe-hall-skeleton__thumbnail"
            variant="rect"
            height="auto"
            radius="var(--neoverse-radius-md)"
            effect="none"
          />
          <div class="vibe-project__copy">
            <UiSkeleton class="vibe-project__title" :lines="1" width="48%" effect="none" />
            <UiSkeleton :lines="2" width="92%" effect="none" />
            <div class="vibe-project__meta">
              <UiSkeleton width="3.5rem" effect="none" />
              <UiSkeleton
                variant="rect"
                width="2.5rem"
                height="var(--neoverse-space-7)"
                radius="var(--neoverse-radius-pill)"
                effect="none"
              />
            </div>
            <UiSkeleton
              variant="rect"
              width="6rem"
              height="var(--neoverse-space-6)"
              radius="var(--neoverse-radius-control-compact)"
              effect="none"
            />
          </div>
          <UiSkeleton
            variant="rect"
            width="4.5rem"
            height="var(--neoverse-button-height-sm)"
            radius="var(--neoverse-radius-control-compact)"
            effect="none"
          />
        </UiCard>
      </div>
    </div>
  </div>
</template>

<style scoped>
.vibe-hall-skeleton {
  align-content: start;
}

.vibe-hall-skeleton__thumbnail {
  inline-size: 100%;
  aspect-ratio: var(--vibe-catalogue-thumb-ratio);
}
</style>
