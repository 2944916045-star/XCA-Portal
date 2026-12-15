<script setup lang="ts">
import { UiButton, UiNotice } from "@neoverse-ui/vue";
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  useTemplateRef,
  watch,
} from "vue";
import InvitationDetail from "~/components/admin/InvitationDetail.vue";
import InvitationDirectory from "~/components/admin/InvitationDirectory.vue";
import InvitationEditor from "~/components/admin/InvitationEditor.vue";
import InvitationRecovery from "~/components/admin/InvitationRecovery.vue";
import SiteIcon from "~/components/site/SiteIcon.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { type InvitationResult, invitationMessage } from "~/features/admin/invitation-change";
import { initialSelection } from "~/features/admin/invitation-filters";
import type { MessageKey } from "~/i18n";
import { isUUID } from "~/utils/uuid";

const admin = useAdmin();
const { t } = useSiteLocale();
const { currentRoute } = useRouter();
const heading = useTemplateRef<HTMLElement>("heading");
const visible = ref(false);
const readable = computed(() => visible.value && admin.live.value && admin.can("invitation.read"));
const id = computed(() => {
  const value = currentRoute.value.query.id;
  if (value === undefined) return;
  return typeof value === "string" ? value.toLowerCase() : "";
});
const selection = shallowRef(initialSelection());
const creating = ref<"single" | "batch">();
const recovery = ref<string[]>();
const notice = ref<MessageKey>();
function clear() {
  creating.value = undefined;
  recovery.value = undefined;
  notice.value = undefined;
}
function hide() {
  visible.value = false;
}
function restore(event: PageTransitionEvent) {
  if (!event.persisted) return;
  void admin.refresh();
  visible.value = true;
}
onMounted(() => {
  visible.value = true;
  window.addEventListener("pagehide", hide);
  window.addEventListener("pageshow", restore);
});
onBeforeUnmount(() => {
  window.removeEventListener("pagehide", hide);
  window.removeEventListener("pageshow", restore);
});
watch(
  [admin.actor, readable],
  () => {
    clear();
    selection.value = initialSelection();
  },
  { flush: "sync" },
);
// Compare values: putting the router's shallow ref in this group forces a reset on same-user reads.
// 按值比较；混入路由的浅引用会让同一账户的会话复核也清空确认页。
watch(
  [
    () => currentRoute.value,
    () => admin.can("invitation.create"),
    () => admin.can("rbac.assignment.grant"),
  ],
  clear,
  { flush: "sync" },
);
function finish(result?: InvitationResult, requestIds?: string[]) {
  clear();
  void nextTick().then(() => heading.value?.focus());
  if (!result) return;
  if (result === "saved" || result === "expired" || requestIds)
    selection.value = initialSelection();
  recovery.value = requestIds;
  notice.value = invitationMessage(result, "create");
  if (result === "denied" || result === "signIn") admin.changed();
}
</script>

<template>
  <section v-if="readable" class="admin-stack" data-testid="admin-invitations">
    <template v-if="id !== undefined">
      <NuxtLink to="/admin/invitations" data-testid="invitation-back" no-prefetch>{{
        t("adminInvitations.back")
      }}</NuxtLink>
      <InvitationDetail v-if="isUUID(id)" :id="id" />
      <UiNotice v-else variant="warning" role="status">{{
        t("adminInvitations.notFound")
      }}</UiNotice>
    </template>
    <InvitationEditor v-else-if="creating" :mode="creating" @finish="finish" />
    <template v-else>
      <header ref="heading" class="invitation-header admin-actions" tabindex="-1">
        <p class="invitation-intro">{{ t("adminInvitations.hint") }}</p>
        <div v-if="admin.can('invitation.create')" class="admin-actions">
          <UiButton
            type="button"
            variant="secondary"
            data-testid="invitation-batch-create"
            @click="creating = 'batch'"
          >
            <span class="invitation-action"
              ><SiteIcon name="members" aria-hidden="true" />{{
                t("adminInvitations.batchCreate")
              }}</span
            >
          </UiButton>
          <UiButton type="button" data-testid="invitation-create" @click="creating = 'single'"
            ><span class="invitation-action"
              ><SiteIcon name="invitations" aria-hidden="true" />{{
                t("adminInvitations.create")
              }}</span
            ></UiButton
          >
        </div>
      </header>
      <UiNotice v-if="notice" role="status">{{ t(notice) }}</UiNotice>
      <InvitationRecovery v-if="recovery" :request-ids="recovery" @dismiss="clear" />
      <InvitationDirectory v-model:selection="selection" />
    </template>
  </section>
</template>

<style scoped>
.invitation-header {
  justify-content: space-between;
}
.invitation-intro {
  flex: 1 1 20rem;
}
.invitation-action {
  display: inline-flex;
  align-items: center;
  gap: var(--neoverse-space-2);
}
.invitation-action svg {
  inline-size: var(--neoverse-space-4);
  block-size: var(--neoverse-space-4);
}
</style>
