<script setup lang="ts">
import { UiAction, UiButton, UiNotice } from "@neoverse-ui/vue";
import { watch } from "vue";
import { NuxtLink } from "#components";
import AccountDraftGuard from "~/components/account/AccountDraftGuard.vue";
import AccountProfileForm from "~/components/account/AccountProfileForm.vue";
import AccountSectionSkeleton from "~/components/account/AccountSectionSkeleton.vue";
import AccountWave from "~/components/account/AccountWave.vue";
import { ACCOUNT_ROUTE } from "~/config/site";
import { accountLink } from "~/features/account/sections";
import type { AccountController } from "~/features/account/use-account";
import "~/components/account/account-center.css";

const props = defineProps<{ account: AccountController }>();
const { t } = useSiteLocale();
const router = useRouter();
const { status, info, draft, retry, setupRequired, dirty } = props.account;
watch(
  [status, setupRequired, dirty],
  ([state, required, editing]) => {
    if (state === "guest" || (state === "ready" && !required && !editing)) {
      void router.replace(ACCOUNT_ROUTE);
    }
  },
  { immediate: true },
);
</script>

<template>
  <section class="profile-setup" aria-labelledby="setup-title" data-testid="profile-setup">
    <header class="profile-setup__intro">
      <AccountWave class="profile-setup__wave" />
      <h1 id="setup-title">{{ t("accountCenter.setupTitle") }}</h1>
      <p class="account-panel__hint">{{ t("accountCenter.setupHint") }}</p>
    </header>
    <template v-if="status === 'ready' && info && draft && (setupRequired || dirty)">
      <AccountProfileForm
        :account="account"
        :profile="draft"
        :latest="info.profile"
        @change="draft = $event"
      />
      <UiAction :as="NuxtLink" variant="ghost" :to="accountLink('security')">
        {{ t("accountCenter.security") }}
      </UiAction>
    </template>
    <template v-else-if="status === 'unavailable'">
      <UiNotice variant="warning" role="status">{{ t("accountCenter.unavailable") }}</UiNotice>
      <UiButton variant="secondary" @click="retry">{{ t("accountCenter.retry") }}</UiButton>
    </template>
    <AccountSectionSkeleton v-else section="profile" setup />
    <AccountDraftGuard :account="account" />
  </section>
</template>

<style scoped>
.profile-setup {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--neoverse-space-5);
  inline-size: min(48rem, 100% - 2 * var(--neoverse-space-4));
  margin-inline: auto;
  padding-block: clamp(var(--neoverse-space-5), 5vw, var(--neoverse-space-12));
}
.profile-setup__intro {
  position: relative;
  isolation: isolate;
  display: grid;
  gap: var(--neoverse-space-2);
  padding-block: var(--neoverse-space-3);
}
.profile-setup__wave {
  position: absolute;
  z-index: -1;
  inset-inline-end: 0;
  inline-size: 44%;
  block-size: 100%;
  opacity: 0.24;
}
.profile-setup h1 {
  margin: 0;
  font-size: var(--neoverse-font-size-2xl);
  font-weight: var(--neoverse-font-weight-semibold);
  line-height: var(--neoverse-line-height-snug);
}
</style>
