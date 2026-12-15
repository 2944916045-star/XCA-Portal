<script setup lang="ts">
import { UiCheckbox, UiRadioGroup } from "@neoverse-ui/vue";
import { computed } from "vue";
import { useSiteLocale } from "~/composables/useSiteLocale";
import { useAdmin } from "~/features/admin/context";
import {
  describeRoles,
  type InvitationPreset,
  portalPreset,
} from "~/features/admin/invitation-preset";
import { type Department, departments } from "~/features/admin/member-records";
import { rolePresets } from "~/features/authorization/role-presets";

const preset = defineModel<InvitationPreset>({ required: true });
const props = defineProps<{ name: string; defaults?: boolean }>();
const { t } = useSiteLocale();
const admin = useAdmin();
const title = computed(() =>
  t(props.defaults ? "adminInvitations.defaults" : "adminInvitations.preset"),
);
const choices = computed(() => [
  { value: "portal", label: t("adminInvitations.type.portal") },
  { value: "member", label: t("adminInvitations.type.member") },
  ...(admin.can("rbac.assignment.grant")
    ? rolePresets.map((value) => ({ value, label: t(`accountPermissions.${value}`) }))
    : []),
]);
const selection = computed(() =>
  preset.value.role_preset === "none" ? preset.value.account_type : preset.value.role_preset,
);
function select(value: unknown) {
  if (value === selection.value) return;
  if (value === "portal") {
    preset.value = portalPreset();
    return;
  }
  const role = value === "member" ? "none" : rolePresets.find((item) => item === value);
  if (!role || (role !== "none" && !admin.can("rbac.assignment.grant"))) return;
  preset.value = { ...preset.value, account_type: "member", role_preset: role };
}
function toggle(slug: Department, checked: boolean) {
  const selected = preset.value.department_slugs;
  preset.value = {
    ...preset.value,
    department_slugs: checked
      ? [...selected, slug].sort()
      : selected.filter((item) => item !== slug),
  };
}
</script>

<template>
  <div class="invitation-preset" :data-testid="name">
    <h3>{{ title }}</h3>
    <UiRadioGroup
      :name="name"
      :aria-label="title"
      class="invitation-choices"
      :model-value="selection"
      :options="choices"
      @update:model-value="select"
    />
    <p v-if="preset.role_preset !== 'none'" role="status" class="invitation-grants">
      {{ t("adminInvitations.grants", { roles: describeRoles(t, preset.role_preset) }) }}
    </p>
    <fieldset v-if="preset.account_type === 'member'">
      <legend>{{ t("adminInvitations.departments") }}</legend>
      <div class="admin-actions">
        <UiCheckbox
          v-for="slug in departments"
          :key="slug"
          :name="`${name}-${slug}`"
          :model-value="preset.department_slugs.includes(slug)"
          @update:model-value="(checked) => toggle(slug, checked)"
          >{{
            t(`adminMembers.department.${slug}`)
          }}</UiCheckbox
        >
      </div>
    </fieldset>
  </div>
</template>

<style scoped>
.invitation-preset {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--neoverse-space-2);
}
.invitation-choices {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
}
.invitation-preset fieldset {
  min-inline-size: 0;
}
.invitation-grants,
.invitation-preset legend {
  font-size: var(--neoverse-font-size-sm);
  color: var(--neoverse-color-text-secondary);
}
</style>
