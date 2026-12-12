<script setup lang="ts">
import { UiAction } from "@neoverse-ui/vue";
import { computed } from "vue";
import { type ExhibitionProject, parsePreviewUrl } from "./projects";

const props = defineProps<{
  project: Pick<
    ExhibitionProject,
    "preview" | "repository" | "minimum" | "recommended" | "changelog"
  >;
  link?: boolean;
}>();
const { t } = useSiteLocale();
const repository = computed(() => parsePreviewUrl(props.project.repository ?? ""));
const url = computed(() => parsePreviewUrl(props.project.preview?.url ?? ""));
</script>

<template>
  <dl
    v-if="url || repository || project.minimum || project.recommended || project.changelog"
    class="project-publication"
  >
    <template v-if="url && project.preview">
      <dt>{{ t("vibe.previewSource") }}</dt>
      <dd>
        {{ t(`vibe.previewSource.${project.preview.source}`) }}
        <UiAction
          v-if="link"
          :href="url.href"
          variant="ghost"
          size="sm"
          target="_blank"
          rel="noopener noreferrer"
        >
          {{ url.host }}
        </UiAction>
        <template v-else> · {{ url.host }} </template>
      </dd>
    </template>
    <template v-if="repository">
      <dt>{{ t("vibe.repository") }}</dt>
      <dd>
        <UiAction
          v-if="link"
          :href="repository.href"
          variant="ghost"
          size="sm"
          target="_blank"
          rel="noopener noreferrer"
          >{{
            repository.host
          }}</UiAction
        >
        <template v-else>{{ repository.host }}</template>
      </dd>
    </template>
    <template v-if="project.minimum || project.recommended">
      <dt>{{ t("vibe.requirements") }}</dt>
      <dd>
        <p v-if="project.minimum">
          <strong>{{ t("vibe.minimumShort") }}</strong>{{ project.minimum }}
        </p>
        <p v-if="project.recommended">
          <strong>{{ t("vibe.recommendedShort") }}</strong>{{ project.recommended }}
        </p>
      </dd>
    </template>
    <template v-if="project.changelog">
      <dt>{{ t("vibe.changelog") }}</dt>
      <dd>{{ project.changelog }}</dd>
    </template>
  </dl>
</template>

<style scoped>
.project-publication {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr);
  gap: var(--neoverse-space-2) var(--neoverse-space-4);
  margin: 0;
  padding-block-start: var(--neoverse-space-3);
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-color-border-subtle);
  font-size: var(--neoverse-font-size-sm);
}

.project-publication dt {
  color: var(--neoverse-color-text-secondary);
}

.project-publication dd {
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-line;
}

.project-publication dd p + p {
  margin-block-start: var(--neoverse-space-1);
}

.project-publication strong {
  margin-inline-end: var(--neoverse-space-2);
}
</style>
