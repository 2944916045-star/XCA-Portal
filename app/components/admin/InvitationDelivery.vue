<script setup lang="ts">
import { UiBadge, UiButton, UiNotice } from "@neoverse-ui/vue";
import { onMounted, ref, useTemplateRef } from "vue";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { describePreset } from "~/features/admin/invitation-preset";
import type { InvitationCreated } from "~/features/admin/invitation-records";

const props = defineProps<{ items: InvitationCreated[]; current: () => boolean }>();
const emit = defineEmits<{ dismiss: [] }>();
const { t, time } = useAuditDisplay();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
onMounted(() => heading.value?.focus());
const feedback = ref<{ id: string; state: "copyFailed" | "copied" | "copying" }>();
const copied = ref(new Set<string>());

// Keep fragments inside the current client view and never emit them as events or navigation.
// 链接片段仅在当前客户端界面使用，不进入组件事件或导航。
const rows = props.items.map(({ invitation, token }) => ({
  ...invitation,
  link: invitation.status === "active" ? `${window.location.origin}/#invite=${token}` : undefined,
}));
const active = rows.filter((row) => row.link);
async function copy(id: string) {
  if (!props.current() || feedback.value?.state === "copying") return;
  const selected = id === "all" ? active : active.filter((row) => row.id === id);
  if (!selected.length) return;
  const content = selected
    .map((row) => (id === "all" ? `${row.login_name}\t${row.link}` : row.link))
    .join("\n");
  feedback.value = { id, state: "copying" };
  try {
    await navigator.clipboard.writeText(content);
    if (!props.current()) return;
    for (const row of selected) copied.value.add(row.id);
    feedback.value = { id, state: "copied" };
  } catch {
    if (props.current()) feedback.value = { id, state: "copyFailed" };
  }
}
</script>

<template>
  <h2 ref="heading" tabindex="-1">
    {{
      rows.length > 1
        ? t("adminInvitations.batchSaved", { count: rows.length })
        : t("adminInvitations.saved")
    }}
  </h2>
  <UiNotice variant="warning">{{ t("adminInvitations.oneTime") }}</UiNotice>
  <template v-if="rows.length > 1">
    <div class="admin-actions">
      <UiButton
        type="button"
        data-testid="invitation-copy-all"
        :disabled="feedback?.state === 'copying'"
        @click="copy('all')"
        >{{
          t("adminInvitations.copyAll")
        }}</UiButton
      >
      <span>{{ t("adminInvitations.copyHint") }}</span>
    </div>
    <p v-if="feedback?.id === 'all'" role="status" data-testid="invitation-copy-feedback">
      {{
        feedback.state === "copied"
          ? t("adminInvitations.allCopied", { count: active.length })
          : t(`adminInvitations.${feedback.state}`)
      }}
    </p>
  </template>
  <p v-else-if="rows[0]">
    {{ t("adminInvitations.delivery", { time: time(rows[0].expires_at) }) }}
  </p>
  <ul class="invitation-deliveries">
    <li v-for="row in rows" :key="row.id" data-testid="invitation-delivery">
      <div class="admin-actions">
        <strong>{{ row.login_name }}</strong>
        <span>{{ row.masked_email }}</span>
        <span>{{ describePreset(t, row) }}</span>
        <UiBadge v-if="!row.link" variant="warning">{{
          t("adminInvitations.status.expired")
        }}</UiBadge>
        <UiBadge v-else-if="copied.has(row.id)" variant="success" size="sm">{{
          t("adminInvitations.copiedLabel")
        }}</UiBadge>
      </div>
      <template v-if="row.link">
        <small v-if="rows.length > 1"
          >{{ t("adminInvitations.expiresAt") }} · {{ time(row.expires_at) }}</small
        >
        <div class="invitation-copy">
          <code data-testid="invitation-secret" dir="ltr" translate="no">{{ row.link }}</code>
          <UiButton
            type="button"
            :variant="rows.length > 1 ? 'secondary' : 'primary'"
            :aria-label="t('adminInvitations.copyFor', { login: row.login_name })"
            data-testid="invitation-copy"
            :disabled="feedback?.state === 'copying'"
            @click="copy(row.id)"
            >{{
              t("adminInvitations.copy")
            }}</UiButton
          >
        </div>
        <p v-if="feedback?.id === row.id" role="status" data-testid="invitation-copy-feedback">
          {{ t(`adminInvitations.${feedback.state}`) }}
        </p>
      </template>
    </li>
  </ul>
  <div class="admin-actions">
    <UiButton
      type="button"
      variant="secondary"
      data-testid="invitation-dismiss"
      @click="emit('dismiss')"
      >{{
        t("adminInvitations.dismiss")
      }}</UiButton
    >
  </div>
</template>

<style scoped>
.invitation-deliveries {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: var(--neoverse-space-4);
  grid-template-columns: minmax(0, 1fr);
  overflow-wrap: anywhere;
}
.invitation-deliveries li {
  display: grid;
  gap: var(--neoverse-space-2);
  grid-template-columns: minmax(0, 1fr);
}
.invitation-deliveries li + li {
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-table-grid-line);
  padding-block-start: var(--neoverse-space-4);
}
.invitation-deliveries :is(span, small) {
  font-size: var(--neoverse-font-size-sm);
  color: var(--neoverse-color-text-secondary);
}
.invitation-copy {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--neoverse-space-3);
}
.invitation-copy code {
  flex: 1 1 23rem;
  user-select: all;
  min-inline-size: 0;
  font-size: var(--neoverse-font-size-sm);
}
</style>
