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
    <span v-if="state === 'ready' && page" role="status">
      {{ t("adminRoles.page", { page }) }}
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
