<script setup lang="ts">
import {
  type TabOption,
  UiAction,
  UiButton,
  UiCard,
  UiDialog,
  UiNotice,
  UiSpinner,
  UiTabs,
} from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import { NuxtLink } from "#components";
import AccountIdentity from "~/components/account/AccountIdentity.vue";
import AccountMembership from "~/components/account/AccountMembership.vue";
import AccountOverview from "~/components/account/AccountOverview.vue";
import AccountProfileForm from "~/components/account/AccountProfileForm.vue";
import AuthPanel from "~/components/auth/AuthPanel.vue";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import { useAccount } from "~/features/account/use-account";
import "./account-center.css";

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
  validationShown,
  writesReady,
  retry,
  save,
  discard,
} = useAccount();
const { data: capabilities } = useFetch("/api/v1/auth/passkeys/capabilities", {
  server: false,
  retry: 0,
});
const selected = ref("overview");
const confirmLeave = ref(false);
const securityBusy = ref(false);
const recovery = ref(false);
const sections = ["overview", "profile", "organization", "security"] as const;
const options = computed<TabOption[]>(() =>
  sections.map((value) => ({
    value,
    label: t(`accountCenter.${value}`),
    disabled: (securityBusy.value || saving.value) && value !== selected.value,
  })),
);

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

async function changeSection(next: string) {
  if (securityBusy.value || saving.value || !options.value.some((item) => item.value === next))
    return;
  if (!dirty.value || (await askToLeave())) selected.value = next;
}

onBeforeRouteLeave(() => {
  if (status.value === "guest") return true;
  if (securityBusy.value || saving.value) return false;
  return !dirty.value || askToLeave();
});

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
  <section class="account-center page-container" data-testid="account-center" :data-status="status">
    <header class="account-center__header">
      <h1>{{ t("accountCenter.heading") }}</h1>
      <p class="account-center__hint">{{ t("accountCenter.description") }}</p>
    </header>
    <template v-if="status === 'ready' && info && draft">
      <AccountIdentity :info="info" />
      <UiNotice v-if="securityBusy" variant="info" role="status">
        {{ t("accountCenter.securityBusy") }}
      </UiNotice>
      <UiTabs
        :options="options"
        v-bind="{ ariaLabel: t('accountCenter.tabs') }"
        :model-value="selected"
        variant="pill"
        class="account-center__tabs"
        @update:model-value="changeSection"
      >
        <template #default="{ value }">
          <AccountOverview
            v-if="value === 'overview'"
            :info="info"
            :management="capabilities?.management"
          />
          <AccountProfileForm
            v-else-if="value === 'profile'"
            :profile="draft"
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
          <AccountMembership v-else-if="value === 'organization'" :membership="info.membership" />
          <div v-else data-testid="account-security">
            <AuthPanel
              embedded
              :capabilities="capabilities ?? undefined"
              @busy="securityBusy = $event"
              @recovery="recovery = $event"
            />
          </div>
        </template>
      </UiTabs>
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
  </section>
</template>
