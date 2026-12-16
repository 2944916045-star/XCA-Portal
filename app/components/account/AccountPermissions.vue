<script setup lang="ts">
import { UiButton } from "@neoverse-ui/vue";
import { computed } from "vue";
import type { PermissionController } from "~/features/authorization/controller";
import { isRoleBundle, roleBundles, rolePresets } from "~/features/authorization/role-presets";
import AccountReveal from "./AccountReveal.vue";
import ManagementRoleList from "./ManagementRoleList.vue";

const props = defineProps<{ controller: PermissionController }>();
const { t } = useSiteLocale();
const { state } = props.controller;
// Summarize the effective set, not the preset originally used to grant access.
// 按当前生效的角色组合展示，不推断当初采用的授权方式。
const bundle = computed(() => {
  if (state.value.status !== "ready") return;
  const roles = state.value.value.roles;
  return rolePresets.find(
    (key) =>
      isRoleBundle(key) &&
      roleBundles[key].length === roles.length &&
      roleBundles[key].every((role) => roles.some((entry) => entry.role === role)),
  );
});
</script>

<template>
  <div class="account-permissions" data-testid="account-permissions">
    <dt>{{ t("accountPermissions.heading") }}</dt>
    <dd>
      <AccountReveal
        role="status"
        :loading="state.status === 'loading'"
        :label="t('accountPermissions.loading')"
        :data-state="state.status"
        variant="line"
      >
        <template v-if="state.status === 'ready'">
          <template v-if="state.value.roles.length">
            <div v-if="bundle" class="role-summary">
              <strong>{{ t(`accountPermissions.${bundle}`) }}</strong>
              <span>{{
                t("accountPermissions.included", { count: state.value.roles.length })
              }}</span>
            </div>
            <ManagementRoleList :roles="state.value.roles" />
          </template>
          <template v-else>{{ t("accountPermissions.empty") }}</template>
        </template>
        <template v-else-if="state.status === 'denied' || state.status === 'unauthenticated'">{{
          t("accountPermissions.denied")
        }}</template>
        <template v-else-if="state.status === 'unavailable'">{{
          t("accountPermissions.unavailable")
        }}</template>
      </AccountReveal>
      <UiButton
        v-if="state.status === 'unavailable' || state.status === 'unauthenticated'"
        variant="ghost"
        @click="controller.refresh()"
      >
        {{ t("accountCenter.retry") }}
      </UiButton>
    </dd>
  </div>
</template>

<style scoped>
.account-facts > .account-permissions {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
}
.role-summary {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: var(--neoverse-space-1) var(--neoverse-space-3);
  margin-block-end: var(--neoverse-space-4);
}
.role-summary strong {
  font-size: var(--neoverse-font-size-lg);
}
.role-summary span {
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-sm);
}
</style>
