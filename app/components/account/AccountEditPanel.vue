<script setup lang="ts">
import { UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import type { AccountController } from "~/features/account/use-account";

const props = defineProps<{ account: AccountController; savedLabel: string }>();
const { writesReady, conflict, conflictReady, refreshing, notice, keepDraft, acceptLatest, retry } =
  props.account;
const { t } = useSiteLocale();
</script>

<template>
  <UiCard as="section" surface="auto" class="account-panel">
    <UiNotice v-if="writesReady === false" variant="warning" role="status">
      {{ t("account.writeCoordinationUnavailable") }}
    </UiNotice>
    <template v-if="conflict">
      <UiNotice variant="warning" role="status" data-testid="profile-conflict">
        {{ t("accountCenter.profileConflict") }}
      </UiNotice>
      <slot v-if="conflictReady" name="latest" />
      <div class="account-actions">
        <UiButton
          variant="secondary"
          :disabled="!conflictReady"
          data-testid="profile-conflict-keep"
          @click="keepDraft"
        >
          {{ t("accountCenter.keepDraft") }}
        </UiButton>
        <UiButton
          variant="ghost"
          :disabled="!conflictReady"
          data-testid="profile-conflict-discard"
          @click="acceptLatest"
        >
          {{ t("accountCenter.useLatest") }}
        </UiButton>
        <UiButton v-if="!conflictReady" variant="ghost" :loading="refreshing" @click="retry">
          {{ t("accountCenter.retry") }}
        </UiButton>
      </div>
    </template>
    <slot />
    <UiNotice
      v-if="notice && notice !== 'writeCoordinationUnavailable' && notice !== 'loginUnavailable'"
      :variant="notice === 'saved' ? 'success' : notice === 'saveUncertain' ? 'warning' : 'danger'"
      :role="notice === 'saved' ? 'status' : 'alert'"
      :data-code="notice"
      data-testid="profile-notice"
    >
      {{ notice === "saved" ? savedLabel : t(`accountCenter.${notice}`) }}
    </UiNotice>
  </UiCard>
</template>
