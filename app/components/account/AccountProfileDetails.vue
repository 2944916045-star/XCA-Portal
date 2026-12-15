<script setup lang="ts">
import { UiButton, UiField, UiInput, UiSelect } from "@neoverse-ui/vue";
import { computed } from "vue";
import AccountClassPicker from "~/components/account/AccountClassPicker.vue";
import type { CodeTarget } from "~/features/account/client";
import {
  colleges,
  majorsFor,
  type ProfileFields,
  type ProfileIssues,
  type Verification,
} from "~/features/account/profile";
import type { ProfileCodes } from "~/features/account/profile-codes";

const props = defineProps<{
  profile: ProfileFields;
  currentEmail: string;
  issues: ProfileIssues;
  blocked: boolean;
  verification: Verification;
  codes: ProfileCodes;
}>();
const emit = defineEmits<{ change: [value: ProfileFields]; requestCode: [target: CodeTarget] }>();
const { t } = useSiteLocale();
const collegeOptions = computed(() => [
  { value: "", label: t("accountCenter.noCollege") },
  ...colleges.map((value) => ({ value, label: value })),
]);
const majorOptions = computed(() => [
  {
    value: "",
    label: t(
      props.profile.college ? "accountCenter.chooseMajor" : "accountCenter.chooseCollegeFirst",
    ),
  },
  ...majorsFor(props.profile.college).map((value) => ({ value, label: value })),
]);
const targets = computed(() => {
  const names: CodeTarget[] = props.verification === "both" ? ["current", "new"] : ["current"];
  return names.map((target) => ({ target, field: props.codes.fields[target] }));
});
function edit(field: "college" | "major" | "class_name" | "email", value: unknown) {
  if (typeof value !== "string" || props.profile[field] === value) return;
  const next = { ...props.profile, [field]: value };
  if (field === "college") next.major = "";
  emit("change", next);
}
</script>

<template>
  <div class="profile-details">
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-college"
      :label="t('accountCenter.college')"
    >
      <UiSelect
        v-bind="controlAttrs"
        data-testid="profile-college"
        :aria-label="t('accountCenter.college')"
        :options="collegeOptions"
        :model-value="profile.college"
        :disabled="blocked"
        @update:model-value="edit('college', $event)"
      />
    </UiField>
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-major"
      :label="t('accountCenter.major')"
      :required="Boolean(profile.college)"
      :validation="issues.program ? 'error' : 'none'"
      :message="issues.program ? t('accountCenter.invalidProgram') : undefined"
    >
      <UiSelect
        v-bind="controlAttrs"
        data-testid="profile-major"
        :aria-label="t('accountCenter.major')"
        :options="majorOptions"
        :model-value="profile.major"
        :disabled="blocked || !profile.college"
        @update:model-value="edit('major', $event)"
      />
    </UiField>
    <AccountClassPicker
      :model-value="profile.class_name"
      :disabled="blocked"
      :invalid="issues.className"
      @update:model-value="edit('class_name', $event)"
    />
    <UiField
      v-slot="{ controlAttrs }"
      control-id="profile-email"
      :label="t(verification === 'both' ? 'accountCenter.newEmail' : 'accountCenter.email')"
      :description="
        verification === 'both'
          ? t('accountCenter.currentEmail', { email: currentEmail })
          : undefined
      "
      :validation="issues.email ? 'error' : 'none'"
      :message="issues.email ? t('accountCenter.invalidEmail') : undefined"
      required
    >
      <UiInput
        v-bind="controlAttrs"
        type="email"
        data-testid="profile-email"
        autocomplete="off"
        :model-value="profile.email"
        :disabled="blocked"
        :validation="issues.email ? 'error' : 'none'"
        @update:model-value="edit('email', $event)"
      />
    </UiField>
    <template v-if="verification">
      <p class="account-panel__hint profile-details__hint">
        {{
          t(verification === "both" ? "accountCenter.verifyBoth" : "accountCenter.verifyCurrent")
        }}
      </p>
      <UiField
        v-for="{ target, field } in targets"
        :key="target"
        v-slot="{ controlAttrs }"
        :control-id="`profile-${target}-code`"
        :label="t(target === 'current' ? 'accountCenter.currentCode' : 'accountCenter.newCode')"
        :validation="field.error ? 'error' : 'none'"
        :message="field.error ? t(field.error) : undefined"
        required
      >
        <div class="profile-details__code">
          <UiInput
            v-bind="controlAttrs"
            :data-testid="`profile-${target}-code`"
            autocomplete="one-time-code"
            inputmode="numeric"
            maxlength="6"
            pattern="[0-9]{6}"
            :placeholder="t('accountCenter.codePlaceholder')"
            class="profile-details__input"
            :model-value="field.code"
            :disabled="blocked || !field.flowId || field.sending"
            @update:model-value="codes.edit(target, $event)"
          />
          <UiButton
            type="button"
            variant="secondary"
            :data-testid="`profile-${target}-send`"
            :loading="field.sending"
            :disabled="
              blocked ||
              codes.sending ||
              field.cooldown > 0 ||
              issues.email ||
              issues.program ||
              issues.className
            "
            @click="emit('requestCode', target)"
          >
            {{
              field.cooldown > 0
                ? t("account.resendIn", { seconds: field.cooldown })
                : t(field.flowId ? "accountCenter.resendCode" : "accountCenter.sendCode")
            }}
          </UiButton>
        </div>
        <p v-if="!field.error && field.flowId" class="account-panel__hint" role="status">
          {{ t("accountCenter.codeSent") }}
        </p>
      </UiField>
    </template>
  </div>
</template>

<style scoped>
.profile-details {
  display: grid;
  grid-column: 1 / -1;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--neoverse-space-4);
  overflow-wrap: anywhere;
}
.profile-details__hint {
  grid-column: 1 / -1;
}
.profile-details__code {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--neoverse-space-2);
}
.profile-details__input {
  flex: 1 1 8rem;
  min-inline-size: 0;
}
@media (max-width: 42rem) {
  .profile-details {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
