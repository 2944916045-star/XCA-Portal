<script setup lang="ts">
import { UiButton, UiField, UiSelect } from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import {
  classNumbers,
  classParts,
  classYearOpens,
  firstClassYear,
  latestClassYear,
} from "~/features/account/profile";

const props = defineProps<{ modelValue: string; disabled: boolean; invalid: boolean }>();
const emit = defineEmits<{ "update:modelValue": [value: string] }>();
const { t } = useSiteLocale();
const latest = ref(latestClassYear());
const selection = computed(() => classParts(props.modelValue, latest.value));
const legacy = computed(() => props.modelValue && !selection.value?.number && !props.invalid);
const years = computed(() => {
  const options = [{ value: "", label: t("accountCenter.noClass") }];
  for (let year = latest.value; year >= firstClassYear; year--) {
    options.push({ value: String(year), label: t("accountCenter.yearOption", { year }) });
  }
  return options;
});
const numbers = computed(() =>
  classNumbers.map((value) => ({
    value,
    label: t("accountCenter.classOption", { number: value }),
  })),
);

// Browsers cap a timeout at 2^31 - 1 ms. Keep an open editor current across October 1.
// 浏览器定时器上限为 2^31 - 1 毫秒，跨过 10 月 1 日时自动更新仍打开的表单。
let timer: ReturnType<typeof setTimeout>;
function scheduleYearChange() {
  const now = Date.now();
  latest.value = latestClassYear(now);
  const delay = classYearOpens(latest.value + 1) - now;
  timer = setTimeout(scheduleYearChange, Math.min(delay, 2_147_483_647));
}
onMounted(scheduleYearChange);
onBeforeUnmount(() => clearTimeout(timer));

function choose(year: unknown, number: unknown) {
  if (typeof year !== "string") return;
  const suffix = number ? `${number}班` : "";
  emit("update:modelValue", year ? `${year}级${suffix}` : "");
}
</script>

<template>
  <div class="profile-class">
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-class-year"
      :label="t('accountCenter.classYear')"
    >
      <UiSelect
        v-bind="controlAttrs"
        data-testid="profile-class-year"
        :aria-label="t('accountCenter.classYear')"
        :options="years"
        :model-value="selection?.year ?? ''"
        :disabled="disabled"
        @update:model-value="choose($event, selection?.number)"
      />
    </UiField>
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-class-number"
      :label="t('accountCenter.className')"
      :required="Boolean(selection?.year)"
      :validation="invalid ? 'error' : 'none'"
      :message="invalid ? t('accountCenter.invalidClass') : undefined"
    >
      <UiSelect
        v-bind="controlAttrs"
        data-testid="profile-class-number"
        :aria-label="t('accountCenter.className')"
        :options="numbers"
        :model-value="selection?.number"
        :placeholder="
          t(selection?.year ? 'accountCenter.chooseClass' : 'accountCenter.chooseYearFirst')
        "
        :disabled="disabled || !selection?.year"
        @update:model-value="choose(selection?.year, $event)"
      />
    </UiField>
    <div v-if="legacy" class="profile-class__previous account-panel__hint">
      {{ t("accountCenter.previousClass", { value: modelValue }) }}
      <UiButton
        type="button"
        variant="ghost"
        :disabled="disabled"
        @click="emit('update:modelValue', '')"
      >
        {{ t("accountCenter.clearClass") }}
      </UiButton>
    </div>
  </div>
</template>

<style scoped>
.profile-class {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-content: start;
  gap: var(--neoverse-space-3);
}
.profile-class__previous {
  grid-column: 1 / -1;
}
@media (max-width: 22rem) {
  .profile-class {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
