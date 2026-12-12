<script setup lang="ts">
import { presenceTransitionName } from "@neoverse-ui/motion";
import { presence, UiButton, UiEmptyState } from "@neoverse-ui/vue";
import AboutBackdrop from "~/components/about/AboutBackdrop.vue";
import "~/features/vibe-hall/vibe-hall-layout.css";
import { useVibeContent } from "~/features/vibe-hall/useVibeContent";
import VibeHall from "~/features/vibe-hall/VibeHall.vue";
import VibeHallSkeleton from "~/features/vibe-hall/VibeHallSkeleton.vue";

const { locale, t } = useSiteLocale();
const nuxtApp = useNuxtApp();
// The route snapshot already animates content available on entry.
// 进入时已就绪的正文由路由快照负责过渡。
const clientEntry = import.meta.client && !nuxtApp.isHydrating && !nuxtApp.$routeHasSnapshot();
const { data, status, refresh } = await useVibeContent();
const page = computed(() => data.value?.editions.find((entry) => entry.locale === locale.value));
const showSkeleton = computed(
  () => !page.value && (status.value === "idle" || status.value === "pending"),
);

useSeoMeta({
  title: () => page.value?.title ?? t("nav.vibe"),
  description: () => page.value?.description,
  ogTitle: () => page.value?.title ?? t("nav.vibe"),
  ogDescription: () => page.value?.description,
});
</script>

<template>
  <section
    class="vibe-hall-frame"
    data-neoverse-glass-occlusion="surfaces"
    :aria-label="t(showSkeleton ? 'vibe.loading' : 'nav.vibe')"
    :aria-busy="showSkeleton"
  >
    <AboutBackdrop composition="exhibition" />
    <VibeHallSkeleton v-if="showSkeleton" />
    <div v-else-if="!page" class="page-container vibe-hall-fallback">
      <h1>{{ t("nav.vibe") }}</h1>
      <UiEmptyState :title="t('vibe.unavailable')">
        <template #action>
          <UiButton variant="secondary" @click="refresh()">{{ t("vibe.retry") }}</UiButton>
        </template>
      </UiEmptyState>
    </div>
    <Transition :name="presenceTransitionName" :appear="clientEntry">
      <VibeHall
        v-if="page && data"
        v-bind="presence('rise')"
        :page="page"
        :editions="data.editions"
        :catalogue="data.catalogue"
      />
    </Transition>
  </section>
</template>

<style scoped>
.vibe-hall-frame {
  position: relative;
  overflow-x: clip;
  background-color: var(--neoverse-color-surface-canvas);
}

.vibe-hall-fallback {
  position: relative;
  display: grid;
  gap: var(--neoverse-space-5);
  padding-block: var(--neoverse-space-10);
}
</style>
