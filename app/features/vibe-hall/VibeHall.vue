<script setup lang="ts">
import {
  UiButton,
  UiEmptyState,
  UiNotice,
  UiSearchBox,
  UiSelect,
  UiSkeleton,
} from "@neoverse-ui/vue";
import { computed, nextTick, onMounted, onScopeDispose, ref, shallowRef, useId } from "vue";
import type { VibeCatalogue, VibeHallDocument } from "#shared/types/portal-documents";
import { galleryProjects } from "./gallery";
import { listLocalProjects } from "./local-projects";
import ProjectCard from "./ProjectCard.vue";
import ProjectDetails from "./ProjectDetails.vue";
import {
  categoryOptions,
  type ExhibitionProject,
  matchesProject,
  normalizeSearch,
} from "./projects";
import { useVibeLocalReview } from "./useVibeContent";
import VibeEmptyGuide from "./VibeEmptyGuide.vue";
import VibeHallHero from "./VibeHallHero.vue";

const props = defineProps<{
  page: VibeHallDocument;
  catalogue: VibeCatalogue;
}>();
const { locale, t } = useSiteLocale();
const localReview = useVibeLocalReview();
const entries = shallowRef<ExhibitionProject[]>([]);
const status = ref<"pending" | "ready" | "error">("pending");
const category = ref("");
const search = ref("");
const searchId = useId();
const projectsHeadingId = useId();
const selectedId = ref<string>();
const detailsOpen = ref(false);
const imageUrls: string[] = [];
let disposed = false;

const categories = computed(() => categoryOptions(props.catalogue.categories, locale.value));
const labels = computed(() => new Map(categories.value.map(({ value, label }) => [value, label])));
const options = computed(() => [{ value: "", label: t("vibe.all") }, ...categories.value]);
const selectedProject = computed(() => entries.value.find(({ id }) => id === selectedId.value));
const searchTerm = computed(() => normalizeSearch(search.value));
const results = computed(() =>
  entries.value.filter(
    (project) =>
      (!category.value || project.category === category.value) &&
      matchesProject(project, searchTerm.value),
  ),
);

async function loadProjects() {
  status.value = "pending";
  try {
    if (localReview) {
      const projects = await listLocalProjects();
      if (disposed) return;
      entries.value = projects.map(({ project, thumbnail }) => {
        if (!thumbnail) return project;
        const url = URL.createObjectURL(thumbnail);
        imageUrls.push(url);
        return { ...project, thumbnail: url };
      });
    } else {
      const projects = await galleryProjects();
      if (disposed) return;
      entries.value = projects;
    }
    status.value = "ready";
  } catch {
    if (!disposed) status.value = "error";
  }
}

onMounted(loadProjects);

onScopeDispose(() => {
  disposed = true;
  for (const url of imageUrls) URL.revokeObjectURL(url);
});

function openProject(id: string) {
  selectedId.value = id;
  detailsOpen.value = true;
}

async function applySearch(term: string) {
  search.value = term;
  await nextTick();
  const input = document.getElementById(searchId);
  input?.focus({ preventScroll: true });
  input?.scrollIntoView({ block: "center" });
}

function clearFilters() {
  category.value = "";
  return applySearch("");
}
</script>

<template>
  <div class="page-container vibe-hall">
    <VibeHallHero :title="page.title" :description="page.description" />

    <section
      class="vibe-hall__catalogue"
      data-neoverse-glass-occlusion="surfaces"
      :aria-labelledby="projectsHeadingId"
      :aria-busy="status === 'pending'"
    >
      <div class="vibe-hall__toolbar">
        <div class="vibe-hall__browse">
          <h2 :id="projectsHeadingId">{{ t("vibe.projects") }}</h2>
          <div v-if="entries.length" class="vibe-hall__category">
            <UiSelect
              :model-value="category"
              :options="options"
              :aria-label="t('vibe.categories')"
              @update:model-value="category = String($event)"
            />
          </div>
        </div>
        <div v-if="entries.length" class="vibe-hall__search">
          <UiSearchBox
            :id="searchId"
            v-model="search"
            autocomplete="off"
            :aria-label="t('vibe.search')"
            :placeholder="t('vibe.search')"
            :clear-label="t('vibe.clearSearch')"
          />
        </div>
      </div>

      <UiSkeleton
        v-if="status === 'pending'"
        variant="rect"
        height="var(--neoverse-empty-state-min-height)"
        radius="var(--neoverse-radius-card)"
        effect="none"
      />
      <UiNotice v-else-if="status === 'error'" variant="warning">
        {{ t(localReview ? "vibe.localLoadFailed" : "vibe.publicLoadFailed") }}
        <UiButton size="sm" variant="ghost" @click="loadProjects">{{ t("vibe.retry") }}</UiButton>
      </UiNotice>
      <VibeEmptyGuide v-else-if="!entries.length" />
      <div v-else-if="results.length" class="vibe-hall__grid">
        <ProjectCard
          v-for="project in results"
          :key="project.id"
          :project="project"
          :category-label="labels.get(project.category)"
          :filter-term="searchTerm"
          @filter="applySearch"
          @details="openProject(project.id)"
        />
      </div>
      <UiEmptyState v-else variant="compact" :title="t('vibe.empty')">
        <template #action>
          <UiButton size="sm" variant="secondary" @click="clearFilters">
            {{ t("vibe.clear") }}
          </UiButton>
        </template>
      </UiEmptyState>
    </section>

    <ProjectDetails
      v-if="selectedProject"
      v-model:open="detailsOpen"
      :project="selectedProject"
      :category-label="labels.get(selectedProject.category)"
    />
  </div>
</template>
