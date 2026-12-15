<script setup lang="ts">
import { UiButton, UiDialog, UiNotice } from "@neoverse-ui/vue";
import { computed, ref, useId } from "vue";
import { updateCheckpointRotation } from "~/features/activity/api";
import {
  type ActivityCheckpoint,
  activityErrorKey,
  type PulseSession,
} from "~/features/activity/types";
import type { MessageKey } from "~/i18n";
import PulseRotationField from "./PulseRotationField.vue";

const props = defineProps<{
  checkpoint: ActivityCheckpoint;
  session?: PulseSession | null;
  actorId: string;
  disabled: boolean;
}>();
const emit = defineEmits<{ refresh: [] }>();
const { t } = useSiteLocale();
const formId = useId();
const editing = ref(false);
const saving = ref(false);
const seconds = ref<number | null>(null);
const error = ref<MessageKey>();
const active = computed(() => {
  const status = props.session?.status ?? props.checkpoint.session_status;
  return status === "open" || status === "paused";
});
const current = computed(() => (active.value ? props.session?.rotation_seconds : undefined));
const canSave = computed(
  () =>
    !props.disabled &&
    !saving.value &&
    seconds.value !== null &&
    seconds.value !== props.checkpoint.rotation_seconds,
);

function edit() {
  seconds.value = props.checkpoint.rotation_seconds;
  error.value = undefined;
  editing.value = true;
}

async function save() {
  if (!canSave.value || seconds.value === null) return;
  saving.value = true;
  error.value = undefined;
  const result = await updateCheckpointRotation(props.checkpoint, seconds.value, props.actorId);
  saving.value = false;
  if (!result.ok) {
    error.value = activityErrorKey(result.code, "checkpoint");
    if (result.code === "activity_conflict") emit("refresh");
    return;
  }
  editing.value = false;
  emit("refresh");
}
</script>

<template>
  <div class="activity-inline-actions">
    <div class="activity-meta" data-testid="pulse-rotation-summary" role="status">
      <span v-if="current">{{ t("activity.rotation.current", { seconds: current }) }}</span>
      <span v-if="current !== checkpoint.rotation_seconds">{{
        t(active ? "activity.rotation.next" : "activity.rotation.interval", {
          seconds: checkpoint.rotation_seconds,
        })
      }}</span>
    </div>
    <UiButton
      size="sm"
      variant="secondary"
      :disabled="disabled"
      data-testid="pulse-rotation-edit"
      @click="edit"
      >{{
        t("activity.rotation.edit")
      }}</UiButton
    >
  </div>
  <UiDialog
    v-if="editing"
    open
    size="sm"
    :title="t('activity.rotation.edit')"
    :description="checkpoint.title"
    @update:open="!saving && (editing = $event)"
  >
    <form :id="formId" class="activity-section" @submit.prevent="save">
      <PulseRotationField
        v-model="seconds"
        :disabled="saving || disabled"
        @update:model-value="error = undefined"
      />
      <p class="activity-muted">{{ t("activity.rotation.hint") }}</p>
      <UiNotice v-if="active" variant="info">{{ t("activity.rotation.activeHint") }}</UiNotice>
      <UiNotice v-if="error" variant="warning" role="alert">{{ t(error) }}</UiNotice>
    </form>
    <template #footer>
      <UiButton variant="secondary" :disabled="saving" @click="editing = false">{{
        t("activity.admin.cancelBtn")
      }}</UiButton>
      <UiButton
        type="submit"
        :form="formId"
        :loading="saving"
        :disabled="!canSave"
        data-testid="pulse-rotation-save"
        >{{
          t("activity.admin.save")
        }}</UiButton
      >
    </template>
  </UiDialog>
</template>
