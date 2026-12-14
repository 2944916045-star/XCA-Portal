<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiCard,
  UiNotice,
  UiProgress,
  UiSelect,
  UiSpinner,
  UiStatCard,
} from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { NuxtLink } from "#components";
import {
  controlPulseSession,
  getPublicActivity,
  getPulseConsole,
  revokePulseProjectionToken,
  rotatePulseProjectionToken,
} from "~/features/activity/api";
import {
  activityErrorKey,
  formatDateTime,
  type PulseConsoleState,
} from "~/features/activity/types";
import { getAuthClient } from "~/features/auth/session/client";
import PulseAttendancePanel from "./PulseAttendancePanel.vue";
import PulseCountdownRing from "./PulseCountdownRing.vue";
import PulseQRCode from "./PulseQRCode.vue";
import "./activity.css";

const props = defineProps<{ slug: string }>();
const { locale, t } = useSiteLocale();
const auth = getAuthClient();

const activityId = ref("");
const checkpointId = ref("");
const consoleState = ref<PulseConsoleState>();
const loading = ref(true);
const offline = ref(false);
const errorText = ref("");
const busy = ref(false);
const projectionLink = ref("");
const copied = ref(false);

let pollTimer: ReturnType<typeof setTimeout> | undefined;
let activeAbort: AbortController | undefined;
let unmounted = false;
let stopAuthSub: (() => void) | undefined;
let backoffMs = 4000;

const actorId = ref<string | undefined>(undefined);
function syncActor() {
  const snap = auth.getSnapshot();
  actorId.value = snap.status === "authenticated" ? snap.identity?.user_id : undefined;
}

const checkpointOptions = computed(
  () =>
    consoleState.value?.checkpoints.map((cp) => ({
      value: cp.id,
      label: `${cp.title} (${t(`activity.checkpoint.${cp.kind}`)})`,
    })) ?? [],
);

function schedulePoll() {
  if (unmounted) return;
  if (pollTimer) clearTimeout(pollTimer);
  const hidden = typeof document !== "undefined" && document.hidden;
  const delay = hidden ? Math.max(backoffMs, 15000) : backoffMs;
  pollTimer = setTimeout(() => {
    void refreshConsole(false);
  }, delay);
}

async function refreshConsole(showSpinner = false) {
  if (!activityId.value || unmounted) return;
  activeAbort?.abort();
  const ctrl = new AbortController();
  activeAbort = ctrl;
  const owner = actorId.value;
  if (showSpinner) loading.value = true;
  const res = await getPulseConsole(
    activityId.value,
    checkpointId.value || undefined,
    owner,
    ctrl.signal,
  );
  if (unmounted || ctrl.signal.aborted || owner !== actorId.value) return;
  loading.value = false;
  if (!res.ok) {
    if (res.status === 0 || res.status >= 500) {
      offline.value = true;
      backoffMs = Math.min(20000, backoffMs * 2);
      schedulePoll();
    } else {
      errorText.value = t(activityErrorKey(res.code));
    }
    return;
  }
  offline.value = false;
  errorText.value = "";
  backoffMs = 4000;
  consoleState.value = res.data;
  if (!checkpointId.value && res.data.active_checkpoint_id) {
    checkpointId.value = res.data.active_checkpoint_id;
  }
  schedulePoll();
}

async function sessionAction(action: "open" | "pause" | "resume" | "close") {
  if (!activityId.value || !checkpointId.value || busy.value) return;
  busy.value = true;
  errorText.value = "";
  const res = await controlPulseSession(
    activityId.value,
    checkpointId.value,
    action,
    actorId.value,
  );
  busy.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  await refreshConsole(false);
}

async function rotateProjection() {
  if (!activityId.value || busy.value) return;
  busy.value = true;
  const res = await rotatePulseProjectionToken(activityId.value, actorId.value);
  busy.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  projectionLink.value = `${origin}/activities/${props.slug}/pulse#display=${res.data.display_token}`;
  copied.value = false;
  await refreshConsole(false);
}

