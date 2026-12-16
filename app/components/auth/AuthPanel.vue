<script setup lang="ts">
import { UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import AuthEmailForm from "~/components/auth/AuthEmailForm.vue";
import AuthSessionStatus from "~/components/auth/AuthSessionStatus.vue";
import PasskeyCredentialList from "~/components/auth/PasskeyCredentialList.vue";
import { usePasskeyInventory } from "~/composables/usePasskeyInventory";
import {
  getPasskeyWorkflow,
  type PasskeyManagementErrorCode,
  type PasskeyOperationOutcome,
  type PasskeyPhaseListener,
  type PasskeyWorkflow,
} from "~/features/auth/passkey/workflow";
import { type AuthSnapshot, getAuthClient } from "~/features/auth/session/client";
import type { MessageKey } from "~/i18n";
import "./auth-panel.css";

const {
  capabilities,
  checkingCapabilities,
  signedInWith,
  qa = false,
  embedded = false,
} = defineProps<{
  capabilities?: { management: boolean; authentication: boolean };
  checkingCapabilities?: boolean;
  signedInWith?: string;
  qa?: boolean;
  embedded?: boolean;
}>();

const emit = defineEmits<{ busy: [value: boolean]; recovery: [value: boolean]; retry: [] }>();
const { t } = useSiteLocale();
const email = ref("");
const invitation = ref("");
const code = ref("");
const snapshot = ref<AuthSnapshot>({
  status: "unknown",
  identity: null,
  needsReconciliation: false,
});
const inventory = usePasskeyInventory(
  () => (snapshot.value.status === "authenticated" ? snapshot.value.identity?.user_id : undefined),
  () => capabilities?.management === true,
);
const { credentials, state: credentialState } = inventory;
const supported = ref<boolean>();
const writesReady = ref<boolean>();
const conditionalAvailable = ref(false);
const loginMethod = ref<"choice" | "email">("choice");
const cooldown = ref(0);
const activationGuide = ref(false);
let cooldownTimer: ReturnType<typeof setInterval> | undefined;
const running = ref("");
watch(running, (name) => emit("busy", Boolean(name)), { flush: "sync" });
const cancelable = ref(false);
const notice = ref<{ tone: "error" | "success" | "info"; key: MessageKey; code?: string }>();
const workflow = shallowRef<PasskeyWorkflow>();
const cancelController = shallowRef<AbortController>();
let unsubscribe = () => {};
let stop = () => {};

const errorKeys: Record<PasskeyManagementErrorCode, MessageKey> = {
  unsupported: "passkeyQa.error.unsupported",
  cancelled: "passkeyQa.error.cancelled",
  invalid: "passkeyQa.error.invalid",
  security: "passkeyQa.error.security",
  network: "passkeyQa.error.network",
  already_authenticated: "account.alreadyAuthenticated",
  recovery_otp_required: "account.recoveryOtpRequired",
  authentication_required: "passkeyQa.error.authenticationRequired",
  recent_otp_required: "passkeyQa.error.recentOtpRequired",
  invalid_request: "passkeyQa.error.invalidRequest",
  invalid_or_expired_code: "passkeyQa.error.invalidCode",
  invalid_or_expired_registration: "passkeyQa.error.invalidRegistration",
  invalid_or_expired_step_up: "account.invalidStepUp",
  invalid_or_expired_authentication: "passkeyQa.error.invalidAuthentication",
  credential_exists: "passkeyQa.error.credentialExists",
  credential_not_found: "passkeyQa.error.credentialNotFound",
  operation_abandoned: "passkeyQa.error.operationAbandoned",
  rate_limited: "passkeyQa.error.rateLimited",
  service_unavailable: "passkeyQa.error.unavailable",
  write_coordination_unavailable: "account.writeCoordinationUnavailable",
};

function showError(code: PasskeyManagementErrorCode) {
  if (code === "write_coordination_unavailable") {
    writesReady.value = false;
    return;
  }
  notice.value = { tone: "error", key: errorKeys[code], code };
}

function showNotice(key: MessageKey, tone: "success" | "info" = "success") {
  notice.value = { tone, key };
}

function outcomeNotice(outcome: PasskeyOperationOutcome | "failed") {
  if (outcome === "registration_revoked")
    showNotice("passkeyQa.outcome.registrationRevoked", "info");
  else if (outcome === "revocation_committed")
    showNotice("passkeyQa.outcome.revocationCommitted", "info");
  else if (outcome === "failed") showNotice("passkeyQa.outcome.pending", "info");
}

async function loadCredentials(explicit = false) {
  const error = await inventory.load();
  if (explicit && error && error !== "authentication_required") showError(error);
}

async function withCeremony(
  name: string,
  task: (signal: AbortSignal, onPhase: PasskeyPhaseListener) => Promise<void>,
) {
  if (running.value || writesReady.value !== true) return;
  running.value = name;
  cancelable.value = true;
  notice.value = undefined;
  const controller = new AbortController();
  cancelController.value = controller;
  try {
    await task(controller.signal, (phase) => {
      cancelable.value = phase !== "submit";
    });
  } catch (error) {
    showError(
      error instanceof DOMException && error.name === "AbortError" ? "cancelled" : "network",
    );
  } finally {
    if (cancelController.value === controller) cancelController.value = undefined;
    running.value = "";
    cancelable.value = false;
  }
}

function syncCooldown() {
  cooldown.value = getAuthClient().codeRetryAfter(email.value);
}

watch(email, syncCooldown);

async function requestCodeWithFlow() {
  if (!email.value.trim()) return showError("invalid_request");
  if (running.value || cooldown.value || snapshot.value.status !== "guest") return;
  await withCeremony("request", async (signal, phase) => {
    phase("submit");
    const result = await getAuthClient().requestCode(
      {
        email: email.value.trim(),
        ...(invitation.value.trim() ? { invitation: invitation.value.trim() } : {}),
      },
      signal,
    );
    syncCooldown();
    if (!result.ok) return showError(result.code);
    flowForActivation = Boolean(invitation.value.trim());
    currentFlow.value = result.value.flow_id;
    code.value = "";
    showNotice("auth.codeSent", "info");
  });
}

async function verifyCode() {
  if (running.value || snapshot.value.status !== "guest") return;
  if (!currentFlow.value || !/^\d{6}$/.test(code.value.trim())) {
    return showError("invalid_request");
  }
  await withCeremony("verify", async (signal, phase) => {
    phase("submit");
    const result = await getAuthClient().verifyCode(
      {
        flow_id: currentFlow.value,
        code: code.value.trim(),
      },
      signal,
    );
    if (!result.ok) return showError(result.code);
    activationGuide.value =
      flowForActivation && Boolean(capabilities?.management && supported.value);
    flowForActivation = false;
    currentFlow.value = "";
    code.value = "";
    invitation.value = "";
    email.value = "";
    showNotice("passkeyQa.notice.otpLoggedIn");
  });
}

// Keep the opaque request ID in memory for the current tab only.
// 不透明的请求 ID 只保留在当前标签页内存中。
const currentFlow = ref("");
let flowForActivation = false;

async function register() {
  if (!workflow.value) return;
  await withCeremony("register", async (signal, onPhase) => {
    if (!workflow.value) return;
    let result = await workflow.value.register(signal, onPhase);
    if (
      !result.ok &&
      result.code === "recent_otp_required" &&
      (credentials.value?.length ?? 0) > 0
    ) {
      const grant = await workflow.value.stepUp("register", signal, onPhase);
      if (!grant.ok) return showError(grant.code);
      result = await workflow.value.register(signal, onPhase, grant.value);
    }
    if (!result.ok) return showError(result.code);
    showNotice("passkeyQa.notice.registered");
    await loadCredentials();
  });
}

async function login(conditional = false) {
  if (!workflow.value || snapshot.value.status !== "guest" || !supported.value) return;
  await withCeremony("login", async (signal, onPhase) => {
    if (conditional) document.getElementById("qa-email")?.focus();
    const result = await workflow.value?.login(
      signal,
      onPhase,
      conditional ? "conditional" : undefined,
    );
    if (!result) return;
    if (!result.ok) {
      if (result.code === "already_authenticated") await getAuthClient().getSession(signal);
      return showError(result.code);
    }
    showNotice("passkeyQa.notice.loggedIn");
    await loadCredentials();
  });
}

async function revoke(id: string) {
  if (!workflow.value) return;
  await withCeremony("revoke", async (signal, onPhase) => {
    if (!workflow.value) return;
    onPhase("submit");
    let result = await workflow.value.revoke(id, signal);
    if (!result.ok && result.code === "recent_otp_required") {
      if ((credentials.value?.length ?? 0) === 1) return showError("recovery_otp_required");
      if (supported.value) {
        const grant = await workflow.value.stepUp("revoke", signal, onPhase);
        if (!grant.ok) return showError(grant.code);
        result = await workflow.value.revoke(id, signal, grant.value);
      }
    }
    if (!result.ok) return showError(result.code);
    showNotice("passkeyQa.notice.revoked");
    await loadCredentials();
  });
}

async function logout(next: "choice" | "email" = "choice") {
  if (running.value || snapshot.value.status !== "authenticated") return;
  await withCeremony("logout", async (signal, phase) => {
    phase("submit");
    if (embedded && next === "email") emit("recovery", true);
    const result = await getAuthClient().logout(signal);
    if (!result.ok) {
      if (embedded) emit("recovery", false);
      return showError(result.code);
    }
    inventory.reset();
    loginMethod.value = next;
    activationGuide.value = false;
    showNotice("passkeyQa.notice.loggedOut");
  });
}

function cancel() {
  cancelController.value?.abort();
}

onMounted(async () => {
  const auth = getAuthClient();
  workflow.value = getPasskeyWorkflow();
  supported.value = workflow.value.supported();
  void workflow.value.conditionalAvailable().then((available) => {
    conditionalAvailable.value = available;
  });
  unsubscribe = auth.subscribe((next) => {
    const prior = snapshot.value.identity?.user_id;
    snapshot.value = next;
    if (next.status === "guest" || prior !== next.identity?.user_id) inventory.reset();
    if (next.status === "authenticated" && next.identity?.user_id !== prior) {
      // A sibling tab may have completed authentication while this ceremony was idle.
      // 另一标签页可能在本标签页等待期间完成认证。
      if (running.value === "login" && cancelable.value) cancel();
      if (running.value !== "verify" && running.value !== "login") {
        currentFlow.value = "";
        flowForActivation = false;
        code.value = "";
        invitation.value = "";
        email.value = "";
      }
      void loadCredentials();
    }
  });
  snapshot.value = auth.getSnapshot();
  stop = auth.start();
  cooldownTimer = setInterval(syncCooldown, 250);
  if (snapshot.value.status === "authenticated") void loadCredentials();
  syncCooldown();
  writesReady.value = await auth.canCoordinateWrites();
  if (writesReady.value) outcomeNotice(await workflow.value.settle());
});

watch(
  () => capabilities?.management,
  (available) => {
    if (available) void loadCredentials();
    else inventory.reset();
  },
);

onBeforeUnmount(() => {
  emit("busy", false);
  if (cooldownTimer !== undefined) clearInterval(cooldownTimer);
  cancelController.value?.abort();
  unsubscribe();
  stop();
});

if (!embedded) {
  useSeoMeta({
    title: () => t(qa ? "passkeyQa.title" : "account.title"),
    robots: "noindex,nofollow",
  });
}
</script>

<template>
  <section
    class="passkey-qa"
    :class="embedded ? 'passkey-qa--embedded' : 'page-container'"
    :data-web-authn="supported === undefined ? 'checking' : supported ? 'supported' : 'unsupported'"
  >
    <UiCard
      as="article"
      surface="auto"
      class="passkey-qa__card"
      :aria-labelledby="embedded ? 'workspace-title' : 'passkey-qa-title'"
    >
      <header v-if="!embedded" class="passkey-qa__header">
        <p v-if="qa" class="passkey-qa__flag">{{ t("passkeyQa.optIn") }}</p>
        <h1 id="passkey-qa-title">{{ t(qa ? "passkeyQa.title" : "account.title") }}</h1>
        <p class="passkey-qa__hint">
          {{ t(qa ? "passkeyQa.description" : "account.description") }}
        </p>
      </header>

      <UiNotice
        v-if="
          supported === false && (qa || capabilities?.authentication || capabilities?.management)
        "
        class="passkey-qa__unsupported"
        variant="danger"
        role="alert"
      >
        {{ t("passkeyQa.error.unsupported") }}
      </UiNotice>

      <AuthSessionStatus
        :snapshot="snapshot"
        :signed-in-with="signedInWith"
        :running="Boolean(running)"
        :writes-ready="writesReady"
        :qa="qa"
        @refresh="getAuthClient().getSession()"
        @logout="logout()"
      />

      <section
        v-if="qa && snapshot.status === 'guest' && writesReady === true"
        class="passkey-qa__section"
        aria-labelledby="auth-method-title"
      >
        <h2 id="auth-method-title">{{ t("account.method") }}</h2>
        <div class="passkey-qa__actions">
          <UiButton
            v-if="capabilities?.authentication && supported"
            data-testid="qa-login"
            :disabled="Boolean(running)"
            :loading="running === 'login'"
            @click="login()"
          >
            {{ t("passkeyQa.login") }}
          </UiButton>
          <UiButton
            v-if="loginMethod !== 'email'"
            data-testid="qa-choose-email"
            variant="secondary"
            :disabled="Boolean(running)"
            @click="loginMethod = 'email'"
          >
            {{ t("account.emailMethod") }}
          </UiButton>
        </div>
      </section>

      <AuthEmailForm
        v-if="qa && snapshot.status === 'guest' && writesReady === true && loginMethod === 'email'"
        v-model:email="email"
        v-model:invitation="invitation"
        v-model:code="code"
        :running="running"
        :cooldown="cooldown"
        :current-flow="currentFlow"
        :allow-conditional="Boolean(capabilities?.authentication && conditionalAvailable)"
        @request="requestCodeWithFlow"
        @verify="verifyCode"
        @conditional="login(true)"
      />

      <AccountReveal
        v-if="snapshot.status === 'authenticated' && (embedded || capabilities?.management)"
        :loading="!!checkingCapabilities"
        :label="t('accountCenter.checkingPasskeys')"
        variant="details"
      >
        <section class="passkey-qa__section" aria-labelledby="passkey-qa-passkey">
          <div class="passkey-qa__section-heading">
            <h2 id="passkey-qa-passkey">
              {{ t(embedded ? "accountCenter.passkey" : "passkeyQa.passkeyTitle") }}
            </h2>
            <UiButton
              v-if="capabilities?.management"
              data-testid="qa-register"
              :disabled="!supported || writesReady !== true || Boolean(running)"
              :loading="running === 'register'"
              @click="register"
            >
              {{ t(embedded ? "accountCenter.passkeyRegister" : "passkeyQa.register") }}
            </UiButton>
          </div>
          <UiNotice v-if="activationGuide" variant="info">{{
            t("account.activationGuide")
          }}</UiNotice>
          <p v-if="capabilities?.management === false" class="passkey-qa__hint" role="status">
            {{ t("accountCenter.passkeyManagementOff") }}
          </p>
          <div v-else-if="!capabilities?.management" class="passkey-qa__actions">
            <span role="status">{{ t("accountCenter.passkeyCheckFailed") }}</span>
            <UiButton variant="secondary" size="sm" @click="emit('retry')">
              {{ t("accountCenter.retry") }}
            </UiButton>
          </div>
          <p v-else-if="qa" class="passkey-qa__hint">{{ t("passkeyQa.cancelHint") }}</p>
        </section>

        <PasskeyCredentialList
          v-if="capabilities?.management"
          :credentials="credentials"
          :state="credentialState"
          :running="Boolean(running)"
          :read-only="writesReady !== true"
          :embedded="embedded"
          @refresh="loadCredentials(true)"
          @revoke="revoke"
        />
      </AccountReveal>

      <UiButton
        v-if="
          snapshot.status === 'authenticated' &&
          (notice?.code === 'recent_otp_required' || notice?.code === 'recovery_otp_required')
        "
        variant="secondary"
        :disabled="Boolean(running) || writesReady !== true"
        @click="logout('email')"
      >
        {{ t("account.otpRecovery") }}
      </UiButton>

      <UiButton
        v-if="running && cancelable && cancelController"
        data-testid="qa-cancel"
        variant="ghost"
        @click="cancel"
      >
        {{ t("passkeyQa.cancel") }}
      </UiButton>

      <UiNotice
        v-if="notice"
        class="passkey-qa__notice"
        data-testid="qa-message"
        :data-code="notice.code"
        :data-tone="notice.tone"
        :variant="notice.tone === 'error' ? 'danger' : notice.tone"
        :role="notice.tone === 'error' ? 'alert' : 'status'"
        aria-live="polite"
      >
        {{ t(notice.key) }}
      </UiNotice>
    </UiCard>
  </section>
</template>
