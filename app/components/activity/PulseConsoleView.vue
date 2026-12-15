<script setup lang="ts">
import {
  UiAction,
  UiButton,
  UiCard,
  UiField,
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
import { useActivityViewer } from "~/features/activity/viewer";
import type { MessageKey } from "~/i18n";
import PulseAttendancePanel from "./PulseAttendancePanel.vue";
import PulseCountdownRing from "./PulseCountdownRing.vue";
import PulseQRCode from "./PulseQRCode.vue";
import PulseRotationSetting from "./PulseRotationSetting.vue";
import "./activity.css";

const props = defineProps<{ slug: string }>();
const { locale, t } = useSiteLocale();
const checkpointId = ref("");
const state = ref<PulseConsoleState>();
const loading = ref(true);
const offline = ref(false);
const error = ref<MessageKey>();
const busy = ref(false);
const projectionLink = ref("");
const copied = ref(false);
let activityId = "";
let timer: number | undefined;
let activeAbort: AbortController | undefined;
let generation = 0;
let delay = 4000;
const actorId = useActivityViewer(initialize);
const published = computed(() => state.value?.activity_status === "published");
const checkpoint = computed(() =>
  state.value?.checkpoints.find((cp) => cp.id === checkpointId.value),
);
const checkpointOptions = computed(
  () => state.value?.checkpoints.map((cp) => ({ value: cp.id, label: cp.title })) ?? [],
);
const projectionPath = computed(() => {
  const path = `/activities/${props.slug}/pulse`;
  return checkpointOptions.value.length > 1 ? `${path}?checkpoint=${checkpointId.value}` : path;
});
const stats = computed(() => {
  const counts = state.value?.stats;
  if (!counts) return [];
  const values = [
    ["statRegistered", counts.registered_count],
    ["statEligible", counts.eligible_count],
    ["statCheckedIn", counts.checked_in_count],
    ["statRate", counts.attendance_rate],
    ["statPending", counts.pending_count],
    ["statLate", counts.late_count],
    ["statAbsent", counts.absent_count],
    ["statRevoked", counts.revoked_count],
  ] as const;
  return values.map(([label, count]) => ({
    label: t(`activity.console.${label}`),
    value:
      count === null
        ? t("activity.console.statUnavailable")
        : `${count}${label === "statRate" ? "%" : ""}`,
  }));
});

function stopPolling() {
  window.clearTimeout(timer);
  activeAbort?.abort();
}

async function initialize() {
  const current = ++generation;
  stopPolling();
  loading.value = true;
  state.value = undefined;
  activityId = "";
  checkpointId.value = "";
  projectionLink.value = "";
  error.value = undefined;
  busy.value = false;
  offline.value = false;
  const detail = await getPublicActivity(props.slug);
  if (current !== generation) return;
  if (!detail.ok) {
    loading.value = false;
    error.value = activityErrorKey(detail.code);
    return;
  }
  activityId = detail.data.id;
  await refresh();
}

async function refresh() {
  if (!activityId || busy.value) return;
  stopPolling();
  const ctrl = new AbortController();
  activeAbort = ctrl;
  const res = await getPulseConsole(
    activityId,
    checkpointId.value || undefined,
    actorId.value,
    ctrl.signal,
  );
  if (ctrl.signal.aborted) return;
  loading.value = false;
  if (res.ok) {
    offline.value = false;
    delay = 4000;
    state.value = res.data;
    checkpointId.value = res.data.active_checkpoint_id;
    if (!res.data.has_projection_token || !published.value) projectionLink.value = "";
  } else if (res.status === 0 || res.status >= 500) {
    offline.value = true;
    delay = Math.min(20000, delay * 2);
  } else {
    state.value = undefined;
    projectionLink.value = "";
    offline.value = false;
    error.value = activityErrorKey(res.code);
    return;
  }
  if (published.value || offline.value)
    timer = window.setTimeout(refresh, document.hidden ? Math.max(delay, 15000) : delay);
}

function changeCheckpoint(value: string | number) {
  checkpointId.value = String(value);
  state.value = undefined;
  projectionLink.value = "";
  error.value = undefined;
  loading.value = true;
  void refresh();
}

async function run(action: "open" | "pause" | "resume" | "close" | "rotate" | "revoke") {
  if (busy.value || !published.value || !state.value) return;
  const current = generation;
  stopPolling();
  busy.value = true;
  error.value = undefined;
  const res =
    action === "rotate"
      ? await rotatePulseProjectionToken(activityId, actorId.value)
      : action === "revoke"
        ? await revokePulseProjectionToken(activityId, actorId.value)
        : await controlPulseSession(activityId, checkpointId.value, action, actorId.value);
  if (current !== generation) return;
  busy.value = false;
  if (!res.ok) {
    error.value = activityErrorKey(
      res.code,
      action === "rotate" || action === "revoke" ? "projection" : action,
    );
  } else if (res.data && "display_token" in res.data) {
    projectionLink.value = `${window.location.origin}${projectionPath.value}#display=${res.data.display_token}`;
    copied.value = false;
  } else if (action === "revoke") {
    projectionLink.value = "";
  }
  await refresh();
}

async function copyProjectionLink() {
  error.value = undefined;
  try {
    await navigator.clipboard.writeText(projectionLink.value);
    copied.value = true;
  } catch {
    copied.value = false;
    error.value = "activity.console.copyFailed";
  }
}

function handleVisibility() {
  if (!document.hidden && state.value) void refresh();
}
onMounted(() => document.addEventListener("visibilitychange", handleVisibility));
onBeforeUnmount(() => {
  generation++;
  stopPolling();
  document.removeEventListener("visibilitychange", handleVisibility);
});
</script>

<template>
  <div class="activity-page" data-testid="pulse-console">
    <div class="activity-toolbar">
      <UiAction :as="NuxtLink" :to="`/activities/${slug}`" variant="ghost" size="sm">{{
        t("activity.backToDetail")
      }}</UiAction>
      <UiButton
        variant="secondary"
        size="sm"
        :disabled="busy || loading"
        @click="state ? refresh() : initialize()"
        >{{
          t("activity.refreshStatus")
        }}</UiButton
      >
    </div>
    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiNotice v-if="offline" variant="warning" role="status">{{
      t("activity.console.offline")
    }}</UiNotice>
    <UiNotice v-if="error" variant="warning" role="alert">{{ t(error) }}</UiNotice>
    <template v-if="state">
      <header class="activity-hero">
        <div class="activity-meta">
          <strong class="activity-accent">{{ t("activity.console.title") }}</strong
          ><span>{{ t(`activity.status.${state.activity_status}`) }}</span>
        </div>
        <h1>{{ state.activity_title }}</h1>
      </header>
      <UiCard class="activity-panel" surface="auto">
        <p v-if="state.activity_status !== 'published'" class="activity-muted">
          {{ t(`activity.admin.lifecycle.${state.activity_status}`) }}
        </p>
        <div class="activity-control-row">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="pulse-checkpoint"
            :label="t('activity.admin.manageCheckpoints')"
          >
            <UiSelect
              v-bind="controlAttrs"
              :disabled="busy"
              :aria-label="t('activity.admin.manageCheckpoints')"
              :model-value="checkpointId"
              :options="checkpointOptions"
              @update:model-value="changeCheckpoint"
            />
          </UiField>
          <div v-if="published && checkpoint" class="activity-inline-actions">
            <UiButton
              v-if="!state.session || state.session.status === 'closed'"
              :disabled="offline || busy"
              data-testid="pulse-open-btn"
              @click="run('open')"
              >{{
                t("activity.console.open")
              }}</UiButton
            >
            <UiButton
              v-if="state.session?.status === 'open'"
              variant="secondary"
              :disabled="offline || busy"
              data-testid="pulse-pause-btn"
              @click="run('pause')"
              >{{
                t("activity.console.pause")
              }}</UiButton
            >
            <UiButton
              v-if="state.session?.status === 'paused'"
              :disabled="offline || busy"
              data-testid="pulse-resume-btn"
              @click="run('resume')"
              >{{
                t("activity.console.resume")
              }}</UiButton
            >
            <UiButton
              v-if="state.session && state.session.status !== 'closed'"
              variant="danger"
              :disabled="offline || busy"
              data-testid="pulse-close-btn"
              @click="run('close')"
              >{{
                t("activity.console.close")
              }}</UiButton
            >
          </div>
        </div>
        <PulseRotationSetting
          v-if="published && checkpoint && actorId"
          :key="checkpoint.id"
          :checkpoint="checkpoint"
          :session="state.session"
          :actor-id="actorId"
          :disabled="offline || busy"
          @refresh="refresh"
        />
        <template v-if="published && !offline">
          <div v-if="state.session?.status === 'open' && state.challenge" class="pulse-live">
            <PulseQRCode v-if="checkpoint?.allow_qr" :value="state.challenge.qr_url" />
            <div class="activity-heading">
              <strong>{{ t("activity.console.session.open") }}</strong>
              <p
                v-if="checkpoint?.allow_code"
                class="pulse-code-display"
                data-testid="console-manual-code"
              >
                {{ state.challenge.manual_code }}
              </p>
              <PulseCountdownRing
                :expires-at="state.challenge.expires_at"
                :server-now="state.server_now"
                :rotation-seconds="state.challenge.rotation_seconds"
                @rotated="refresh"
              />
            </div>
          </div>
          <p v-else class="activity-muted">
            {{
              t(
                state.session?.status === "paused"
                  ? "activity.projection.paused"
                  : "activity.projection.closed",
              )
            }}
          </p>
          <div class="activity-inline-actions">
            <UiAction
              :as="NuxtLink"
              :to="projectionPath"
              variant="secondary"
              size="sm"
              target="_blank"
              >{{
                t("activity.console.launchProjection")
              }}</UiAction
            >
            <UiButton size="sm" variant="secondary" :disabled="busy" @click="run('rotate')">{{
              t("activity.console.rotateProjection")
            }}</UiButton>
            <UiButton
              v-if="state.has_projection_token"
              size="sm"
              variant="ghost"
              :disabled="busy"
              @click="run('revoke')"
              >{{
                t("activity.console.revokeProjection")
              }}</UiButton
            >
          </div>
        </template>
        <div v-if="projectionLink" class="activity-section">
          <p>
            {{ t("activity.console.projectionOnce") }}
            <span v-if="state.projection_expires_at">{{
              t("activity.console.projectionExpires", {
                time: formatDateTime(state.projection_expires_at, locale),
              })
            }}</span>
          </p>
          <div class="activity-toolbar">
            <code data-testid="projection-share-link">{{ projectionLink }}</code>
            <UiButton size="sm" variant="secondary" @click="copyProjectionLink">{{
              copied ? t("activity.console.copied") : t("activity.console.copyLink")
            }}</UiButton>
          </div>
        </div>
      </UiCard>
      <div class="activity-stats-row">
        <UiStatCard
          v-for="stat in stats"
          :key="stat.label"
          :label="stat.label"
          :value="stat.value"
        />
      </div>
      <UiProgress
        v-if="state.stats.attendance_rate !== null"
        :value="state.stats.attendance_rate"
        :max="100"
      />
      <PulseAttendancePanel
        :key="checkpointId"
        :activity-id="state.activity_id"
        :checkpoint-id="checkpointId"
        :actor-id="actorId"
        :attendance="state.attendance"
        @refresh="refresh"
      />
    </template>
  </div>
</template>
