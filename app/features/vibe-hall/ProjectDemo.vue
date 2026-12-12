<script setup lang="ts">
import { UiButton } from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import ProjectFocusTimer from "./ProjectFocusTimer.vue";
import type { ExhibitionProject } from "./projects";

const props = defineProps<{ demo: NonNullable<ExhibitionProject["demo"]> }>();
const { t } = useSiteLocale();
const landmarks = ["library", "lab", "print"] as const;
const weekdayRecords = [
  { weekday: "mon", minutes: 25, sets: 8 },
  { weekday: "tue", minutes: 38, sets: 11 },
  { weekday: "wed", minutes: 29, sets: 9 },
  { weekday: "thu", minutes: 65, sets: 18 },
  { weekday: "fri", minutes: 48, sets: 14 },
  { weekday: "sat", minutes: 20, sets: 6 },
  { weekday: "sun", minutes: 35, sets: 10 },
] as const;

const landmark = ref<(typeof landmarks)[number]>("library");
const record = ref<(typeof weekdayRecords)[number]>(weekdayRecords[3]);
const trainingStatus = computed(() =>
  t("vibe.trainingStatus", {
    day: t(`vibe.${record.value.weekday}`),
    minutes: record.value.minutes,
    sets: record.value.sets,
  }),
);
</script>

<template>
  <template v-if="props.demo === 'atlas'">
    <fieldset class="vibe-demo-options" :aria-label="t('vibe.landmarks')">
      <UiButton
        v-for="item in landmarks"
        :key="item"
        size="sm"
        :variant="item === landmark ? 'primary' : 'secondary'"
        :aria-pressed="item === landmark"
        @click="landmark = item"
      >
        {{ t(`vibe.${item}`) }}
      </UiButton>
    </fieldset>
    <p role="status">{{ t(`vibe.${landmark}Hours`) }}</p>
  </template>
  <template v-else-if="props.demo === 'training'">
    <fieldset class="vibe-demo-options" :aria-label="t('vibe.training')">
      <UiButton
        v-for="item in weekdayRecords"
        :key="item.weekday"
        size="sm"
        :variant="item.weekday === record.weekday ? 'primary' : 'secondary'"
        :aria-pressed="item.weekday === record.weekday"
        @click="record = item"
      >
        {{ t(`vibe.${item.weekday}`) }}
      </UiButton>
    </fieldset>
    <p role="status">{{ trainingStatus }}</p>
  </template>
  <ProjectFocusTimer v-else />
</template>

<style scoped>
.vibe-demo-options {
  display: flex;
  flex-wrap: wrap;
  gap: var(--neoverse-space-2);
  min-inline-size: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
</style>
