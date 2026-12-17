<script setup lang="ts">
import {
  UiAction,
  UiAvatar,
  UiButton,
  UiCard,
  UiNotice,
  UiProgress,
  UiStatCard,
} from "@neoverse-ui/vue";
import { computed } from "vue";
import { NuxtLink } from "#components";
import AccountReveal from "~/components/account/AccountReveal.vue";
import AuditEvents from "~/components/admin/AuditEvents.vue";
import RoleCatalog from "~/components/admin/RoleCatalog.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { useAdminQuery } from "~/features/admin/query";
import { isUUID } from "~/utils/uuid";
import type { components } from "../../../backend/api/openapi.generated";

const { t } = useSiteLocale();
const { can } = useAdmin();
const { data, state, refresh } = useAdminQuery<components["schemas"]["AdminOverview"]>(() =>
  can("membership.read") || can("rbac.assignment.read") ? "/api/v1/admin/overview" : undefined,
);
const membership = computed(() => (can("membership.read") ? data.value?.membership : undefined));
const rbac = computed(() => (can("rbac.assignment.read") ? data.value?.rbac : undefined));
const statuses = ["active", "pending", "suspended", "left", "none"] as const;
const departments = ["ai", "hardware", "networks", "events"] as const;
const assignmentCounts = ["total", "effective", "revoked"] as const;
// Department memberships may overlap; scale each count to the largest department, not a total.
// 同一人可加入多个部门；条形长度相对人数最多的部门，不表示占总人数的比例。
const largest = computed(() =>
  Math.max(1, ...departments.map((key) => membership.value?.departments[key] ?? 0)),
);
</script>

