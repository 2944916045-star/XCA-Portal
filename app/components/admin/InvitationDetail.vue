<script setup lang="ts">
import { UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { computed, nextTick, ref, useTemplateRef, watch } from "vue";
import InvitationEditor from "~/components/admin/InvitationEditor.vue";
import InvitationReadState from "~/components/admin/InvitationReadState.vue";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { useAdmin } from "~/features/admin/context";
import { type InvitationResult, invitationMessage } from "~/features/admin/invitation-change";
import { describePreset } from "~/features/admin/invitation-preset";
import { invitationDetail, invitationsPath } from "~/features/admin/invitation-records";
import { useAdminQuery } from "~/features/admin/query";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ id: string }>();
const admin = useAdmin();
const { t, unknown, time } = useAuditDisplay();
const {
  data: row,
  state,
  refresh,
} = useAdminQuery(
  () => (admin.can("invitation.read") ? `${invitationsPath}/${props.id}` : undefined),
  (raw) => invitationDetail(raw, props.id),
);
const heading = useTemplateRef<HTMLHeadingElement>("heading");
const editing = ref(false);
const notice = ref<MessageKey>();
const canRevoke = computed(
  () =>
    row.value?.status === "active" &&
    admin.can("invitation.revoke") &&
    (!row.value.roles.length || admin.can("rbac.assignment.grant")),
);
watch(
  [() => props.id, admin.actor],
  () => {
    notice.value = undefined;
    editing.value = false;
  },
  { flush: "sync" },
);
watch(
  canRevoke,
  () => {
    editing.value = false;
  },
  { flush: "sync" },
);
function finish(result?: InvitationResult) {
  editing.value = false;
  void nextTick(() => heading.value?.focus());
  if (!result) return;
  notice.value = invitationMessage(result, "revoke");
  if (result === "denied" || result === "signIn") admin.changed();
  if (
    result === "saved" ||
    result === "conflict" ||
    result === "uncertain" ||
    result === "notFound"
  )
    void refresh();
}
</script>

<template>
  <InvitationEditor v-if="editing && row && canRevoke" :row="row" @finish="finish" />
  <UiCard v-else as="section" class="admin-panel admin-stack" data-testid="invitation-summary">
    <h2 ref="heading" tabindex="-1">{{ t("adminInvitations.detail") }}</h2>
    <UiNotice v-if="notice" role="status">{{ t(notice) }}</UiNotice>
    <InvitationReadState :state="state" variant="details" @refresh="refresh">
      <template v-if="row">
        <dl class="admin-facts">
          <div>
            <dt>{{ t("adminInvitations.id") }}</dt>
            <dd>{{ row.id }}</dd>
          </div>
          <div>
            <dt>{{ t("adminMembers.login") }}</dt>
            <dd>{{ row.login_name }}</dd>
          </div>
          <div>
            <dt>{{ t("adminInvitations.email") }}</dt>
            <dd>{{ row.masked_email }}</dd>
          </div>
          <div>
            <dt>{{ t("adminInvitations.preset") }}</dt>
            <dd data-testid="invitation-detail-preset">{{ describePreset(t, row) }}</dd>
          </div>
          <div>
            <dt>{{ t("adminInvitations.status") }}</dt>
            <dd data-testid="invitation-current-status">
              {{ t(`adminInvitations.status.${row.status}`) }}
            </dd>
          </div>
          <div>
            <dt>{{ t("adminInvitations.createdAt") }}</dt>
            <dd>{{ time(row.created_at) }}</dd>
          </div>
          <div>
            <dt>{{ t("adminInvitations.expiresAt") }}</dt>
            <dd>{{ time(row.expires_at) }}</dd>
          </div>
          <div>
            <dt>{{ t(row.operator ? "adminAudit.operator" : "adminInvitations.creator") }}</dt>
            <dd>{{ row.creator_id ?? row.operator ?? unknown() }}</dd>
          </div>
          <div>
            <dt>{{ t("adminInvitations.reason") }}</dt>
            <dd>{{ row.reason ?? unknown() }}</dd>
          </div>
          <div v-if="row.used_at">
            <dt>{{ t("adminInvitations.usedAt") }}</dt>
            <dd>{{ time(row.used_at) }}</dd>
          </div>
          <div v-if="row.revoked_at">
            <dt>{{ t("adminInvitations.revokedAt") }}</dt>
            <dd>{{ time(row.revoked_at) }}</dd>
          </div>
          <div v-if="row.status === 'used'">
            <dt>{{ t("adminMembers.id") }}</dt>
            <dd>
              <NuxtLink
                v-if="row.user_id && admin.can('membership.read')"
                :to="`/admin/members/${row.user_id}`"
                no-prefetch
                >{{
                  row.user_id
                }}</NuxtLink
              >
              <template v-else>{{ row.user_id ?? unknown() }}</template>
            </dd>
          </div>
        </dl>
        <p v-if="row.status !== 'active'">{{ t(`adminInvitations.note.${row.status}`) }}</p>
        <div class="admin-actions">
          <UiButton
            v-if="canRevoke"
            type="button"
            data-testid="invitation-revoke"
            @click="editing = true"
            >{{
              t("adminInvitations.revoke")
            }}</UiButton
          >
          <UiButton type="button" variant="secondary" @click="refresh()">{{
            t("adminMembers.retryRead")
          }}</UiButton>
          <NuxtLink
            v-if="admin.can('audit.membership.read')"
            :to="{ path: '/admin/audit', query: { invitation_id: row.id } }"
            data-testid="invitation-history"
            no-prefetch
            >{{
              t("adminInvitations.history")
            }}</NuxtLink
          >
        </div>
      </template>
    </InvitationReadState>
  </UiCard>
</template>
