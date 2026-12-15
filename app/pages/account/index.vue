<script setup lang="ts">
import { UiAction, UiButton, UiCard, UiDialog, UiNotice, UiSpinner } from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate } from "vue-router";
import { NuxtLink } from "#components";
import AccountApplications from "~/components/account/AccountApplications.vue";
import AccountIdentity from "~/components/account/AccountIdentity.vue";
import AccountMembership from "~/components/account/AccountMembership.vue";
import AccountOverview from "~/components/account/AccountOverview.vue";
import AccountProfileForm from "~/components/account/AccountProfileForm.vue";
import AccountActivitiesSection from "~/components/activity/AccountActivitiesSection.vue";
import AuthPanel from "~/components/auth/AuthPanel.vue";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import { accountSection } from "~/features/account/sections";
import type { AccountController } from "~/features/account/use-account";
import type { PermissionController } from "~/features/authorization/controller";
import "~/components/account/account-center.css";

const props = defineProps<{ account: AccountController; permissions: PermissionController }>();

const { t } = useSiteLocale();
const {
  status,
  info,
  draft,
  dirty,
  conflict,
  conflictReady,
  acceptLatest,
  keepDraft,
  refreshing,
  saving,
  notice,
  codes,
  verification,
  requestCode,
  validationShown,
  writesReady,
  retry,
  save,
  discard,
} = props.account;
const {
  data: capabilities,
  status: capabilityStatus,
  refresh: refreshCapabilities,
} = useFetch("/api/v1/auth/passkeys/capabilities", { server: false, retry: 0 });
const checkingCapabilities = computed(
  () => capabilityStatus.value === "idle" || capabilityStatus.value === "pending",
);
const route = useRoute();
const selected = computed(() => accountSection(route.query.section));
const confirmLeave = ref(false);
const securityBusy = ref(false);
const recovery = ref(false);

let resolveLeave: ((allowed: boolean) => void) | undefined;
function finish(allowed: boolean) {
  if (allowed) discard();
  confirmLeave.value = false;
  const resolve = resolveLeave;
  resolveLeave = undefined;
  resolve?.(allowed);
}

function askToLeave(): Promise<boolean> {
  if (confirmLeave.value) return Promise.resolve(false);
  confirmLeave.value = true;
  return new Promise((resolve) => {
    resolveLeave = resolve;
  });
}

function mayLeave() {
  if (status.value === "guest") return true;
  if (securityBusy.value || saving.value) return false;
  return !dirty.value || askToLeave();
}
onBeforeRouteLeave(mayLeave);
onBeforeRouteUpdate(
  (to, from) =>
    accountSection(to.query.section) === accountSection(from.query.section) || mayLeave(),
);

watch(status, (state) => {
  if (state === "guest") finish(false);
  if (state === "ready") recovery.value = false;
});

function beforeUnload(event: BeforeUnloadEvent) {
  if (!dirty.value) return;
  event.preventDefault();
  event.returnValue = true;
}

watch(dirty, (unsaved) => {
  if (unsaved) window.addEventListener("beforeunload", beforeUnload);
  else window.removeEventListener("beforeunload", beforeUnload);
});
onBeforeUnmount(() => {
  window.removeEventListener("beforeunload", beforeUnload);
  finish(false);
});
</script>

<template>
  <div class="account-content">
    <template v-if="status === 'ready' && info && draft">
      <UiNotice v-if="securityBusy" variant="info" role="status">
        {{ t("accountCenter.securityBusy") }}
      </UiNotice>
      <template v-if="selected === 'overview'">
        <AccountIdentity :info="info" />
        <AccountOverview
          :info="info"
          :management="capabilities?.management"
          :checking-capabilities="checkingCapabilities"
          :permissions="permissions"
        />
      </template>
      <AccountProfileForm
        v-else-if="selected === 'profile'"
        :profile="draft"
        :codes="codes"
        :verification="verification"
        @request-code="requestCode"
        :dirty="dirty"
        :saving="saving"
        :writes-ready="writesReady"
        :validation-shown="validationShown"
        :notice="notice"
        :conflict="conflict"
        :conflict-ready="conflictReady"
        :latest="info.profile"
        :refreshing="refreshing"
        @reload="retry"
        @keep-draft="keepDraft"
        @discard-draft="acceptLatest"
        @change="draft = $event"
        @save="save"
        @reset="discard"
      />
      <AccountMembership v-else-if="selected === 'organization'" :membership="info.membership" />
      <AccountActivitiesSection v-else-if="selected === 'activities'" :user-id="info.account.id" />
      <AccountApplications
        v-else-if="selected === 'applications'"
        :user-id="info.account.id"
        :writes-ready="account.writesReady"
        @busy="securityBusy = $event"
      />
      <div v-else data-testid="account-security">
        <AuthPanel
          embedded
          :capabilities="capabilities ?? undefined"
          :checking-capabilities="checkingCapabilities"
          :signed-in-with="t(`accountCenter.${info.account.authentication_method}`)"
          @retry="refreshCapabilities()"
          @busy="securityBusy = $event"
          @recovery="recovery = $event"
        />
      </div>
    </template>
    <UiCard v-else class="account-state" surface="auto">
      <template v-if="status === 'guest'">
        <UiNotice variant="info" role="status">
          {{ t(recovery ? "accountCenter.terminalRecovery" : "accountCenter.terminalSignin") }}
        </UiNotice>
        <UiAction :as="NuxtLink" :to="TERMINAL_LOGIN_LINK" data-testid="account-terminal-login">{{
          t("account.signin")
        }}</UiAction>
      </template>
      <template v-else-if="status === 'unavailable'">
        <UiNotice variant="warning" role="status">{{ t("accountCenter.unavailable") }}</UiNotice>
        <UiButton variant="secondary" data-testid="account-retry" @click="retry">{{
          t("accountCenter.retry")
        }}</UiButton>
      </template>
      <UiSpinner v-else :label="t('accountCenter.checking')" />
    </UiCard>
    <UiDialog
      :open="confirmLeave"
      :title="t('accountCenter.leaveTitle')"
      :description="t('accountCenter.leaveBody')"
      role="alertdialog"
      @update:open="!$event && finish(false)"
    >
      <template #footer>
        <UiButton variant="secondary" @click="finish(false)">{{
          t("accountCenter.keepEditing")
        }}</UiButton>
        <UiButton variant="danger" @click="finish(true)">{{ t("accountCenter.discard") }}</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
