<script setup lang="ts">
import {
  type FieldControlAttrs,
  UiDatePicker,
  UiField,
  UiInput,
  UiSelect,
  UiTextarea,
} from "@neoverse-ui/vue";
import { useId } from "vue";

const props = defineProps<{
  label: string;
  required?: boolean;
  field?: string;
  inputType?: "date" | "text" | "url";
  options?: readonly { value: string; label: string }[];
  rows?: number;
  placeholder?: string;
  maxLength?: number;
  warning?: string;
}>();

const { locale, t } = useSiteLocale();
const value = defineModel<string>({ required: true });
const controlId = useId();
const warningId = `${controlId}-warning`;

function fieldAttrs(attrs: FieldControlAttrs) {
  return {
    ...attrs,
    "data-vibe-field": props.field,
    "aria-describedby":
      [attrs["aria-describedby"], props.warning ? warningId : undefined]
        .filter(Boolean)
        .join(" ") || undefined,
  };
}
</script>

<template>
  <UiField
    :control-id="inputType === 'date' ? undefined : controlId"
    :label="label"
    :message="maxLength ? t('vibe.characterLimit', { count: maxLength }) : undefined"
    :required="required"
    v-slot="{ controlAttrs }"
  >
    <UiSelect
      v-if="options"
      v-bind="fieldAttrs(controlAttrs)"
      :model-value="value"
      :options="options"
      :placeholder="placeholder"
      :aria-label="label"
      :aria-required="required || undefined"
      :validation="warning ? 'error' : 'none'"
      @update:model-value="value = String($event)"
    />
    <UiDatePicker
      v-else-if="inputType === 'date'"
      v-bind="{
        ...fieldAttrs(controlAttrs),
        yearLabel: t('vibe.date.year'),
        monthLabel: t('vibe.date.month'),
      }"
      :model-value="value || null"
      :aria-label="label"
      :aria-required="required || undefined"
      :locale="locale"
      :placeholder="placeholder"
      :previous-month-label="t('vibe.date.previousMonth')"
      :next-month-label="t('vibe.date.nextMonth')"
      :today-label="t('vibe.date.today')"
      :clear-label="t('vibe.date.clear')"
      :validation="warning ? 'error' : 'none'"
      @update:model-value="value = $event ?? ''"
    />
    <UiTextarea
      v-else-if="rows"
      v-bind="fieldAttrs(controlAttrs)"
      v-model="value"
      :rows="rows"
      :placeholder="placeholder"
      :maxlength="maxLength"
      :validation="warning ? 'error' : 'none'"
    />
    <UiInput
      v-else
      v-bind="fieldAttrs(controlAttrs)"
      v-model="value"
      :type="inputType ?? 'text'"
      :placeholder="placeholder"
      :maxlength="maxLength"
      :validation="warning ? 'error' : 'none'"
    />
    <div
      v-if="warning"
      :id="warningId"
      class="neoverse-callout neoverse-callout--warning"
      role="alert"
    >
      {{ warning }}
    </div>
  </UiField>
</template>
