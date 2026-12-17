<script setup lang="ts">
import { UiAction, UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import { NuxtLink } from "#components";
import AccountApplications from "~/components/account/AccountApplications.vue";
import AccountDraftGuard from "~/components/account/AccountDraftGuard.vue";
import AccountEmailForm from "~/components/account/AccountEmailForm.vue";
import AccountIdentity from "~/components/account/AccountIdentity.vue";
import AccountMembership from "~/components/account/AccountMembership.vue";
import AccountOverview from "~/components/account/AccountOverview.vue";
import AccountProfileForm from "~/components/account/AccountProfileForm.vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import AccountSectionSkeleton from "~/components/account/AccountSectionSkeleton.vue";
import AccountActivitiesSection from "~/components/activity/AccountActivitiesSection.vue";
import AuthPanel from "~/components/auth/AuthPanel.vue";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import { accountSection } from "~/features/account/sections";
import type { AccountController } from "~/features/account/use-account";
import type { PermissionController } from "~/features/authorization/controller";
import "~/components/account/account-center.css";

const props = defineProps<{ account: AccountController; permissions: PermissionController }>();

const { t } = useSiteLocale();
const { status, info, draft, notice, retry } = props.account;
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
const securityBusy = ref(false);
const recovery = ref(false);

watch(selected, () => {
  notice.value = undefined;
});

watch(status, (state) => {
  if (state === "ready") recovery.value = false;
});
</script>

<template>
  <div class="account-content">
    <AccountReveal :loading="status === 'checking'" :label="t('accountCenter.checking')">
      <template #skeleton><AccountSectionSkeleton :section="selected" /></template>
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
          :account="account"
          :profile="draft"
          :latest="info.profile"
          @change="draft = $event"
        />
        <AccountMembership v-else-if="selected === 'organization'" :membership="info.membership" />
        <AccountActivitiesSection
          v-else-if="selected === 'activities'"
          :user-id="info.account.id"
        />
        <AccountApplications
          v-else-if="selected === 'applications'"
          :user-id="info.account.id"
          :writes-ready="account.writesReady"
          @busy="securityBusy = $event"
        />
        <div v-else class="account-content" data-testid="account-security">
          <AccountEmailForm
            :account="account"
            :current-email="info.profile.email"
            :busy="securityBusy"
          />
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
      </UiCard>
    </AccountReveal>
    <AccountDraftGuard :account="account" :busy="securityBusy" />
  </div>
</template>
