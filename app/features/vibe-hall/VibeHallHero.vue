<script setup lang="ts">
import { UiAction, UiCard, UiSkeleton, UiStagger, UiSurface } from "@neoverse-ui/vue";
import { NuxtLink } from "#components";
import { SITE } from "~/config/site";

defineProps<{
  title?: string;
  description?: string;
}>();
const { t } = useSiteLocale();
</script>

<template>
  <header class="vibe-hall__intro">
    <!-- Frosted keeps the placard's edge behind the overlapping artwork.
         磨砂材质让标题卡片的边缘留在重叠插画下方。 -->
    <UiCard as="div" class="vibe-hall__placard" surface="frosted">
      <div class="vibe-hall__heading">
        <h1 v-if="title" class="vibe-hall__title">{{ title }}</h1>
        <div v-else class="vibe-hall__title">
          <UiSkeleton variant="rect" width="4em" height="1lh" effect="none" />
        </div>
        <p v-if="description" class="vibe-hall__description">{{ description }}</p>
        <div v-else class="vibe-hall__description">
          <UiSkeleton variant="rect" width="12em" height="1lh" effect="none" />
        </div>
      </div>
      <div class="vibe-hall__submit" data-neoverse-material="solid">
        <UiAction v-if="title" :as="NuxtLink" :to="SITE.routes.vibeSubmit" variant="primary">
          {{ t("vibe.submit") }}
        </UiAction>
        <UiSkeleton
          v-else
          variant="rect"
          height="var(--neoverse-action-height-md)"
          radius="var(--neoverse-radius-control-compact)"
          effect="none"
        />
      </div>
    </UiCard>

    <UiStagger
      class="vibe-hall__showcase"
      variant="fade"
      trigger="visible"
      :disabled="!title"
      aria-hidden="true"
      :inert="!title"
    >
      <UiCard
        v-for="artwork in SITE.vibeArtwork"
        :key="artwork.dark"
        surface="elevated"
        class="vibe-hall__cover"
      >
        <UiSurface surface="subtle" content-overflow="clip" class="vibe-hall__cover-frame">
          <template v-if="title">
            <img
              :src="artwork.light"
              alt=""
              class="vibe-hall__cover-media vibe-hall__cover-media--light"
            >
            <img
              :src="artwork.dark"
              alt=""
              class="vibe-hall__cover-media vibe-hall__cover-media--dark"
            >
          </template>
          <UiSkeleton v-else variant="rect" height="100%" effect="none" />
        </UiSurface>
      </UiCard>
    </UiStagger>
  </header>
</template>
