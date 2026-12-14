<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiCard,
  UiField,
  UiInput,
  UiNotice,
  UiSpinner,
} from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref } from "vue";
import { NuxtLink } from "#components";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import {
  resolvePulseContext,
  runActivityStepUp,
  submitPulseCheckIn,
} from "~/features/activity/api";
import {
  type ActivityPass,
  activityErrorKey,
  formatDateRange,
  type PulseScanContext,
} from "~/features/activity/types";
import { getAuthClient } from "~/features/auth/session/client";
import ActivityPassCard from "./ActivityPassCard.vue";
import "./activity.css";

const props = defineProps<{ slug: string }>();
const { locale, t } = useSiteLocale();
const auth = getAuthClient();

const loading = ref(true);
const submitting = ref(false);
const qrToken = ref("");
const codeInput = ref("");
const context = ref<PulseScanContext>();
const errorText = ref("");
const pass = ref<ActivityPass>();

const actorId = ref<string | undefined>(undefined);
let loadSeq = 0;
let unmounted = false;
let stopAuthSub: (() => void) | undefined;

function syncActor() {
  const snap = auth.getSnapshot();
  actorId.value = snap.status === "authenticated" ? snap.identity?.user_id : undefined;
}

function extractFragmentToken(): string {
  if (typeof window === "undefined") return "";
  const hash = window.location.hash;
  if (!hash.startsWith("#pulse=")) return "";
  const token = decodeURIComponent(hash.slice("#pulse=".length)).trim();
  // Immediately remove the ephemeral challenge from the URL bar without keeping it in history.
  // 立即从地址栏移除短期挑战片段，不留在浏览器历史或持久存储中。
  window.history.replaceState(null, "", window.location.pathname + window.location.search);
  return token;
}

async function fetchContext(opts?: { code?: string }) {
  const seq = ++loadSeq;
  const owner = actorId.value;
  loading.value = true;
  errorText.value = "";
  const payload = opts?.code
    ? { slug: props.slug, code: opts.code.trim() }
    : qrToken.value
      ? { slug: props.slug, qr_token: qrToken.value }
      : { slug: props.slug };
  const res = await resolvePulseContext(payload);
  if (unmounted || seq !== loadSeq || owner !== actorId.value) return;
  loading.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  context.value = res.data;
}

async function handleVerifyCode() {
  if (!codeInput.value.trim() || submitting.value) return;
  qrToken.value = "";
  await fetchContext({ code: codeInput.value });
}

async function handleCheckIn(usePasskey: boolean) {
  if (!context.value || submitting.value) return;
  const owner = actorId.value;
  submitting.value = true;
  errorText.value = "";
  const code = qrToken.value ? undefined : codeInput.value.trim() || undefined;
  const qr = qrToken.value || undefined;
  let stepUpId: string | undefined;
  if (usePasskey || context.value.require_passkey) {
    const step = await runActivityStepUp(
      "activity_checkin",
      "passkey",
      {
        activity_id: context.value.activity_id,
        checkpoint_id: context.value.checkpoint_id,
        qr_token: qr,
        code,
      },
      owner,
    );
    if (unmounted || owner !== actorId.value) {
      submitting.value = false;
      return;
    }
    if (!step.ok) {
      submitting.value = false;
      errorText.value = t(activityErrorKey(step.code));
      return;
    }
    stepUpId = step.data;
  }
  const res = await submitPulseCheckIn(
    {
      activity_id: context.value.activity_id,
      checkpoint_id: context.value.checkpoint_id,
      qr_token: qr,
      code,
      step_up_id: stepUpId,
    },
    owner,
  );
  if (unmounted || owner !== actorId.value) {
    submitting.value = false;
    return;
  }
  submitting.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    await fetchContext(code ? { code } : undefined);
    return;
  }
  pass.value = res.data;
}

onMounted(async () => {
  qrToken.value = extractFragmentToken();
  await auth.getSession().catch(() => {});
  syncActor();
  stopAuthSub = auth.subscribe(() => {
    const prev = actorId.value;
    syncActor();
    if (prev !== actorId.value) {
      pass.value = undefined;
      context.value = undefined;
      qrToken.value = "";
      codeInput.value = "";
      void fetchContext();
    }
  });
  await fetchContext();
});

onBeforeUnmount(() => {
  unmounted = true;
  stopAuthSub?.();
});
</script>