async function revokeProjection() {
  if (!activityId.value || busy.value) return;
  busy.value = true;
  const res = await revokePulseProjectionToken(activityId.value, actorId.value);
  busy.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  projectionLink.value = "";
  await refreshConsole(false);
}

async function copyProjectionLink() {
  if (!projectionLink.value) return;
  await navigator.clipboard.writeText(projectionLink.value).catch(() => {});
  copied.value = true;
}

function handleVisibility() {
  if (!document.hidden) void refreshConsole(false);
}

onMounted(async () => {
  await auth.getSession().catch(() => {});
  syncActor();
  stopAuthSub = auth.subscribe(() => {
    const prev = actorId.value;
    syncActor();
    if (prev !== actorId.value) {
      activeAbort?.abort();
      consoleState.value = undefined;
      projectionLink.value = "";
      if (actorId.value) void refreshConsole(true);
    }
  });
  const detail = await getPublicActivity(props.slug);
  if (unmounted) return;
  if (!detail.ok) {
    loading.value = false;
    errorText.value = t(activityErrorKey(detail.code));
    return;
  }
  activityId.value = detail.data.id;
  await refreshConsole(true);
  document.addEventListener("visibilitychange", handleVisibility);
});

onBeforeUnmount(() => {
  unmounted = true;
  activeAbort?.abort();
  stopAuthSub?.();
  if (pollTimer) clearTimeout(pollTimer);
  document.removeEventListener("visibilitychange", handleVisibility);
});
</script>

