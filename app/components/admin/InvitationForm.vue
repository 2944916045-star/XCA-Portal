<script setup lang="ts">
import {
  UiBadge,
  UiButton,
  UiField,
  UiInput,
  UiNotice,
  UiSegmentedControl,
  UiSelect,
  UiTextarea,
} from "@neoverse-ui/vue";
import { computed, onMounted, reactive, ref, useTemplateRef, watch } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import {
  batchLimit,
  captureBatch,
  captureCreation,
  captureRevocation,
  type InvitationDraft,
  type InvitationIntent,
  invitationFields,
  lifetimeUnits,
  parseRecipients,
} from "~/features/admin/invitation-intent";
import type { Invitation } from "~/features/admin/invitation-records";
import type { MessageKey } from "~/i18n";

const props = defineProps<{
  row?: Invitation;
  mode?: "single" | "batch";
  reviewing: boolean;
  failure?: { key: MessageKey; line?: number };
}>();
const emit = defineEmits<{ review: [intent: InvitationIntent]; cancel: []; edit: [] }>();
const admin = useAdmin();
const { t } = useSiteLocale();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
onMounted(() => heading.value?.focus());
watch(
  () => props.reviewing,
  (reviewing) => {
    if (!reviewing) heading.value?.focus();
  },
  { flush: "post" },
);
const mode = ref<string>(props.mode ?? "single");
const modes = computed(() => [
  { value: "single", label: t("adminInvitations.single") },
  { value: "batch", label: t("adminInvitations.batch") },
]);
const text = ref("");
const batch = computed(() => parseRecipients(text.value));
const invalidBatch = computed(() => batch.value.count > 0 && !batch.value.valid);
const draft = reactive<InvitationDraft>({
  email: "",
  login: "",
  display: "",
  ttl: "168",
  unit: "hours",
  reason: "",
});
const fields = ["email", "login", "display"] as const;
const units = computed(() =>
  lifetimeUnits.map((value) => ({ value, label: t(`adminInvitations.unit.${value}`) })),
);
const values = computed(() => invitationFields(draft));
const canReview = computed(
  () =>
    !!values.value.reason &&
    (props.row
      ? props.row.status === "active"
      : !!values.value.ttl &&
        (mode.value === "batch"
          ? batch.value.valid
          : !!(values.value.email && values.value.login && values.value.display))),
);
watch([mode, text, draft], () => emit("edit"));
function invalid(key: keyof ReturnType<typeof invitationFields>) {
  return draft[key].length > 0 && !values.value[key];
}
function review() {
  const intent = props.row
    ? captureRevocation(admin.actor.value, props.row, draft.reason)
    : mode.value === "batch"
      ? captureBatch(admin.actor.value, draft, text.value)
      : captureCreation(admin.actor.value, draft);
  if (intent) emit("review", intent);
}
</script>

