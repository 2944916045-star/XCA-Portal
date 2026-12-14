<script setup lang="ts">
import { UiButton, UiCard, UiField, UiInput, UiNotice, UiSelect } from "@neoverse-ui/vue";
import { computed, reactive, ref, watch } from "vue";
import AuditRange from "~/components/admin/AuditRange.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import {
  type AuditDomain,
  type AuditFilters,
  actorSources,
  auditSearch,
  blankFilters,
  idFields,
  operations,
  resourceFields,
  targets,
} from "~/features/admin/audit";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ domains: readonly AuditDomain[]; applied: AuditFilters }>();
const emit = defineEmits<{ apply: [filters: AuditFilters, query: string] }>();
const { t } = useSiteLocale();
const draft = reactive({ ...props.applied });
const error = ref<MessageKey>();
const invalidClock = ref(false);
const selected = computed(() => props.domains.filter((d) => !draft.domain || d === draft.domain));
const textFields = computed(
  () =>
    [...idFields, "operator", ...selected.value.flatMap((d) => [...resourceFields[d]])] as const,
);
const options = computed(() => {
  const any = { value: "", label: t("adminAudit.any") };
  return {
    domain: [
      any,
      ...props.domains.map((value) => ({ value, label: t(`adminAudit.domain.${value}`) })),
    ],
    actor_source: [
      any,
      ...actorSources.map((value) => ({ value, label: t(`adminAudit.source.${value}`) })),
    ],
    operation: [
      any,
      ...selected.value.flatMap((d) =>
        operations[d].map((value) => ({ value, label: t(`adminAudit.operation.${value}`) })),
      ),
    ],
    target_type: [
      any,
      ...selected.value.flatMap((d) =>
        targets[d].map((value) => ({ value, label: t(`adminAudit.target.${value}`) })),
      ),
    ],
  };
});
const selectFields = ["domain", "operation", "target_type", "actor_source"] as const;
function select(field: (typeof selectFields)[number], value: string | number) {
  draft[field] = String(value);
  if (field === "domain") {
    if (!options.value.operation.some((option) => option.value === draft.operation))
      draft.operation = "";
    if (!options.value.target_type.some((option) => option.value === draft.target_type))
      draft.target_type = "";
    for (const d of props.domains) {
      if (!selected.value.includes(d)) {
        for (const key of resourceFields[d]) draft[key] = "";
      }
    }
  }
}
function apply() {
  if (invalidClock.value) {
    error.value = "adminAudit.invalidClock";
    return;
  }
  const result = auditSearch(draft, props.domains);
  if (result.error) {
    error.value = result.error;
    return;
  }
  error.value = undefined;
  emit("apply", { ...draft }, result.query);
}
function reset() {
  Object.assign(draft, blankFilters);
  invalidClock.value = false;
  apply();
}
watch(
  () => props.applied,
  (applied) => {
    Object.assign(draft, applied);
    error.value = undefined;
  },
);
</script>

<template>
  <UiCard as="section" class="admin-panel admin-stack">
    <h2 id="audit-filters-title">{{ t("adminAudit.filters") }}</h2>
    <form class="admin-stack" aria-labelledby="audit-filters-title" @submit.prevent="apply">
      <div class="admin-toolbar">
        <UiField
          v-for="field in selectFields"
          :key="field"
          :control-id="`audit-${field}`"
          :label="t(`adminAudit.${field}`)"
        >
          <template #default="{ controlAttrs }">
            <UiSelect
              v-bind="controlAttrs"
              :aria-label="t(`adminAudit.${field}`)"
              :name="field"
              :options="options[field]"
              :model-value="draft[field]"
              @update:model-value="select(field, $event)"
            />
          </template>
        </UiField>
      </div>
      <AuditRange
        v-model:from="draft.from"
        v-model:to="draft.to"
        @update:invalid="invalidClock = $event"
      />
      <div class="admin-toolbar">
        <UiField
          v-for="field in textFields"
          :key="field"
          :control-id="`audit-${field}`"
          :label="t(`adminAudit.${field}`)"
        >
          <template #default="{ controlAttrs }">
            <UiInput
              v-model="draft[field]"
              v-bind="controlAttrs"
              :name="field"
              autocomplete="off"
              :spellcheck="false"
            />
          </template>
        </UiField>
      </div>
      <UiNotice v-if="error" variant="warning" role="alert">{{ t(error) }}</UiNotice>
      <div class="admin-actions">
        <UiButton type="submit">{{ t("adminAudit.apply") }}</UiButton>
        <UiButton type="button" variant="ghost" @click="reset">{{
          t("adminAudit.reset")
        }}</UiButton>
      </div>
    </form>
  </UiCard>
</template>
