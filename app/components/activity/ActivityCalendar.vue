<script setup lang="ts">
import { UiButton, UiCard } from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import { NuxtLink } from "#components";
import type { ActivitySummary } from "~/features/activity/types";

const props = defineProps<{ activities: readonly ActivitySummary[] }>();
const { locale, t } = useSiteLocale();

const anchor = ref(new Date(new Date().getFullYear(), new Date().getMonth(), 1));

const monthLabel = computed(() =>
  new Intl.DateTimeFormat(locale.value, { year: "numeric", month: "long" }).format(anchor.value),
);

const weekdays = computed(() => {
  const fmt = new Intl.DateTimeFormat(locale.value, { weekday: "short" });
  return Array.from({ length: 7 }, (_, i) => fmt.format(new Date(2026, 0, 4 + i)));
});

const byDate = computed(() => {
  const map = new Map<string, ActivitySummary[]>();
  for (const act of props.activities) {
    const d = new Date(act.starts_at);
    const key = `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
    const list = map.get(key) ?? [];
    list.push(act);
    map.set(key, list);
  }
  return map;
});

const cells = computed(() => {
  const year = anchor.value.getFullYear();
  const month = anchor.value.getMonth();
  const firstDow = new Date(year, month, 1).getDay();
  const result: { key: string; day: number; inMonth: boolean; items: ActivitySummary[] }[] = [];
  for (let i = 0; i < 42; i += 1) {
    const d = new Date(year, month, 1 - firstDow + i);
    const key = `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
    result.push({
      key,
      day: d.getDate(),
      inMonth: d.getMonth() === month,
      items: byDate.value.get(key) ?? [],
    });
  }
  return result;
});

function shiftMonth(delta: number) {
  anchor.value = new Date(anchor.value.getFullYear(), anchor.value.getMonth() + delta, 1);
}
function resetMonth() {
  const now = new Date();
  anchor.value = new Date(now.getFullYear(), now.getMonth(), 1);
}
</script>

<template>
  <UiCard class="activity-panel" surface="auto" data-testid="activity-calendar">
    <div class="activity-toolbar">
      <strong>{{ monthLabel }}</strong>
      <div class="activity-inline-actions activity-calendar-nav">
        <UiButton size="sm" variant="secondary" @click="shiftMonth(-1)">{{
          t("activity.calendarPrev")
        }}</UiButton>
        <UiButton size="sm" variant="ghost" @click="resetMonth">{{
          t("activity.calendarToday")
        }}</UiButton>
        <UiButton size="sm" variant="secondary" @click="shiftMonth(1)">{{
          t("activity.calendarNext")
        }}</UiButton>
      </div>
    </div>
    <div class="activity-calendar-grid">
      <p class="activity-calendar-empty">{{ t("activity.empty") }}</p>
      <div v-for="day in weekdays" :key="day" class="activity-calendar-weekday">{{ day }}</div>
      <div
        v-for="cell in cells"
        :key="cell.key"
        class="activity-calendar-cell"
        :class="{ 'activity-calendar-cell--muted': !cell.inMonth }"
      >
        <span class="activity-calendar-day">{{ cell.day }}</span>
        <NuxtLink
          v-for="item in cell.items"
          :key="item.id"
          :to="`/activities/${item.slug}`"
          class="activity-calendar-link"
          :title="item.title"
        >
          {{ item.title }}
        </NuxtLink>
      </div>
    </div>
  </UiCard>
</template>
