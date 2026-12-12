<script setup lang="ts">
import { UiBadge, UiCard } from "@neoverse-ui/vue";
import ProjectPublication from "./ProjectPublication.vue";
import ProjectTags from "./ProjectTags.vue";
import ProjectThumbnail from "./ProjectThumbnail.vue";
import type { ExhibitionProject } from "./projects";

defineProps<{
  project: Omit<ExhibitionProject, "id">;
  categoryLabel?: string;
}>();
const { t } = useSiteLocale();
</script>

<template>
  <UiCard as="article" class="vibe-submit-preview">
    <ProjectThumbnail :src="project.thumbnail" :alt="t('vibe.thumbnail')" />
    <div class="vibe-submit-preview__summary">
      <div class="vibe-submit-preview__title">
        <h3>{{ project.name || t("vibe.untitled") }}</h3>
        <UiBadge v-if="categoryLabel" variant="info">{{ categoryLabel }}</UiBadge>
      </div>
      <p
        v-if="project.author || project.releaseDate || project.version"
        class="vibe-submit-preview__meta"
      >
        {{
          [project.author ? `@${project.author}` : "", project.releaseDate, project.version]
            .filter(Boolean)
            .join(" · ")
        }}
      </p>
      <p v-if="project.description">{{ project.description }}</p>
      <ProjectTags :tags="project.tags" />
    </div>
    <ProjectPublication :project="project" />
  </UiCard>
</template>

<style scoped>
.vibe-submit-preview,
.vibe-submit-preview__summary {
  display: grid;
  gap: var(--neoverse-space-3);
  overflow-wrap: anywhere;
}

.vibe-submit-preview__summary {
  gap: var(--neoverse-space-2);
}

.vibe-submit-preview__title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--neoverse-space-2);
}

.vibe-submit-preview__title h3 {
  font-size: var(--neoverse-typography-title-lg-size);
  font-weight: var(--neoverse-typography-title-lg-weight);
}

.vibe-submit-preview__meta {
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-sm);
}
</style>
