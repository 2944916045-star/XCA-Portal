<script setup lang="ts">
import { UiButton, UiCard, UiCheckbox, UiField, UiInput, UiRadioGroup } from "@neoverse-ui/vue";
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, useTemplateRef, watch } from "vue";
import MemberReview from "~/components/admin/MemberReview.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import { MemberChange } from "~/features/admin/member-change";
import {
  canReviewMemberChange,
  captureMemberIntent,
  departmentOptions,
  type MemberDraft,
  nextStatuses,
} from "~/features/admin/member-intent";
import type { Department, MemberSummary, Status } from "~/features/admin/member-records";
import type { StepUpMethod } from "~/features/admin/member-step-up";

const props = defineProps<{ member: MemberSummary }>();
const emit = defineEmits<{ refresh: [] }>();
const admin = useAdmin();
const route = useRoute();
const { t } = useSiteLocale();
const self = computed(() => admin.actor.value === props.member.user_id);
const canStatus = computed(() => !self.value && admin.can("membership.status.manage"));
const available = computed(() => departmentOptions(props.member));
const canDepartments = computed(
  () => !self.value && admin.can("department.assignment.manage") && available.value.length > 0,
);
const choices = computed(() =>
  nextStatuses[props.member.membership_status].map((value) => ({
    value,
    label: t(`adminMembers.status.${value}`),
  })),
);
const kind = ref<MemberDraft["kind"]>();
const reason = ref("");
const status = ref<Status>();
const selected = ref<Department[]>([]);
const attempt = shallowRef<MemberChange>();
const busy = ref(false);
const formHeading = useTemplateRef<HTMLHeadingElement>("formHeading");
const editHeading = useTemplateRef<HTMLHeadingElement>("editHeading");
let mounted = true;
const draft = computed((): MemberDraft | undefined => {
  if (kind.value === "status" && status.value) return { kind: "status", status: status.value };
  if (kind.value === "departments") return { kind: "departments", departments: selected.value };
});
const canReview = computed(
  () =>
    !!draft.value &&
    canReviewMemberChange(admin.actor.value, props.member, draft.value, reason.value),
);
function start(value: MemberDraft["kind"]) {
  kind.value = value;
  selected.value = [...props.member.department_slugs];
  status.value = undefined;
  reason.value = "";
  void nextTick(() => formHeading.value?.focus());
}
function cancel() {
  attempt.value?.cancel();
  if (busy.value) return;
  attempt.value = undefined;
  kind.value = undefined;
  reason.value = "";
  void nextTick(() => editHeading.value?.focus());
}
function toggle(slug: Department, checked: boolean) {
  selected.value = checked
    ? [...selected.value, slug]
    : selected.value.filter((item) => item !== slug);
}
function review() {
  if (!draft.value || attempt.value) return;
  const intent = captureMemberIntent(admin.actor.value, props.member, draft.value, reason.value);
  if (!intent) return;
  const current = () =>
    mounted &&
    admin.actor.value === intent.actor &&
    props.member.version === intent.version &&
    typeof route.params.id === "string" &&
    route.params.id.toLowerCase() === intent.id &&
    (intent.kind === "status" ? canStatus.value : canDepartments.value);
  if (current()) attempt.value = new MemberChange(intent, admin.request, current);
}
async function submit(method?: StepUpMethod) {
  const op = attempt.value;
  if (!op || busy.value) return;
  busy.value = true;
  const result = await op.submit(method);
  busy.value = false;
  if (mounted || result !== "cancelled") admin.notify(op.intent.actor, `adminMembers.${result}`);
  if (mounted && attempt.value === op) cancel();
  if (result === "saved" || result === "uncertain" || result === "signIn" || result === "denied")
    admin.changed();
  if (
    mounted &&
    admin.actor.value === op.intent.actor &&
    admin.can("membership.read") &&
    (result === "saved" || result === "conflict" || result === "uncertain" || result === "notFound")
  )
    emit("refresh");
}
watch(
  [admin.actor, canStatus, canDepartments, () => route.params.id],
  () => {
    if (kind.value) cancel();
  },
  { flush: "sync" },
);
onBeforeUnmount(() => {
  mounted = false;
  attempt.value?.cancel();
});
</script>

<template>
  <p v-if="self">{{ t("adminMembers.self") }}</p>
  <UiCard
    v-else-if="canStatus || canDepartments"
    as="section"
    surface="auto"
    class="admin-panel admin-stack"
  >
    <h2 ref="editHeading" tabindex="-1">{{ t("adminMembers.actions") }}</h2>
    <MemberReview
      v-if="attempt"
      :intent="attempt.intent"
      :busy="busy"
      @confirm="submit"
      @cancel="cancel"
    />
    <form v-else-if="kind" class="admin-stack" @submit.prevent="review">
      <h3 ref="formHeading" tabindex="-1">
        {{ t(kind === "status" ? "adminMembers.changeStatus" : "adminMembers.changeDepartments") }}
      </h3>
      <fieldset v-if="kind === 'status'">
        <legend>{{ t("adminMembers.newStatus") }}</legend>
        <UiRadioGroup
          name="member-new-status"
          :aria-label="t('adminMembers.newStatus')"
          :options="choices"
          :model-value="status"
          @update:model-value="
            (value) => {
              status = choices.find((choice) => choice.value === value)?.value;
            }
          "
        />
      </fieldset>
      <fieldset v-else>
        <legend>{{ t("adminMembers.newDepartments") }}</legend>
        <p>
          {{
            t(
              member.membership_status === "suspended"
                ? "adminMembers.removeOnly"
                : "adminMembers.chooseDepartments",
            )
          }}
        </p>
        <div class="admin-actions">
          <UiCheckbox
            v-for="slug in available"
            :key="slug"
            :name="slug"
            :model-value="selected.includes(slug)"
            @update:model-value="(checked) => toggle(slug, checked)"
            >{{
              t(`adminMembers.department.${slug}`)
            }}</UiCheckbox
          >
        </div>
      </fieldset>
      <UiField
        v-slot="{ controlAttrs }"
        control-id="member-change-reason"
        :label="t('adminMembers.reason')"
        :description="t('adminMembers.reasonHint')"
        required
      >
        <UiInput v-bind="controlAttrs" v-model="reason" autocomplete="off" />
      </UiField>
      <div class="admin-actions">
        <UiButton type="submit" :disabled="!canReview" data-testid="member-open-review">{{
          t("adminMembers.review")
        }}</UiButton>
        <UiButton type="button" variant="ghost" @click="cancel">{{
          t("adminMembers.cancel")
        }}</UiButton>
      </div>
    </form>
    <div v-else class="admin-actions">
      <UiButton
        v-if="canStatus"
        type="button"
        data-testid="member-edit-status"
        @click="start('status')"
        >{{
          t("adminMembers.changeStatus")
        }}</UiButton
      >
      <UiButton
        v-if="canDepartments"
        type="button"
        variant="secondary"
        data-testid="member-edit-departments"
        @click="start('departments')"
        >{{
          t("adminMembers.changeDepartments")
        }}</UiButton
      >
    </div>
  </UiCard>
</template>
