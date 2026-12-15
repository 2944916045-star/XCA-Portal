<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiDisclosure,
  UiField,
  UiInput,
  UiNotice,
  UiSkeleton,
  UiSurface,
} from "@neoverse-ui/vue";
import { computed, nextTick, reactive, ref, useId, useTemplateRef } from "vue";
import { NuxtLink } from "#components";
import { SITE } from "~/config/site";
import GalleryReviews from "./GalleryReviews.vue";
import { submitProject } from "./gallery";
import { saveLocalProject } from "./local-projects";
import ProjectField from "./ProjectField.vue";
import ProjectTags from "./ProjectTags.vue";
import {
  categoryOptions,
  type ProjectCategory,
  parsePreviewUrl,
  parseTags,
  previewSources,
} from "./projects";
import { useGalleryAccount } from "./useGalleryAccount";
import { useProjectThumbnail } from "./useProjectThumbnail";
import { useVibeLocalReview } from "./useVibeContent";
import VibeSubmitPreview from "./VibeSubmitPreview.vue";

const props = defineProps<{ categories: readonly ProjectCategory[] }>();
const { locale, t } = useSiteLocale();
const localReview = useVibeLocalReview();
const { mine, state, refresh } = useGalleryAccount(localReview);
const canSubmit = computed(() => localReview || mine.value?.member || mine.value?.canReview);
let requestId = "";
let lastContent = "";
const limits = {
  name: 60,
  author: 40,
  tags: 120,
  description: 300,
  url: 2048,
  minimum: 200,
  recommended: 200,
  version: 32,
  changelog: 2000,
} as const;
const form = reactive({
  name: "",
  author: "",
  category: "",
  tags: [] as string[],
  description: "",
  source: "",
  url: "",
  repository: "",
  thumbnail: "",
  minimum: "",
  recommended: "",
  releaseDate: "",
  version: "",
  changelog: "",
});
const tagsId = useId();
const tagDraft = ref("");
const thumbnailId = useId();
const previewId = useId();
const tagField = useTemplateRef<HTMLDivElement>("tagField");
const fileInput = useTemplateRef<HTMLInputElement>("fileInput");
const {
  image,
  pending: imagePending,
  error: imageError,
  select,
  clear,
  accept,
  maxMiB,
} = useProjectThumbnail();
const saving = ref(false);
const saved = ref(false);
const saveFailed = ref(false);

const options = computed(() => categoryOptions(props.categories, locale.value));
const categoryLabel = computed(
  () => options.value.find(({ value }) => value === form.category)?.label,
);
const sourceOptions = computed(() =>
  previewSources.map((value) => ({ value, label: t(`vibe.previewSource.${value}`) })),
);
const source = computed(() => previewSources.find((value) => value === form.source));
const url = computed(() => parsePreviewUrl(form.url));
const labels = computed(() => new Map(options.value.map(({ value, label }) => [value, label])));
const repository = computed(() => parsePreviewUrl(form.repository));
const thumbnail = computed(() => {
  const path = form.thumbnail.trim();
  return /^\/vibe-thumbnails\/[a-zA-Z0-9_-]+\.(png|jpg|jpeg|webp|avif|svg)$/.test(path)
    ? path
    : undefined;
});
const project = computed(() => ({
  name: form.name.trim(),
  repository: repository.value?.href,
  author: form.author.trim(),
  category: form.category,
  tags: [...form.tags],
  description: form.description.trim(),
  releaseDate: form.releaseDate,
  version: form.version.trim(),
  changelog: form.changelog.trim(),
  minimum: form.minimum.trim(),
  recommended: form.recommended.trim(),
  preview: source.value && url.value ? { source: source.value, url: url.value.href } : undefined,
}));
const previewProject = computed(() => ({
  ...project.value,
  thumbnail: localReview ? image.value?.url : thumbnail.value,
}));
const fieldErrors = computed(
  () =>
    ({
      repository:
        form.repository.trim() && (!repository.value || repository.value.href.length > limits.url)
          ? "vibe.invalidRepository"
          : undefined,
      thumbnail: form.thumbnail.trim() && !thumbnail.value ? "vibe.invalidCover" : undefined,
      tags:
        form.tags.length > 30 || form.tags.some((tag) => [...tag].length > 120)
          ? "vibe.tooManyTags"
          : undefined,
      name: !project.value.name ? "vibe.requiredField" : undefined,
      author: !project.value.author ? "vibe.requiredField" : undefined,
      category: !categoryLabel.value ? "vibe.selectCategory" : undefined,
      description: !project.value.description ? "vibe.requiredField" : undefined,
      source: !source.value ? "vibe.selectSource" : undefined,
      url: !url.value || url.value.href.length > limits.url ? "vibe.invalidPreviewUrl" : undefined,
      releaseDate: !project.value.releaseDate ? "vibe.selectDate" : undefined,
      version: !project.value.version ? "vibe.requiredField" : undefined,
    }) as const,
);
type RequiredField = keyof typeof fieldErrors.value;
const invalidField = ref<RequiredField>();

