<script setup lang="ts">
import { UiButton, UiField, UiInput, UiSelect } from "@neoverse-ui/vue";
import { computed, onMounted, reactive, useTemplateRef } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import {
  captureCreation,
  captureRevocation,
  type InvitationDraft,
  type InvitationIntent,
  invitationFields,
  lifetimeUnits,
} from "~/features/admin/invitation-intent";
import type { Invitation } from "~/features/admin/invitation-records";

const props = defineProps<{ row?: Invitation }>();
const emit = defineEmits<{ review: [intent: InvitationIntent]; cancel: [] }>();
const admin = useAdmin();
const { t } = useSiteLocale();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
onMounted(() => heading.value?.focus());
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
      : !!(values.value.email && values.value.login && values.value.display && values.value.ttl)),
);
function invalid(key: keyof ReturnType<typeof invitationFields>) {
  return draft[key].length > 0 && !values.value[key];
}
function review() {
  const intent = props.row
    ? captureRevocation(admin.actor.value, props.row, draft.reason)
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
    <h2 id="invitation-heading" ref="heading" tabindex="-1">
      {{ t(row ? "adminInvitations.revoke" : "adminInvitations.create") }}
    </h2>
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
      <p>{{ t("adminInvitations.creationHint") }}</p>
      <div class="admin-toolbar">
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
      <div class="admin-toolbar">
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
    </template>
    <UiField
      v-slot="{ controlAttrs }"
      control-id="invitation-reason"
      :label="t(row ? 'adminInvitations.revokeReason' : 'adminInvitations.reason')"
      :description="t('adminInvitations.reasonHint')"
      :validation="invalid('reason') ? 'error' : 'none'"
      :message="invalid('reason') ? t('adminInvitations.invalid.reason') : undefined"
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
    <div class="admin-actions">
      <UiButton type="submit" data-testid="invitation-review" :disabled="!canReview">{{
        t("adminMembers.review")
      }}</UiButton>
      <UiButton type="button" variant="ghost" @click="emit('cancel')">{{
        t("adminMembers.cancel")
      }}</UiButton>
    </div>
  </form>
</template>
