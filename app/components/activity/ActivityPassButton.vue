<script setup lang="ts">
import { UiButton, UiDialog, UiNotice } from "@neoverse-ui/vue";
import { ref } from "vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import { getMyActivityPass } from "~/features/activity/api";
import { type ActivityPass, activityErrorKey } from "~/features/activity/types";
import type { MessageKey } from "~/i18n";
import ActivityPassCard from "./ActivityPassCard.vue";

const props = defineProps<{ activityId: string; actorId: string; testId: string }>();
const { t } = useSiteLocale();
const open = ref(false);
const pass = ref<ActivityPass>();
const error = ref<MessageKey>();
let sequence = 0;

async function show() {
  const current = ++sequence;
  open.value = true;
  pass.value = undefined;
  error.value = undefined;
  const res = await getMyActivityPass(props.activityId, props.actorId);
  if (current !== sequence) return;
  if (res.ok) pass.value = res.data;
  else error.value = activityErrorKey(res.code);
}
</script>

<template>
  <UiButton variant="secondary" :data-testid="testId" @click="show">{{
    t("activity.viewPass")
  }}</UiButton>
  <UiDialog
    v-if="open"
    open
    class="activity-pass-dialog"
    close-on-backdrop
    :title="t('activity.pass.dialog')"
    @update:open="open = $event"
  >
    <AccountReveal :loading="!pass && !error" :label="t('activity.loading')" variant="details">
      <ActivityPassCard v-if="pass" :pass="pass" />
      <div v-else-if="error" class="activity-stack">
        <UiNotice role="alert" variant="warning">{{ t(error) }}</UiNotice>
        <UiButton variant="secondary" @click="show">{{ t("activity.retry") }}</UiButton>
      </div>
    </AccountReveal>
    <template #footer>
      <UiButton variant="secondary" @click="open = false">{{ t("activity.pass.close") }}</UiButton>
    </template>
  </UiDialog>
</template>
