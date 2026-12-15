<script setup lang="ts">
import { UiCard } from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import InvitationDelivery from "~/components/admin/InvitationDelivery.vue";
import InvitationForm from "~/components/admin/InvitationForm.vue";
import InvitationReview from "~/components/admin/InvitationReview.vue";
import { useAdmin } from "~/features/admin/context";
import {
  InvitationChange,
  type InvitationResult,
  invitationMessage,
} from "~/features/admin/invitation-change";
import { type InvitationIntent, invitationScope } from "~/features/admin/invitation-intent";
import type { Invitation, InvitationCreated } from "~/features/admin/invitation-records";
import type { StepUpMethod } from "~/features/admin/member-step-up";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ row?: Invitation; mode?: "single" | "batch" }>();
const emit = defineEmits<{ finish: [result?: InvitationResult, requestIds?: string[]] }>();
const admin = useAdmin();
const { currentRoute } = useRouter();

const actor = admin.actor.value;
const route = currentRoute.value;
const id = props.row?.id;
const canGrant = admin.can("rbac.assignment.grant");
const attempt = shallowRef<InvitationChange>();
const busy = ref(false);
const deliveries = shallowRef<InvitationCreated[]>();
const failure = ref<{ key: MessageKey; line?: number }>();
let disposed = false;
function current() {
  return (
    !disposed &&
    admin.live.value &&
    admin.actor.value === actor &&
    currentRoute.value === route &&
    admin.can("invitation.read") &&
    (id
      ? props.row?.id === id &&
        props.row.status === "active" &&
        admin.can("invitation.revoke") &&
        (!props.row.roles.length || admin.can("rbac.assignment.grant"))
      : !props.row &&
        admin.can("invitation.create") &&
        canGrant === admin.can("rbac.assignment.grant"))
  );
}
function dispose() {
  disposed = true;
  deliveries.value = undefined;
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
  if (!canGrant && invitationScope(intent) !== "none") return;
  if (intent.kind === "revoke" ? id !== intent.target.invitation_id : !!id) return;
  failure.value = undefined;
  attempt.value = new InvitationChange(intent, admin.request, current);
}
function edit() {
  failure.value = undefined;
  attempt.value?.cancel();
  if (!busy.value) attempt.value = undefined;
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
  if (typeof result !== "string") {
    const items = Array.isArray(result) ? result : [result];
    if (items.every((item) => item.invitation.status === "expired")) emit("finish", "expired");
    else deliveries.value = items;
    return;
  }
  const { intent } = op;
  if (intent.kind !== "revoke") {
    if (result === "uncertain" || (result === "conflict" && !op.conflictLine)) {
      const ids =
        intent.kind === "batch"
          ? intent.target.recipients.map((row) => row.request_id)
          : [intent.target.request_id];
      emit("finish", result, ids);
      return;
    }
    if (result !== "denied" && result !== "sessionChanged" && result !== "signIn") {
      failure.value = op.conflictLine
        ? { key: "adminInvitations.batchConflict", line: op.conflictLine }
        : { key: invitationMessage(result, intent.kind) };
      return;
    }
  }
  emit("finish", result);
}
function dismiss() {
  deliveries.value = undefined;
  emit("finish", "saved");
}
</script>

<template>
  <UiCard as="section" class="admin-panel admin-stack">
    <InvitationDelivery
      v-if="deliveries"
      :items="deliveries"
      :current="current"
      @dismiss="dismiss"
    />
    <template v-else>
      <InvitationForm
        v-show="!attempt"
        :row="row"
        :mode="mode"
        :reviewing="!!attempt"
        :failure="failure"
        @review="review"
        @cancel="cancel"
        @edit="edit"
      />
      <InvitationReview
        v-if="attempt"
        :intent="attempt.intent"
        :busy="busy"
        @confirm="submit"
        @edit="edit"
        @cancel="cancel"
      />
    </template>
  </UiCard>
</template>
