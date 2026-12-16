<script setup lang="ts">
import { UiField, UiSelect } from "@neoverse-ui/vue";
import { computed } from "vue";
import AccountClassPicker from "~/components/account/AccountClassPicker.vue";
import {
  colleges,
  majorsFor,
  type ProfileFields,
  type ProfileIssues,
} from "~/features/account/profile";

const props = defineProps<{
  profile: ProfileFields;
  issues: ProfileIssues;
  blocked: boolean;
}>();
const emit = defineEmits<{ change: [value: ProfileFields] }>();
const { t } = useSiteLocale();
const collegeOptions = colleges.map((value) => ({ value, label: value }));
const majorOptions = computed(() =>
  majorsFor(props.profile.college).map((value) => ({ value, label: value })),
);
function edit(field: "college" | "major" | "class_name", value: unknown) {
  if (typeof value !== "string" || props.profile[field] === value) return;
  const next = { ...props.profile, [field]: value };
  if (field === "college") next.major = "";
  emit("change", next);
}
</script>

<template>
  <div class="account-profile__pair">
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-college"
      required
      :label="t('accountCenter.college')"
    >
      <UiSelect
        v-bind="controlAttrs"
        data-testid="profile-college"
        :aria-label="t('accountCenter.college')"
        :options="collegeOptions"
        :model-value="profile.college || undefined"
        :placeholder="t('accountCenter.chooseCollege')"
        :disabled="blocked"
        @update:model-value="edit('college', $event)"
      />
    </UiField>
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-major"
      :label="t('accountCenter.major')"
      required
      :validation="profile.college && issues.program ? 'error' : 'none'"
      :message="profile.college && issues.program ? t('accountCenter.invalidProgram') : undefined"
    >
      <UiSelect
        v-bind="controlAttrs"
        data-testid="profile-major"
        :aria-label="t('accountCenter.major')"
        :options="majorOptions"
        :model-value="profile.major || undefined"
        :placeholder="
          t(profile.college ? 'accountCenter.chooseMajor' : 'accountCenter.chooseCollegeFirst')
        "
        :disabled="blocked || !profile.college"
        @update:model-value="edit('major', $event)"
      />
    </UiField>
    <AccountClassPicker
      :model-value="profile.class_name"
      :disabled="blocked"
      :invalid="!!profile.class_name && issues.className"
      @update:model-value="edit('class_name', $event)"
    />
  </div>
</template>
