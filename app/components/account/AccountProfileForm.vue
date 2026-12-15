<script setup lang="ts">
import {
  UiButton,
  UiCard,
  UiField,
  UiInput,
  UiNotice,
  UiRadioGroup,
  UiTextarea,
} from "@neoverse-ui/vue";
import { computed } from "vue";
import AccountAvatar from "~/components/account/AccountAvatar.vue";
import AccountProfileDetails from "~/components/account/AccountProfileDetails.vue";
import type { CodeTarget } from "~/features/account/client";
import {
  avatarStyle,
  avatarStyles,
  type ProfileFields,
  profileLimits,
  unicodeLength,
  type Verification,
  validateProfile,
} from "~/features/account/profile";
import type { ProfileCodes } from "~/features/account/profile-codes";
import type { ProfileNotice } from "~/features/account/use-account";

const props = defineProps<{
  profile: ProfileFields;
  dirty: boolean;
  saving: boolean;
  writesReady?: boolean;
  validationShown: boolean;
  conflict: boolean;
  conflictReady: boolean;
  latest: ProfileFields;
  refreshing: boolean;
  notice?: ProfileNotice;
  verification: Verification;
  codes: ProfileCodes;
}>();
const emit = defineEmits<{
  change: [value: ProfileFields];
  requestCode: [target: CodeTarget];
  save: [];
  reset: [];
  reload: [];
  keepDraft: [];
  discardDraft: [];
}>();
const { t } = useSiteLocale();
const issues = computed(() => validateProfile(props.profile, props.latest.class_name));
const blocked = computed(() => props.writesReady !== true || props.saving || props.conflict);
const canSave = computed(() => {
  const { program, className, email } = issues.value;
  return (
    props.dirty &&
    !blocked.value &&
    !program &&
    !className &&
    !email &&
    props.codes.ready(props.verification)
  );
});
const labels = {
  default: "accountCenter.avatarDefault",
  ocean: "accountCenter.avatarOcean",
  forest: "accountCenter.avatarForest",
  amber: "accountCenter.avatarAmber",
  slate: "accountCenter.avatarSlate",
} as const;
const options = computed(() => avatarStyles.map((value) => ({ value, label: t(labels[value]) })));
function editName(value: unknown) {
  if (typeof value === "string") emit("change", { ...props.profile, display_name: value });
}
function editBio(value: unknown) {
  if (typeof value === "string") emit("change", { ...props.profile, bio: value });
}
function editStyle(value: unknown) {
  if (avatarStyle(value)) emit("change", { ...props.profile, avatar_style: value });
}
</script>

