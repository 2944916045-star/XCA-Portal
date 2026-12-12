<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiEmptyState,
  UiNotice,
  UiSearchBox,
  UiSelect,
} from "@neoverse-ui/vue";
import { computed, nextTick, onMounted, onScopeDispose, ref, shallowRef, useId } from "vue";
import type { VibeCatalogue, VibeHallDocument } from "#shared/types/portal-documents";
import { SITE } from "~/config/site";
import { galleryProjects } from "./gallery";
import { listLocalProjects } from "./local-projects";
import ProjectCard from "./ProjectCard.vue";
import ProjectDetails from "./ProjectDetails.vue";
import {
  catalogueEntries,
  categoryOptions,
  type ExhibitionProject,
  matchesProject,
  normalizeSearch,
} from "./projects";
import { useVibeLocalReview } from "./useVibeContent";
import VibeHallHero from "./VibeHallHero.vue";

const props = defineProps<{
  page: VibeHallDocument;
  editions: readonly VibeHallDocument[];
  catalogue: VibeCatalogue;
}>();
const { locale, t } = useSiteLocale();
const localReview = useVibeLocalReview();
const approved = shallowRef<ExhibitionProject[]>([]);
const publicLoadFailed = ref(false);
const localProjects = shallowRef<ExhibitionProject[]>([]);
const localLoadFailed = ref(false);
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
const publishedProjects = computed(() =>
  catalogueEntries(props.catalogue, props.page, props.editions),
);
const featured = computed(() =>
  publishedProjects.value.filter((project) => project.featuredThumbnail),
);
const entries = computed(() => [
  ...localProjects.value,
  ...approved.value,
  ...publishedProjects.value,
]);
const selectedProject = computed(() => entries.value.find(({ id }) => id === selectedId.value));
const searchTerm = computed(() => normalizeSearch(search.value));
const results = computed(() =>
  entries.value.filter(
    (project) =>
      (!category.value || project.category === category.value) &&
      matchesProject(project, searchTerm.value, props.editions),
  ),
);

async function loadPublished() {
  publicLoadFailed.value = false;
  try {
    const projects = await galleryProjects();
    if (!disposed) approved.value = projects;
  } catch {
    if (!disposed) publicLoadFailed.value = true;
  }
}

onMounted(async () => {
  if (!localReview) return loadPublished();
  try {
    const projects = await listLocalProjects();
    if (disposed) return;
    localProjects.value = projects.map(({ project, thumbnail }) => {
      if (!thumbnail) return project;
      const url = URL.createObjectURL(thumbnail);
      imageUrls.push(url);
      return { ...project, thumbnail: url };
    });
  } catch {
    if (!disposed) localLoadFailed.value = true;
  }
});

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
    <VibeHallHero
      :title="page.title"
      :description="page.description"
      :featured="featured"
      @details="openProject"
    />

    <UiNotice v-if="publicLoadFailed" variant="warning">
      {{ t("vibe.publicLoadFailed") }}
      <UiButton size="sm" variant="ghost" @click="loadPublished">{{ t("vibe.retry") }}</UiButton>
    </UiNotice>
    <UiNotice v-if="localLoadFailed" variant="warning">{{ t("vibe.localLoadFailed") }}</UiNotice>
    <section class="vibe-hall__catalogue" :aria-labelledby="projectsHeadingId">
      <div class="vibe-hall__toolbar">
        <div class="vibe-hall__browse">
          <h2 :id="projectsHeadingId">{{ t("vibe.projects") }}</h2>
          <div class="vibe-hall__category">
            <UiSelect
              :model-value="category"
              :options="options"
              :aria-label="t('vibe.categories')"
              @update:model-value="category = String($event)"
            />
          </div>
        </div>
        <div class="vibe-hall__search">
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

      <div v-if="results.length" class="vibe-hall__grid">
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
          <UiButton v-if="search || category" size="sm" variant="secondary" @click="clearFilters">
            {{ t("vibe.clear") }}
          </UiButton>
        </template>
      </UiEmptyState>
    </section>

    <footer class="vibe-hall__note">
      <MDCRenderer :body="page.body" />
      <UiAction
        v-if="catalogue.discussion"
        :href="`${SITE.links.repository}/issues/${catalogue.discussion}`"
        size="sm"
        variant="ghost"
      >
        {{ t("vibe.issue", { number: catalogue.discussion }) }}
      </UiAction>
    </footer>

    <ProjectDetails
      v-if="selectedProject"
      v-model:open="detailsOpen"
      :project="selectedProject"
      :category-label="labels.get(selectedProject.category)"
    />
  </div>
</template>
