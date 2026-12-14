<script setup lang="ts">
import { UiBadge, UiCard } from "@neoverse-ui/vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { useAdminQuery } from "~/features/admin/query";
import { parseRoleCatalog, permissionLabels } from "~/features/admin/role-records";
import RoleReadControls from "./RoleReadControls.vue";

const { t } = useSiteLocale();
const admin = useAdmin();
const { data, state, refresh } = useAdminQuery(
  () => (admin.can("rbac.catalog.read") ? "/api/v1/rbac/roles" : undefined),
  parseRoleCatalog,
);
</script>

<template>
  <UiCard class="admin-panel" surface="auto">
    <section aria-labelledby="roles-catalog" class="admin-stack">
      <h2 id="roles-catalog">{{ t("adminRoles.catalog") }}</h2>
      <article v-for="entry in data?.roles" :key="entry.role">
        <h3>
          {{ t(`accountPermissions.${entry.role}`) }}
          <UiBadge>{{ t("accountPermissions.global") }}</UiBadge>
        </h3>
        <p>{{ t(`accountPermissions.${entry.role}Description`) }}</p>
        <p>
          {{
            t(
              entry.requires_active_member
                ? "adminRoles.requiresMember"
                : "adminRoles.requiresAccount",
            )
          }} {{ t(entry.web_delegable ? "adminRoles.delegable" : "adminRoles.cliOnly") }}
        </p>
        <ul>
          <li v-for="permission in entry.permissions" :key="permission">
            <code>{{ permission }}</code> · {{ t(permissionLabels[permission]) }}
          </li>
        </ul>
      </article>
      <RoleReadControls :state="state" @refresh="refresh" />
    </section>
  </UiCard>
</template>
