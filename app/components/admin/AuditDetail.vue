<script setup lang="ts">
import { UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { computed, onMounted, ref, watch } from "vue";
import { NuxtLink } from "#components";
import AccountReveal from "~/components/account/AccountReveal.vue";
import { type AuditDomain, type AuditEvent, auditDetailLink } from "~/features/admin/audit";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { useAdmin } from "~/features/admin/context";
import { useAdminQuery } from "~/features/admin/query";
import { isUUID } from "~/utils/uuid";

const props = defineProps<{ id: string; domains: readonly AuditDomain[] }>();
const emit = defineEmits<{ group: [id: string] }>();
const { t, time, operation, source, target, status, unknown } = useAuditDisplay();
const { can } = useAdmin();
const title = ref<HTMLHeadingElement>();
const { state, data, refresh } = useAdminQuery<AuditEvent>(() =>
  props.domains.length && isUUID(props.id) ? `/api/v1/admin/audit/${props.id}` : undefined,
);
const event = computed(() => {
  const e = data.value;
  return e && e.id === props.id && props.domains.includes(e.domain) ? e : undefined;
});
const facts = computed(() => {
  const e = event.value;
  if (!e) return [];
  const rows: [string, string][] = [
    [t("adminAudit.event_id"), e.id],
    [t("adminAudit.domain"), t(`adminAudit.domain.${e.domain}`)],
    [t("adminAudit.operation"), operation(e)],
    [t("adminAudit.time"), time(e.occurred_at)],
    [t("adminAudit.source"), source(e.actor_source)],
    [t("adminAudit.actor_id"), e.actor_id ?? unknown()],
    [t("adminAudit.operator"), e.operator ?? unknown()],
    [t("adminAudit.target_type"), target(e)],
    [t("adminAudit.before"), status(e.before_state, e.target_type)],
    [t("adminAudit.after"), status(e.after_state, e.target_type)],
    [t("adminAudit.reason"), e.reason ?? unknown()],
  ];
  if (e.target_type === "invitation")
    rows.push([t("adminAudit.invitation_id"), e.invitation_id ?? unknown()]);
  if (e.target_user_id) rows.push([t("adminAudit.target_user_id"), e.target_user_id]);
  if (e.target_type === "department_assignment")
    rows.push(
      [t("adminAudit.department_assignment_id"), e.department_assignment_id ?? unknown()],
      [t("adminAudit.departmentSlug"), e.department_slug ?? unknown()],
    );
  if (e.target_type === "role_assignment")
    rows.push(
      [t("adminAudit.role_assignment_id"), e.role_assignment_id ?? unknown()],
      [t("adminAudit.roleId"), e.role_id ?? unknown()],
    );
  rows.push([t("adminAudit.correlation_id"), e.correlation_id ?? unknown()]);
  return rows;
});
onMounted(() => title.value?.focus());
watch(
  () => props.id,
  () => title.value?.focus(),
  { flush: "post" },
);
</script>

<template>
  <UiCard
    as="section"
    class="admin-panel admin-stack audit-detail"
    aria-labelledby="audit-detail-title"
  >
    <h2 id="audit-detail-title" ref="title" tabindex="-1">{{ t("adminAudit.detail") }}</h2>
    <NuxtLink to="/admin/audit" :prefetch="false">{{ t("adminAudit.back") }}</NuxtLink>
    <AccountReveal
      :loading="state === 'loading'"
      :label="t('adminAudit.loading')"
      variant="details"
    >
      <template v-if="event">
        <dl class="admin-facts">
          <div v-for="[ label, value ] in facts" :key="label">
            <dt>{{ label }}</dt>
            <dd>{{ value }}</dd>
          </div>
          <div>
            <dt>{{ t("adminAudit.upstream") }}</dt>
            <dd>
              <NuxtLink
                v-if="isUUID(event.upstream_event_id)"
                :to="auditDetailLink(event.upstream_event_id)"
                :prefetch="false"
                >{{
                  event.upstream_event_id
                }}</NuxtLink
              >
              <template v-else>{{ t("adminAudit.noUpstream") }}</template>
            </dd>
          </div>
        </dl>
        <div v-if="isUUID(event.correlation_id)" class="admin-actions">
          <template v-if="event.target_type === 'invitation' && isUUID(event.invitation_id)">
            <NuxtLink
              :to="{ path: '/admin/audit', query: { invitation_id: event.invitation_id } }"
              :prefetch="false"
              >{{
                t("adminAudit.history")
              }}</NuxtLink
            >
            <NuxtLink
              v-if="can('invitation.read')"
              :to="{ path: '/admin/invitations', query: { id: event.invitation_id } }"
              :prefetch="false"
              >{{
                t("adminAudit.viewInvitation")
              }}</NuxtLink
            >
          </template>
          <UiButton variant="secondary" @click="emit('group', event.correlation_id)">{{
            t("adminAudit.group")
          }}</UiButton>
        </div>
      </template>
      <template v-else>
        <UiNotice variant="warning" role="status">{{
          t(state === "denied" ? "admin.denied" : "adminAudit.detailError")
        }}</UiNotice>
        <div v-if="state === 'error'" class="admin-actions">
          <UiButton variant="secondary" @click="refresh()">{{ t("accountCenter.retry") }}</UiButton>
        </div>
      </template>
    </AccountReveal>
  </UiCard>
</template>

<style scoped>
.audit-detail dd {
  margin-inline-start: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.audit-detail .admin-facts > div {
  min-inline-size: 0;
}
</style>
