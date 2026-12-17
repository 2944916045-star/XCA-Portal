<script setup lang="ts">
import { UiButton, UiField, UiInput } from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import AccountEditPanel from "~/components/account/AccountEditPanel.vue";
import { normalizedEmail } from "~/features/account/profile";
import type { AccountController } from "~/features/account/use-account";

const props = defineProps<{ account: AccountController; currentEmail: string; busy: boolean }>();
const { t } = useSiteLocale();
const {
  newEmail,
  emailTarget,
  codes,
  conflict,
  notice,
  saving,
  writesReady,
  requestCode,
  save,
  discard,
} = props.account;
const editing = ref(Boolean(newEmail.value));
const blocked = computed(
  () => props.busy || writesReady.value !== true || saving.value || conflict.value,
);
const canSave = computed(() => !blocked.value && Boolean(emailTarget.value) && codes.ready());
const error = computed(() => {
  if (!newEmail.value || emailTarget.value) return;
  return t(
    normalizedEmail(newEmail.value) === props.currentEmail
      ? "accountCenter.sameEmail"
      : "accountCenter.invalidEmail",
  );
});
const targets = computed(() =>
  (["current", "new"] as const).map((target) => ({ target, field: codes.fields[target] })),
);
watch(notice, (value) => {
  if (value === "saved") editing.value = false;
});
function close() {
  discard();
  editing.value = false;
}
</script>

<template>
  <AccountEditPanel
    :account="account"
    :saved-label="t('accountCenter.emailChanged')"
    data-testid="account-email"
  >
    <div class="account-email__header">
      <div class="account-email__identity">
        <h2 class="account-panel__title">{{ t("accountCenter.email") }}</h2>
        <p class="account-panel__hint" data-testid="account-current-email">{{ currentEmail }}</p>
      </div>
      <UiButton
        v-if="!editing"
        variant="secondary"
        :disabled="blocked"
        data-testid="email-change"
        @click="editing = true"
      >
        {{ t("accountCenter.changeEmail") }}
      </UiButton>
    </div>
    <form v-if="editing" class="account-email__form" novalidate @submit.prevent="canSave && save()">
      <p class="account-panel__hint">{{ t("accountCenter.verifyBoth") }}</p>
      <UiField
        v-slot="{ controlAttrs }"
        control-id="profile-email"
        :label="t('accountCenter.newEmail')"
        :validation="error ? 'error' : 'none'"
        :message="error"
        required
      >
        <UiInput
          v-bind="controlAttrs"
          v-model="newEmail"
          type="email"
          data-testid="profile-email"
          autocomplete="off"
          :disabled="blocked"
          :validation="error ? 'error' : 'none'"
        />
      </UiField>
      <div v-if="!conflict" class="account-email__codes">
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
          <div class="account-email__code">
            <UiInput
              v-bind="controlAttrs"
              :data-testid="`profile-${target}-code`"
              autocomplete="one-time-code"
              inputmode="numeric"
              maxlength="6"
              pattern="[0-9]{6}"
              :placeholder="t('accountCenter.codePlaceholder')"
              :model-value="field.code"
              :disabled="blocked || !field.flowId || field.sending"
              @update:model-value="codes.edit(target, $event)"
            />
            <UiButton
              type="button"
              variant="secondary"
              :data-testid="`profile-${target}-send`"
              :loading="field.sending"
              :disabled="blocked || codes.sending || field.cooldown > 0 || !emailTarget"
              @click="requestCode(target)"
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
      </div>
      <div class="account-actions">
        <UiButton type="submit" :disabled="!canSave" :loading="saving" data-testid="email-save">
          {{
            codes.save.cooldown
              ? t("accountCenter.retrySave", { seconds: codes.save.cooldown })
              : t("accountCenter.confirmEmail")
          }}
        </UiButton>
        <UiButton type="button" variant="ghost" :disabled="saving || conflict" @click="close">
          {{ t("interaction.cancel") }}
        </UiButton>
      </div>
    </form>
  </AccountEditPanel>
</template>

<style scoped>
.account-email__header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--neoverse-space-3);
}
.account-email__identity {
  display: grid;
  gap: var(--neoverse-space-1);
  overflow-wrap: anywhere;
}
.account-email__form,
.account-email__codes {
  display: grid;
  align-items: start;
  gap: var(--neoverse-space-4);
  min-inline-size: 0;
}
.account-email__codes {
  grid-template-columns: repeat(auto-fit, minmax(min(20rem, 100%), 1fr));
}
.account-email__code {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: var(--neoverse-space-2);
}
</style>
