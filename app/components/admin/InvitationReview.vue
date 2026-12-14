<script setup lang="ts">
import { UiButton, UiNotice } from "@neoverse-ui/vue";
import { onMounted, useTemplateRef } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import type { InvitationIntent } from "~/features/admin/invitation-intent";
import type { StepUpMethod } from "~/features/admin/member-step-up";

defineProps<{ intent: InvitationIntent; busy: boolean }>();
const emit = defineEmits<{ confirm: [method: StepUpMethod]; cancel: [] }>();
const { t } = useSiteLocale();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
onMounted(() => heading.value?.focus());
</script>

<template>
  <h2 ref="heading" tabindex="-1">
    {{
      t(
        intent.kind === "create"
          ? "adminInvitations.confirmCreate"
          : "adminInvitations.confirmRevoke",
      )
    }}
  </h2>
  <dl class="admin-facts">
    <div>
      <dt>{{ t("adminMembers.actor") }}</dt>
      <dd>{{ intent.actor }}</dd>
    </div>
    <template v-if="intent.kind === 'create'">
      <div>
        <dt>{{ t("adminInvitations.email") }}</dt>
        <dd>{{ intent.target.email }}</dd>
      </div>
      <div>
        <dt>{{ t("adminInvitations.login") }}</dt>
        <dd>{{ intent.target.login_name }}</dd>
      </div>
      <div>
        <dt>{{ t("adminInvitations.display") }}</dt>
        <dd>{{ intent.target.display_name }}</dd>
      </div>
      <div>
        <dt>{{ t("adminInvitations.ttl") }}</dt>
        <dd>{{ intent.duration }} {{ t(`adminInvitations.unit.${intent.unit}`) }}</dd>
      </div>
    </template>
    <template v-else>
      <div>
        <dt>{{ t("adminInvitations.id") }}</dt>
        <dd>{{ intent.target.invitation_id }}</dd>
      </div>
      <div>
        <dt>{{ t("adminInvitations.recipient") }}</dt>
        <dd>{{ intent.login }} · {{ intent.masked }}</dd>
      </div>
    </template>
    <div>
      <dt>
        {{
          t(intent.kind === "create" ? "adminInvitations.reason" : "adminInvitations.revokeReason")
        }}
      </dt>
      <dd>{{ intent.target.reason }}</dd>
    </div>
  </dl>
  <UiNotice variant="warning">{{
    t(intent.kind === "create" ? "adminInvitations.oneTime" : "adminInvitations.revokeRisk")
  }}</UiNotice>
  <p>{{ t("adminMembers.methodHint") }}</p>
  <p v-if="busy" role="status">{{ t("adminMembers.submitting") }}</p>
  <div class="admin-actions">
    <UiButton
      type="button"
      data-testid="invitation-confirm"
      :disabled="busy"
      @click="emit('confirm', 'passkey')"
      >{{
        t("adminMembers.confirmPasskey")
      }}</UiButton
    >
    <UiButton
      type="button"
      variant="secondary"
      data-testid="invitation-otp"
      :disabled="busy"
      @click="emit('confirm', 'email_otp')"
      >{{
        t("adminMembers.confirmOtp")
      }}</UiButton
    >
    <UiButton
      type="button"
      variant="ghost"
      data-testid="invitation-cancel"
      @click="emit('cancel')"
      >{{
        t("adminMembers.cancel")
      }}</UiButton
    >
  </div>
</template>
