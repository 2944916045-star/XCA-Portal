<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiDialog,
  UiField,
  UiInput,
  UiNotice,
  UiRadioGroup,
} from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, ref } from "vue";
import { NuxtLink } from "#components";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import { accountLink } from "~/features/account/sections";
import { useAdmin } from "~/features/admin/context";
import { assignmentErrors, type RoleSelection, roleIntent } from "~/features/admin/role-change";
import type { AssignmentCode, StepUpMethod } from "~/features/authorization/assignment-step-up";
import type { AssignmentOperation, AssignmentRequest } from "~/features/authorization/assignments";
import { validAdminReason } from "~/features/authorization/reason";

const props = defineProps<{
  target: RoleSelection;
  prepare: (request: AssignmentRequest) => AssignmentOperation;
}>();
const emit = defineEmits<{ close: [] }>();
const { t } = useSiteLocale();
const admin = useAdmin();
const owner = admin.actor.value;
const reason = ref("");
const method = ref<StepUpMethod>("passkey");
const preset = computed(() =>
  props.target.action === "grant" ? props.target.preset : props.target.role,
);
const passkeyOnly = computed(() => preset.value === "full_admin");
const valid = computed(() => validAdminReason(reason.value));
const methods = computed(() => [
  { value: "passkey", label: t("adminRoles.passkey") },
  { value: "email_otp", label: t("adminRoles.otp") },
]);
const busy = ref(false);
const error = ref<AssignmentCode>();
const stale = computed(
  () =>
    error.value === "assignment_conflict" ||
    error.value === "assignment_not_found" ||
    error.value === "already_submitted",
);
let active: AssignmentOperation | undefined;
function cancel() {
  active?.cancel();
  active = undefined;
  emit("close");
}
onBeforeUnmount(() => {
  active?.cancel();
  active = undefined;
});
async function submit() {
  const target = props.target;
  if (
    !valid.value ||
    stale.value ||
    busy.value ||
    !owner ||
    admin.actor.value !== owner ||
    owner === target.userId ||
    !admin.can(`rbac.assignment.${target.action}`)
  )
    return;
  const operation = props.prepare(roleIntent(target, reason.value.trim()));
  active = operation;
  busy.value = true;
  error.value = undefined;
  const outcome = await operation.submit(passkeyOnly.value ? "passkey" : method.value);
  if (outcome.status === "applied") {
    if ("assignmentIds" in outcome)
      admin.notify(
        owner,
        outcome.assignmentIds.length ? "adminRoles.appliedBundle" : "adminRoles.noChange",
      );
    else
      admin.notify(
        owner,
        target.action === "grant" ? "adminRoles.appliedGrant" : "adminRoles.appliedRevoke",
      );
  }
  if (outcome.status === "uncertain")
    admin.notify(owner, `adminRoles.observed.${outcome.observation.state}`);
  if (
    outcome.status === "rejected" &&
    (outcome.code === "permission_denied" || outcome.code === "authentication_required")
  )
    admin.notify(owner, assignmentErrors[outcome.code]);
  if (active !== operation) return;
  active = undefined;
  busy.value = false;
  if (outcome.status === "rejected") error.value = outcome.code;
  else emit("close");
}
</script>

<template>
  <UiDialog
    open
    :title="t(target.action === 'grant' ? 'adminRoles.confirmGrant' : 'adminRoles.confirmRevoke')"
    :description="
      t(
        target.action === 'grant'
          ? `accountPermissions.${preset}Description`
          : 'adminRoles.revokeHint',
      )
    "
    @update:open="!$event && cancel()"
  >
    <form id="role-confirmation" class="admin-stack role-confirmation" @submit.prevent="submit">
      <div>
        <strong
          >{{ t(`accountPermissions.${preset}`) }} ·
          {{ t("accountPermissions.global") }}</strong
        >
        <p v-if="target.action === 'grant'">{{ target.name }} · {{ target.login }}</p>
        <p>{{ t("adminRoles.accountId") }}: {{ target.userId }}</p>
        <p v-if="target.action === 'revoke'">
          {{ t("adminRoles.assignmentId") }}: {{ target.assignmentId }}
        </p>
      </div>
      <UiField
        control-id="role-reason"
        :label="t('adminRoles.reason')"
        :description="t('adminRoles.reasonHint')"
        required
      >
        <template #default="{ controlAttrs }"
          ><UiInput
            v-bind="controlAttrs"
            id="role-reason"
            :model-value="reason"
            :disabled="busy"
            autocomplete="off"
            @update:model-value="reason = String($event)"
          /></template
        >
      </UiField>
      <p v-if="passkeyOnly">{{ t("adminRoles.passkeyOnly") }}</p>
      <fieldset v-else>
        <legend>{{ t("adminRoles.method") }}</legend>
        <UiRadioGroup
          name="role-step-up-method"
          :aria-label="t('adminRoles.method')"
          :options="methods"
          :model-value="method"
          :disabled="busy"
          @update:model-value="method = $event === 'email_otp' ? 'email_otp' : 'passkey'"
        />
      </fieldset>
      <p v-if="!passkeyOnly">{{ t("adminRoles.otpHint") }}</p>
      <p v-if="busy" role="status">{{ t("adminRoles.verifying") }}</p>
      <UiNotice v-if="error" variant="warning" role="alert">{{
        t(assignmentErrors[error])
      }}</UiNotice>
      <UiAction v-if="error === 'passkey_required'" :as="NuxtLink" :to="accountLink('security')">
        {{ t("accountCenter.security") }}
      </UiAction>
      <UiAction
        v-if="
          !passkeyOnly && (error === 'recent_otp_required' || error === 'authentication_required')
        "
        :as="NuxtLink"
        :to="TERMINAL_LOGIN_LINK"
        >{{
          t("adminRoles.recover")
        }}</UiAction
      >
    </form>
    <template #footer>
      <UiButton variant="secondary" @click="cancel">{{ t("interaction.cancel") }}</UiButton>
      <UiButton
        type="submit"
        form="role-confirmation"
        :variant="target.action === 'revoke' ? 'danger' : 'primary'"
        :disabled="!valid || stale || busy"
        :loading="busy"
        >{{
          t(target.action === "grant" ? "adminRoles.confirmGrant" : "adminRoles.confirmRevoke")
        }}</UiButton
      >
    </template>
  </UiDialog>
</template>

<style scoped>
.role-confirmation {
  overflow-wrap: anywhere;
}
</style>
