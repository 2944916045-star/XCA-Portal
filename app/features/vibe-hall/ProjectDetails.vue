<script setup lang="ts">
import { UiBadge, UiButton, UiDialog } from "@neoverse-ui/vue";
import ProjectPublication from "./ProjectPublication.vue";
import ProjectTags from "./ProjectTags.vue";
import type { ExhibitionProject } from "./projects";

defineProps<{ project: ExhibitionProject; categoryLabel?: string }>();
const open = defineModel<boolean>("open", { required: true });
const { t } = useSiteLocale();
</script>

<template>
  <UiDialog
    v-model:open="open"
    :title="project.name"
    :description="`@${project.author}`"
    close-on-backdrop
  >
    <div class="vibe-project-details">
      <p v-if="project.releaseDate || project.version">
        <time v-if="project.releaseDate" :datetime="project.releaseDate">{{
          project.releaseDate
        }}</time>
        <span v-if="project.releaseDate && project.version"> · </span>
        <span v-if="project.version">{{ project.version }}</span>
      </p>
      <p>{{ project.description }}</p>
      <div v-if="categoryLabel"><UiBadge variant="info">{{ categoryLabel }}</UiBadge></div>
      <ProjectTags :tags="project.tags" />
      <ProjectPublication :project="project" link />
    </div>
    <template #footer>
      <UiButton variant="ghost" @click="open = false">{{ t("vibe.close") }}</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
.vibe-project-details {
  display: grid;
  min-inline-size: 0;
  gap: var(--neoverse-space-3);
  overflow-wrap: anywhere;
}
</style>
