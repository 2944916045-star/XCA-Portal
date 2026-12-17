<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiCard,
  UiDivider,
  UiNotice,
  UiSegmentedControl,
  UiSelect,
  UiSpinner,
} from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, ref } from "vue";
import { NuxtLink } from "#components";
import {
  cancelActivityRegistration,
  getPublicActivity,
  registerForActivity,
} from "~/features/activity/api";
import { useActivityCategories } from "~/features/activity/categories";
import { type ActivityDetail, activityErrorKey, formatDateRange } from "~/features/activity/types";
import { useActivityViewer } from "~/features/activity/viewer";
import type { MessageKey } from "~/i18n";
import ActivityMarkdown from "./ActivityMarkdown.vue";
import ActivityParticipation from "./ActivityParticipation.vue";
import "./activity.css";

const props = defineProps<{ slug: string }>();
const { locale, t } = useSiteLocale();
const { categoryNames } = useActivityCategories();
const loading = ref(true);
const failure = ref<MessageKey>();
const detail = ref<ActivityDetail>();
const activeTab = ref("overview");
const busy = ref(false);
const error = ref<MessageKey>();
let sequence = 0;
const actorId = useActivityViewer(() => {
  detail.value = undefined;
  busy.value = false;
  error.value = undefined;
  void load();
});

const tabs = computed(() => [
  { value: "overview", label: t("activity.tabOverview") },
  { value: "agenda", label: t("activity.tabAgenda") },
  { value: "checkpoints", label: t("activity.tabCheckpoints") },
  { value: "recap", label: t("activity.tabRecap") },
]);
const checked = computed(
  () =>
    new Set(
      detail.value?.my_checkpoints
        .filter((mark) => mark.status === "valid")
        .map((mark) => mark.checkpoint_id),
    ),
);

async function load() {
  const current = ++sequence;
  loading.value = true;
  const res = await getPublicActivity(props.slug);
  if (current !== sequence) return;
  loading.value = false;
  if (res.ok) {
    detail.value = res.data;
    failure.value = undefined;
  } else {
    failure.value = res.status === 404 ? "activity.notFound" : activityErrorKey(res.code);
  }
}

async function changeRegistration(cancel: boolean) {
  if (!detail.value || !actorId.value || busy.value) return;
  busy.value = true;
  error.value = undefined;
  const current = sequence;
  const change = cancel ? cancelActivityRegistration : registerForActivity;
  const res = await change(detail.value.id, actorId.value);
  if (current !== sequence) return;
  busy.value = false;
  if (!res.ok) error.value = activityErrorKey(res.code, cancel ? "withdraw" : "register");
  await load();
}

onBeforeUnmount(() => {
  sequence++;
});
</script>

