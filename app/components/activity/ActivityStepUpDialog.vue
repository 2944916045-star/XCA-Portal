<script setup lang="ts">
import { UiButton, UiDialog, UiField, UiInput, UiNotice, UiRadioGroup } from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import { runActivityStepUp } from "~/features/activity/api";
import {
  type ActivityStepUpPurpose,
  type ActivityStepUpTarget,
  activityErrorKey,
} from "~/features/activity/types";
import { validAdminReason } from "~/features/authorization/reason";

const props = defineProps<{
  open: boolean;
  purpose: ActivityStepUpPurpose;
  title?: string;
  target: Omit<ActivityStepUpTarget, "reason">;
  actorId?: string;
}>();
const emit = defineEmits<{
  close: [];
  verified: [payload: { reason: string; stepUpId: string }];
}>();

const { t } = useSiteLocale();
const reason = ref("");
const method = ref<"passkey" | "email_otp">("passkey");
const busy = ref(false);
const errorText = ref("");

const methods = computed(() => [
  { value: "passkey", label: t("adminRoles.passkey") },
  { value: "email_otp", label: t("adminRoles.otp") },
]);
const valid = computed(() => validAdminReason(reason.value));

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      reason.value = "";
      errorText.value = "";
      method.value = "passkey";
    }
  },
);

async function submit() {
  if (!valid.value || busy.value) return;
  busy.value = true;
  errorText.value = "";
  const trimmed = reason.value.trim();
  const res = await runActivityStepUp(
    props.purpose,
    method.value,
    { ...props.target, reason: trimmed },
    props.actorId,
  );
  busy.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  emit("verified", { reason: trimmed, stepUpId: res.data });
}
</script>

<template>
  <UiDialog
    :open="open"
    :title="title || t('activity.admin.stepUpTitle')"
    :description="t('activity.admin.stepUpHint')"
    @update:open="!$event && emit('close')"
  >
    <form id="activity-stepup-form" class="activity-stack" @submit.prevent="submit">
      <UiField control-id="activity-stepup-reason" :label="t('activity.admin.reason')" required>
        <template #default="{ controlAttrs }">
          <UiInput
            v-bind="controlAttrs"
            id="activity-stepup-reason"
            v-model="reason"
            maxlength="240"
            data-testid="activity-stepup-reason"
          />
        </template>
      </UiField>
      <p v-if="reason && !valid" role="alert" class="activity-muted">
        {{ t("activity.admin.invalidReason") }}
      </p>
      <UiField control-id="activity-stepup-method" :label="t('adminRoles.method')">
        <UiRadioGroup
          :model-value="method"
          :options="methods"
          @update:model-value="method = $event === 'email_otp' ? 'email_otp' : 'passkey'"
        />
      </UiField>
      <UiNotice v-if="errorText" variant="warning" role="status">{{ errorText }}</UiNotice>
    </form>
    <template #footer>
      <UiButton variant="secondary" @click="emit('close')">
        {{ t("activity.admin.cancelBtn") }}
      </UiButton>
      <UiButton
        type="submit"
        form="activity-stepup-form"
        variant="primary"
        :disabled="!valid"
        :loading="busy"
        data-testid="activity-stepup-submit"
      >
        {{ t("activity.admin.confirm") }}
      </UiButton>
    </template>
  </UiDialog>
</template>
