<script setup lang="ts">
import { UiButton, UiTag } from "@neoverse-ui/vue";
import type { PasskeySummary } from "~/features/auth/passkey/workflow";

defineProps<{
  credentials?: readonly PasskeySummary[];
  running: boolean;
  readOnly: boolean;
  state: "idle" | "loading" | "ready" | "unavailable";
  embedded: boolean;
}>();
const emit = defineEmits<{ revoke: [id: string]; refresh: [] }>();
const { locale, t } = useSiteLocale();

function format(value: string | null): string {
  return value
    ? new Intl.DateTimeFormat(locale.value).format(new Date(value))
    : t("passkeyQa.never");
}
</script>

<template>
  <section class="passkey-qa__section" aria-labelledby="passkey-qa-credentials">
    <div class="passkey-qa__section-heading">
      <h2 id="passkey-qa-credentials">
        {{ t(embedded ? "accountCenter.passkeyInventory" : "passkeyQa.credentials") }}
      </h2>
      <UiButton
        data-testid="qa-refresh"
        variant="ghost"
        size="sm"
        :disabled="running"
        :loading="state === 'loading'"
        @click="emit('refresh')"
      >
        {{ t("passkeyQa.refresh") }}
      </UiButton>
    </div>
    <p v-if="!credentials" class="passkey-qa__hint" role="status">
      {{
        t(
          state === "unavailable"
            ? "accountCenter.passkeysUnavailable"
            : "accountCenter.checkingPasskeys",
        )
      }}
    </p>
    <p v-else-if="credentials.length === 0" class="passkey-qa__hint" data-testid="qa-empty">
      {{ t(embedded ? "accountCenter.passkeyEmpty" : "passkeyQa.empty") }}
    </p>
    <ul v-else class="passkey-qa__credentials">
      <li
        v-for="credential in credentials"
        :key="credential.id"
        class="passkey-qa__credential"
        data-testid="qa-credential"
      >
        <div>
          <code class="passkey-qa__id">{{ credential.id }}</code>
          <p class="passkey-qa__meta">
            {{ t("passkeyQa.created") }} {{ format(credential.created_at) }}
          </p>
          <p class="passkey-qa__meta">
            {{ t("passkeyQa.lastUsed") }} {{ format(credential.last_used_at) }}
          </p>
          <p class="passkey-qa__meta passkey-qa__tags">
            <span>{{ t("passkeyQa.backup") }}</span>
            <UiTag :variant="credential.backup_eligible ? 'info' : 'neutral'" size="sm">
              {{
                credential.backup_eligible
                  ? t("passkeyQa.backupEligible")
                  : t("passkeyQa.backupLocal")
              }}
            </UiTag>
            <UiTag :variant="credential.backup_state ? 'success' : 'neutral'" size="sm">
              {{ credential.backup_state ? t("passkeyQa.backedUp") : t("passkeyQa.notBackedUp") }}
            </UiTag>
          </p>
        </div>
        <UiButton
          data-testid="qa-revoke"
          :data-credential="credential.id"
          variant="secondary"
          size="sm"
          :disabled="running || readOnly"
          @click="emit('revoke', credential.id)"
        >
          {{ t("passkeyQa.revoke") }}
        </UiButton>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.passkey-qa__hint,
.passkey-qa__meta {
  color: var(--neoverse-color-text-muted);
  font-size: var(--neoverse-font-size-sm);
}
.passkey-qa__tags {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--neoverse-space-2);
}
.passkey-qa__credentials {
  display: grid;
  gap: var(--neoverse-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
.passkey-qa__credential {
  display: flex;
  flex-wrap: wrap;
  gap: var(--neoverse-space-4);
  align-items: flex-start;
  justify-content: space-between;
  overflow-wrap: anywhere;
  padding: var(--neoverse-space-3);
  border: var(--neoverse-border-width-thin) solid var(--neoverse-color-border-default);
  border-radius: var(--neoverse-radius-md);
}
</style>
