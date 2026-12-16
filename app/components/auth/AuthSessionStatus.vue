<script setup lang="ts">
import { UiBadge, UiButton, UiNotice } from "@neoverse-ui/vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import type { AuthSnapshot } from "~/features/auth/session/client";

defineProps<{
  snapshot: AuthSnapshot;
  signedInWith?: string;
  running: boolean;
  writesReady?: boolean;
  qa: boolean;
}>();
defineEmits<{ refresh: []; logout: [] }>();
const { t } = useSiteLocale();
</script>

<template>
  <section class="passkey-qa__section passkey-qa__session" aria-labelledby="passkey-qa-session">
    <h2 id="passkey-qa-session">{{ t("passkeyQa.session") }}</h2>
    <AccountReveal
      class="passkey-qa__summary"
      data-testid="qa-status"
      :data-status="snapshot.status"
      :loading="snapshot.status === 'checking' || snapshot.status === 'unknown'"
      :label="t('passkeyQa.checking')"
      variant="line"
    >
      <p class="passkey-qa__status">
        <template v-if="snapshot.status === 'authenticated' && snapshot.identity">
          <strong data-testid="qa-identity">{{ snapshot.identity.user }}</strong>
          <UiBadge variant="success">{{ t("passkeyQa.authenticated") }}</UiBadge>
          <span v-if="signedInWith" class="passkey-qa__method">
            {{ t("accountCenter.authenticationMethod") }} · {{ signedInWith }}
          </span>
        </template>
        <template v-else-if="snapshot.status === 'guest'">{{ t("passkeyQa.guest") }}</template>
        <template v-else-if="snapshot.status === 'error'">
          {{ t("passkeyQa.error.unavailable") }}
          <UiButton variant="ghost" @click="$emit('refresh')">
            {{ t("passkeyQa.refresh") }}
          </UiButton>
        </template>
      </p>
    </AccountReveal>
    <UiNotice
      v-if="writesReady === false"
      variant="warning"
      role="status"
      data-testid="auth-read-only"
    >
      {{ t("account.writeCoordinationUnavailable") }}
    </UiNotice>
    <UiNotice
      v-if="snapshot.needsReconciliation"
      class="passkey-qa__warning"
      variant="warning"
      role="status"
    >
      {{ t("passkeyQa.reconcile") }}
    </UiNotice>
    <div v-if="snapshot.status === 'authenticated'" class="passkey-qa__actions">
      <UiButton
        data-testid="qa-logout"
        variant="secondary"
        :disabled="running || writesReady !== true"
        @click="$emit('logout')"
      >
        {{ t(qa ? "passkeyQa.logout" : "account.changeAccount") }}
      </UiButton>
    </div>
  </section>
</template>
