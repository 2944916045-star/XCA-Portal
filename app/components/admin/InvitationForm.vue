<script setup lang="ts">
import {
  UiButton,
  UiField,
  UiInput,
  UiNotice,
  UiSegmentedControl,
  UiSelect,
} from "@neoverse-ui/vue";
import { computed, onMounted, reactive, ref, useTemplateRef, watch } from "vue";
import InvitationIdentity from "~/components/admin/InvitationIdentity.vue";
import InvitationPresetInput from "~/components/admin/InvitationPresetInput.vue";
import InvitationRecipients from "~/components/admin/InvitationRecipients.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import {
  captureBatch,
  captureCreation,
  captureRevocation,
  type InvitationDraft,
  type InvitationIntent,
  type InvitationList,
  invitationFields,
  lifetimeUnits,
  parseRecipients,
} from "~/features/admin/invitation-intent";
import { describePreset, portalPreset } from "~/features/admin/invitation-preset";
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
function newDraft(): InvitationDraft {
  return {
    email: "",
    login: "",
    display: "",
    ttl: "168",
    unit: "hours",
    reason: "",
    preset: portalPreset(),
  };
}
const single = reactive(newDraft());
const multiple = reactive(newDraft());
const draft = computed(() => (mode.value === "batch" ? multiple : single));
const list = ref<InvitationList>("");
const batch = computed(() => parseRecipients(list.value, multiple.preset));
const fields = ["email", "login", "display"] as const;
const problems = computed(() => fields.filter(invalid));
const units = computed(() =>
  lifetimeUnits.map((value) => ({ value, label: t(`adminInvitations.unit.${value}`) })),
);
const values = computed(() => invitationFields(draft.value));
const canReview = computed(
  () =>
    !!values.value.reason &&
    (props.row
      ? props.row.status === "active"
      : values.value.preset &&
        !!values.value.ttl &&
        (mode.value === "batch"
          ? batch.value.valid
          : !!values.value.email && !problems.value.length)),
);
watch([mode, list, draft], () => emit("edit"), { deep: true, flush: "sync" });
function invalid(key: (typeof fields)[number] | "ttl" | "reason") {
  return draft.value[key].length > 0 && values.value[key] === undefined;
}
function review() {
  if (!canReview.value || props.reviewing) return;
  const intent = props.row
    ? captureRevocation(admin.actor.value, props.row, draft.value.reason)
    : mode.value === "batch"
      ? captureBatch(admin.actor.value, multiple, list.value)
      : captureCreation(admin.actor.value, single);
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
        class="site-segmented-control"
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
      <div>
        <dt>{{ t("adminInvitations.preset") }}</dt>
        <dd>{{ describePreset(t, row) }}</dd>
      </div>
    </dl>
    <template v-else>
      <p class="invitation-note">{{ t("adminInvitations.identityHint") }}</p>
      <InvitationIdentity
        v-if="mode === 'single'"
        :recipient="single"
        prefix="invitation"
        :problems="problems"
        @change="(field, value) => (single[field] = value)"
      />
      <InvitationPresetInput
        v-model="draft.preset"
        name="invitation-preset"
        :defaults="mode === 'batch'"
      />
      <UiNotice v-if="!values.preset" variant="warning" role="alert">{{
        t("adminInvitations.invalid.preset")
      }}</UiNotice>
      <p v-else class="invitation-note">{{ t("adminInvitations.hint") }}</p>
      <InvitationRecipients
        v-if="mode === 'batch'"
        v-model="list"
        :batch="batch"
        :defaults="multiple.preset"
      />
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
.invitation-note {
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-sm);
}
</style>
