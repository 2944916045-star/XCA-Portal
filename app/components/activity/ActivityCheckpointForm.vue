<script setup lang="ts">
import { UiButton, UiCheckbox, UiField, UiInput, UiNotice, UiSelect } from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import {
  type ActivityCheckpoint,
  type CheckpointKind,
  type CheckpointSettings,
  checkpointHasHistory,
} from "~/features/activity/types";
import PulseRotationField from "./PulseRotationField.vue";

const props = defineProps<{
  checkpoint?: ActivityCheckpoint;
  disabled: boolean;
  save: (settings: CheckpointSettings) => Promise<boolean>;
}>();
const emit = defineEmits<{ cancel: [] }>();
const { t } = useSiteLocale();
const title = ref(props.checkpoint?.title ?? "");
const kind = ref<CheckpointKind>(props.checkpoint?.kind ?? "checkpoint");
const passkey = ref(props.checkpoint?.require_passkey ?? false);
const required = ref(props.checkpoint?.required_for_completion ?? true);
const rotation = ref<number | null>(props.checkpoint?.rotation_seconds ?? 30);
const locked = computed(() => !!props.checkpoint && checkpointHasHistory(props.checkpoint));
const kinds = computed(() =>
  (["check_in", "checkpoint", "check_out"] as const).map((value) => ({
    value,
    label: t(`activity.checkpoint.${value}`),
  })),
);
const canSave = computed(
  () =>
    !props.disabled &&
    rotation.value !== null &&
    !!title.value.trim() &&
    (!locked.value || rotation.value !== props.checkpoint?.rotation_seconds),
);

async function submit() {
  if (!canSave.value || rotation.value === null) return;
  const saved = await props.save({
    title: title.value.trim(),
    kind: kind.value,
    require_passkey: passkey.value,
    required_for_completion: required.value,
    rotation_seconds: rotation.value,
  });
  if (saved && !props.checkpoint) title.value = "";
}
</script>

<template>
  <form class="activity-section" @submit.prevent="submit">
    <UiNotice v-if="locked" variant="info">{{
      t("activity.error.checkpoint_has_history")
    }}</UiNotice>
    <div class="activity-form-grid checkpoint-fields">
      <UiField
        v-slot="{ controlAttrs }"
        :control-id="checkpoint ? 'edit-cp-title' : 'cp-title'"
        :label="t('activity.admin.checkpointTitle')"
        :disabled="disabled || locked"
        required
      >
        <UiInput v-bind="controlAttrs" v-model="title" maxlength="120" />
      </UiField>
      <UiField
        v-slot="{ controlAttrs }"
        :control-id="checkpoint ? 'edit-cp-kind' : 'cp-kind'"
        :label="t('activity.admin.checkpointKind')"
        :disabled="disabled || locked"
        required
      >
        <UiSelect
          v-bind="controlAttrs"
          v-model="kind"
          :options="kinds"
          :aria-label="t('activity.admin.checkpointKind')"
        />
      </UiField>
      <PulseRotationField v-model="rotation" :disabled="disabled" />
    </div>
    <p
      v-if="checkpoint?.session_status === 'open' || checkpoint?.session_status === 'paused'"
      class="activity-muted"
    >
      {{ t("activity.rotation.activeHint") }}
    </p>
    <div class="activity-toolbar">
      <div class="activity-inline-actions">
        <UiCheckbox v-model="passkey" :disabled="disabled || locked">{{
          t("activity.checkpoint.passkey")
        }}</UiCheckbox>
        <UiCheckbox v-model="required" :disabled="disabled || locked">{{
          t("activity.checkpoint.required")
        }}</UiCheckbox>
      </div>
      <div class="activity-inline-actions">
        <UiButton
          v-if="checkpoint"
          variant="secondary"
          :disabled="disabled"
          @click="emit('cancel')"
        >
          {{ t("activity.admin.cancelBtn") }}
        </UiButton>
        <UiButton
          type="submit"
          :variant="checkpoint ? 'primary' : 'secondary'"
          :disabled="!canSave"
        >
          {{ t(checkpoint ? "activity.admin.save" : "activity.admin.addCheckpoint") }}
        </UiButton>
      </div>
    </div>
  </form>
</template>
