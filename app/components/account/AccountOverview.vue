<script setup lang="ts">
import { UiBadge, UiButton, UiCard } from "@neoverse-ui/vue";
import { onMounted, watch } from "vue";
import AccountAvatar from "~/components/account/AccountAvatar.vue";
import AccountPermissions from "~/components/account/AccountPermissions.vue";
import { usePasskeyInventory } from "~/composables/usePasskeyInventory";
import type { AccountOverview } from "~/features/account/client";

const props = defineProps<{ info: AccountOverview; management?: boolean }>();
const emit = defineEmits<{ open: [section: "profile" | "organization" | "security"] }>();
const inventory = usePasskeyInventory(
  () => props.info.account.id,
  () => props.management === true,
);
const { credentials, state } = inventory;
onMounted(() => {
  watch(
    () => [props.info.account.id, props.management] as const,
    () => {
      inventory.reset();
      if (props.management) void inventory.load();
    },
    { immediate: true },
  );
});
const { locale, t } = useSiteLocale();
function format(value: string) {
  return new Intl.DateTimeFormat(locale.value, { dateStyle: "medium" }).format(new Date(value));
}
</script>

<template>
  <UiCard as="section" surface="auto" class="account-content" data-testid="account-overview">
    <div class="account-content__lead">
      <AccountAvatar :name="info.profile.display_name" :style-key="info.profile.avatar_style" />
      <h2 class="account-content__break">{{ info.profile.display_name }}</h2>
    </div>
    <dl class="account-content__facts">
      <div>
        <dt>{{ t("accountCenter.accountName") }}</dt>
        <dd>{{ info.account.login_name }}</dd>
      </div>
      <div>
        <dt>{{ t("accountCenter.accountStatus") }}</dt>
        <dd>
          <UiBadge :variant="info.account.status === 'active' ? 'success' : 'warning'">
            {{ t(`accountCenter.${info.account.status}`) }}
          </UiBadge>
        </dd>
      </div>
      <div>
        <dt>{{ t("accountCenter.authenticationMethod") }}</dt>
        <dd>{{ t(`accountCenter.${info.account.authentication_method}`) }}</dd>
      </div>
      <div>
        <dt>{{ t("accountCenter.created") }}</dt>
        <dd>
          <time :datetime="info.account.created_at">{{ format(info.account.created_at) }}</time>
        </dd>
      </div>
      <div>
        <dt>{{ t("accountCenter.membershipStatus") }}</dt>
        <dd v-if="info.membership">
          <UiBadge :variant="info.membership.status === 'active' ? 'success' : 'warning'">
            {{ t(`accountCenter.${info.membership.status}`) }}
          </UiBadge>
        </dd>
        <dd v-else>{{ t("accountCenter.organizationNone") }}</dd>
      </div>
      <div>
        <dt>{{ t("accountCenter.departments") }}</dt>
        <dd v-if="info.membership?.departments.length">
          <ul class="account-content__departments">
            <li v-for="department in info.membership.departments" :key="department.slug">
              {{ locale === "zh-CN" ? department.name_zh : department.name_en }}
            </li>
          </ul>
        </dd>
        <dd v-else>{{ t("accountCenter.departmentsNone") }}</dd>
      </div>
      <AccountPermissions :account-id="info.account.id" />
      <div>
        <dt>{{ t("accountCenter.passkeyInventory") }}</dt>
        <dd role="status" data-testid="account-passkey-status" :data-state="state">
          <template v-if="state === 'ready' && credentials">
            {{ t("accountCenter.passkeyCount", { count: credentials.length }) }}
          </template>
          <template v-else-if="state === 'loading'">{{
            t("accountCenter.checkingPasskeys")
          }}</template>
          <template v-else>{{ t("accountCenter.passkeysUnavailable") }}</template>
        </dd>
      </div>
    </dl>
    <div class="account-content__actions">
      <UiButton
        variant="secondary"
        data-testid="account-open-profile"
        @click="emit('open', 'profile')"
      >
        {{ t("accountCenter.profile") }}
      </UiButton>
      <UiButton
        variant="ghost"
        data-testid="account-open-organization"
        @click="emit('open', 'organization')"
      >
        {{ t("accountCenter.organization") }}
      </UiButton>
      <UiButton
        variant="ghost"
        data-testid="account-open-security"
        @click="emit('open', 'security')"
      >
        {{ t("accountCenter.security") }}
      </UiButton>
    </div>
  </UiCard>
</template>
