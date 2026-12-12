<script setup lang="ts">
import { UiButton, UiStatCard } from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, ref } from "vue";

const { t } = useSiteLocale();
const duration = 25 * 60;
const remaining = ref(duration);
const running = ref(false);
let deadline = 0;
let interval: ReturnType<typeof setInterval> | undefined;

const display = computed(() =>
  [Math.floor(remaining.value / 60), remaining.value % 60]
    .map((part) => String(part).padStart(2, "0"))
    .join(":"),
);

function pause() {
  clearInterval(interval);
  running.value = false;
}

function updateRemaining() {
  if (!running.value) return;
  remaining.value = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
  if (remaining.value === 0) pause();
}

function toggle() {
  if (running.value) {
    updateRemaining();
    pause();
    return;
  }
  if (remaining.value === 0) remaining.value = duration;
  deadline = Date.now() + remaining.value * 1000;
  running.value = true;
  interval = setInterval(updateRemaining, 250);
}

function reset() {
  pause();
  remaining.value = duration;
}

onBeforeUnmount(pause);
</script>

<template>
  <UiStatCard :label="t('vibe.remaining')" :value="display" />
  <p v-if="remaining === 0" role="status">{{ t("vibe.timerDone") }}</p>
  <div class="vibe-timer-actions">
    <UiButton @click="toggle">{{ t(running ? "vibe.pause" : "vibe.start") }}</UiButton>
    <UiButton variant="secondary" @click="reset">{{ t("vibe.resetTimer") }}</UiButton>
  </div>
</template>

<style scoped>
.vibe-timer-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--neoverse-space-2);
}
</style>
