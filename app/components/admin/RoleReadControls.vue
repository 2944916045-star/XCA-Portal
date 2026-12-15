<script setup lang="ts">
import { UiButton, UiPagination } from "@neoverse-ui/vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import type { ReadState } from "~/features/admin/query";

defineProps<{ state: ReadState; page?: number; hasNext?: boolean }>();
const emit = defineEmits<{ refresh: []; go: [page: number] }>();
const { t } = useSiteLocale();
</script>

<template>
  <div class="admin-actions">
    <span role="status" class="read-status">
      <template v-if="state === 'loading'">{{ t("adminRoles.loading") }}</template>
      <template v-else-if="state === 'error'">{{ t("adminRoles.readError") }}</template>
      <template v-else-if="state === 'denied'">{{ t("accountPermissions.denied") }}</template>
      <template v-else-if="state === 'ready' && page">{{
        t("adminRoles.page", { page })
      }}</template>
    </span>
    <UiPagination
      v-if="page"
      :page="page"
      :total-pages="page + (hasNext ? 1 : 0)"
      v-bind="{ ariaLabel: t('adminRoles.paging') }"
      :previous-label="t('adminRoles.previous')"
      :next-label="t('adminRoles.next')"
      :format-page-label="(page) => t('adminRoles.page', { page })"
      @update:page="emit('go', $event)"
    />
    <UiButton
      variant="secondary"
      :disabled="state === 'idle' || state === 'loading'"
      @click="emit('refresh')"
      >{{
        t("adminRoles.refresh")
      }}</UiButton
    >
  </div>
</template>

<style scoped>
.read-status:empty {
  display: none;
}
</style>
