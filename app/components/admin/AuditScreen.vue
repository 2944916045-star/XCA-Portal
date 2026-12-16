<script setup lang="ts">
import { UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { computed, shallowRef, watch } from "vue";
import { NuxtLink } from "#components";
import AccountReveal from "~/components/account/AccountReveal.vue";
import AuditDetail from "~/components/admin/AuditDetail.vue";
import AuditEvents from "~/components/admin/AuditEvents.vue";
import AuditFilters from "~/components/admin/AuditFilters.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import {
  type AuditPage,
  auditDomains,
  blankFilters,
  type AuditFilters as Filters,
} from "~/features/admin/audit";
import { useAdmin } from "~/features/admin/context";
import { useAdminQuery } from "~/features/admin/query";
import { isUUID } from "~/utils/uuid";

const admin = useAdmin();
const { t } = useSiteLocale();
const route = useRoute();
const router = useRouter();
const detail = computed(() => route.query.id !== undefined);
const domains = computed(() => auditDomains.filter((d) => admin.can(`audit.${d}.read`)));
const invitation = computed(() => route.query.invitation_id);
const unavailable = computed(
  () =>
    invitation.value !== undefined &&
    (!domains.value.includes("membership") || !isUUID(invitation.value)),
);
function first() {
  const filters = { ...blankFilters };
  if (!unavailable.value && isUUID(invitation.value)) filters.invitation_id = invitation.value;
  return {
    filters,
    query: filters.invitation_id ? `invitation_id=${filters.invitation_id}` : "",
    cursors: [""],
  };
}
const page = shallowRef(first());
watch(
  [admin.actor, () => domains.value.join(",")],
  () => {
    page.value = first();
  },
  { flush: "sync" },
);
watch(
  invitation,
  (id) => {
    if (id !== undefined) page.value = first();
  },
  { flush: "sync" },
);
const { data, state, refresh } = useAdminQuery<AuditPage>(() => {
  if (detail.value || unavailable.value || !domains.value.length) return;
  const params = new URLSearchParams(page.value.query);
  const cursor = page.value.cursors.at(-1);
  if (cursor) params.set("cursor", cursor);
  const query = params.toString();
  return `/api/v1/admin/audit${query ? `?${query}` : ""}`;
});
const events = computed(
  () => data.value?.events.filter((e) => domains.value.includes(e.domain)) ?? [],
);
function apply(filters: Filters, query: string) {
  page.value = { filters, query, cursors: [""] };
  if (invitation.value !== undefined) void router.replace("/admin/audit");
}
function group(id: string) {
  apply(
    { ...blankFilters, correlation_id: id },
    new URLSearchParams({ correlation_id: id }).toString(),
  );
  void router.push("/admin/audit");
}
function next() {
  if (data.value?.next_cursor)
    page.value = { ...page.value, cursors: [...page.value.cursors, data.value.next_cursor] };
}
function previous() {
  if (page.value.cursors.length > 1)
    page.value = { ...page.value, cursors: page.value.cursors.slice(0, -1) };
}
</script>

<template>
  <UiCard v-if="unavailable" class="admin-panel admin-stack">
    <UiNotice variant="warning" role="status">{{ t("adminAudit.detailError") }}</UiNotice>
    <NuxtLink to="/admin/audit" :prefetch="false">{{ t("adminAudit.back") }}</NuxtLink>
  </UiCard>
  <AuditDetail
    v-else-if="detail"
    :id="typeof route.query.id === 'string' ? route.query.id : ''"
    :domains="domains"
    @group="group"
  />
  <div v-else-if="domains.length" class="admin-stack">
    <AuditFilters :domains="domains" :applied="page.filters" @apply="apply" />
    <UiCard as="section" class="admin-panel admin-stack" aria-labelledby="audit-results-title">
      <h2 id="audit-results-title">{{ t("adminAudit.results") }}</h2>
      <AccountReveal
        v-if="state !== 'idle'"
        :loading="state === 'loading'"
        :label="t('adminAudit.loading')"
        variant="table"
      >
        <AuditEvents v-if="data" :events="events" :label="t('adminAudit.results')" />
        <UiNotice
          v-else-if="state === 'denied' || state === 'error'"
          variant="warning"
          role="status"
          >{{
            t(state === "denied" ? "admin.denied" : "adminAudit.error")
          }}</UiNotice
        >
      </AccountReveal>
      <div class="admin-actions">
        <UiButton variant="ghost" :disabled="page.cursors.length === 1" @click="previous">{{
          t("adminAudit.previous")
        }}</UiButton>
        <span role="status">{{ t("adminAudit.page", { page: page.cursors.length }) }}</span>
        <UiButton variant="ghost" :disabled="!data?.next_cursor" @click="next">{{
          t("adminAudit.next")
        }}</UiButton>
        <UiButton v-if="state === 'error'" variant="secondary" @click="refresh()">{{
          t("accountCenter.retry")
        }}</UiButton>
      </div>
    </UiCard>
  </div>
</template>
