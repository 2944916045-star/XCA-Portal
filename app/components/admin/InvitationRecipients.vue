<script setup lang="ts">
import { UiBadge, UiButton, UiCheckbox, UiField, UiNotice, UiTextarea } from "@neoverse-ui/vue";
import { computed, nextTick } from "vue";
import InvitationIdentity from "~/components/admin/InvitationIdentity.vue";
import InvitationPresetInput from "~/components/admin/InvitationPresetInput.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import {
  batchLimit,
  type InvitationList,
  type parseRecipients,
  type RecipientDraft,
  type RecipientProblem,
} from "~/features/admin/invitation-intent";
import { describePreset, type InvitationPreset } from "~/features/admin/invitation-preset";

const list = defineModel<InvitationList>({ required: true });
const props = defineProps<{
  batch: ReturnType<typeof parseRecipients>;
  defaults: InvitationPreset;
}>();
const { t } = useSiteLocale();
const invalid = computed(() => props.batch.count > 0 && !props.batch.valid);
const converting = computed(() => typeof list.value === "string" && props.batch.count > 0);
const errors = computed(() => {
  const result = new Map<number, RecipientProblem[]>();
  for (const { line, problem } of props.batch.issues) {
    const fields = result.get(line);
    if (fields) fields.push(problem);
    else result.set(line, [problem]);
  }
  return result;
});
function focus(line: number) {
  void nextTick().then(() =>
    document.getElementById(line ? `invitation-row-${line}-email` : "invitation-list")?.focus(),
  );
}
function convert() {
  const { inputs, count } = props.batch;
  if (!count || inputs.length !== count) return;
  list.value = inputs.map((input, key) => ({ ...input, key }));
  focus(1);
}
function add() {
  if (props.batch.count >= batchLimit) return;
  const rows = typeof list.value === "string" ? [] : list.value;
  const key = (rows.at(-1)?.key ?? -1) + 1;
  list.value = [...rows, { email: "", login: "", display: "", key }];
  focus(rows.length + 1);
}
function remove(index: number) {
  if (typeof list.value === "string") return;
  const rows = list.value.filter((_, i) => i !== index);
  list.value = rows.length ? rows : "";
  focus(Math.min(index + 1, rows.length));
}
function customize(row: RecipientDraft, checked: boolean) {
  row.preset = checked
    ? { ...props.defaults, department_slugs: [...props.defaults.department_slugs] }
    : undefined;
}
</script>

<template>
  <div class="admin-stack">
    <UiField
      v-if="typeof list === 'string'"
      v-slot="{ controlAttrs }"
      control-id="invitation-list"
      :label="t('adminInvitations.list')"
      :description="t('adminInvitations.listHint')"
      required
      :validation="invalid ? 'error' : 'none'"
    >
      <UiTextarea
        v-bind="controlAttrs"
        v-model="list"
        rows="5"
        autocomplete="off"
        autocorrect="off"
        autocapitalize="off"
        :spellcheck="false"
        :placeholder="t('adminInvitations.example')"
        data-testid="invitation-list"
        :validation="invalid ? 'error' : 'none'"
      />
    </UiField>
    <template v-else>
      <section
        v-for="(row, index) in list"
        :key="row.key"
        class="admin-stack invitation-row"
        :aria-label="t('adminInvitations.line', { line: index + 1 })"
        data-testid="invitation-editable-row"
      >
        <header class="admin-actions">
          <h3>{{ t("adminInvitations.line", { line: index + 1 }) }}</h3>
          <UiButton
            type="button"
            variant="ghost"
            :aria-label="t('adminInvitations.removeRow', { line: index + 1 })"
            data-testid="invitation-remove"
            @click="remove(index)"
            >{{
              t("adminInvitations.remove")
            }}</UiButton
          >
        </header>
        <InvitationIdentity
          :recipient="row"
          :prefix="`invitation-row-${index + 1}`"
          :problems="errors.get(index + 1) ?? []"
          @change="(field, value) => (row[field] = value)"
        />
        <div class="admin-actions">
          <UiCheckbox
            :model-value="!!row.preset"
            @update:model-value="(checked) => customize(row, checked)"
            >{{
              t("adminInvitations.customize")
            }}</UiCheckbox
          >
          <span v-if="!row.preset" class="invitation-note">{{
            t("adminInvitations.inherited", { preset: describePreset(t, defaults) })
          }}</span>
        </div>
        <InvitationPresetInput
          v-if="row.preset"
          v-model="row.preset"
          :name="`invitation-preset-${row.key}`"
        />
        <UiNotice v-if="errors.get(index + 1)?.includes('preset')" variant="warning" role="alert">
          {{ t("adminInvitations.invalid.preset") }}
        </UiNotice>
      </section>
    </template>
    <div class="admin-actions">
      <UiButton
        v-if="converting"
        type="button"
        variant="secondary"
        data-testid="invitation-convert"
        :disabled="batch.inputs.length !== batch.count"
        @click="convert"
        >{{
          t("adminInvitations.convert")
        }}</UiButton
      >
      <UiButton
        v-else
        type="button"
        variant="secondary"
        data-testid="invitation-add"
        :disabled="batch.count >= batchLimit"
        @click="add"
        >{{
          t("adminInvitations.add")
        }}</UiButton
      >
      <UiBadge
        role="status"
        :variant="invalid ? 'warning' : batch.valid ? 'success' : 'neutral'"
        data-testid="invitation-count"
        >{{
          t("adminInvitations.count", { count: batch.count, max: batchLimit })
        }}</UiBadge
      >
      <span class="invitation-note">{{ t("adminInvitations.batchHint") }}</span>
    </div>
    <UiNotice
      v-if="invalid && typeof list === 'string'"
      variant="warning"
      role="alert"
      data-testid="invitation-errors"
    >
      <p v-if="batch.count > batchLimit">
        {{ t("adminInvitations.tooMany", { max: batchLimit }) }}
      </p>
      <p v-for="issue in batch.issues" :key="`${issue.line}-${issue.problem}`">
        {{ t("adminInvitations.line", { line: issue.line }) }} ·
        {{ t(`adminInvitations.invalid.${issue.problem}`) }}
      </p>
    </UiNotice>
  </div>
</template>

<style scoped>
.invitation-row {
  padding-block-start: var(--neoverse-space-3);
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-table-grid-line);
  gap: var(--neoverse-space-3);
}
.invitation-row header {
  justify-content: space-between;
}
.invitation-note {
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-sm);
}
</style>
