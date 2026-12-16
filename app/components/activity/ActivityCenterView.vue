<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiCard,
  UiDialog,
  UiEmptyState,
  UiNotice,
  UiSearchBox,
  UiSegmentedControl,
  UiSelect,
  UiSpinner,
} from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import { NuxtLink } from "#components";
import { listPublicActivities } from "~/features/activity/api";
import { useActivityCategories } from "~/features/activity/categories";
import { type ActivitySummary, formatDateRange } from "~/features/activity/types";
import { useActivityViewer } from "~/features/activity/viewer";
import ActivityCalendar from "./ActivityCalendar.vue";
import PulseScanner from "./PulseScanner.vue";
import "./activity.css";

const { locale, t } = useSiteLocale();
const scope = ref("all");
const view = ref("timeline");
const category = ref("");
const sort = ref("starts_asc");
const draft = ref("");
const search = ref("");
const invalidSearch = ref(false);
const loading = ref(true);
const unavailable = ref(false);
const activities = ref<ActivitySummary[]>([]);
const scanning = ref(false);
let sequence = 0;

const scopeOptions = computed(() =>
  (["all", "upcoming", "ongoing", "past"] as const).map((value) => ({
    value,
    label: t(`activity.scope.${value}`),
  })),
);
const viewOptions = computed(() => [
  { value: "timeline", label: t("activity.view.timeline") },
  { value: "calendar", label: t("activity.view.calendar") },
]);
const directory = useActivityCategories();
const categoryOptions = computed(() => [
  { value: "", label: t("activity.category.all") },
  ...directory.options.value,
]);
const sortOptions = computed(() => [
  { value: "starts_asc", label: t("activity.sortAsc") },
  { value: "starts_desc", label: t("activity.sortDesc") },
]);
const month = computed(() => new Intl.DateTimeFormat(locale.value, { month: "short" }));

async function load() {
  const current = ++sequence;
  loading.value = true;
  unavailable.value = false;
  const res = await listPublicActivities({
    scope: scope.value,
    category: category.value,
    q: search.value,
    sort: sort.value,
  });
  if (current !== sequence) return;
  loading.value = false;
  unavailable.value = !res.ok;
  activities.value = res.ok ? res.data : [];
}

function applySearch() {
  const value = draft.value.trim();
  invalidSearch.value = new TextEncoder().encode(value).length > 64;
  if (!invalidSearch.value) search.value = value;
}

function openCheckIn(slug: string, token: string) {
  scanning.value = false;
  window.location.assign(`/activities/${slug}/checkin#pulse=${token}`);
}

watch([scope, category, sort, search], load);
useActivityViewer(() => {
  scanning.value = false;
  void load();
});
</script>

