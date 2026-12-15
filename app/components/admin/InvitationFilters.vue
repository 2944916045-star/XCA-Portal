<script setup lang="ts">
import { UiButton, UiField, UiInput, UiNotice, UiSelect } from "@neoverse-ui/vue";
import { computed, reactive, ref } from "vue";
import AuditRange from "~/components/admin/AuditRange.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import {
  type InvitationFilters,
  type InvitationSelection,
  initialSelection,
  invitationSearch,
  pageSizes,
} from "~/features/admin/invitation-filters";
import { invitationStatuses } from "~/features/admin/invitation-records";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ applied: InvitationFilters }>();
const emit = defineEmits<{ apply: [selection: InvitationSelection] }>();
const { t } = useSiteLocale();
const draft = reactive({ ...props.applied });
const advanced = ref(!!(draft.creator || draft.from || draft.to));
const invalidClock = ref(false);
const error = ref<MessageKey>();
const statuses = computed(() => [
  { value: "", label: t("adminMembers.all") },
  ...invitationStatuses.map((value) => ({ value, label: t(`adminInvitations.status.${value}`) })),
]);
function apply() {
  const result = invitationSearch(draft);
  error.value = invalidClock.value ? "adminAudit.invalidClock" : result.error;
  if (error.value || !result.query) {
    advanced.value = true;
    return;
  }
  emit("apply", { filters: { ...draft }, params: result.query, cursors: [] });
}
function reset() {
  Object.assign(draft, initialSelection().filters);
  invalidClock.value = false;
  apply();
}
</script>

<template>
  <form
    autocomplete="off"
    class="admin-stack"
    :aria-label="t('adminInvitations.filters')"
    @submit.prevent="apply"
  >
    <div class="invitation-filter-bar">
      <div class="invitation-quick">
        <UiField
          v-slot="{ controlAttrs }"
          control-id="invitation-status"
          :label="t('adminInvitations.status')"
        >
          <UiSelect
            v-bind="controlAttrs"
            :model-value="draft.status"
            data-testid="invitation-status"
            :aria-label="t('adminInvitations.status')"
            :options="statuses"
            @update:model-value="draft.status = String($event)"
          />
        </UiField>
        <UiField
          v-slot="{ controlAttrs }"
          control-id="invitation-limit"
          :label="t('adminMembers.pageSize')"
        >
          <UiSelect
            v-bind="controlAttrs"
            :model-value="draft.limit"
            :aria-label="t('adminMembers.pageSize')"
            :options="pageSizes"
            @update:model-value="draft.limit = Number($event)"
          />
        </UiField>
      </div>

      <div class="admin-actions">
        <UiButton type="submit" data-testid="invitation-apply">{{
          t("adminInvitations.apply")
        }}</UiButton>
        <UiButton
          type="button"
          variant="secondary"
          data-testid="invitation-advanced"
          aria-controls="invitation-advanced"
          :aria-expanded="advanced"
          @click="advanced = !advanced"
          >{{
            t(advanced ? "adminInvitations.hideFilters" : "adminInvitations.moreFilters")
          }}</UiButton
        >
        <UiButton type="button" variant="ghost" @click="reset">{{
          t("adminInvitations.reset")
        }}</UiButton>
      </div>
    </div>
    <div id="invitation-advanced" v-show="advanced" class="admin-stack">
      <UiField
        v-slot="{ controlAttrs }"
        control-id="invitation-creator"
        :label="t('adminInvitations.creatorId')"
      >
        <UiInput
          v-bind="controlAttrs"
          v-model="draft.creator"
          data-testid="invitation-creator"
          autocomplete="off"
          :spellcheck="false"
        />
      </UiField>
      <AuditRange
        v-model:from="draft.from"
        v-model:to="draft.to"
        @update:invalid="invalidClock = $event"
      />
    </div>
    <UiNotice v-if="error" variant="warning" role="alert">{{ t(error) }}</UiNotice>
  </form>
</template>

<style scoped>
.invitation-filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: end;
  gap: var(--neoverse-space-3);
}
.invitation-quick {
  flex: 1 1 17rem;
  min-inline-size: 0;
  display: grid;
  grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
  gap: var(--neoverse-space-3);
}
</style>
