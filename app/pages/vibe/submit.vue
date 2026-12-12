<script setup lang="ts">
import { UiButton, UiEmptyState, UiSkeleton } from "@neoverse-ui/vue";
import { useVibeContent } from "~/features/vibe-hall/useVibeContent";
import VibeSubmission from "~/features/vibe-hall/VibeSubmission.vue";

const { t } = useSiteLocale();
const { data, status, refresh } = await useVibeContent();
useSeoMeta({ title: () => t("vibe.submit") });
</script>

<template>
  <VibeSubmission v-if="data" :categories="data.catalogue.categories" />
  <div v-else class="page-container vibe-submit-fallback">
    <h1>{{ t("vibe.submit") }}</h1>
    <UiSkeleton v-if="status === 'idle' || status === 'pending'" variant="title" width="12rem" />
    <UiEmptyState v-else :title="t('vibe.unavailable')">
      <template #action>
        <UiButton variant="secondary" @click="refresh()">{{ t("vibe.retry") }}</UiButton>
      </template>
    </UiEmptyState>
  </div>
</template>

<style scoped>
.vibe-submit-fallback {
  display: grid;
  gap: var(--neoverse-space-5);
  padding-block: var(--neoverse-space-8);
}
</style>
