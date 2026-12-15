<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiCard,
  UiCheckbox,
  UiDialog,
  UiField,
  UiInput,
  UiNotice,
  UiTable,
} from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import { manualActivityAttendance, revokeActivityAttendance } from "~/features/activity/api";
import { type AttendanceRecord, activityErrorKey, formatDateTime } from "~/features/activity/types";
import ActivityStepUpDialog from "./ActivityStepUpDialog.vue";

const props = defineProps<{
  activityId: string;
  checkpointId: string;
  actorId?: string;
  attendance: readonly AttendanceRecord[];
}>();
const emit = defineEmits<{ refresh: [] }>();
const { locale, t } = useSiteLocale();

const manualOpen = ref(false);
const manualUserId = ref("");
const manualLate = ref(false);
const errorText = ref("");
const stepUpAction = ref<
  { kind: "manual"; userId: string; isLate: boolean } | { kind: "revoke"; attendanceId: string }
>();

const stepUpTarget = computed(() => {
  const act = stepUpAction.value;
  if (!act) return undefined;
  if (act.kind === "manual") {
    return {
      activity_id: props.activityId,
      checkpoint_id: props.checkpointId,
      action: "manual",
      user_id: act.userId,
      is_late: act.isLate,
    };
  }
  return {
    activity_id: props.activityId,
    action: "revoke",
    attendance_id: act.attendanceId,
  };
});

function startManualStepUp() {
  if (!manualUserId.value.trim()) return;
  manualOpen.value = false;
  stepUpAction.value = {
    kind: "manual",
    userId: manualUserId.value.trim(),
    isLate: manualLate.value,
  };
}

async function onStepUpVerified(payload: { reason: string; stepUpId: string }) {
  const act = stepUpAction.value;
  stepUpAction.value = undefined;
  errorText.value = "";
  if (!act) return;
  if (act.kind === "manual") {
    const res = await manualActivityAttendance(
      props.activityId,
      {
        checkpoint_id: props.checkpointId,
        user_id: act.userId,
        is_late: act.isLate,
        reason: payload.reason,
        step_up_id: payload.stepUpId,
      },
      props.actorId,
    );
    if (!res.ok)
      errorText.value = t(
        res.code === "activity_not_found"
          ? "activity.admin.userNotFound"
          : activityErrorKey(res.code),
      );
    else {
      manualUserId.value = "";
      manualLate.value = false;
    }
  } else {
    const res = await revokeActivityAttendance(
      props.activityId,
      act.attendanceId,
      payload.reason,
      payload.stepUpId,
      props.actorId,
    );
    if (!res.ok)
      errorText.value = t(
        res.code === "activity_not_found"
          ? "activity.console.alreadyRevoked"
          : activityErrorKey(res.code),
      );
  }
  emit("refresh");
}
</script>

<template>
  <UiCard class="activity-panel" surface="auto">
    <div class="activity-toolbar">
      <h2>{{ t("activity.admin.records") }}</h2>
      <div class="activity-inline-actions">
        <UiButton
          size="sm"
          variant="secondary"
          data-testid="pulse-manual-btn"
          @click="manualOpen = true"
        >
          {{ t("activity.console.manualCheckIn") }}
        </UiButton>
        <UiAction
          size="sm"
          variant="ghost"
          :href="`/api/v1/admin/activities/${activityId}/export?kind=registrations`"
        >
          {{ t("activity.console.exportRegistrations") }}
        </UiAction>
        <UiAction
          size="sm"
          variant="ghost"
          :href="`/api/v1/admin/activities/${activityId}/export?kind=attendance`"
        >
          {{ t("activity.console.exportAttendance") }}
        </UiAction>
        <UiAction
          size="sm"
          variant="ghost"
          :href="`/api/v1/admin/activities/${activityId}/export?kind=summary`"
        >
          {{ t("activity.console.exportSummary") }}
        </UiAction>
      </div>
    </div>

    <UiNotice v-if="errorText" variant="warning" role="status">{{ errorText }}</UiNotice>

    <UiTable v-if="attendance.length" class="pulse-attendance">
      <thead>
        <tr>
          <th>{{ t("activity.pass.participant") }}</th>
          <th>{{ t("activity.console.methodTime") }}</th>
          <th>{{ t("adminRoles.state") }}</th>
          <th>{{ t("adminRoles.action") }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="rec in attendance" :key="rec.id">
          <td>{{ rec.display_name }} · {{ rec.login_name }}</td>
          <td>
            {{ t(`activity.method.${rec.verification_method}`) }} ·
            {{ formatDateTime(rec.checked_in_at, locale) }}
          </td>
          <td>
            {{ t(`activity.mark.${rec.status}`) }}
            <template v-if="rec.is_late"> · {{ t("activity.pass.late") }}</template>
          </td>
          <td>
            <UiButton
              v-if="rec.status === 'valid'"
              size="sm"
              variant="ghost"
              @click="stepUpAction = { kind: 'revoke', attendanceId: rec.id }"
            >
              {{ t("activity.console.revokeAttendance") }}
            </UiButton>
          </td>
        </tr>
      </tbody>
    </UiTable>
    <p v-else class="activity-muted">{{ t("activity.console.noAttendance") }}</p>

    <UiDialog
      :open="manualOpen"
      :title="t('activity.console.manualCheckIn')"
      :description="t('activity.console.manualNotice')"
      @update:open="manualOpen = $event"
    >
      <div class="activity-stack">
        <UiField control-id="manual-user-id" :label="t('activity.admin.userId')" required>
          <template #default="{ controlAttrs }">
            <UiInput v-bind="controlAttrs" id="manual-user-id" v-model="manualUserId" />
          </template>
        </UiField>
        <UiCheckbox v-model="manualLate">{{ t("activity.pass.late") }}</UiCheckbox>
      </div>
      <template #footer>
        <UiButton variant="secondary" @click="manualOpen = false">
          {{ t("activity.admin.cancelBtn") }}
        </UiButton>
        <UiButton variant="primary" :disabled="!manualUserId.trim()" @click="startManualStepUp">
          {{ t("activity.admin.confirm") }}
        </UiButton>
      </template>
    </UiDialog>

    <ActivityStepUpDialog
      v-if="stepUpAction && stepUpTarget"
      open
      purpose="activity_attendance_override"
      :actor-id="actorId"
      :target="stepUpTarget"
      @close="stepUpAction = undefined"
      @verified="onStepUpVerified"
    />
  </UiCard>
</template>
