<script setup lang="ts">
import { UiButton, UiCard } from "@neoverse-ui/vue";
import { computed } from "vue";
import InvitationReadState from "~/components/admin/InvitationReadState.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { invitationsPath, recoveredInvitation } from "~/features/admin/invitation-records";
import { useAdminQuery } from "~/features/admin/query";

const props = defineProps<{ requestId: string }>();
const emit = defineEmits<{ dismiss: [] }>();
const admin = useAdmin();
const { t } = useSiteLocale();
const { data, state, refresh } = useAdminQuery(
  () =>
    admin.can("invitation.read")
      ? `${invitationsPath}?request_id=${encodeURIComponent(props.requestId)}`
      : undefined,
  (raw) => recoveredInvitation(raw, admin.actor.value),
);
const row = computed(() => data.value?.invitations[0]);
</script>

<template>
  <UiCard
    as="section"
    class="admin-panel admin-stack"
    data-testid="invitation-recovery"
    aria-live="polite"
  >
    <h3>{{ t("adminInvitations.recovery") }}</h3>
    <InvitationReadState :state="state" @refresh="refresh" />
    <template v-if="row">
      <p class="invitation-match">
        <NuxtLink :to="{ path: '/admin/invitations', query: { id: row.id } }" no-prefetch
          >{{ row.login_name }} · {{ row.masked_email }}</NuxtLink
        >
        · {{ t(`adminInvitations.status.${row.status}`) }}
      </p>
      <p>
        {{
          t(row.status === "active" ? "adminInvitations.recovered" : "adminInvitations.inactive")
        }}
      </p>
    </template>
    <p v-else-if="data">{{ t("adminInvitations.notConfirmed") }}</p>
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
