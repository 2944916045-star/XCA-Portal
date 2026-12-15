<script setup lang="ts">
import { computed } from "vue";
import { encodeQRCode } from "~/features/activity/qr";

const props = defineProps<{
  value: string;
  label?: string;
}>();

const { t } = useSiteLocale();
const qr = computed(() => {
  try {
    return encodeQRCode(props.value);
  } catch {
    return undefined;
  }
});

const total = computed(() => (qr.value ? qr.value.size + qr.value.quietZone * 2 : 0));

const pathData = computed(() => {
  const matrix = qr.value;
  if (!matrix) return "";
  const q = matrix.quietZone;
  const parts: string[] = [];
  for (let r = 0; r < matrix.size; r += 1) {
    const row = matrix.modules[r];
    if (!row) continue;
    for (let c = 0; c < matrix.size; c += 1) {
      if (row[c]) parts.push(`M${c + q},${r + q}h1v1h-1z`);
    }
  }
  return parts.join("");
});
</script>

<template>
  <div v-if="qr" class="pulse-qr-frame">
    <svg
      class="pulse-qr-svg"
      :viewBox="`0 0 ${total} ${total}`"
      role="img"
      :aria-label="label || t('activity.method.qr')"
      data-testid="pulse-qr-svg"
    >
      <title>{{ label || t("activity.method.qr") }}</title>
      <rect :width="total" :height="total" fill="#ffffff" />
      <path :d="pathData" fill="#000000" />
    </svg>
  </div>
  <p v-else role="alert">{{ t("activity.scan.encodeFailed") }}</p>
</template>