<template>
  <main class="activity-page" data-testid="pulse-checkin-page">
    <div>
      <UiAction :as="NuxtLink" :to="`/activities/${slug}`" variant="ghost" size="sm">
        {{ t("activity.backToCenter") }}
      </UiAction>
    </div>

    <header class="activity-hero">
      <h1>{{ t("activity.pulse.title") }}</h1>
    </header>

    <UiSpinner v-if="loading" :label="t('activity.loading')" />

    <template v-else-if="pass">
      <UiNotice variant="success" role="status" data-testid="pulse-checkin-success">
        {{ t("activity.pulse.success") }}
      </UiNotice>
      <ActivityPassCard :pass="pass" />
    </template>

    <UiCard v-else-if="context" class="activity-panel" surface="auto">
      <div class="activity-badges">
        <UiBadge variant="neutral">{{ t(`activity.category.${context.category}`) }}</UiBadge>
        <UiBadge variant="info">{{ context.checkpoint_title }}</UiBadge>
        <UiBadge
          :variant="
            context.session_status === 'open'
              ? 'success'
              : context.session_status === 'paused'
                ? 'warning'
                : 'neutral'
          "
        >
          {{ t(`activity.console.session.${context.session_status}`) }}
        </UiBadge>
        <UiBadge v-if="context.require_passkey" variant="warning">
          {{ t("activity.checkpoint.passkey") }}
        </UiBadge>
      </div>

      <h2>{{ context.activity_title }}</h2>
      <div class="activity-meta">
        <span>{{ formatDateRange(context.starts_at, context.ends_at, locale) }}</span>
        <span v-if="context.location">{{ context.location }}</span>
      </div>

      <UiNotice v-if="errorText" variant="warning" role="status" data-testid="pulse-checkin-error">
        {{ errorText }}
      </UiNotice>

      <template v-if="!context.authenticated">
        <UiNotice variant="info">{{ t("activity.pulse.signinRequired") }}</UiNotice>
        <div>
          <UiAction :as="NuxtLink" :to="TERMINAL_LOGIN_LINK" variant="primary">
            {{ t("account.signin") }}
          </UiAction>
        </div>
      </template>

      <template v-else>
        <div class="activity-meta">
          <strong>{{ context.user_display_name }}</strong> · {{ context.user_login_name }}
        </div>

        <UiNotice v-if="context.already_checked_in" variant="success">
          {{ t("activity.pulse.alreadyCheckedIn") }}
        </UiNotice>
        <UiNotice v-else-if="!context.eligible" variant="warning">
          {{ t("activity.pulse.notEligible") }}
        </UiNotice>

        <form
          v-if="!qrToken && context.allow_code && !context.already_checked_in"
          class="activity-filters"
          @submit.prevent="handleVerifyCode"
        >
          <UiField control-id="pulse-manual-code" :label="t('activity.pulse.codeLabel')">
            <template #default="{ controlAttrs }">
              <UiInput
                v-bind="controlAttrs"
                id="pulse-manual-code"
                v-model="codeInput"
                :placeholder="t('activity.pulse.codePlaceholder')"
                data-testid="pulse-code-input"
              />
            </template>
          </UiField>
          <UiButton type="submit" variant="secondary" data-testid="pulse-verify-code-btn">
            {{ t("activity.pulse.verifyCode") }}
          </UiButton>
        </form>

        <template v-if="!context.already_checked_in && context.eligible">
          <UiNotice v-if="context.challenge_valid" variant="success">
            {{ t("activity.pulse.challengeReady") }}
          </UiNotice>
          <UiNotice v-else-if="qrToken || codeInput" variant="warning">
            {{ t("activity.pulse.challengeExpired") }}
          </UiNotice>

          <div v-if="context.challenge_valid" class="activity-inline-actions">
            <UiButton
              v-if="!context.require_passkey"
              variant="primary"
              :loading="submitting"
              data-testid="pulse-confirm-btn"
              @click="handleCheckIn(false)"
            >
              {{ t("activity.pulse.confirmCheckIn") }}
            </UiButton>
            <UiButton
              :variant="context.require_passkey ? 'primary' : 'secondary'"
              :loading="submitting"
              data-testid="pulse-confirm-passkey-btn"
              @click="handleCheckIn(true)"
            >
              {{ t("activity.pulse.confirmPasskey") }}
            </UiButton>
          </div>
        </template>
      </template>
    </UiCard>

    <UiCard v-else class="activity-panel" surface="auto">
      <UiNotice variant="warning">{{ errorText || t("activity.notFound") }}</UiNotice>
    </UiCard>
  </main>
</template>
