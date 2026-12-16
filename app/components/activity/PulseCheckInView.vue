<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiCard,
  UiField,
  UiInput,
  UiNotice,
  UiSpinner,
} from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { NuxtLink } from "#components";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import {
  getPublicActivity,
  resolvePulseContext,
  runActivityStepUp,
  submitPulseCheckIn,
} from "~/features/activity/api";
import { useActivityCategories } from "~/features/activity/categories";
import { checkInBlock, parsePulseQR } from "~/features/activity/participation";
import {
  type ActivityPass,
  activityErrorKey,
  formatDateRange,
  type PulseScanContext,
} from "~/features/activity/types";
import { useActivityViewer } from "~/features/activity/viewer";
import type { MessageKey } from "~/i18n";
import ActivityPassCard from "./ActivityPassCard.vue";
import PulseScanner from "./PulseScanner.vue";
import "./activity.css";

type Challenge = { qr_token: string } | { code: string };
const props = defineProps<{ slug: string; checkpoint?: string }>();
const { locale, t } = useSiteLocale();
const { categoryNames } = useActivityCategories();
const loading = ref(true);
const submitting = ref(false);
const codeInput = ref("");
const context = ref<PulseScanContext>();
const verified = ref<Challenge>();
const blocked = ref<MessageKey>();
const error = ref<MessageKey>();
const pass = ref<ActivityPass>();
const retryRegistration = computed(
  () =>
    blocked.value === "activity.pulse.registerFirst" ||
    blocked.value === "activity.pulse.registrationCancelled",
);
let sequence = 0;
let expires: number | undefined;
let initialQR: Challenge | undefined;

onMounted(() => {
  if (!window.location.hash.startsWith("#pulse=")) return;
  const { href, origin, pathname, search } = window.location;
  window.history.replaceState(null, "", pathname + search);
  const qr = parsePulseQR(href, origin);
  if (qr?.slug === props.slug) initialQR = { qr_token: qr.token };
  else error.value = "activity.scan.invalid";
});

const actorId = useActivityViewer(() => {
  pass.value = undefined;
  context.value = undefined;
  codeInput.value = "";
  submitting.value = false;
  void load(initialQR, sequence === 0 ? error.value : undefined);
  initialQR = undefined;
});

function resetChallenge() {
  window.clearTimeout(expires);
  verified.value = undefined;
  error.value = undefined;
  codeInput.value = "";
}

async function eligibilityIssue(scan: PulseScanContext): Promise<MessageKey> {
  const detail = await getPublicActivity(props.slug);
  if (!detail.ok) return activityErrorKey(detail.code);
  if (!detail.data.eligible_for_register) return "activity.memberRequired";
  const cp = detail.data.checkpoints.find((item) => item.id === scan.checkpoint_id);
  const now = Date.parse(scan.server_now);
  if (cp?.opens_at && Date.parse(cp.opens_at) > now) return "activity.pulse.early";
  if (cp?.closes_at && Date.parse(cp.closes_at) < now) return "activity.pulse.ended";
  return "activity.pulse.notEligible";
}

async function load(challenge?: Challenge, feedback?: MessageKey) {
  const seq = ++sequence;
  resetChallenge();
  loading.value = true;
  const res = await resolvePulseContext({
    slug: props.slug,
    checkpoint_id: props.checkpoint,
    ...challenge,
  });
  if (seq !== sequence) return;
  if (!res.ok) {
    loading.value = false;
    error.value = activityErrorKey(res.code);
    if (res.status === 401 || res.status === 403 || res.status === 404) context.value = undefined;
    return;
  }
  const scan = res.data;
  context.value = scan;
  blocked.value = checkInBlock(scan);
  if (!actorId.value && !blocked.value) blocked.value = "activity.pulse.signinRequired";
  if (blocked.value === "activity.pulse.notEligible") {
    const reason = await eligibilityIssue(scan);
    if (seq !== sequence) return;
    blocked.value = reason;
  }
  loading.value = false;
  if (blocked.value) return;
  error.value = feedback;
  if (!challenge) return;
  if (!scan.challenge_valid) {
    error.value =
      "qr_token" in challenge && !scan.allow_qr
        ? "activity.scan.disabled"
        : "activity.pulse.challengeExpired";
    return;
  }
  verified.value = challenge;
  if (scan.expires_at) {
    expires = window.setTimeout(() => {
      verified.value = undefined;
      error.value = "activity.pulse.challengeExpired";
    }, Date.parse(scan.expires_at) - Date.parse(scan.server_now));
  }
}

function verifyCode() {
  const code = codeInput.value.trim().toUpperCase();
  if (!/^[2-9A-HJKMNP-Z]{6}$/.test(code.replace(/[ -]/g, ""))) {
    error.value = "activity.pulse.invalidCode";
    return;
  }
  void load({ code });
}