function addTags() {
  if (!tagDraft.value.trim()) return;
  form.tags = parseTags([...form.tags, tagDraft.value].join(","));
  tagDraft.value = "";
}

function addTagsOnEnter(event: KeyboardEvent) {
  if (event.isComposing) return;
  event.preventDefault();
  addTags();
}

function removeTag(tag: string) {
  document.getElementById(tagsId)?.focus();
  form.tags = form.tags.filter((value) => value !== tag);
}

function warningFor(field: RequiredField) {
  const key = invalidField.value === field ? fieldErrors.value[field] : undefined;
  return key ? t(key) : undefined;
}

async function submit(event: SubmitEvent) {
  if (!canSubmit.value || saving.value || saved.value || imagePending.value || imageError.value)
    return;
  saveFailed.value = false;
  addTags();
  const errors = fieldErrors.value;
  const field = (Object.keys(errors) as RequiredField[]).find((key) => errors[key]);
  invalidField.value = field;
  if (field) {
    const formElement = event.currentTarget;
    await nextTick();
    if (formElement instanceof HTMLFormElement) {
      formElement.querySelector<HTMLElement>(`[data-vibe-field="${field}"]`)?.focus();
    }
    return;
  }
  saving.value = true;
  try {
    if (localReview) {
      await saveLocalProject(project.value, image.value?.file);
    } else {
      const preview = project.value.preview;
      const category = props.categories.find((item) => item.id === form.category)?.id;
      if (
        !preview ||
        (category !== "web" && category !== "tools" && category !== "ai" && category !== "creative")
      )
        throw new Error("Invalid project");
      const content = { ...project.value, category, preview, thumbnail: thumbnail.value } as const;
      const serialized = JSON.stringify(content);
      if (lastContent !== serialized) {
        requestId = crypto.randomUUID();
        lastContent = serialized;
      }
      await submitProject(requestId, content);
    }
    saved.value = true;
  } catch {
    saveFailed.value = true;
    if (!localReview) await refresh();
  } finally {
    saving.value = false;
  }
  if (saved.value && localReview) await navigateTo(SITE.routes.vibe);
  else if (saved.value) await refresh();
}
</script>

