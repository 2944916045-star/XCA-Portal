<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";

const props = defineProps<{
  expiresAt: string;
  serverNow: string;
  rotationSeconds: number;
}>();
const emit = defineEmits<{ rotated: [] }>();
const { t } = useSiteLocale();

const offsetMs = computed(() => Date.parse(props.serverNow) - Date.now());
const remaining = ref(props.rotationSeconds);
let timer: ReturnType<typeof setInterval> | undefined;
let emittedFor = "";

function tick() {
  const serverClock = Date.now() + offsetMs.value;
  const left = Math.max(0, Math.ceil((Date.parse(props.expiresAt) - serverClock) / 1000));
  remaining.value = left;
  if (left === 0 && emittedFor !== props.expiresAt) {
    emittedFor = props.expiresAt;
    emit("rotated");
  }
}

const circumference = 2 * Math.PI * 18;
const dashOffset = computed(() => {
  const ratio = Math.min(1, Math.max(0, remaining.value / Math.max(1, props.rotationSeconds)));
  return circumference * (1 - ratio);
});

onMounted(() => {
  tick();
  timer = setInterval(tick, 500);
});
onBeforeUnmount(() => {
  if (timer) clearInterval(timer);
});
</script>

<template>
  <div class="pulse-ring-wrap" data-testid="pulse-countdown">
    <svg class="pulse-ring-svg" viewBox="0 0 44 44" aria-hidden="true">
      <circle class="pulse-ring-track" cx="22" cy="22" r="18" />
      <circle
        class="pulse-ring-fill"
        cx="22"
        cy="22"
        r="18"
        :stroke-dasharray="circumference"
        :stroke-dashoffset="dashOffset"
      />
    </svg>
    <span>{{ t("activity.console.countdown", { seconds: remaining }) }}</span>
  </div>
</template>
