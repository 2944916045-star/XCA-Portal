<script setup lang="ts">
import { UiBadge, UiButton, UiCard, UiEmptyState, UiTable } from "@neoverse-ui/vue";
import InvitationFilters from "~/components/admin/InvitationFilters.vue";
import InvitationReadState from "~/components/admin/InvitationReadState.vue";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { useAdmin } from "~/features/admin/context";
import type { InvitationSelection } from "~/features/admin/invitation-filters";
import { describePreset } from "~/features/admin/invitation-preset";
import { invitationPage, invitationsPath } from "~/features/admin/invitation-records";
import { useAdminQuery } from "~/features/admin/query";

const selection = defineModel<InvitationSelection>("selection", { required: true });
const admin = useAdmin();
const tones = { active: "info", used: "success", expired: "neutral", revoked: "warning" } as const;
const { t, time, unknown } = useAuditDisplay();
const { data, state, refresh } = useAdminQuery(() => {
  if (!admin.can("invitation.read")) return;
  const { params, cursors } = selection.value;
  const cursor = cursors.at(-1);
  return `${invitationsPath}?${params}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`;
}, invitationPage);
function apply(next: InvitationSelection) {
  if (next.params === selection.value.params && !selection.value.cursors.length) void refresh();
  selection.value = next;
}
function page(next: boolean) {
  const { cursors } = selection.value;
  const cursor = data.value?.next_cursor;
  if (next && cursor && !cursors.includes(cursor))
    selection.value = { ...selection.value, cursors: [...cursors, cursor] };
  if (!next && cursors.length)
    selection.value = { ...selection.value, cursors: cursors.slice(0, -1) };
}
</script>

<template>
  <UiCard as="section" class="admin-panel admin-stack">
    <InvitationFilters :applied="selection.filters" @apply="apply" />
    <div class="admin-actions invitation-records">
      <h2>{{ t("adminInvitations.results") }}</h2>
      <UiBadge v-if="data" variant="neutral" size="sm">{{
        t("adminInvitations.pageCount", { count: data.invitations.length })
      }}</UiBadge>
      <UiButton
        v-if="data"
        type="button"
        variant="ghost"
        data-testid="invitation-refresh"
        @click="refresh()"
        >{{
          t("adminInvitations.refresh")
        }}</UiButton
      >
    </div>
    <InvitationReadState :state="state" variant="table" @refresh="refresh">
      <template v-if="data">
        <UiTable
          v-if="data.invitations.length"
          class="admin-table"
          :aria-label="t('adminInvitations.results')"
        >
          <thead>
            <tr>
              <th scope="col">{{ t("adminInvitations.recipient") }}</th>
              <th scope="col">{{ t("adminInvitations.status") }}</th>
              <th scope="col">{{ t("adminInvitations.creator") }}</th>
              <th scope="col">{{ t("adminInvitations.createdAt") }}</th>
              <th scope="col">{{ t("adminInvitations.expiresAt") }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in data.invitations" :key="row.id" data-testid="invitation-row">
              <td :data-label="t('adminInvitations.recipient')">
                <NuxtLink
                  :to="{ path: '/admin/invitations', query: { id: row.id } }"
                  no-prefetch
                  data-testid="invitation-detail"
                  >{{
                    row.login_name
                  }}</NuxtLink
                >
                <div class="invitation-secondary">{{ row.masked_email }}</div>
                <div class="invitation-secondary">{{ describePreset(t, row) }}</div>
              </td>
              <td :data-label="t('adminInvitations.status')">
                <UiBadge :variant="tones[row.status]" size="sm">{{
                  t(`adminInvitations.status.${row.status}`)
                }}</UiBadge>
              </td>
              <td :data-label="t('adminInvitations.creator')" class="invitation-secondary">
                <span v-if="row.creator_id" :title="row.creator_id">{{
                  row.creator_id === admin.actor.value
                    ? t("adminInvitations.me")
                    : `${row.creator_id.slice(0, 8)}…${row.creator_id.slice(-4)}`
                }}</span>
                <template v-else>{{ row.operator ?? unknown() }}</template>
              </td>
              <td :data-label="t('adminInvitations.createdAt')">{{ time(row.created_at) }}</td>
              <td :data-label="t('adminInvitations.expiresAt')">{{ time(row.expires_at) }}</td>
            </tr>
          </tbody>
        </UiTable>
        <UiEmptyState v-else role="status" variant="compact" :title="t('adminInvitations.empty')" />
      </template>
    </InvitationReadState>
    <nav
      v-if="selection.cursors.length || data?.next_cursor"
      class="admin-actions invitation-pagination"
      :aria-label="t('adminInvitations.pagination')"
    >
      <UiButton variant="secondary" :disabled="!selection.cursors.length" @click="page(false)">{{
        t("adminMembers.previous")
      }}</UiButton>
      <span role="status">{{
        t("adminMembers.page", { page: selection.cursors.length + 1 })
      }}</span>
      <UiButton variant="secondary" :disabled="!data?.next_cursor" @click="page(true)">{{
        t("adminMembers.next")
      }}</UiButton>
    </nav>
  </UiCard>
</template>

<style scoped>
.invitation-records h2 {
  margin-inline-end: auto;
}
.invitation-records {
  padding-block-start: var(--neoverse-space-4);
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-table-grid-line);
}
.invitation-secondary {
  font-size: var(--neoverse-font-size-sm);
  color: var(--neoverse-color-text-secondary);
}
.invitation-pagination {
  justify-content: center;
}
</style>
