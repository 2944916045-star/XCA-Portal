<script setup lang="ts">
import { UiButton, UiCard, UiTable } from "@neoverse-ui/vue";
import InvitationFilters from "~/components/admin/InvitationFilters.vue";
import InvitationReadState from "~/components/admin/InvitationReadState.vue";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { useAdmin } from "~/features/admin/context";
import type { InvitationSelection } from "~/features/admin/invitation-filters";
import { invitationPage, invitationsPath } from "~/features/admin/invitation-records";
import { useAdminQuery } from "~/features/admin/query";

const selection = defineModel<InvitationSelection>("selection", { required: true });
const admin = useAdmin();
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
  <InvitationFilters :applied="selection.filters" @apply="apply" />
  <UiCard as="section" class="admin-panel admin-stack" :aria-busy="state === 'loading'">
    <div class="admin-actions">
      <h2>{{ t("adminInvitations.results") }}</h2>
      <UiButton
        v-if="data"
        type="button"
        variant="ghost"
        data-testid="invitation-refresh"
        @click="refresh()"
        >{{
          t("adminMembers.retryRead")
        }}</UiButton
      >
    </div>
    <InvitationReadState :state="state" @refresh="refresh" />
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
              <div>{{ row.masked_email }}</div>
            </td>
            <td :data-label="t('adminInvitations.status')">
              {{ t(`adminInvitations.status.${row.status}`) }}
            </td>
            <td :data-label="t('adminInvitations.creator')">
              {{ row.creator_id ?? row.operator ?? unknown() }}
            </td>
            <td :data-label="t('adminInvitations.createdAt')">{{ time(row.created_at) }}</td>
            <td :data-label="t('adminInvitations.expiresAt')">{{ time(row.expires_at) }}</td>
          </tr>
        </tbody>
      </UiTable>
      <p v-else role="status">{{ t("adminInvitations.empty") }}</p>
    </template>
    <nav class="admin-actions" :aria-label="t('adminInvitations.pagination')">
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