<template>
  <div class="activity-page" data-testid="activity-center">
    <header class="activity-hero">
      <div class="activity-toolbar">
        <h1>{{ t("activity.centerTitle") }}</h1>
        <UiButton data-testid="activity-scan" @click="scanning = true">{{
          t("activity.scan.title")
        }}</UiButton>
      </div>
      <p>{{ t("activity.centerSubtitle") }}</p>
    </header>
    <UiDialog
      v-if="scanning"
      open
      :title="t('activity.scan.title')"
      @update:open="scanning = $event"
    >
      <PulseScanner @scanned="openCheckIn" />
    </UiDialog>

    <UiCard class="activity-panel" surface="auto">
      <div class="activity-toolbar">
        <div class="activity-tabs">
          <UiSegmentedControl
            v-model="scope"
            class="site-segmented-control"
            size="sm"
            :aria-label="t('activity.scopeLabel')"
            :options="scopeOptions"
          />
        </div>
        <UiSegmentedControl
          v-model="view"
          class="site-segmented-control"
          size="sm"
          :aria-label="t('activity.viewLabel')"
          :options="viewOptions"
        />
      </div>
      <form class="activity-search" @submit.prevent="applySearch">
        <div class="activity-control-row">
          <UiSearchBox
            v-model="draft"
            :placeholder="t('activity.searchPlaceholder')"
            :aria-label="t('activity.searchPlaceholder')"
            :clear-label="t('adminMembers.clearSearch')"
            @update:model-value="invalidSearch = false"
            @clear="search = ''"
          />
          <UiButton type="submit" variant="secondary">{{ t("adminRoles.search") }}</UiButton>
        </div>
        <UiSelect
          v-model="category"
          :options="categoryOptions"
          :disabled="directory.loading.value || directory.unavailable.value"
          :aria-label="t('activity.admin.category')"
        />
        <UiSelect v-model="sort" :options="sortOptions" :aria-label="t('activity.sortLabel')" />
      </form>
      <div v-if="directory.unavailable.value" class="activity-inline-actions">
        <UiNotice variant="warning" role="status">{{
          t("activity.category.unavailable")
        }}</UiNotice>
        <UiButton variant="secondary" @click="directory.reload">{{ t("activity.retry") }}</UiButton>
      </div>
      <UiNotice v-if="invalidSearch" role="alert" variant="warning">{{
        t("activity.searchTooLong")
      }}</UiNotice>
    </UiCard>

    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiCard v-else-if="unavailable" class="activity-panel" surface="auto">
      <UiNotice variant="warning" role="status">{{ t("activity.unavailable") }}</UiNotice>
      <div><UiButton variant="secondary" @click="load">{{ t("activity.retry") }}</UiButton></div>
    </UiCard>
    <UiEmptyState
      v-else-if="!activities.length"
      :title="t('activity.empty')"
      data-testid="activity-empty"
    />
    <ActivityCalendar v-else-if="view === 'calendar'" :activities="activities" />
    <section v-else class="activity-stack" data-testid="activity-timeline">
      <UiCard
        v-for="item in activities"
        :key="item.id"
        as="article"
        class="activity-row"
        surface="auto"
        data-testid="activity-list-row"
      >
        <time class="activity-date" :datetime="item.starts_at" aria-hidden="true">
          <span>{{ month.format(new Date(item.starts_at)) }}</span>
          <strong>{{ new Date(item.starts_at).getDate() }}</strong>
        </time>
        <div class="activity-heading">
          <div class="activity-meta">
            <strong
              v-if="item.featured"
              class="activity-accent"
              data-testid="activity-featured-item"
              >{{
                t("activity.featured")
              }}</strong
            >
            <span>{{ directory.categoryNames(item.categories) }}</span>
            <span>{{ t(`activity.format.${item.format}`) }}</span>
            <strong v-if="item.status !== 'published'">{{
              t(`activity.status.${item.status}`)
            }}</strong>
            <strong v-else-if="item.ongoing">{{ t("activity.scope.ongoing") }}</strong>
          </div>
          <h2><NuxtLink :to="`/activities/${item.slug}`">{{ item.title }}</NuxtLink></h2>
          <div class="activity-meta">
            <span>{{ formatDateRange(item.starts_at, item.ends_at, locale) }}</span>
            <span v-if="item.format !== 'online' && item.location">{{ item.location }}</span>
            <span v-if="item.organizer_label">{{ item.organizer_label }}</span>
          </div>
          <p v-if="item.summary">{{ item.summary }}</p>
          <div class="activity-meta">
            <strong v-if="item.my_registration_status">{{
              t(`activity.reg.${item.my_registration_status}`)
            }}</strong>
            <span v-else-if="item.registration_open">{{
              t(
                `activity.eligibility.${item.visibility === "member" ? "active_member" : item.eligibility}`,
              )
            }}</span>
            <span>{{
              item.capacity
                ? t("activity.capacitySeats", {
                    registered: item.registered_count,
                    capacity: item.capacity,
                  })
                : t("activity.capacityUnlimited")
            }}</span>
            <span v-if="item.waitlisted_count">{{
              t("activity.waitlistCount", { count: item.waitlisted_count })
            }}</span>
          </div>
        </div>
        <div class="activity-inline-actions">
          <UiAction
            v-if="item.pulse_open && item.status === 'published'"
            :as="NuxtLink"
            :to="`/activities/${item.slug}/checkin`"
            variant="primary"
            >{{
              t("activity.enterPulse")
            }}</UiAction
          >
          <UiAction v-else :as="NuxtLink" :to="`/activities/${item.slug}`" variant="secondary">{{
            t("activity.tabOverview")
          }}</UiAction>
        </div>
      </UiCard>
    </section>
  </div>
</template>
