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
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { type InvitationResult, invitationMessage } from "~/features/admin/invitation-change";
import { initialSelection } from "~/features/admin/invitation-filters";
import type { MessageKey } from "~/i18n";
import { isUUID } from "~/utils/uuid";

const admin = useAdmin();
const { t } = useSiteLocale();
const { currentRoute } = useRouter();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
const visible = ref(false);
const readable = computed(() => visible.value && admin.live.value && admin.can("invitation.read"));
const id = computed(() => {
  const value = currentRoute.value.query.id;
  if (value === undefined) return;
  return typeof value === "string" ? value.toLowerCase() : "";
});
const selection = shallowRef(initialSelection());
const creating = ref(false);
const recovery = ref<string>();
const notice = ref<MessageKey>();
function clear() {
  creating.value = false;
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
watch([() => currentRoute.value, () => admin.can("invitation.create")], clear, { flush: "sync" });
function finish(result?: InvitationResult, requestId?: string) {
  clear();
  void nextTick(() => heading.value?.focus());
  if (!result) return;
  if (result === "saved" || result === "expired" || requestId) selection.value = initialSelection();
  recovery.value = requestId;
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
    <InvitationEditor v-else-if="creating" @finish="finish" />
    <template v-else>
      <header class="admin-stack">
        <div class="admin-actions">
          <h2 ref="heading" tabindex="-1">{{ t("adminInvitations.directory") }}</h2>
          <UiButton
            v-if="admin.can('invitation.create')"
            type="button"
            data-testid="invitation-create"
            @click="creating = true"
            >{{
              t("adminInvitations.create")
            }}</UiButton
          >
        </div>
        <p>{{ t("adminInvitations.hint") }}</p>
      </header>
      <UiNotice v-if="notice" role="status">{{ t(notice) }}</UiNotice>
      <InvitationRecovery v-if="recovery" :request-id="recovery" @dismiss="clear" />
      <InvitationDirectory v-model:selection="selection" />
    </template>
  </section>
</template>
