<script setup lang="ts">
import { UiBadge, UiButton, UiCard, UiNotice, UiProgress, UiSpinner } from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref } from "vue";
import { getPublicActivity, getPulseDisplay } from "~/features/activity/api";
import type { PulseDisplayState } from "~/features/activity/types";
import PulseCountdownRing from "./PulseCountdownRing.vue";
import PulseQRCode from "./PulseQRCode.vue";
import "./activity.css";

const props = defineProps<{ slug: string }>();
const { t } = useSiteLocale();

const activityRef = ref("");
const displayToken = ref("");
const state = ref<PulseDisplayState>();
const loading = ref(true);
const terminalState = ref<"" | "expired" | "revoked" | "denied">("");
const offline = ref(false);

let pollTimer: ReturnType<typeof setTimeout> | undefined;
let activeAbort: AbortController | undefined;
let unmounted = false;
let backoffMs = 4000;

function extractDisplayToken(): string {
  if (typeof window === "undefined") return "";
  const hash = window.location.hash;
  if (!hash.startsWith("#display=")) return "";
  const tok = decodeURIComponent(hash.slice("#display=".length)).trim();
  // Strip display token from the URL bar so it is never leaked via screenshots or history.
  // 立即从地址栏移除投影令牌片段，避免残留在历史记录或截图中。
  window.history.replaceState(null, "", window.location.pathname + window.location.search);
  return tok;
}

function schedule() {
  if (unmounted || terminalState.value) return;
  if (pollTimer) clearTimeout(pollTimer);
  const hidden = typeof document !== "undefined" && document.hidden;
  pollTimer = setTimeout(
    () => {
      void poll();
    },
    hidden ? Math.max(backoffMs, 15000) : backoffMs,
  );
}

async function poll() {
  if (!activityRef.value || unmounted) return;
  activeAbort?.abort();
  const ctrl = new AbortController();
  activeAbort = ctrl;
  const res = await getPulseDisplay(
    activityRef.value,
    displayToken.value || undefined,
    undefined,
    ctrl.signal,
  );
  if (unmounted || ctrl.signal.aborted) return;
  loading.value = false;
  if (!res.ok) {
    if (res.code === "projection_expired") {
      terminalState.value = "expired";
      state.value = undefined;
      return;
    }
    if (res.code === "projection_revoked") {
      terminalState.value = "revoked";
      state.value = undefined;
      return;
    }
    if (res.status === 401 || res.status === 403 || res.status === 404) {
      terminalState.value = "denied";
      state.value = undefined;
      return;
    }
    offline.value = true;
    backoffMs = Math.min(20000, backoffMs * 2);
    schedule();
    return;
  }
  offline.value = false;
  terminalState.value = "";
  backoffMs = 4000;
  state.value = res.data;
  if (res.data.activity_status !== "published") return;
  schedule();
}

function toggleFullscreen() {
  if (typeof document === "undefined") return;
  if (document.fullscreenElement) void document.exitFullscreen().catch(() => {});
  else void document.documentElement.requestFullscreen?.().catch(() => {});
}

function onVisibility() {
  if (!document.hidden && !terminalState.value) void poll();
}

onMounted(async () => {
  displayToken.value = extractDisplayToken();
  if (displayToken.value) {
    // Query projection directly by slug with the display token so internal activities work on unauthenticated projectors.
    // 持有投影令牌时直接按活动标识查询投影接口，使未登录投影端也能安全展示内部活动。
    activityRef.value = props.slug;
  } else {
    const pub = await getPublicActivity(props.slug);
    if (unmounted) return;
    if (!pub.ok) {
      loading.value = false;
      terminalState.value = "denied";
      return;
    }
    activityRef.value = pub.data.id;
  }
  await poll();
  document.addEventListener("visibilitychange", onVisibility);
});

onBeforeUnmount(() => {
  unmounted = true;
  activeAbort?.abort();
  if (pollTimer) clearTimeout(pollTimer);
  document.removeEventListener("visibilitychange", onVisibility);
});
</script>

<template>
  <main class="pulse-projection" data-testid="pulse-projection">
    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiCard v-else-if="terminalState" class="activity-panel" surface="auto">
      <UiNotice variant="warning" data-testid="projection-terminal-notice">
        {{ t(`activity.projection.${terminalState}`) }}
      </UiNotice>
    </UiCard>
    <UiCard v-else-if="state" class="pulse-projection-stage" surface="auto">
      <div class="activity-stack">
        <div class="activity-badges">
          <UiBadge variant="info">{{ t("activity.projection.title") }}</UiBadge>
          <UiBadge variant="neutral">{{ state.checkpoint_title }}</UiBadge>
          <UiBadge
            :variant="
              state.activity_status !== 'published'
                ? 'neutral'
                : state.session_status === 'open'
                  ? 'success'
                  : state.session_status === 'paused'
                    ? 'warning'
                    : 'neutral'
            "
          >
            {{
              state.activity_status !== "published"
                ? t(`activity.status.${state.activity_status}`)
                : t(`activity.console.session.${state.session_status}`)
            }}
          </UiBadge>
        </div>

        <h1>{{ state.activity_title }}</h1>
        <p class="activity-meta">{{ t("activity.projection.scanHint") }}</p>

        <UiNotice v-if="offline" variant="warning" role="status">
          {{ t("activity.console.offline") }}
        </UiNotice>

        <UiNotice v-if="state.activity_status !== 'published'" variant="info">
          {{ t("activity.projection.ended") }}
        </UiNotice>
        <template v-else-if="state.session_status === 'open' && state.challenge">
          <p class="pulse-code-display" data-testid="projection-manual-code">
            {{ state.challenge.manual_code }}
          </p>
          <PulseCountdownRing
            :expires-at="state.challenge.expires_at"
            :server-now="state.server_now"
            :rotation-seconds="state.challenge.rotation_seconds"
            @rotated="poll"
          />
        </template>
        <UiNotice v-else-if="state.session_status === 'paused'" variant="warning">
          {{ t("activity.projection.paused") }}
        </UiNotice>
        <UiNotice v-else variant="info">
          {{ t("activity.projection.closed") }}
        </UiNotice>

        <div class="activity-stack">
          <div class="activity-toolbar">
            <strong>
              {{ t("activity.console.statCheckedIn") }}:
              <span data-testid="projection-checked-count">{{ state.stats.checked_in_count }}</span>
              <template v-if="state.stats.eligible_count !== null">
                / {{ state.stats.eligible_count }}
              </template>
            </strong>
            <span v-if="state.stats.attendance_rate !== null">
              {{ state.stats.attendance_rate }}%
            </span>
          </div>
          <UiProgress
            v-if="state.stats.attendance_rate !== null"
            :value="state.stats.attendance_rate"
            :max="100"
          />
        </div>

        <div>
          <UiButton variant="secondary" size="sm" @click="toggleFullscreen">
            {{ t("activity.projection.fullscreen") }}
          </UiButton>
        </div>
      </div>

      <div
        v-if="
          state.activity_status === 'published' &&
          state.session_status === 'open' &&
          state.challenge
        "
      >
        <PulseQRCode :value="state.challenge.qr_url" :label="state.activity_title" />
      </div>
    </UiCard>
  </main>
</template>