<template>
  <AccountReveal
    class="admin-stack admin-overview"
    :loading="state === 'loading'"
    :label="t('adminAudit.loading')"
    variant="cards"
  >
    <section v-if="membership" aria-labelledby="membership-overview" class="admin-stack">
      <header class="admin-actions">
        <h2 id="membership-overview">{{ t("adminOverview.membership") }}</h2>
        <UiAction :as="NuxtLink" to="/admin/members" :prefetch="false" variant="secondary">
          {{ t("adminOverview.allMembers") }}
        </UiAction>
        <UiAction
          v-if="can('invitation.read')"
          :as="NuxtLink"
          to="/admin/invitations"
          :prefetch="false"
          variant="secondary"
        >
          {{ t("admin.invitations") }}
        </UiAction>
      </header>
      <section class="overview-stats" :aria-label="t('adminOverview.statuses')">
        <UiStatCard
          v-for="status in statuses"
          :key="status"
          surface="auto"
          :label="t(status === 'none' ? 'adminOverview.none' : `adminMembers.status.${status}`)"
          :value="membership.statuses[status]"
        />
        <UiStatCard
          v-if="can('invitation.read') && membership.active_invitations != null"
          surface="auto"
          :label="t('adminOverview.activeInvitations')"
          :value="membership.active_invitations"
        />
      </section>
      <div class="overview-pair">
        <UiCard as="section" surface="auto" class="admin-panel admin-stack">
          <h3>{{ t("adminOverview.departments") }}</h3>
          <dl class="overview-bars">
            <div v-for="department in departments" :key="department">
              <dt>{{ t(`adminOverview.department.${department}`) }}</dt>
              <dd>
                <UiProgress
                  aria-hidden="true"
                  :value="membership.departments[department]"
                  :max="largest"
                  :show-value="false"
                />
                {{ membership.departments[department] }}
              </dd>
            </div>
          </dl>
        </UiCard>
        <UiCard as="section" surface="auto" class="admin-panel admin-stack">
          <h3>{{ t("adminOverview.pending") }}</h3>
          <ul v-if="membership.pending.length" class="admin-stack overview-pending">
            <li v-for="member in membership.pending" :key="member.user_id">
              <UiAvatar :name="member.display_name" shape="circle" size="sm" />
              <NuxtLink
                v-if="isUUID(member.user_id)"
                :to="`/admin/members/${member.user_id}`"
                :prefetch="false"
                >{{
                  member.display_name
                }}</NuxtLink
              >
              <span v-else>{{ member.display_name }}</span>
              <small>@{{ member.login_name }}</small>
            </li>
          </ul>
          <p v-else>{{ t("adminOverview.noPending") }}</p>
        </UiCard>
      </div>
    </section>
    <section v-if="rbac" aria-labelledby="rbac-overview" class="admin-stack">
      <header class="admin-actions">
        <h2 id="rbac-overview">{{ t("adminOverview.rbac") }}</h2>
        <UiAction :as="NuxtLink" to="/admin/roles" :prefetch="false" variant="secondary">
          {{ t("adminOverview.allRoles") }}
        </UiAction>
      </header>
      <div class="overview-stats">
        <UiStatCard
          v-for="key in assignmentCounts"
          :key="key"
          surface="auto"
          :label="t(`adminOverview.${key}`)"
          :value="rbac[key]"
        />
      </div>
      <RoleCatalog v-if="can('rbac.catalog.read')" />
    </section>
    <UiCard
      v-if="membership && can('audit.membership.read')"
      as="section"
      surface="auto"
      class="admin-panel admin-stack"
    >
      <h2>{{ t("adminOverview.membershipRecent") }}</h2>
      <AuditEvents
        :events="membership.recent.filter((event) => event.domain === 'membership')"
        :label="t('adminOverview.membershipRecent')"
      />
    </UiCard>
    <UiCard
      v-if="rbac && can('audit.rbac.read')"
      as="section"
      surface="auto"
      class="admin-panel admin-stack"
    >
      <h2>{{ t("adminOverview.rbacRecent") }}</h2>
      <AuditEvents
        :events="rbac.recent.filter((event) => event.domain === 'rbac')"
        :label="t('adminOverview.rbacRecent')"
      />
    </UiCard>
    <UiNotice v-if="state === 'denied' || state === 'error'" variant="warning" role="status">{{
      t(state === "denied" ? "admin.denied" : "adminOverview.error")
    }}</UiNotice>
    <div v-if="state === 'error'" class="admin-actions">
      <UiButton variant="secondary" @click="refresh()">{{ t("accountCenter.retry") }}</UiButton>
    </div>
  </AccountReveal>
</template>

<style scoped>
.admin-overview {
  gap: var(--neoverse-space-6);
}
.admin-actions {
  justify-content: space-between;
}
.overview-stats,
.overview-pair {
  display: grid;
  gap: var(--neoverse-space-4);
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 9rem), 1fr));
}
.overview-stats {
  --neoverse-typography-display-md-size: var(--neoverse-font-size-3xl);
  --neoverse-typography-label-lg-size: var(--neoverse-font-size-sm);
}
.overview-pair {
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr));
}
@media (max-width: 31rem) {
  .overview-stats > :last-child:nth-child(odd) {
    grid-column: 1 / -1;
  }
}
.overview-bars {
  display: grid;
  gap: var(--neoverse-space-3);
  grid-template-columns: auto minmax(0, 1fr);
  margin: 0;
  font-variant-numeric: tabular-nums;
}
.overview-bars > div,
.overview-bars dd,
.overview-pending li {
  display: grid;
  align-items: center;
  gap: var(--neoverse-space-3);
  min-inline-size: 0;
  margin: 0;
}
.overview-bars > div {
  grid-column: 1 / -1;
  grid-template-columns: subgrid;
}
.overview-bars dd {
  grid-template-columns: minmax(0, 1fr) minmax(3ch, auto);
}
.overview-pending {
  margin: 0;
  padding: 0;
  list-style: none;
}
.overview-pending li {
  grid-template-columns: auto minmax(0, 1fr) minmax(0, 1fr);
  overflow-wrap: anywhere;
}
.overview-pending small {
  text-align: end;
  color: var(--neoverse-color-text-secondary);
}
</style>
