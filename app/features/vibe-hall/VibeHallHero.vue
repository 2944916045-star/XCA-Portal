<script setup lang="ts">
import { UiAction, UiCard, UiSkeleton, UiSurface } from "@neoverse-ui/vue";
import { NuxtLink } from "#components";
import { SITE } from "~/config/site";
import type { ExhibitionProject } from "./projects";

defineProps<{
  title?: string;
  description?: string;
  featured?: readonly ExhibitionProject[];
}>();
defineEmits<{ details: [id: string] }>();
const { t } = useSiteLocale();
</script>

<template>
  <header class="vibe-hall__intro">
    <UiCard as="div" class="vibe-hall__placard" surface="auto">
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

    <UiCard v-if="featured?.length || !title" as="div" surface="auto" class="vibe-hall__showcase">
      <template v-if="title">
        <UiAction
          v-for="(project, index) in featured"
          :key="project.id"
          as="button"
          variant="ghost"
          surface="none"
          class="vibe-hall__cover"
          :aria-label="t('vibe.namedDetails', { name: project.name })"
          @click="$emit('details', project.id)"
        >
          <template #decoration>
            <UiSurface
              as="span"
              surface="frosted"
              content-overflow="clip"
              class="vibe-hall__cover-frame"
            >
              <img
                class="vibe-hall__cover-media"
                :src="project.featuredThumbnail"
                alt=""
                width="760"
                height="314"
                decoding="async"
                :fetchpriority="index === 0 ? 'high' : 'auto'"
              >
              <span class="vibe-hall__cover-label">{{ project.name }}</span>
            </UiSurface>
          </template>
        </UiAction>
      </template>
      <template v-else>
        <UiSkeleton
          v-for="index in 2"
          :key="index"
          class="vibe-hall__cover"
          variant="rect"
          height="auto"
          radius="var(--neoverse-radius-md)"
          effect="none"
        />
      </template>
    </UiCard>
  </header>
</template>