async function handleCheckIn(usePasskey: boolean) {
  const scan = context.value;
  const challenge = verified.value;
  const owner = actorId.value;
  if (!scan || !challenge || !owner || submitting.value || blocked.value) return;
  submitting.value = true;
  error.value = undefined;
  const seq = sequence;
  const payload = {
    activity_id: scan.activity_id,
    checkpoint_id: scan.checkpoint_id,
    ...challenge,
  };
  let stepUpId: string | undefined;
  if (usePasskey || scan.require_passkey) {
    const step = await runActivityStepUp("activity_checkin", "passkey", payload, owner);
    if (seq !== sequence) return;
    if (!step.ok || !verified.value) {
      submitting.value = false;
      if (!step.ok && step.code === "invalid_or_expired_challenge")
        await load(undefined, "activity.pulse.challengeExpired");
      else if (!step.ok) error.value = activityErrorKey(step.code);
      return;
    }
    stepUpId = step.data;
  }
  const res = await submitPulseCheckIn({ ...payload, step_up_id: stepUpId }, owner);
  if (seq !== sequence) return;
  submitting.value = false;
  resetChallenge();
  if (res.ok) pass.value = res.data;
  else await load(undefined, activityErrorKey(res.code));
}

onBeforeUnmount(() => {
  sequence++;
  window.clearTimeout(expires);
});
</script>

<template>
  <div class="activity-page pulse-checkin" data-testid="pulse-checkin-page">
    <div>
      <UiAction :as="NuxtLink" :to="`/activities/${slug}`" variant="ghost" size="sm">{{
        t("activity.backToDetail")
      }}</UiAction>
    </div>
    <header class="activity-hero" aria-live="polite">
      <h1 v-if="pass" data-testid="pulse-checkin-success">{{ t("activity.pulse.success") }}</h1>
      <h1 v-else>{{ t("activity.pulse.title") }}</h1>
    </header>
    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <ActivityPassCard v-else-if="pass" :pass="pass" />
    <UiCard v-else class="activity-panel" surface="auto">
      <header v-if="context" class="activity-heading">
        <div class="activity-meta">
          <strong>{{ context.checkpoint_title }}</strong>
          <span>{{ t(`activity.console.session.${context.session_status}`) }}</span>
        </div>
        <h2>{{ context.activity_title }}</h2>
        <div class="activity-meta">
          <span>{{ categoryNames(context.categories) }}</span>
          <span>{{ formatDateRange(context.starts_at, context.ends_at, locale) }}</span>
          <span v-if="context.location">{{ context.location }}</span>
        </div>
        <div v-if="context.authenticated" class="activity-meta">
          <span>
            {{ t("activity.pass.participant") }} · {{ context.user_display_name }}
            <template v-if="context.user_login_name">({{ context.user_login_name }})</template>
          </span>
          <span v-if="context.require_passkey">{{ t("activity.checkpoint.passkey") }}</span>
        </div>
      </header>
      <UiNotice v-if="error" variant="warning" role="alert" data-testid="pulse-checkin-error">{{
        t(error)
      }}</UiNotice>
      <template v-if="!context || blocked">
        <UiNotice
          v-if="context && blocked"
          :variant="context.already_checked_in ? 'success' : 'info'"
          role="status"
          >{{
            t(blocked)
          }}</UiNotice
        >
        <div class="activity-inline-actions">
          <UiAction v-if="!actorId" :as="NuxtLink" :to="TERMINAL_LOGIN_LINK" variant="primary">{{
            t("account.signin")
          }}</UiAction>
          <UiAction
            v-else-if="retryRegistration"
            :as="NuxtLink"
            :to="`/activities/${slug}`"
            variant="primary"
            >{{
              t("activity.backToDetail")
            }}</UiAction
          >
          <UiButton v-if="!context?.already_checked_in" variant="secondary" @click="load()">{{
            t("activity.refreshStatus")
          }}</UiButton>
        </div>
      </template>
      <template v-else-if="verified">
        <UiNotice variant="success" role="status">{{
          t("activity.pulse.challengeReady")
        }}</UiNotice>
        <div class="activity-inline-actions">
          <UiButton
            v-if="!context.require_passkey"
            :loading="submitting"
            data-testid="pulse-confirm-btn"
            @click="handleCheckIn(false)"
            >{{
              t("activity.pulse.confirmCheckIn")
            }}</UiButton
          >
          <UiButton
            :variant="context.require_passkey ? 'primary' : 'secondary'"
            :loading="submitting"
            data-testid="pulse-confirm-passkey-btn"
            @click="handleCheckIn(true)"
            >{{
              t("activity.pulse.confirmPasskey")
            }}</UiButton
          >
          <UiButton variant="ghost" :disabled="submitting" @click="resetChallenge">{{
            t("activity.pulse.startOver")
          }}</UiButton>
        </div>
      </template>
      <template v-else-if="!submitting">
        <section v-if="context.allow_qr" class="activity-section">
          <h3>{{ t("activity.scan.title") }}</h3>
          <PulseScanner :slug="slug" @scanned="(_, token) => load({ qr_token: token })" />
        </section>
        <form v-if="context.allow_code" class="activity-section" @submit.prevent="verifyCode">
          <div class="activity-control-row">
            <UiField
              v-slot="{ controlAttrs }"
              control-id="pulse-manual-code"
              :label="t('activity.pulse.codeLabel')"
            >
              <UiInput
                v-bind="controlAttrs"
                v-model="codeInput"
                :placeholder="t('activity.pulse.codePlaceholder')"
                autocomplete="off"
                autocapitalize="characters"
                :spellcheck="false"
                data-testid="pulse-code-input"
                @update:model-value="error = undefined"
              />
            </UiField>
            <UiButton type="submit" variant="secondary" data-testid="pulse-verify-code-btn">{{
              t("activity.pulse.verifyCode")
            }}</UiButton>
          </div>
        </form>
      </template>
    </UiCard>
  </div>
</template>
