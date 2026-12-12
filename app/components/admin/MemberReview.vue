<script setup lang="ts">
import { UiButton, UiNotice } from "@neoverse-ui/vue";
import { onMounted, useTemplateRef } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import type { MemberIntent } from "~/features/admin/member-intent";
import type { Department } from "~/features/admin/member-records";
import type { StepUpMethod } from "~/features/admin/member-step-up";

defineProps<{ intent: MemberIntent; busy: boolean }>();
const emit = defineEmits<{ confirm: [method?: StepUpMethod]; cancel: [] }>();
const { t } = useSiteLocale();
const heading = useTemplateRef<HTMLHeadingElement>("heading");
onMounted(() => heading.value?.focus());
function names(values: readonly Department[]) {
  return (
    values.map((slug) => t(`adminMembers.department.${slug}`)).join(t("adminMembers.separator")) ||
    t("adminMembers.noDepartments")
  );
}
</script>

<template>
  <section class="admin-stack" aria-labelledby="member-review" data-testid="member-review">
    <h3 id="member-review" ref="heading" tabindex="-1">{{ t("adminMembers.reviewHeading") }}</h3>
    <dl class="admin-facts">
      <div>
        <dt>{{ t("adminMembers.target") }}</dt>
        <dd>{{ intent.name }} · {{ intent.id }}</dd>
      </div>
      <div>
        <dt>{{ t("adminMembers.actor") }}</dt>
        <dd>{{ intent.actor }}</dd>
      </div>
      <div>
        <dt>{{ t("adminMembers.version") }}</dt>
        <dd>{{ intent.version }}</dd>
      </div>
      <div>
        <dt>{{ t("adminMembers.before") }}</dt>
        <dd>
          {{
            intent.kind === "status"
              ? t(`adminMembers.status.${intent.previousStatus}`)
              : names(intent.previousDepartments)
          }}
        </dd>
      </div>
      <div>
        <dt>{{ t("adminMembers.after") }}</dt>
        <dd>
          {{
            intent.kind === "status"
              ? t(`adminMembers.status.${intent.status}`)
              : names(intent.departments)
          }}
        </dd>
      </div>
      <div>
        <dt>{{ t("adminMembers.reason") }}</dt>
        <dd>{{ intent.reason }}</dd>
      </div>
    </dl>
    <UiNotice variant="warning">
      <template v-if="intent.kind === 'departments'">{{
        t("adminMembers.departmentRisk")
      }}</template>
      <template v-else-if="intent.status === 'left'">{{
        t("adminMembers.leaveRisk", { departments: names(intent.previousDepartments) })
      }}</template>
      <template v-else-if="intent.status === 'suspended'">{{
        t("adminMembers.suspendRisk")
      }}</template>
      <template v-else>{{ t("adminMembers.statusRisk") }}</template>
    </UiNotice>
    <p v-if="intent.kind === 'status'">{{ t("adminMembers.methodHint") }}</p>
    <p v-if="busy" role="status">{{ t("adminMembers.submitting") }}</p>
    <div class="admin-actions">
      <UiButton
        v-if="intent.kind === 'status'"
        type="button"
        :disabled="busy"
        data-testid="member-confirm-passkey"
        @click="emit('confirm', 'passkey')"
        >{{
          t("adminMembers.confirmPasskey")
        }}</UiButton
      >
      <UiButton
        v-if="intent.kind === 'status'"
        type="button"
        variant="secondary"
        :disabled="busy"
        data-testid="member-confirm-otp"
        @click="emit('confirm', 'email_otp')"
        >{{
          t("adminMembers.confirmOtp")
        }}</UiButton
      >
      <UiButton
        v-else
        type="button"
        :disabled="busy"
        data-testid="member-confirm-departments"
        @click="emit('confirm')"
        >{{
          t("adminMembers.confirmDepartments")
        }}</UiButton
      >
      <UiButton type="button" variant="ghost" @click="emit('cancel')">{{
        t("adminMembers.cancel")
      }}</UiButton>
    </div>
  </section>
</template>
