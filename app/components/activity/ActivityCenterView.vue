<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiCard,
  UiEmptyState,
  UiNotice,
  UiSearchBox,
  UiSegmentedControl,
  UiSelect,
  UiSpinner,
} from "@neoverse-ui/vue";
import { computed, onMounted, ref, watch } from "vue";
import { NuxtLink } from "#components";
import { listPublicActivities } from "~/features/activity/api";
import {
  ACTIVITY_CATEGORIES,
  type ActivitySummary,
  formatDateRange,
  registrationBadgeVariant,
  statusBadgeVariant,
} from "~/features/activity/types";
import ActivityCalendar from "./ActivityCalendar.vue";
import "./activity.css";

const { locale, t } = useSiteLocale();

const scope = ref<"all" | "upcoming" | "ongoing" | "past">("all");
const viewMode = ref<"timeline" | "calendar">("timeline");
const category = ref("");
const sort = ref<"starts_asc" | "starts_desc">("starts_asc");
const searchDraft = ref("");
const search = ref("");

const loading = ref(true);
const unavailable = ref(false);
const activities = ref<ActivitySummary[]>([]);

const scopeOptions = computed(() => [
  { value: "all", label: t("activity.scope.all") },
  { value: "upcoming", label: t("activity.scope.upcoming") },
  { value: "ongoing", label: t("activity.scope.ongoing") },
  { value: "past", label: t("activity.scope.past") },
]);

const viewOptions = computed(() => [
  { value: "timeline", label: t("activity.view.timeline") },
  { value: "calendar", label: t("activity.view.calendar") },
]);

const categoryOptions = computed(() => [
  { value: "", label: t("activity.category.all") },
  ...ACTIVITY_CATEGORIES.map((c) => ({ value: c, label: t(`activity.category.${c}`) })),
]);

const sortOptions = computed(() => [
  { value: "starts_asc", label: t("activity.sortAsc") },
  { value: "starts_desc", label: t("activity.sortDesc") },
]);

const featured = computed(() => activities.value.filter((a) => a.featured).slice(0, 2));

async function load() {
  loading.value = true;
  unavailable.value = false;
  const res = await listPublicActivities({
    scope: scope.value,
    category: category.value || undefined,
    q: search.value || undefined,
    sort: sort.value,
  });
  loading.value = false;
  if (!res.ok) {
    unavailable.value = true;
    activities.value = [];
    return;
  }
  activities.value = res.data;
}

function applySearch() {
  search.value = searchDraft.value.trim();
}

watch([scope, category, sort, search], load);
onMounted(load);
</script>

