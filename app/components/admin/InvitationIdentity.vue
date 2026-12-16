<script setup lang="ts">
import { UiField, UiInput } from "@neoverse-ui/vue";
import { computed } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import type { RecipientDraft, RecipientProblem } from "~/features/admin/invitation-intent";

const fields = ["email", "login", "display"] as const;
type Field = (typeof fields)[number];
const props = defineProps<{
  recipient: RecipientDraft;
  prefix: string;
  problems: readonly RecipientProblem[];
}>();
const emit = defineEmits<{ change: [field: Field, value: string] }>();
const { t } = useSiteLocale();
const errors = computed(() => {
  const messages: Partial<Record<Field, string>> = {};
  for (const problem of props.problems) {
    if (problem === "columns" || problem === "preset") continue;
    const field =
      problem === "duplicateEmail" ? "email" : problem === "duplicateLogin" ? "login" : problem;
    messages[field] = t(`adminInvitations.invalid.${problem}`);
  }
  return messages;
});
</script>

<template>
  <div class="admin-toolbar invitation-fields">
    <UiField
      v-for="field in fields"
      :key="field"
      :control-id="`${prefix}-${field}`"
      :label="
        field === 'email' ? t('adminInvitations.email') : t(`adminInvitations.optional.${field}`)
      "
      :validation="errors[field] ? 'error' : 'none'"
      :message="errors[field]"
      :required="field === 'email'"
    >
      <template #default="{ controlAttrs }">
        <UiInput
          v-bind="controlAttrs"
          :model-value="recipient[field]"
          :data-testid="`${prefix}-${field}`"
          :inputmode="field === 'email' ? 'email' : 'text'"
          :validation="errors[field] ? 'error' : 'none'"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="off"
          :spellcheck="false"
          @update:model-value="(value) => emit('change', field, value)"
        />
      </template>
    </UiField>
  </div>
</template>

<style scoped>
.invitation-fields {
  align-items: start;
}
</style>
