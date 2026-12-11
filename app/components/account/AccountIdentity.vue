<script setup lang="ts">
import { UiBadge, UiCard } from "@neoverse-ui/vue";
import AccountAvatar from "~/components/account/AccountAvatar.vue";
import type { AccountOverview } from "~/features/account/client";

defineProps<{ info: AccountOverview }>();
const { t } = useSiteLocale();
</script>

<template>
  <!-- The identity card stays above the sections so every tab opens on the same account.
       身份卡片留在栏目之上，使每个栏目都从同一账号展开。 -->
  <UiCard as="section" surface="auto" class="account-identity" data-testid="account-identity">
    <AccountAvatar :name="info.profile.display_name" :style-key="info.profile.avatar_style" />
    <div class="account-identity__body">
      <h2 class="account-identity__name">{{ info.profile.display_name }}</h2>
      <p class="account-identity__handle">{{ info.account.login_name }}</p>
      <p class="account-identity__bio">
        {{ info.profile.bio || t("accountCenter.emptyBio") }}
      </p>
      <ul class="account-identity__badges">
        <li>
          <UiBadge :variant="info.account.status === 'active' ? 'success' : 'warning'">
            {{ t(`accountCenter.${info.account.status}`) }}
          </UiBadge>
        </li>
        <li v-if="info.membership">
          <UiBadge :variant="info.membership.status === 'active' ? 'success' : 'warning'">
            {{ t(`accountCenter.${info.membership.status}`) }}
          </UiBadge>
        </li>
      </ul>
    </div>
  </UiCard>
</template>