<template>
  <main class="activity-page" data-testid="activity-center">
    <header class="activity-hero">
      <h1>{{ t("activity.centerTitle") }}</h1>
      <p>{{ t("activity.centerSubtitle") }}</p>
    </header>

    <section
      v-if="featured.length && scope === 'all' && !search && !category"
      class="activity-stack"
    >
      <div class="activity-badges">
        <UiBadge variant="info">{{ t("activity.featured") }}</UiBadge>
      </div>
      <div class="activity-featured">
        <UiCard
          v-for="item in featured"
          :key="item.id"
          class="activity-featured-card"
          surface="auto"
          data-testid="activity-featured-item"
        >
          <div class="activity-stack">
            <div class="activity-badges">
              <UiBadge variant="neutral">{{ t(`activity.category.${item.category}`) }}</UiBadge>
              <UiBadge :variant="statusBadgeVariant(item.status)">
                {{ t(`activity.status.${item.status}`) }}
              </UiBadge>
              <UiBadge v-if="item.pulse_open" variant="success">
                {{ t("activity.pulseLiveBadge") }}
              </UiBadge>
            </div>
            <h2>{{ item.title }}</h2>
            <p v-if="item.summary">{{ item.summary }}</p>
            <div class="activity-meta">
              <span>{{ formatDateRange(item.starts_at, item.ends_at, locale) }}</span>
              <span v-if="item.location">{{ item.location }}</span>
            </div>
          </div>
          <div class="activity-toolbar">
            <span class="activity-meta">
              {{
                item.capacity
                  ? t("activity.capacitySeats", {
                      registered: item.registered_count,
                      capacity: item.capacity,
                    })
                  : t("activity.capacityUnlimited")
              }}
            </span>
            <UiAction :as="NuxtLink" :to="`/activities/${item.slug}`" variant="primary" size="sm">
              {{ t("activity.tabOverview") }}
            </UiAction>
          </div>
        </UiCard>
      </div>
    </section>

    <section class="activity-toolbar">
      <UiSegmentedControl
        :model-value="scope"
        :options="scopeOptions"
        @update:model-value="scope = $event as typeof scope"
      />
      <UiSegmentedControl
        :model-value="viewMode"
        :options="viewOptions"
        @update:model-value="viewMode = $event as typeof viewMode"
      />
    </section>

    <form class="activity-filters" @submit.prevent="applySearch">
      <UiSearchBox
        v-model="searchDraft"
        :placeholder="t('activity.searchPlaceholder')"
        :aria-label="t('activity.searchPlaceholder')"
        @clear="search = ''"
      />
      <UiSelect
        :model-value="category"
        :options="categoryOptions"
        @update:model-value="category = String($event ?? '')"
      />
      <UiSelect
        :model-value="sort"
        :options="sortOptions"
        @update:model-value="sort = $event === 'starts_desc' ? 'starts_desc' : 'starts_asc'"
      />
      <UiButton type="submit" variant="secondary" size="sm">{{ t("adminRoles.search") }}</UiButton>
    </form>

    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiCard v-else-if="unavailable" class="activity-panel" surface="auto">
      <UiNotice variant="warning" role="status">{{ t("activity.unavailable") }}</UiNotice>
      <div>
        <UiButton variant="secondary" @click="load">{{ t("activity.retry") }}</UiButton>
      </div>
    </UiCard>
    <UiEmptyState
      v-else-if="!activities.length"
      :title="t('activity.empty')"
      data-testid="activity-empty"
    />
    <ActivityCalendar v-else-if="viewMode === 'calendar'" :activities="activities" />
    <section v-else class="activity-timeline" data-testid="activity-timeline">
      <UiCard
        v-for="item in activities"
        :key="item.id"
        class="activity-row"
        surface="auto"
        data-testid="activity-list-row"
      >
        <div class="activity-row-time">
          <strong>{{ formatDateRange(item.starts_at, item.ends_at, locale) }}</strong>
          <span>{{ t(`activity.format.${item.format}`) }}</span>
          <span v-if="item.location">{{ item.location }}</span>
        </div>
        <div class="activity-row-body">
          <div class="activity-badges">
            <UiBadge variant="neutral">{{ t(`activity.category.${item.category}`) }}</UiBadge>
            <UiBadge :variant="statusBadgeVariant(item.status)">
              {{ t(`activity.status.${item.status}`) }}
            </UiBadge>
            <UiBadge v-if="item.pulse_open" variant="success">
              {{ t("activity.pulseLiveBadge") }}
            </UiBadge>
            <UiBadge
              v-if="item.my_registration_status"
              :variant="registrationBadgeVariant(item.my_registration_status)"
            >
              {{ t(`activity.reg.${item.my_registration_status}`) }}
            </UiBadge>
          </div>
          <h3>
            <NuxtLink :to="`/activities/${item.slug}`">{{ item.title }}</NuxtLink>
          </h3>
          <p v-if="item.summary">{{ item.summary }}</p>
          <div class="activity-meta">
            <span v-if="item.organizer_label">{{ item.organizer_label }}</span>
            <span>{{ t(`activity.eligibility.${item.eligibility}`) }}</span>
            <span>
              {{
                item.capacity
                  ? t("activity.capacitySeats", {
                      registered: item.registered_count,
                      capacity: item.capacity,
                    })
                  : t("activity.capacityUnlimited")
              }}
            </span>
            <span v-if="item.waitlisted_count > 0">
              {{ t("activity.waitlistCount", { count: item.waitlisted_count }) }}
            </span>
          </div>
        </div>
        <div class="activity-inline-actions">
          <UiAction :as="NuxtLink" :to="`/activities/${item.slug}`" variant="secondary" size="sm">
            {{ t("activity.tabOverview") }}
          </UiAction>
        </div>
      </UiCard>
    </section>
  </main>
</template>
