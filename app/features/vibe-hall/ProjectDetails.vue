<script setup lang="ts">
import { UiAction, UiBadge, UiButton, UiDialog } from "@neoverse-ui/vue";
import { computed, nextTick, ref, watch } from "vue";
import ProjectDemo from "./ProjectDemo.vue";
import ProjectPublication from "./ProjectPublication.vue";
import ProjectTags from "./ProjectTags.vue";
import type { ExhibitionProject } from "./projects";

const props = defineProps<{ project: ExhibitionProject; categoryLabel?: string }>();
const open = defineModel<boolean>("open", { required: true });
const { t } = useSiteLocale();
type View = "details" | "demo" | "source";
const view = ref<View>("details");
const content = ref<HTMLElement>();
const fileName = computed(() => `${props.project.id}-sample.js`);
const downloadUrl = computed(() =>
  props.project.source
    ? `data:text/plain;charset=utf-8,${encodeURIComponent(props.project.source)}`
    : undefined,
);
const title = computed(() =>
  view.value === "details"
    ? props.project.name
    : `${props.project.name} · ${t(`vibe.${view.value}`)}`,
);

watch(open, (isOpen) => {
  if (isOpen) view.value = "details";
});

async function show(next: View) {
  view.value = next;
  await nextTick();
  content.value?.focus({ preventScroll: true });
}
</script>

<template>
  <UiDialog
    v-model:open="open"
    :title="title"
    :description="`@${project.author}`"
    close-on-backdrop
  >
    <div ref="content" class="vibe-project-details" tabindex="-1">
      <ProjectDemo v-if="open && view === 'demo' && project.demo" :demo="project.demo" />
      <template v-else-if="view === 'source' && project.source">
        <div class="neoverse-prose">
          <figure data-code-block>
            <figcaption data-code-block-header>
              <span class="neoverse-code-block__title">{{ fileName }}</span>
              <span class="neoverse-code-block__language">JavaScript</span>
            </figcaption>
            <pre><code>{{ project.source }}</code></pre>
          </figure>
        </div>
        <div>
          <UiAction :href="downloadUrl" :download="fileName" variant="secondary">
            {{ t("vibe.download") }}
          </UiAction>
        </div>
      </template>
      <template v-else>
        <p v-if="project.releaseDate || project.version">
          <time v-if="project.releaseDate" :datetime="project.releaseDate">{{
            project.releaseDate
          }}</time>
          <span v-if="project.releaseDate && project.version"> · </span>
          <span v-if="project.version">{{ project.version }}</span>
        </p>
        <p>{{ project.details || project.description }}</p>
        <div v-if="categoryLabel || project.tools?.length" class="vibe-project-details__tags">
          <UiBadge v-if="categoryLabel" variant="info">{{ categoryLabel }}</UiBadge>
          <UiBadge v-for="tool in project.tools" :key="tool">{{ tool }}</UiBadge>
        </div>
        <ProjectTags :tags="project.tags" />
        <ProjectPublication :project="project" link />
      </template>
    </div>
    <template #footer>
      <template v-if="view === 'details'">
        <UiButton v-if="project.demo" @click="show('demo')">{{ t("vibe.demo") }}</UiButton>
        <UiButton v-if="project.source" variant="secondary" @click="show('source')">
          {{ t("vibe.source") }}
        </UiButton>
      </template>
      <UiButton v-else variant="secondary" @click="show('details')">{{ t("vibe.back") }}</UiButton>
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

.vibe-project-details__tags {
  display: flex;
  flex-wrap: wrap;
  gap: var(--neoverse-space-2);
}
</style>
