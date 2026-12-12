<script setup lang="ts">
import { UiBadge, UiButton, UiCard } from "@neoverse-ui/vue";
import ProjectTags from "./ProjectTags.vue";
import ProjectThumbnail from "./ProjectThumbnail.vue";
import type { ExhibitionProject } from "./projects";

defineProps<{ project: ExhibitionProject; categoryLabel?: string; filterTerm: string }>();
defineEmits<{ details: []; filter: [term: string] }>();
const { t } = useSiteLocale();
</script>

<template>
  <UiCard as="article" class="vibe-project">
    <ProjectThumbnail :src="project.thumbnail" :tone="project.thumbnailTone" lazy />
    <div class="vibe-project__copy">
      <h3 class="vibe-project__title">{{ project.name }}</h3>
      <p class="vibe-project__secondary">{{ project.description }}</p>
      <div class="vibe-project__meta">
        <span class="vibe-project__secondary">@{{ project.author }}</span>
        <UiBadge v-if="categoryLabel" variant="info">{{ categoryLabel }}</UiBadge>
      </div>
      <ProjectTags
        :tags="project.tags"
        :filter-term="filterTerm"
        @filter="$emit('filter', $event)"
      />
    </div>
    <UiButton
      size="sm"
      variant="secondary"
      :aria-label="t('vibe.namedDetails', { name: project.name })"
      @click="$emit('details')"
    >
      {{ t("vibe.details") }}
    </UiButton>
  </UiCard>
</template>
