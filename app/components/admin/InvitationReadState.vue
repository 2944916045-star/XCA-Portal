<script setup lang="ts">
import { UiButton, UiNotice } from "@neoverse-ui/vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import type { ReadState } from "~/features/admin/query";

defineProps<{ state: ReadState }>();
const emit = defineEmits<{ refresh: [] }>();
const { t } = useSiteLocale();
</script>

<template>
  <div v-if="state === 'error' || state === 'denied'" class="admin-stack">
    <UiNotice variant="warning" role="status">{{
      t(state === "denied" ? "admin.denied" : "adminInvitations.readError")
    }}</UiNotice>
    <div class="admin-actions">
      <UiButton type="button" variant="secondary" @click="emit('refresh')">{{
        t("adminMembers.retryRead")
      }}</UiButton>
    </div>
  </div>
  <p v-else-if="state !== 'ready'" role="status" aria-busy="true">{{ t("adminAudit.loading") }}</p>
</template>
