<script setup lang="ts">
import { UiButton, UiField, UiInput, UiOTPInput } from "@neoverse-ui/vue";

const { t } = useSiteLocale();
defineProps<{
  running: string;
  cooldown: number;
  currentFlow: string;
  allowConditional: boolean;
}>();
defineEmits<{ request: []; verify: []; conditional: [] }>();
const email = defineModel<string>("email", { required: true });
const invitation = defineModel<string>("invitation", { required: true });
const code = defineModel<string>("code", { required: true });
</script>

<template>
  <section class="passkey-qa__section" aria-labelledby="passkey-qa-otp">
    <h2 id="passkey-qa-otp">{{ t("passkeyQa.otpTitle") }}</h2>
    <div class="passkey-qa__grid">
      <UiField :control-id="'qa-email'" :label="t('passkeyQa.email')">
        <UiInput
          id="qa-email"
          v-model="email"
          data-testid="qa-email"
          type="email"
          :autocomplete="allowConditional ? 'username webauthn' : 'email'"
        />
      </UiField>
      <UiField :control-id="'qa-invitation'" :label="t('passkeyQa.invitation')">
        <UiInput
          id="qa-invitation"
          v-model="invitation"
          data-testid="qa-invitation"
          type="password"
          autocomplete="off"
        />
      </UiField>
    </div>
    <div class="passkey-qa__actions">
      <UiButton
        data-testid="qa-request-code"
        variant="secondary"
        :disabled="Boolean(running) || cooldown > 0"
        :loading="running === 'request'"
        @click="$emit('request')"
      >
        {{
          cooldown > 0 ? t("account.resendIn", { seconds: cooldown }) : t("passkeyQa.requestCode")
        }}
      </UiButton>
    </div>
    <div v-if="currentFlow" class="passkey-qa__grid">
      <UiField :label="t('passkeyQa.code')">
        <UiOTPInput
          v-model="code"
          data-testid="qa-code"
          :length="6"
          mode="numeric"
          :aria-label="t('passkeyQa.code')"
          :digit-label="t('passkeyQa.codeDigit')"
        />
      </UiField>
    </div>
    <div class="passkey-qa__actions">
      <UiButton
        v-if="currentFlow"
        data-testid="qa-verify-code"
        :disabled="Boolean(running) || code.length !== 6"
        @click="$emit('verify')"
      >
        {{ t("passkeyQa.verifyCode") }}
      </UiButton>
    </div>
    <UiButton
      v-if="allowConditional"
      variant="ghost"
      :disabled="Boolean(running)"
      @click="$emit('conditional')"
    >
      {{ t("account.autofill") }}
    </UiButton>
    <p class="passkey-qa__hint">{{ t("account.emailHint") }}</p>
  </section>
</template>