<template>
  <form
    autocomplete="off"
    :spellcheck="false"
    class="admin-stack"
    aria-labelledby="invitation-heading"
    @submit.prevent="review"
  >
    <div class="admin-actions invitation-form-header">
      <h2 id="invitation-heading" ref="heading" tabindex="-1">
        {{ t(row ? "adminInvitations.revoke" : "adminInvitations.create") }}
      </h2>
      <UiSegmentedControl
        v-if="!row"
        v-model="mode"
        :options="modes"
        :aria-label="t('adminInvitations.mode')"
      />
    </div>
    <UiNotice v-if="failure" role="alert" variant="warning" data-testid="invitation-failure">{{
      t(failure.key, { line: failure.line ?? 0 })
    }}</UiNotice>
    <dl v-if="row" class="admin-facts">
      <div>
        <dt>{{ t("adminInvitations.id") }}</dt>
        <dd>{{ row.id }}</dd>
      </div>
      <div>
        <dt>{{ t("adminInvitations.recipient") }}</dt>
        <dd>{{ row.login_name }} · {{ row.masked_email }}</dd>
      </div>
    </dl>
    <template v-else>
      <template v-if="mode === 'batch'">
        <UiField
          v-slot="{ controlAttrs }"
          control-id="invitation-list"
          :label="t('adminInvitations.list')"
          :description="t('adminInvitations.listHint')"
          required
          :validation="invalidBatch ? 'error' : 'none'"
        >
          <UiTextarea
            v-bind="controlAttrs"
            v-model="text"
            rows="5"
            autocomplete="off"
            autocorrect="off"
            autocapitalize="off"
            :spellcheck="false"
            :placeholder="t('adminInvitations.example')"
            data-testid="invitation-list"
            :validation="invalidBatch ? 'error' : 'none'"
          />
        </UiField>
        <div class="admin-actions invitation-note" role="status">
          <UiBadge
            :variant="invalidBatch ? 'warning' : batch.valid ? 'success' : 'neutral'"
            data-testid="invitation-count"
            >{{
              t("adminInvitations.count", { count: batch.count, max: batchLimit })
            }}</UiBadge
          >
          <span>{{ t("adminInvitations.batchHint") }}</span>
        </div>
        <UiNotice
          v-if="invalidBatch"
          variant="warning"
          role="alert"
          data-testid="invitation-errors"
        >
          <p v-if="batch.count > batchLimit">
            {{ t("adminInvitations.tooMany", { max: batchLimit }) }}
          </p>
          <p v-for="issue in batch.issues" :key="issue.line">
            {{ t("adminInvitations.line", { line: issue.line }) }} ·
            {{ t(`adminInvitations.invalid.${issue.problem}`) }}
          </p>
        </UiNotice>
      </template>
      <div v-else class="admin-toolbar invitation-fields">
        <UiField
          v-for="field in fields"
          :key="field"
          :control-id="`invitation-${field}`"
          :label="t(`adminInvitations.${field}`)"
          :validation="invalid(field) ? 'error' : 'none'"
          :message="invalid(field) ? t(`adminInvitations.invalid.${field}`) : undefined"
          required
        >
          <template #default="{ controlAttrs }">
            <UiInput
              v-bind="controlAttrs"
              v-model="draft[field]"
              :data-testid="`invitation-${field}`"
              :inputmode="field === 'email' ? 'email' : 'text'"
              :validation="invalid(field) ? 'error' : 'none'"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="off"
              :spellcheck="false"
            />
          </template>
        </UiField>
      </div>
    </template>
    <div class="invitation-policy">
      <div v-if="!row" class="invitation-settings">
        <UiField
          v-slot="{ controlAttrs }"
          control-id="invitation-ttl"
          :label="t('adminInvitations.ttl')"
          :validation="invalid('ttl') ? 'error' : 'none'"
          :message="invalid('ttl') ? t('adminInvitations.invalid.ttl') : undefined"
          required
        >
          <UiInput
            v-bind="controlAttrs"
            v-model="draft.ttl"
            data-testid="invitation-ttl"
            inputmode="numeric"
            autocomplete="off"
            :validation="invalid('ttl') ? 'error' : 'none'"
          />
        </UiField>
        <UiField
          v-slot="{ controlAttrs }"
          control-id="invitation-unit"
          :label="t('adminInvitations.unit')"
          required
        >
          <UiSelect
            v-bind="controlAttrs"
            :model-value="draft.unit"
            data-testid="invitation-unit"
            :options="units"
            :aria-label="t('adminInvitations.unit')"
            @update:model-value="draft.unit = String($event)"
          />
        </UiField>
      </div>
      <UiField
        v-slot="{ controlAttrs }"
        control-id="invitation-reason"
        :label="t(row ? 'adminInvitations.revokeReason' : 'adminInvitations.reason')"
        :validation="invalid('reason') ? 'error' : 'none'"
        :message="
          invalid('reason')
            ? t('adminInvitations.invalid.reason')
            : t('adminInvitations.reasonHint')
        "
        required
      >
        <UiInput
          v-bind="controlAttrs"
          v-model="draft.reason"
          data-testid="invitation-reason"
          autocomplete="off"
          :spellcheck="false"
          :validation="invalid('reason') ? 'error' : 'none'"
        />
      </UiField>
    </div>
    <p v-if="!row" class="invitation-note">{{ t("adminInvitations.creationHint") }}</p>
    <div class="admin-actions">
      <UiButton type="submit" data-testid="invitation-review" :disabled="!canReview">{{
        !row && mode === "batch" && batch.valid
          ? t("adminInvitations.reviewBatch", { count: batch.count })
          : t("adminMembers.review")
      }}</UiButton>
      <UiButton type="button" variant="ghost" @click="emit('cancel')">{{
        t("adminMembers.cancel")
      }}</UiButton>
    </div>
  </form>
</template>

<style scoped>
.invitation-form-header {
  justify-content: space-between;
}
.invitation-policy {
  display: flex;
  gap: var(--neoverse-space-4);
  flex-wrap: wrap;
  align-items: start;
}
.invitation-policy > * {
  min-inline-size: 0;
  flex: 2 1 22rem;
}
.invitation-settings {
  flex: 1 1 18rem;
  display: grid;
  gap: var(--neoverse-space-3);
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  align-items: start;
}
.invitation-fields {
  align-items: start;
}
.invitation-note {
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-sm);
}
</style>
