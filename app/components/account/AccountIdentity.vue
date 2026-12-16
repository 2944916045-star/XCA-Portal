<script setup lang="ts">
import { UiAction, UiBadge, UiCard } from "@neoverse-ui/vue";
import { NuxtLink } from "#components";
import AccountAvatar from "~/components/account/AccountAvatar.vue";
import AccountWave from "~/components/account/AccountWave.vue";
import type { AccountOverview } from "~/features/account/client";
import { accountLink } from "~/features/account/sections";

defineProps<{ info: AccountOverview }>();
const { t } = useSiteLocale();
</script>

<template>
  <UiCard as="section" surface="auto" class="account-identity" data-testid="account-identity">
    <AccountWave class="account-identity__wave" />
    <AccountAvatar
      :name="info.profile.real_name || info.profile.login_name"
      :style-key="info.profile.avatar_style"
    />
    <div class="account-identity__body">
      <div class="account-actions">
        <h2 class="account-identity__name">
          {{ info.profile.real_name || info.profile.login_name }}
        </h2>
        <UiBadge
          :variant="info.account.status === 'active' ? 'success' : 'warning'"
          :title="t('accountCenter.accountStatus')"
          size="sm"
        >
          {{ t(`accountCenter.account.${info.account.status}`) }}
        </UiBadge>
      </div>
      <p v-if="info.profile.real_name" class="account-identity__handle">
        @{{ info.profile.login_name }}
      </p>
      <p class="account-identity__bio">{{ info.profile.bio || t("accountCenter.emptyBio") }}</p>
    </div>
    <UiAction :as="NuxtLink" :to="accountLink('profile')" variant="secondary" aria-current="false">
      {{ t("accountCenter.profile") }}
    </UiAction>
  </UiCard>
</template>
