<script setup lang="ts">
import { UiBadge, UiButton, UiDisclosure, UiNotice } from "@neoverse-ui/vue";
import { onMounted, ref, shallowRef } from "vue";
import {
  type Decision,
  type GalleryProject,
  galleryPending,
  galleryProjects,
  reviewProject,
} from "./gallery";
import ProjectField from "./ProjectField.vue";
import ProjectPublication from "./ProjectPublication.vue";
import ProjectTags from "./ProjectTags.vue";
import ProjectThumbnail from "./ProjectThumbnail.vue";

defineProps<{ labels: ReadonlyMap<string, string> }>();
const emit = defineEmits<{ reviewed: [] }>();
const { t } = useSiteLocale();
const pending = shallowRef<GalleryProject[]>([]);
const published = shallowRef<GalleryProject[]>([]);
const reasons = ref<Record<string, string>>({});
const busy = ref(false);
const failed = ref(false);

async function refresh() {
  busy.value = true;
  failed.value = false;
  try {
    [pending.value, published.value] = await Promise.all([galleryPending(), galleryProjects()]);
  } catch {
    pending.value = [];
    published.value = [];
    failed.value = true;
  } finally {
    busy.value = false;
  }
}
onMounted(refresh);

async function decide(id: string, decision: Decision) {
  if (busy.value) return;
  busy.value = true;
  try {
    await reviewProject(id, decision, reasons.value[id]?.trim() ?? "");
    delete reasons.value[id];
    emit("reviewed");
    await refresh();
  } catch {
    failed.value = true;
    busy.value = false;
  }
}
</script>

<template>
  <UiDisclosure :summary="t('vibe.reviewQueue')">
    <template #summary>
      <span class="gallery-review__row">
        {{ t("vibe.reviewQueue") }}
        <UiBadge size="sm" :variant="pending.length ? 'warning' : 'neutral'">
          {{ t("vibe.pendingCount", { count: pending.length }) }}
        </UiBadge>
      </span>
    </template>
    <div class="gallery-reviews">
      <UiNotice v-if="failed" variant="warning">{{ t("vibe.reviewFailed") }}</UiNotice>
      <div>
        <UiButton size="sm" variant="secondary" :disabled="busy" @click="refresh">{{
          t("vibe.refresh")
        }}</UiButton>
      </div>
      <UiDisclosure
        v-for="item in [...pending, ...published]"
        :key="`${item.id}:${item.status}`"
        :summary="item.name"
      >
        <template #summary>
          <span class="gallery-review__row">
            <span>{{ item.name }}</span>
            <UiBadge :variant="item.status === 'pending' ? 'warning' : 'success'">
              {{ t(`vibe.status.${item.status}`) }}
            </UiBadge>
          </span>
        </template>
        <article class="gallery-review">
          <div class="gallery-review__row">
            <span>{{ t("vibe.author") }} · {{ item.author }}</span>
            <UiBadge>{{ labels.get(item.category) }}</UiBadge>
          </div>
          <p>{{ item.version }} · {{ item.releaseDate }}</p>
          <div v-if="item.thumbnail" class="gallery-review__image">
            <ProjectThumbnail :src="item.thumbnail" :alt="t('vibe.thumbnail')" />
          </div>
          <p>{{ item.description }}</p>
          <ProjectTags :tags="item.tags" />
          <ProjectPublication :project="item" link />
          <ProjectField
            :model-value="reasons[item.id] ?? ''"
            @update:model-value="reasons[item.id] = $event"
            :label="t('vibe.reason')"
            :rows="2"
            :max-length="500"
          />
          <div class="gallery-review__row">
            <UiButton
              v-if="item.status === 'pending'"
              :disabled="busy"
              @click="decide(item.id, 'approved')"
            >
              {{ t("vibe.approve") }}
            </UiButton>
            <UiButton
              variant="secondary"
              :disabled="busy || !reasons[item.id]?.trim()"
              @click="decide(item.id, item.status === 'pending' ? 'rejected' : 'withdrawn')"
            >
              {{ t(item.status === "pending" ? "vibe.reject" : "vibe.withdraw") }}
            </UiButton>
          </div>
        </article>
      </UiDisclosure>
    </div>
  </UiDisclosure>
</template>

<style scoped>
.gallery-reviews,
.gallery-review {
  display: grid;
  gap: var(--neoverse-space-3);
  min-inline-size: 0;
  overflow-wrap: anywhere;
}
.gallery-review__row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--neoverse-space-2);
}
.gallery-review__image {
  max-inline-size: 16rem;
}
</style>
