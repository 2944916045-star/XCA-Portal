<script setup lang="ts">
import { UiField, UiInput } from "@neoverse-ui/vue";
import { ref, useId } from "vue";

const seconds = defineModel<number | null>({ required: true });
defineProps<{ disabled?: boolean }>();
const { t } = useSiteLocale();
const controlId = useId();
const draft = ref(String(seconds.value ?? ""));

// Keep incomplete input visible instead of submitting the last valid interval.
// 输入未完成时保留原文，不沿用上一次有效的间隔。
function update(value: string | number) {
  draft.value = String(value);
  const text = draft.value.trim();
  const n = Number(text);
  seconds.value = /^\d+$/.test(text) && n >= 8 && n <= 120 ? n : null;
}
</script>

<template>
  <UiField
    v-slot="{ controlAttrs }"
    :control-id="controlId"
    :label="t('activity.rotation.label')"
    :disabled="disabled"
    :validation="seconds === null ? 'error' : 'none'"
    :message="seconds === null ? t('activity.rotation.invalid') : undefined"
    required
  >
    <UiInput
      v-bind="controlAttrs"
      :model-value="draft"
      :aria-invalid="seconds === null"
      inputmode="numeric"
      autocomplete="off"
      data-testid="pulse-rotation-seconds"
      @update:model-value="update"
    />
  </UiField>
</template>
