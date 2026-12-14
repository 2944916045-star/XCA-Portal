<script setup lang="ts">
import { UiBadge, UiCard } from "@neoverse-ui/vue";
import type { AccountOverview } from "~/features/account/client";

defineProps<{ membership: AccountOverview["membership"] }>();
const { locale, t } = useSiteLocale();
function format(value: string) {
  return new Intl.DateTimeFormat(locale.value, { dateStyle: "medium" }).format(new Date(value));
}
</script>

<template>
  <UiCard as="section" surface="auto" class="account-content" data-testid="account-membership">
    <h2>{{ t("accountCenter.organization") }}</h2>
    <p class="account-content__hint">{{ t("accountCenter.organizationHint") }}</p>
    <template v-if="membership">
      <dl class="account-content__facts">
        <div>
          <dt>{{ t("accountCenter.membershipStatus") }}</dt>
          <dd>
            <UiBadge :variant="membership.status === 'active' ? 'success' : 'warning'">{{
              t(`accountCenter.${membership.status}`)
            }}</UiBadge>
          </dd>
        </div>
        <div v-if="membership.joined_at">
          <dt>{{ t("accountCenter.joined") }}</dt>
          <dd><time :datetime="membership.joined_at">{{ format(membership.joined_at) }}</time></dd>
        </div>
      </dl>
      <h3>{{ t("accountCenter.departments") }}</h3>
      <ul v-if="membership.departments.length" class="account-content__departments">
        <li v-for="department in membership.departments" :key="department.slug">
          <UiBadge variant="info">{{
            locale === "zh-CN" ? department.name_zh : department.name_en
          }}</UiBadge>
        </li>
      </ul>
      <p v-else class="account-content__hint">{{ t("accountCenter.departmentsNone") }}</p>
    </template>
    <p v-else>{{ t("accountCenter.organizationNone") }}</p>
  </UiCard>
</template>