<template>
  <div class="page-container vibe-submission">
    <header class="vibe-submission__header">
      <UiAction
        :as="NuxtLink"
        :to="SITE.routes.vibe"
        variant="ghost"
        size="sm"
        class="vibe-submission__back"
      >
        {{ t("vibe.returnToHall") }}
      </UiAction>
      <h1>{{ t("vibe.submit") }}</h1>
    </header>

    <section v-if="!localReview" class="vibe-submission__section" aria-live="polite">
      <UiNotice v-if="saved" variant="success">{{ t("vibe.received") }}</UiNotice>
      <UiSkeleton v-if="state === 'loading'" variant="title" width="12rem" />
      <UiNotice v-else-if="state === 'guest'">
        {{ t("vibe.loginHint") }}
        <UiAction :as="NuxtLink" :to="SITE.routes.home" variant="ghost" size="sm">
          {{ t("nav.home") }}
        </UiAction>
      </UiNotice>
      <UiNotice v-else-if="state === 'error'" variant="warning">
        {{ t("vibe.accountError") }}
        <UiButton variant="ghost" size="sm" @click="refresh">{{ t("vibe.retry") }}</UiButton>
      </UiNotice>
      <template v-else-if="mine">
        <UiNotice v-if="!canSubmit">{{ t("vibe.membersOnly") }}</UiNotice>
        <UiDisclosure :summary="t('vibe.mine')" :open="saved">
          <template #summary>
            <span class="vibe-submission__summary">
              {{ t("vibe.mine") }}
              <UiBadge size="sm" variant="info">{{ mine.projects.length }}</UiBadge>
            </span>
          </template>
          <div class="vibe-submission__section">
            <div>
              <UiButton size="sm" variant="ghost" @click="refresh">{{
                t("vibe.refresh")
              }}</UiButton>
            </div>
            <p v-if="!mine.projects.length">{{ t("vibe.noSubmissions") }}</p>
            <article v-for="item in mine.projects" :key="item.id">
              <h3>{{ item.name }} · {{ item.version }}</h3>
              <UiBadge>{{ t(`vibe.status.${item.status}`) }}</UiBadge>
              <p v-if="item.reason">{{ item.reason }}</p>
            </article>
          </div>
        </UiDisclosure>
        <GalleryReviews v-if="mine.canReview" :labels="labels" @reviewed="refresh" />
      </template>
    </section>
    <div v-if="canSubmit && !saved" class="vibe-submission__layout">
      <UiSurface
        as="form"
        surface="glass-elevated"
        class="vibe-submission__form"
        :aria-label="t('vibe.projectInformation')"
        novalidate
        @submit.prevent="submit"
      >
        <section class="vibe-submission__section">
          <h2>{{ t("vibe.projectInformation") }}</h2>
          <div class="vibe-submission__row vibe-submission__identity">
            <ProjectField
              v-model="form.name"
              field="name"
              :label="t('vibe.name')"
              :max-length="limits.name"
              :warning="warningFor('name')"
              required
            />
            <ProjectField
              v-model="form.author"
              field="author"
              :label="t('vibe.author')"
              :max-length="limits.author"
              :warning="warningFor('author')"
              required
            />
            <ProjectField
              v-model="form.category"
              field="category"
              :label="t('vibe.primaryCategory')"
              :placeholder="t('vibe.selectCategory')"
              :options="options"
              :warning="warningFor('category')"
              required
            />
          </div>
          <UiField
            :control-id="tagsId"
            :label="t('vibe.tags')"
            :description="t('vibe.tagsHint', { count: limits.tags })"
            :disabled="saving"
            v-slot="{ controlAttrs }"
          >
            <div ref="tagField" class="vibe-submission__tags">
              <ProjectTags
                :tags="form.tags"
                :reflow-root="tagField"
                removable
                :disabled="saving"
                @remove="removeTag"
              />
              <UiInput
                v-bind="controlAttrs"
                v-model="tagDraft"
                data-vibe-field="tags"
                :placeholder="t('vibe.tagPlaceholder')"
                :maxlength="limits.tags"
                autocomplete="off"
                @keydown.enter="addTagsOnEnter"
              />
            </div>
          </UiField>
          <UiNotice v-if="warningFor('tags')" variant="warning">{{ warningFor("tags") }}</UiNotice>
          <ProjectField
            v-model="form.description"
            field="description"
            :label="t('vibe.description')"
            :rows="2"
            :max-length="limits.description"
            :warning="warningFor('description')"
            required
          />
          <UiField
            v-if="localReview"
            :control-id="thumbnailId"
            :label="t('vibe.thumbnail')"
            :message="imageError ? t(imageError, { size: maxMiB }) : undefined"
            :validation="imageError ? 'error' : 'none'"
            v-slot="{ controlAttrs }"
          >
            <div class="vibe-submission__upload">
              <span v-if="image">{{ image.file.name }}</span>
              <UiButton
                v-bind="controlAttrs"
                type="button"
                variant="secondary"
                size="sm"
                :disabled="saving"
                @click="fileInput?.click()"
              >
                {{ t(image ? "vibe.replaceThumbnail" : "vibe.chooseThumbnail") }}
              </UiButton>
              <UiButton
                v-if="image || imageError"
                type="button"
                variant="ghost"
                size="sm"
                :disabled="saving"
                @click="clear"
              >
                {{ t("vibe.removeThumbnail") }}
              </UiButton>
              <span class="vibe-submission__hint">{{ t("vibe.thumbnailHint") }}</span>
              <input ref="fileInput" type="file" :accept="accept" hidden @change="select">
            </div>
          </UiField>
          <ProjectField
            v-else
            v-model="form.thumbnail"
            field="thumbnail"
            :label="t('vibe.staticCover')"
            :max-length="200"
            placeholder="/vibe-thumbnails/example.webp"
            :warning="warningFor('thumbnail')"
          />
        </section>

        <section class="vibe-submission__section">
          <h2>{{ t("vibe.previewAndDevices") }}</h2>
          <div class="vibe-submission__row vibe-submission__links">
            <ProjectField
              v-model="form.source"
              field="source"
              :label="t('vibe.previewSource')"
              :placeholder="t('vibe.selectSource')"
              :options="sourceOptions"
              :warning="warningFor('source')"
              required
            />
            <ProjectField
              v-model="form.url"
              field="url"
              :label="t('vibe.previewUrl')"
              input-type="url"
              :max-length="limits.url"
              :warning="warningFor('url')"
              required
            />
          </div>
          <ProjectField
            v-model="form.repository"
            field="repository"
            :label="t('vibe.repository')"
            input-type="url"
            :max-length="limits.url"
            :warning="warningFor('repository')"
          />
          <div class="vibe-submission__row vibe-submission__devices">
            <ProjectField
              v-model="form.minimum"
              :label="t('vibe.minimum')"
              :max-length="limits.minimum"
            />
            <ProjectField
              v-model="form.recommended"
              :label="t('vibe.recommended')"
              :max-length="limits.recommended"
            />
          </div>
        </section>

        <section class="vibe-submission__section">
          <h2>{{ t("vibe.releaseAndUpdates") }}</h2>
          <div class="vibe-submission__row">
            <ProjectField
              v-model="form.releaseDate"
              field="releaseDate"
              :label="t('vibe.releaseDate')"
              input-type="date"
              :placeholder="t('vibe.selectDate')"
              :warning="warningFor('releaseDate')"
              required
            />
            <ProjectField
              v-model="form.version"
              field="version"
              :label="t('vibe.version')"
              :max-length="limits.version"
              :warning="warningFor('version')"
              required
            />
          </div>
          <ProjectField
            v-model="form.changelog"
            :label="t('vibe.changelog')"
            :rows="2"
            :max-length="limits.changelog"
          />
        </section>

        <UiNotice v-if="saveFailed" variant="danger" role="alert">{{
          t("vibe.saveFailed")
        }}</UiNotice>
        <div class="vibe-submission__actions">
          <p class="vibe-submission__hint">
            {{ t(localReview ? "vibe.localReviewHint" : "vibe.pendingHint") }}
          </p>
          <UiButton
            type="submit"
            variant="primary"
            :disabled="!canSubmit || saving || saved || imagePending || !!imageError"
          >
            {{ t(saving ? "vibe.saving" : "vibe.submit") }}
          </UiButton>
        </div>
      </UiSurface>

      <aside class="vibe-submission__preview" :aria-labelledby="previewId">
        <h2 :id="previewId">{{ t("vibe.livePreview") }}</h2>
        <VibeSubmitPreview :project="previewProject" :category-label="categoryLabel" />
      </aside>
    </div>
  </div>
</template>

<style scoped src="./vibe-submission-layout.css"></style>