<template>
  <div class="activity-page" data-testid="activity-detail">
    <div>
      <UiAction :as="NuxtLink" to="/activities" variant="ghost" size="sm">{{
        t("activity.backToCenter")
      }}</UiAction>
    </div>
    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiCard v-else-if="failure" class="activity-panel" surface="auto">
      <UiNotice variant="warning">{{ t(failure) }}</UiNotice>
      <div><UiButton variant="secondary" @click="load">{{ t("activity.retry") }}</UiButton></div>
    </UiCard>
    <template v-else-if="detail">
      <header class="activity-hero">
        <div class="activity-meta">
          <strong class="activity-accent">{{ categoryNames(detail.categories) }}</strong>
          <span>{{ t(`activity.format.${detail.format}`) }}</span>
          <span>{{ t(`activity.visibility.${detail.visibility}`) }}</span>
          <strong v-if="detail.status !== 'published'">{{
            t(`activity.status.${detail.status}`)
          }}</strong>
          <strong v-else-if="detail.ongoing">{{ t("activity.scope.ongoing") }}</strong>
        </div>
        <h1>{{ detail.title }}</h1>
        <p v-if="detail.summary && detail.description_md">{{ detail.summary }}</p>
        <div class="activity-meta">
          <span>{{ formatDateRange(detail.starts_at, detail.ends_at, locale) }}</span>
          <span v-if="detail.format !== 'online' && detail.location">{{ detail.location }}</span>
          <span v-if="detail.organizer_label">{{ detail.organizer_label }}</span>
        </div>
      </header>
      <div class="activity-detail-grid">
        <ActivityParticipation
          :detail="detail"
          :actor-id="actorId"
          :busy="busy"
          :error="error"
          @change="changeRegistration"
          @refresh="load"
        />
        <div class="activity-stack">
          <div class="activity-tabs">
            <UiSegmentedControl
              v-model="activeTab"
              class="site-segmented-control"
              :options="tabs"
              :aria-label="t('activity.tabOverview')"
            />
          </div>
          <div class="activity-detail-picker">
            <UiSelect v-model="activeTab" :options="tabs" :aria-label="t('activity.viewLabel')" />
          </div>
          <UiCard v-if="activeTab === 'overview'" class="activity-panel" surface="auto">
            <ActivityMarkdown v-if="detail.description_md" :content="detail.description_md" />
            <p v-else>{{ detail.summary || t("activity.noDescription") }}</p>
            <template v-if="detail.speakers.length">
              <UiDivider />
              <h2>{{ t("activity.speakers") }}</h2>
              <div v-for="(sp, idx) in detail.speakers" :key="idx">
                <strong>{{ sp.name }}</strong><span v-if="sp.role"> · {{ sp.role }}</span>
                <p v-if="sp.bio" class="activity-muted">{{ sp.bio }}</p>
              </div>
            </template>
          </UiCard>
          <UiCard v-else-if="activeTab === 'agenda'" class="activity-panel" surface="auto">
            <div v-for="(item, idx) in detail.agenda" :key="idx" class="activity-section">
              <strong>{{ item.time }} · {{ item.title }}</strong>
              <span v-if="item.speaker" class="activity-muted">{{ item.speaker }}</span>
              <p v-if="item.description">{{ item.description }}</p>
            </div>
            <p v-if="!detail.agenda.length">{{ t("activity.noAgenda") }}</p>
          </UiCard>
          <UiCard v-else-if="activeTab === 'checkpoints'" class="activity-panel" surface="auto">
            <div v-for="cp in detail.checkpoints" :key="cp.id" class="activity-section">
              <div class="activity-toolbar">
                <strong>{{ cp.title }}</strong>
                <span v-if="checked.has(cp.id)" class="activity-accent">{{
                  t("activity.mark.valid")
                }}</span>
                <UiAction
                  v-else-if="cp.session_status === 'open' && detail.status === 'published'"
                  :as="NuxtLink"
                  :to="{ path: `/activities/${detail.slug}/checkin`, query: { checkpoint: cp.id } }"
                  variant="secondary"
                  size="sm"
                  >{{
                    t("activity.enterPulse")
                  }}</UiAction
                >
                <span v-else class="activity-muted">{{
                  t(`activity.console.session.${cp.session_status ?? "closed"}`)
                }}</span>
              </div>
              <div class="activity-meta">
                <span>{{ t(`activity.checkpoint.${cp.kind}`) }}</span>
                <span>{{
                  t(
                    cp.required_for_completion
                      ? "activity.checkpoint.required"
                      : "activity.checkpoint.optional",
                  )
                }}</span>
                <span v-if="cp.require_registration">{{
                  t("activity.checkpoint.registration")
                }}</span>
                <span v-if="cp.require_passkey">{{ t("activity.checkpoint.passkey") }}</span>
              </div>
            </div>
          </UiCard>
          <UiCard v-else class="activity-panel" surface="auto">
            <template v-if="detail.resources.length">
              <h2>{{ t("activity.resources") }}</h2>
              <ul>
                <li v-for="(res, idx) in detail.resources" :key="idx">
                  <a :href="res.url" target="_blank" rel="noopener noreferrer">{{ res.title }}</a>
                </li>
              </ul>
            </template>
            <template v-if="detail.recap_md">
              <UiDivider v-if="detail.resources.length" />
              <h2>{{ t("activity.recap") }}</h2>
              <ActivityMarkdown :content="detail.recap_md" />
            </template>
            <p v-if="!detail.resources.length && !detail.recap_md">
              {{ t("activity.noResources") }}
            </p>
          </UiCard>
        </div>
      </div>
    </template>
  </div>
</template>
