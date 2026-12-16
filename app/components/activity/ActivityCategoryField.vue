<script setup lang="ts">
import {
  UiButton,
  UiDialog,
  UiField,
  UiInput,
  UiMultiSelect,
  UiNotice,
  UiSelect,
} from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import { saveActivityCategory } from "~/features/activity/api";
import { useActivityCategories } from "~/features/activity/categories";
import {
  type ActivityCategory,
  activityErrorKey,
  MAX_ACTIVITY_CATEGORIES,
} from "~/features/activity/types";
import { useAdmin } from "~/features/admin/context";
import type { MessageKey } from "~/i18n";

const selected = defineModel<ActivityCategory[]>({ required: true });
const props = defineProps<{ actorId: string; disabled: boolean }>();
const { t } = useSiteLocale();
const admin = useAdmin();
const { presets, options, loading, unavailable, reload, applyPreset } = useActivityCategories();
const disabled = computed(() => props.disabled || loading.value || unavailable.value);
const mode = ref<"add" | "rename">();
const code = ref("");
const zh = ref("");
const en = ref("");
const saving = ref(false);
const error = ref<MessageKey>();
const limited = computed(() => selected.value.length >= MAX_ACTIVITY_CATEGORIES);
const target = computed(() => presets.value.find((item) => item.code === code.value));
const names = computed(() => ({ name_zh: zh.value.trim(), name_en: en.value.trim() }));
const placeholder = computed(() =>
  unavailable.value
    ? selected.value.join(" · ")
    : t(loading.value ? "activity.loading" : "activity.category.choose"),
);
const tooLong = computed(
  () => exceedsLimit(names.value.name_zh) || exceedsLimit(names.value.name_en),
);
const warning = computed(() => (tooLong.value ? "activity.category.tooLong" : error.value));
const canSave = computed(() => {
  const { name_zh, name_en } = names.value;
  if (saving.value || disabled.value || !name_zh || !name_en || tooLong.value) return false;
  if (mode.value === "add") return !limited.value;
  return target.value && (target.value.name_zh !== name_zh || target.value.name_en !== name_en);
});

function exceedsLimit(value: string) {
  const limit = 48;
  return value.length > limit && (value.length > limit * 2 || [...value].length > limit);
}

function choose(value: string | number) {
  code.value = String(value);
  zh.value = target.value?.name_zh ?? "";
  en.value = target.value?.name_en ?? "";
  error.value = undefined;
}

function open(action: "add" | "rename") {
  choose("");
  mode.value = action;
}

async function save() {
  if (!canSave.value || !admin.can("activity.manage")) return;
  saving.value = true;
  error.value = undefined;
  const result = await saveActivityCategory(names.value, props.actorId, target.value?.code);
  saving.value = false;
  if (!result.ok) {
    error.value =
      result.code === "activity_conflict"
        ? "activity.category.conflict"
        : activityErrorKey(result.code);
    return;
  }
  applyPreset(result.data);
  if (mode.value === "add") selected.value = [...selected.value, result.data.code];
  mode.value = undefined;
}
</script>

<template>
  <div class="activity-heading">
    <UiField
      v-slot="{ controlAttrs }"
      control-id="act-cat"
      :label="t('activity.admin.category')"
      :description="t('activity.category.selection')"
      required
    >
      <UiMultiSelect
        v-bind="controlAttrs"
        v-model="selected"
        :required="false"
        aria-required="true"
        :disabled="disabled"
        :options="options"
        :max-selected="MAX_ACTIVITY_CATEGORIES"
        :aria-label="t('activity.admin.category')"
        :placeholder="placeholder"
        :clear-label="t('activity.category.clear')"
        :toggle-label="t('activity.category.toggle')"
        :remove-label="t('activity.category.remove')"
        :empty-label="t('activity.category.noMatches')"
        @keydown.enter.prevent
      />
    </UiField>
    <div v-if="unavailable" class="activity-inline-actions">
      <UiNotice variant="warning" role="status">{{ t("activity.category.unavailable") }}</UiNotice>
      <UiButton type="button" variant="secondary" @click="reload">{{
        t("activity.retry")
      }}</UiButton>
    </div>
    <div v-else-if="admin.can('activity.manage')" class="activity-inline-actions">
      <UiButton
        type="button"
        size="sm"
        variant="secondary"
        :disabled="disabled || limited"
        @click="open('add')"
      >
        {{ t("activity.category.add") }}
      </UiButton>
      <UiButton
        type="button"
        size="sm"
        variant="ghost"
        :disabled="disabled"
        @click="open('rename')"
      >
        {{ t("activity.category.edit") }}
      </UiButton>
    </div>
    <UiDialog
      v-if="mode && admin.can('activity.manage')"
      open
      size="sm"
      :title="t(mode === 'add' ? 'activity.category.add' : 'activity.category.edit')"
      @update:open="!$event && !saving && (mode = undefined)"
    >
      <div class="activity-section" @input="error = undefined">
        <UiField
          v-if="mode === 'rename'"
          v-slot="{ controlAttrs }"
          control-id="act-preset"
          :label="t('activity.category.target')"
        >
          <UiSelect
            v-bind="controlAttrs"
            :options="options"
            :model-value="code"
            :disabled="saving"
            :placeholder="t('activity.category.choose')"
            :aria-label="t('activity.category.target')"
            @update:model-value="choose"
          />
        </UiField>
        <template v-if="mode === 'add' || target">
          <UiNotice :variant="target ? 'warning' : 'info'">
            {{ t(target ? "activity.category.renameHint" : "activity.category.addHint") }}
          </UiNotice>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-preset-zh"
            :label="t('activity.category.zh')"
            required
          >
            <UiInput v-bind="controlAttrs" v-model="zh" :disabled="saving" />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-preset-en"
            :label="t('activity.category.en')"
            required
          >
            <UiInput v-bind="controlAttrs" v-model="en" :disabled="saving" />
          </UiField>
          <UiNotice v-if="warning" variant="warning" role="alert">{{ t(warning) }}</UiNotice>
        </template>
      </div>
      <template #footer>
        <UiButton type="button" variant="secondary" :disabled="saving" @click="mode = undefined">{{
          t("activity.admin.cancelBtn")
        }}</UiButton>
        <UiButton type="button" :loading="saving" :disabled="!canSave" @click="save">{{
          t(mode === "add" ? "activity.category.addAndSelect" : "activity.category.renameAll")
        }}</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
