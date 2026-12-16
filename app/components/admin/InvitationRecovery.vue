<script setup lang="ts">
import { UiButton, UiCard } from "@neoverse-ui/vue";
import { computed } from "vue";
import InvitationReadState from "~/components/admin/InvitationReadState.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { describePreset } from "~/features/admin/invitation-preset";
import { invitationsPath, recoveredInvitation } from "~/features/admin/invitation-records";
import { useAdminQuery } from "~/features/admin/query";

const props = defineProps<{ requestIds: string[] }>();
const emit = defineEmits<{ dismiss: [] }>();
const admin = useAdmin();
const { t } = useSiteLocale();
const { data, state, refresh } = useAdminQuery(
  () =>
    admin.can("invitation.read")
      ? `${invitationsPath}?${props.requestIds.length === 1 ? "request_id" : "request_ids"}=${encodeURIComponent(props.requestIds.join(","))}`
      : undefined,
  (raw) => recoveredInvitation(raw, admin.actor.value, props.requestIds.length),
);
const active = computed(() => data.value?.invitations.some((row) => row.status === "active"));
</script>

<template>
  <UiCard
    as="section"
    class="admin-panel admin-stack"
    data-testid="invitation-recovery"
    aria-live="polite"
  >
    <h3>{{ t("adminInvitations.recovery") }}</h3>
    <InvitationReadState :state="state" variant="line" @refresh="refresh">
      <template v-if="data?.invitations.length">
        <p v-for="row in data.invitations" :key="row.id" class="invitation-match">
          <NuxtLink :to="{ path: '/admin/invitations', query: { id: row.id } }" no-prefetch
            >{{ row.login_name }} · {{ row.masked_email }}</NuxtLink
          >
          · {{ t(`adminInvitations.status.${row.status}`) }}
          · {{ describePreset(t, row) }}
        </p>
        <p>
          {{ t(active ? "adminInvitations.recovered" : "adminInvitations.inactive") }}
        </p>
      </template>
      <p v-else-if="data">{{ t("adminInvitations.notConfirmed") }}</p>
    </InvitationReadState>
    <div class="admin-actions">
      <UiButton v-if="data" type="button" variant="secondary" @click="refresh()">{{
        t("adminMembers.retryRead")
      }}</UiButton>
      <UiButton type="button" variant="ghost" @click="emit('dismiss')">{{
        t("adminInvitations.close")
      }}</UiButton>
    </div>
  </UiCard>
</template>

<style scoped>
.invitation-match {
  overflow-wrap: anywhere;
}
</style>
