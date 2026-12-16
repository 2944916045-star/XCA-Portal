<script setup lang="ts">
import { UiButton, UiDialog } from "@neoverse-ui/vue";
import { onBeforeUnmount, ref, watch } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate } from "vue-router";
import { accountSection } from "~/features/account/sections";
import type { AccountController } from "~/features/account/use-account";

const props = defineProps<{ account: AccountController; busy?: boolean }>();
const { status, dirty, saving, discard } = props.account;
const { t } = useSiteLocale();
const confirmLeave = ref(false);
let resolveLeave: ((allowed: boolean) => void) | undefined;
function finish(allowed: boolean) {
  if (allowed) discard();
  confirmLeave.value = false;
  const resolve = resolveLeave;
  resolveLeave = undefined;
  resolve?.(allowed);
}

function mayLeave() {
  if (status.value === "guest") return true;
  if (props.busy || saving.value || confirmLeave.value) return false;
  if (!dirty.value) return true;
  confirmLeave.value = true;
  return new Promise<boolean>((resolve) => {
    resolveLeave = resolve;
  });
}
onBeforeRouteLeave(mayLeave);
onBeforeRouteUpdate(
  (to, from) =>
    accountSection(to.query.section) === accountSection(from.query.section) || mayLeave(),
);

function beforeUnload(event: BeforeUnloadEvent) {
  if (!dirty.value) return;
  event.preventDefault();
  event.returnValue = true;
}
watch(dirty, (unsaved) => {
  if (unsaved) window.addEventListener("beforeunload", beforeUnload);
  else {
    window.removeEventListener("beforeunload", beforeUnload);
    finish(false);
  }
});
onBeforeUnmount(() => {
  window.removeEventListener("beforeunload", beforeUnload);
  finish(false);
});
</script>

<template>
  <UiDialog
    :open="confirmLeave"
    :title="t('accountCenter.leaveTitle')"
    :description="t('accountCenter.leaveBody')"
    role="alertdialog"
    @update:open="!$event && finish(false)"
  >
    <template #footer>
      <UiButton variant="secondary" @click="finish(false)">{{
        t("accountCenter.keepEditing")
      }}</UiButton>
      <UiButton variant="danger" @click="finish(true)">{{ t("accountCenter.discard") }}</UiButton>
    </template>
  </UiDialog>
</template>
