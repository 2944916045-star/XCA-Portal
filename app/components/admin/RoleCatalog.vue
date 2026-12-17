<script setup lang="ts">
import { UiCard } from "@neoverse-ui/vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import ManagementRoleList from "~/components/account/ManagementRoleList.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { useAdminQuery } from "~/features/admin/query";
import { parseRoleCatalog } from "~/features/admin/role-records";
import { roleBundles } from "~/features/authorization/role-presets";
import RoleReadControls from "./RoleReadControls.vue";

const { t } = useSiteLocale();
const admin = useAdmin();
const { data, state, refresh } = useAdminQuery(
  () => (admin.can("rbac.catalog.read") ? "/api/v1/rbac/roles" : undefined),
  parseRoleCatalog,
);
</script>

<template>
  <UiCard
    as="section"
    aria-labelledby="roles-catalog"
    class="admin-panel admin-stack role-catalog"
    surface="auto"
  >
    <header class="admin-actions">
      <h2 id="roles-catalog">{{ t("adminRoles.catalog") }}</h2>
      <RoleReadControls :state="state" @refresh="refresh" />
    </header>
    <AccountReveal
      v-if="state !== 'idle'"
      :loading="state === 'loading'"
      :label="t('adminRoles.loading')"
      variant="cards"
    >
      <template v-if="data">
        <ManagementRoleList :roles="data.roles" />
        <section class="role-bundles" aria-labelledby="role-groups">
          <h3 id="role-groups">{{ t("adminRoles.bundles") }}</h3>
          <dl>
            <div v-for="(roles, bundle) in roleBundles" :key="bundle">
              <dt>{{ t(`accountPermissions.${bundle}`) }}</dt>
              <dd>{{ roles.map((role) => t(`accountPermissions.${role}`)).join(" + ") }}</dd>
            </div>
          </dl>
          <p>{{ t("adminRoles.bundleHint") }}</p>
        </section>
      </template>
      <p v-else role="status">
        {{ t(state === "denied" ? "accountPermissions.denied" : "adminRoles.readError") }}
      </p>
    </AccountReveal>
  </UiCard>
</template>

<style scoped>
.role-catalog > header {
  justify-content: space-between;
}
.role-bundles {
  display: grid;
  gap: var(--neoverse-space-3);
  padding-block-start: var(--neoverse-space-4);
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-color-border-subtle);
}
.role-bundles dl {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 23rem), 1fr));
  gap: var(--neoverse-space-3) var(--neoverse-space-6);
  margin: 0;
}
.role-bundles dt {
  font-weight: var(--neoverse-font-weight-semibold);
}
.role-bundles dd {
  margin: var(--neoverse-space-1) 0 0;
  overflow-wrap: anywhere;
}
.role-bundles dd,
.role-bundles p {
  text-wrap: balance;
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-sm);
  line-height: var(--neoverse-line-height-relaxed);
}
</style>
