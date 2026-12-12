<script setup lang="ts">
import { UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import InvitationForm from "~/components/admin/InvitationForm.vue";
import InvitationReview from "~/components/admin/InvitationReview.vue";
import { useAuditDisplay } from "~/features/admin/audit-display";
import { useAdmin } from "~/features/admin/context";
import { InvitationChange, type InvitationResult } from "~/features/admin/invitation-change";
import type { InvitationIntent } from "~/features/admin/invitation-intent";
import type { Invitation } from "~/features/admin/invitation-records";
import type { StepUpMethod } from "~/features/admin/member-step-up";

const props = defineProps<{ row?: Invitation }>();
const emit = defineEmits<{ finish: [result?: InvitationResult, requestId?: string] }>();
const admin = useAdmin();
const { currentRoute } = useRouter();
const { t, time } = useAuditDisplay();
const actor = admin.actor.value;
const route = currentRoute.value;
const id = props.row?.id;
const attempt = shallowRef<InvitationChange>();
const busy = ref(false);
const secret = shallowRef<{ link: string; expires: string }>();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
const feedback = ref<"copyFailed" | "copied" | "copying">();
let disposed = false;
function current() {
  return (
    !disposed &&
    admin.live.value &&
    admin.actor.value === actor &&
    currentRoute.value === route &&
    admin.can("invitation.read") &&
    (id
      ? props.row?.id === id && props.row.status === "active" && admin.can("invitation.revoke")
      : !props.row && admin.can("invitation.create"))
  );
}
function dispose() {
  disposed = true;
  secret.value = undefined;
  attempt.value?.cancel();
  attempt.value = undefined;
}
watch(
  current,
  (ok) => {
    if (!ok) dispose();
  },
  { flush: "sync" },
);
onBeforeRouteLeave(dispose);
onMounted(() => window.addEventListener("pagehide", dispose));
onBeforeUnmount(() => {
  window.removeEventListener("pagehide", dispose);
  dispose();
});
function review(intent: InvitationIntent) {
  if (!current() || attempt.value || intent.actor !== actor) return;
  if (intent.kind === "revoke" ? id !== intent.target.invitation_id : !!id) return;
  attempt.value = new InvitationChange(intent, admin.request, current);
}
function cancel() {
  attempt.value?.cancel();
  if (!busy.value) emit("finish");
}
async function submit(method: StepUpMethod) {
  const op = attempt.value;
  if (!op || busy.value || !current()) return;
  busy.value = true;
  const result = await op.submit(method);
  if (!current() || op !== attempt.value) return;
  busy.value = false;
  attempt.value = undefined;
  if (typeof result === "string") {
    const requestId =
      op.intent.kind === "create" && (result === "uncertain" || result === "conflict")
        ? op.intent.target.request_id
        : undefined;
    emit("finish", result, requestId);
    return;
  }
  if (result.invitation.status === "expired") {
    emit("finish", "expired");
    return;
  }
  // Keep the fragment out of navigation, emitted events, forms and the server-rendered payload.
  // 链接片段只在当前界面显示，不进入导航、组件事件、表单或服务端渲染数据。
  secret.value = {
    link: `${window.location.origin}/#invite=${result.token}`,
    expires: result.invitation.expires_at,
  };
  await nextTick();
  heading.value?.focus();
}
async function copy() {
  if (!current() || !secret.value || feedback.value === "copying") return;
  feedback.value = "copying";
  try {
    await navigator.clipboard.writeText(secret.value.link);
    if (current() && secret.value) feedback.value = "copied";
  } catch {
    if (current() && secret.value) feedback.value = "copyFailed";
  }
}
function dismiss() {
  secret.value = undefined;
  emit("finish", "saved");
}
</script>

<template>
  <UiCard as="section" class="admin-panel admin-stack">
    <template v-if="secret">
      <h2 ref="heading" tabindex="-1">{{ t("adminInvitations.saved") }}</h2>
      <UiNotice variant="warning">{{ t("adminInvitations.oneTime") }}</UiNotice>
      <p>{{ t("adminInvitations.delivery", { time: time(secret.expires) }) }}</p>
      <code data-testid="invitation-secret" class="invitation-link" dir="ltr" translate="no">{{
        secret.link
      }}</code>
      <div class="admin-actions">
        <UiButton
          type="button"
          data-testid="invitation-copy"
          :disabled="feedback === 'copying'"
          @click="copy"
          >{{
            t("adminInvitations.copy")
          }}</UiButton
        >
        <UiButton
          type="button"
          variant="secondary"
          data-testid="invitation-dismiss"
          @click="dismiss"
          >{{
            t("adminInvitations.dismiss")
          }}</UiButton
        >
      </div>
      <p v-if="feedback" role="status" data-testid="invitation-copy-feedback">
        {{ t(`adminInvitations.${feedback}`) }}
      </p>
    </template>
    <InvitationReview
      v-else-if="attempt"
      :intent="attempt.intent"
      :busy="busy"
      @confirm="submit"
      @cancel="cancel"
    />
    <InvitationForm v-else :row="row" @review="review" @cancel="cancel" />
  </UiCard>
</template>

<style scoped>
.invitation-link {
  overflow-wrap: anywhere;
  user-select: all;
}
</style>