<template>
  <UiCard as="section" surface="auto" class="account-panel" data-testid="account-profile">
    <UiNotice v-if="writesReady === false" variant="warning" role="status">
      {{ t("account.writeCoordinationUnavailable") }}
    </UiNotice>
    <UiNotice v-if="conflict" variant="warning" role="status" data-testid="profile-conflict">
      {{ t("accountCenter.profileConflict") }}
    </UiNotice>
    <template v-if="conflict">
      <template v-if="conflictReady">
        <h3 class="account-panel__subtitle">{{ t("accountCenter.latestProfile") }}</h3>
        <dl class="account-facts">
          <div>
            <dt>{{ t("accountCenter.displayName") }}</dt>
            <dd>{{ latest.display_name }}</dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.bio") }}</dt>
            <dd>{{ latest.bio || t("accountCenter.emptyBio") }}</dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.avatar") }}</dt>
            <dd>{{ t(labels[latest.avatar_style]) }}</dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.college") }}</dt>
            <dd>{{ latest.college || t("accountCenter.notSet") }}</dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.major") }}</dt>
            <dd>{{ latest.major || t("accountCenter.notSet") }}</dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.className") }}</dt>
            <dd>{{ latest.class_name || t("accountCenter.notSet") }}</dd>
          </div>
          <div>
            <dt>{{ t("accountCenter.email") }}</dt>
            <dd>{{ latest.email }}</dd>
          </div>
        </dl>
      </template>
      <div class="account-actions">
        <UiButton
          variant="secondary"
          :disabled="!conflictReady"
          data-testid="profile-conflict-keep"
          @click="emit('keepDraft')"
        >
          {{ t("accountCenter.keepDraft") }}
        </UiButton>
        <UiButton
          variant="ghost"
          :disabled="!conflictReady"
          data-testid="profile-conflict-discard"
          @click="emit('discardDraft')"
        >
          {{ t("accountCenter.useLatest") }}
        </UiButton>
        <UiButton
          v-if="!conflictReady"
          variant="ghost"
          :loading="refreshing"
          @click="emit('reload')"
        >
          {{ t("accountCenter.retry") }}
        </UiButton>
      </div>
    </template>
    <!-- The avatar picker sits beside the fields so the preview stays in view while editing.
         头像选择器与字段并排，编辑时预览始终在视野内。 -->
    <form class="account-profile__form" novalidate @submit.prevent="canSave && emit('save')">
      <fieldset class="account-profile__avatar">
        <legend class="account-panel__subtitle">{{ t("accountCenter.avatar") }}</legend>
        <AccountAvatar :name="profile.display_name.trim()" :style-key="profile.avatar_style" />
        <UiRadioGroup
          name="profile-avatar-style"
          data-testid="profile-avatar-style"
          :options="options"
          :aria-label="t('accountCenter.avatar')"
          :model-value="profile.avatar_style"
          :disabled="blocked"
          @update:model-value="editStyle"
        />
      </fieldset>
      <div class="account-profile__fields">
        <UiField
          control-id="profile-display-name"
          :label="t('accountCenter.displayName')"
          :description="t('accountCenter.nameLength', { max: profileLimits.name })"
          :message="
            validationShown && issues.name
              ? t('accountCenter.invalidName', { max: profileLimits.name })
              : undefined
          "
          :validation="validationShown && issues.name ? 'error' : 'none'"
          required
        >
          <template #default="{ controlAttrs }">
            <UiInput
              v-bind="controlAttrs"
              id="profile-display-name"
              data-testid="profile-display-name"
              autocomplete="nickname"
              :disabled="blocked"
              :validation="validationShown && issues.name ? 'error' : 'none'"
              :aria-invalid="validationShown && issues.name ? true : undefined"
              :model-value="profile.display_name"
              @update:model-value="editName"
            />
          </template>
        </UiField>
        <UiField
          control-id="profile-bio"
          :label="t('accountCenter.bio')"
          :description="
            t('accountCenter.bioLength', {
              count: unicodeLength(profile.bio),
              max: profileLimits.bio,
            })
          "
          :message="
            validationShown && issues.bio
              ? t('accountCenter.invalidBio', { max: profileLimits.bio })
              : undefined
          "
          :validation="validationShown && issues.bio ? 'error' : 'none'"
        >
          <template #default="{ controlAttrs }">
            <UiTextarea
              v-bind="controlAttrs"
              id="profile-bio"
              data-testid="profile-bio"
              rows="4"
              :model-value="profile.bio"
              :disabled="blocked"
              :validation="validationShown && issues.bio ? 'error' : 'none'"
              :aria-invalid="validationShown && issues.bio ? true : undefined"
              @update:model-value="editBio"
            />
          </template>
        </UiField>
      </div>
      <AccountProfileDetails
        :profile="profile"
        :current-email="latest.email"
        :issues="issues"
        :verification="conflict ? undefined : verification"
        :codes="codes"
        :blocked="blocked"
        @change="emit('change', $event)"
        @request-code="emit('requestCode', $event)"
      />
      <div class="account-actions account-profile__actions">
        <UiButton type="submit" :disabled="!canSave" :loading="saving" data-testid="profile-save">
          {{
            codes.save.cooldown
              ? t("accountCenter.retrySave", { seconds: codes.save.cooldown })
              : t("accountCenter.save")
          }}
        </UiButton>
        <UiButton
          variant="ghost"
          type="button"
          :disabled="!dirty || saving || conflict"
          data-testid="profile-reset"
          @click="emit('reset')"
        >
          {{ t("accountCenter.reset") }}
        </UiButton>
      </div>
    </form>
    <UiNotice
      v-if="notice && notice !== 'writeCoordinationUnavailable'"
      :variant="notice === 'saved' ? 'success' : notice === 'saveUncertain' ? 'warning' : 'danger'"
      :role="notice === 'saved' ? 'status' : 'alert'"
      :data-code="notice"
      data-testid="profile-notice"
    >
      {{ t(`accountCenter.${notice}`) }}
    </UiNotice>
  </UiCard>
</template>