<template>
  <main class="activity-page" data-testid="pulse-console">
    <div class="activity-toolbar">
      <UiAction :as="NuxtLink" :to="`/activities/${slug}`" variant="ghost" size="sm">
        {{ t("activity.backToCenter") }}
      </UiAction>
      <div v-if="consoleState" class="activity-inline-actions">
        <UiAction
          :as="NuxtLink"
          :to="`/activities/${slug}/pulse`"
          variant="secondary"
          size="sm"
          target="_blank"
        >
          {{ t("activity.console.launchProjection") }}
        </UiAction>
        <UiButton size="sm" variant="secondary" @click="rotateProjection">
          {{ t("activity.console.rotateProjection") }}
        </UiButton>
        <UiButton
          v-if="consoleState.has_projection_token"
          size="sm"
          variant="ghost"
          @click="revokeProjection"
        >
          {{ t("activity.console.revokeProjection") }}
        </UiButton>
      </div>
    </div>

    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiNotice v-if="offline" variant="warning" role="status">
      {{ t("activity.console.offline") }}
    </UiNotice>
    <UiNotice v-if="errorText" variant="warning" role="status">{{ errorText }}</UiNotice>

    <UiCard v-if="projectionLink" class="activity-panel" surface="auto">
      <UiNotice variant="info">
        {{ t("activity.console.projectionOnce") }}
        <span v-if="consoleState?.projection_expires_at">
          ({{
            t("activity.console.projectionExpires", {
              time: formatDateTime(consoleState.projection_expires_at, locale),
            })
          }})
        </span>
      </UiNotice>
      <div class="activity-toolbar">
        <code data-testid="projection-share-link">{{ projectionLink }}</code>
        <UiButton size="sm" variant="secondary" @click="copyProjectionLink">
          {{ copied ? t("activity.console.copied") : t("activity.console.copyLink") }}
        </UiButton>
      </div>
    </UiCard>

    <template v-if="consoleState">
      <header class="activity-hero">
        <h1>{{ t("activity.console.title") }} · {{ consoleState.activity_title }}</h1>
      </header>

      <UiCard class="activity-panel" surface="auto">
        <div class="activity-toolbar">
          <UiSelect
            :model-value="checkpointId"
            :options="checkpointOptions"
            @update:model-value="
              checkpointId = String($event ?? '');
              refreshConsole(false);
            "
          />
          <div class="activity-inline-actions">
            <UiButton
              v-if="!consoleState.session || consoleState.session.status === 'closed'"
              variant="primary"
              :loading="busy"
              data-testid="pulse-open-btn"
              @click="sessionAction('open')"
            >
              {{ t("activity.console.open") }}
            </UiButton>
            <UiButton
              v-if="consoleState.session?.status === 'open'"
              variant="secondary"
              :loading="busy"
              data-testid="pulse-pause-btn"
              @click="sessionAction('pause')"
            >
              {{ t("activity.console.pause") }}
            </UiButton>
            <UiButton
              v-if="consoleState.session?.status === 'paused'"
              variant="primary"
              :loading="busy"
              data-testid="pulse-resume-btn"
              @click="sessionAction('resume')"
            >
              {{ t("activity.console.resume") }}
            </UiButton>
            <UiButton
              v-if="consoleState.session && consoleState.session.status !== 'closed'"
              variant="danger"
              :loading="busy"
              data-testid="pulse-close-btn"
              @click="sessionAction('close')"
            >
              {{ t("activity.console.close") }}
            </UiButton>
          </div>
        </div>

        <div class="activity-stats-row">
          <UiStatCard
            :label="t('activity.console.statRegistered')"
            :value="String(consoleState.stats.registered_count)"
          />
          <UiStatCard
            :label="t('activity.console.statEligible')"
            :value="
              consoleState.stats.eligible_count === null
                ? t('activity.console.statUnavailable')
                : String(consoleState.stats.eligible_count)
            "
          />
          <UiStatCard
            :label="t('activity.console.statCheckedIn')"
            :value="String(consoleState.stats.checked_in_count)"
          />
          <UiStatCard
            :label="t('activity.console.statRate')"
            :value="
              consoleState.stats.attendance_rate === null
                ? t('activity.console.statUnavailable')
                : `${consoleState.stats.attendance_rate}%`
            "
          />
          <UiStatCard
            :label="t('activity.console.statPending')"
            :value="
              consoleState.stats.pending_count === null
                ? t('activity.console.statUnavailable')
                : String(consoleState.stats.pending_count)
            "
          />
          <UiStatCard
            :label="t('activity.console.statLate')"
            :value="String(consoleState.stats.late_count)"
          />
          <UiStatCard
            :label="t('activity.console.statAbsent')"
            :value="
              consoleState.stats.absent_count === null
                ? t('activity.console.statUnavailable')
                : String(consoleState.stats.absent_count)
            "
          />
          <UiStatCard
            :label="t('activity.console.statRevoked')"
            :value="String(consoleState.stats.revoked_count)"
          />
        </div>

        <UiProgress
          v-if="consoleState.stats.attendance_rate !== null"
          :value="consoleState.stats.attendance_rate"
          :max="100"
        />

        <div
          v-if="consoleState.challenge && consoleState.session?.status === 'open'"
          class="activity-toolbar"
        >
          <PulseQRCode :value="consoleState.challenge.qr_url" />
          <div class="activity-stack">
            <p class="pulse-code-display" data-testid="console-manual-code">
              {{ consoleState.challenge.manual_code }}
            </p>
            <PulseCountdownRing
              :expires-at="consoleState.challenge.expires_at"
              :server-now="consoleState.server_now"
              :rotation-seconds="consoleState.challenge.rotation_seconds"
              @rotated="refreshConsole(false)"
            />
          </div>
        </div>
        <UiNotice v-else variant="info">
          {{ t(`activity.console.session.${consoleState.session?.status ?? "closed"}`) }}
        </UiNotice>
      </UiCard>

      <PulseAttendancePanel
        :activity-id="consoleState.activity_id"
        :checkpoint-id="checkpointId"
        :actor-id="actorId"
        :attendance="consoleState.attendance"
        @refresh="refreshConsole(false)"
      />
    </template>
  </main>
</template>
