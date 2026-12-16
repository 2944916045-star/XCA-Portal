<script setup lang="ts">
import { UiBadge, UiCard, UiTag } from "@neoverse-ui/vue";
import { onMounted, watch } from "vue";
import AccountPermissions from "~/components/account/AccountPermissions.vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import SiteIcon from "~/components/site/SiteIcon.vue";
import { usePasskeyInventory } from "~/composables/usePasskeyInventory";
import type { AccountOverview } from "~/features/account/client";
import type { PermissionController } from "~/features/authorization/controller";

const props = defineProps<{
  info: AccountOverview;
  management?: boolean;
  checkingCapabilities: boolean;
  permissions: PermissionController;
}>();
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
  <!-- Each subject owns one panel, so the overview reads as a board instead of one long list.
       每个主题各占一块面板，概览因此读作看板而不是一长串条目。 -->
  <div class="account-overview" data-testid="account-overview">
    <UiCard as="section" surface="auto" class="account-panel">
      <h2 class="account-panel__title">
        <SiteIcon name="profile" />{{ t("accountCenter.accountSection") }}
      </h2>
      <dl class="account-facts">
        <div>
          <dt>{{ t("accountCenter.accountName") }}</dt>
          <dd>{{ info.profile.login_name }}</dd>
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
      </dl>
    </UiCard>

    <UiCard as="section" surface="auto" class="account-panel">
      <h2 class="account-panel__title">
        <SiteIcon name="organization" />{{ t("accountCenter.organization") }}
      </h2>
      <template v-if="info.membership">
        <dl class="account-facts">
          <div>
            <dt>{{ t("accountCenter.membershipStatus") }}</dt>
            <dd>
              <UiBadge :variant="info.membership.status === 'active' ? 'success' : 'warning'">
                {{ t(`accountCenter.${info.membership.status}`) }}
              </UiBadge>
            </dd>
          </div>
          <div v-if="info.membership.joined_at">
            <dt>{{ t("accountCenter.joined") }}</dt>
            <dd>
              <time :datetime="info.membership.joined_at">{{
                format(info.membership.joined_at)
              }}</time>
            </dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.departments") }}</dt>
            <dd>
              <ul v-if="info.membership.departments.length" class="account-tags">
                <li v-for="department in info.membership.departments" :key="department.slug">
                  <UiTag variant="info" size="sm">
                    {{ locale === "zh-CN" ? department.name_zh : department.name_en }}
                  </UiTag>
                </li>
              </ul>
              <span v-else>{{ t("accountCenter.departmentsNone") }}</span>
            </dd>
          </div>
        </dl>
      </template>
      <p v-else class="account-panel__hint">{{ t("accountCenter.organizationNone") }}</p>
    </UiCard>

    <UiCard as="section" surface="auto" class="account-panel account-panel--wide">
      <h2 class="account-panel__title">
        <SiteIcon name="security" />{{ t("accountCenter.security") }}
      </h2>
      <dl class="account-facts">
        <div>
          <dt>{{ t("accountCenter.passkeyInventory") }}</dt>
          <dd data-testid="account-passkey-status" :data-state="state">
            <AccountReveal
              role="status"
              variant="line"
              :label="t('accountCenter.checkingPasskeys')"
              :loading="
                checkingCapabilities ||
                state === 'loading' ||
                (management === true && state === 'idle')
              "
            >
              <template v-if="state === 'ready' && credentials">
                {{ t("accountCenter.passkeyCount", { count: credentials.length }) }}
              </template>
              <template v-else-if="management === false">
                {{ t("accountCenter.passkeyManagementOff") }}
              </template>
              <template v-else>{{ t("accountCenter.passkeysUnavailable") }}</template>
            </AccountReveal>
          </dd>
        </div>
        <AccountPermissions :controller="permissions" />
      </dl>
    </UiCard>
  </div>
</template>
