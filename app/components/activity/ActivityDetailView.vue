<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiCard,
  UiDialog,
  UiDivider,
  UiNotice,
  UiSegmentedControl,
  UiSpinner,
} from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { NuxtLink } from "#components";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import {
  cancelActivityRegistration,
  getMyActivityPass,
  getPublicActivity,
  registerForActivity,
} from "~/features/activity/api";
import {
  type ActivityDetail,
  type ActivityPass,
  activityErrorKey,
  formatDateRange,
  formatDateTime,
  registrationBadgeVariant,
  statusBadgeVariant,
} from "~/features/activity/types";
import { getAuthClient } from "~/features/auth/session/client";
import ActivityMarkdown from "./ActivityMarkdown.vue";
import ActivityPassCard from "./ActivityPassCard.vue";
import "./activity.css";

const props = defineProps<{ slug: string }>();
const { locale, t } = useSiteLocale();
const auth = getAuthClient();

const loading = ref(true);
const notFound = ref(false);
const unavailable = ref(false);
const detail = ref<ActivityDetail>();
const activeTab = ref<"overview" | "agenda" | "checkpoints" | "recap">("overview");
const busy = ref(false);
const feedback = ref<{ variant: "success" | "warning" | "info"; text: string }>();
const passDialog = ref(false);
const passData = ref<ActivityPass>();

const tabOptions = computed(() => [
  { value: "overview", label: t("activity.tabOverview") },
  { value: "agenda", label: t("activity.tabAgenda") },
  { value: "checkpoints", label: t("activity.tabCheckpoints") },
  { value: "recap", label: t("activity.tabRecap") },
]);

const actorId = ref<string | undefined>(undefined);
let loadSeq = 0;
let unmounted = false;
let stopAuthSub: (() => void) | undefined;

function syncActor() {
  const snap = auth.getSnapshot();
  actorId.value = snap.status === "authenticated" ? snap.identity?.user_id : undefined;
}

const seatsFull = computed(
  () =>
    detail.value?.capacity !== null &&
    detail.value?.capacity !== undefined &&
    detail.value.registered_count >= detail.value.capacity,
);

async function load() {
  const seq = ++loadSeq;
  const owner = actorId.value;
  loading.value = true;
  notFound.value = false;
  unavailable.value = false;
  const res = await getPublicActivity(props.slug);
  if (unmounted || seq !== loadSeq || owner !== actorId.value) return;
  loading.value = false;
  if (!res.ok) {
    if (res.status === 404) notFound.value = true;
    else unavailable.value = true;
    return;
  }
  detail.value = res.data;
}

async function handleRegister() {
  if (!detail.value || busy.value) return;
  busy.value = true;
  feedback.value = undefined;
  const res = await registerForActivity(detail.value.id, actorId.value);
  busy.value = false;
  if (!res.ok) {
    feedback.value = { variant: "warning", text: t(activityErrorKey(res.code)) };
    await load();
    return;
  }
  feedback.value = {
    variant: "success",
    text: t(`activity.reg.${res.data.status}`),
  };
  await load();
}

async function handleCancel() {
  if (!detail.value || busy.value) return;
  busy.value = true;
  feedback.value = undefined;
  const res = await cancelActivityRegistration(detail.value.id, actorId.value);
  busy.value = false;
  if (!res.ok) {
    feedback.value = { variant: "warning", text: t(activityErrorKey(res.code)) };
    await load();
    return;
  }
  feedback.value = { variant: "info", text: t("activity.reg.cancelled") };
  await load();
}

async function openPass() {
  if (!detail.value) return;
  const res = await getMyActivityPass(detail.value.id, actorId.value);
  if (res.ok) {
    passData.value = res.data;
    passDialog.value = true;
  }
}

onMounted(async () => {
  await auth.getSession().catch(() => {});
  syncActor();
  stopAuthSub = auth.subscribe(() => {
    const prev = actorId.value;
    syncActor();
    if (prev !== actorId.value) {
      passDialog.value = false;
      passData.value = undefined;
      feedback.value = undefined;
      void load();
    }
  });
  await load();
});

onBeforeUnmount(() => {
  unmounted = true;
  stopAuthSub?.();
});
</script>

<template>
  <main class="activity-page" data-testid="activity-detail">
    <div>
      <UiAction :as="NuxtLink" to="/activities" variant="ghost" size="sm">
        {{ t("activity.backToCenter") }}
      </UiAction>
    </div>

    <UiSpinner v-if="loading" :label="t('activity.loading')" />
    <UiCard v-else-if="notFound" class="activity-panel" surface="auto">
      <UiNotice variant="info">{{ t("activity.notFound") }}</UiNotice>
    </UiCard>
    <UiCard v-else-if="unavailable || !detail" class="activity-panel" surface="auto">
      <UiNotice variant="warning">{{ t("activity.unavailable") }}</UiNotice>
      <div>
        <UiButton variant="secondary" @click="load">{{ t("activity.retry") }}</UiButton>
      </div>
    </UiCard>
    <template v-else>
      <header class="activity-hero">
        <div class="activity-badges">
          <UiBadge variant="neutral">{{ t(`activity.category.${detail.category}`) }}</UiBadge>
          <UiBadge :variant="statusBadgeVariant(detail.status)">
            {{ t(`activity.status.${detail.status}`) }}
          </UiBadge>
          <UiBadge variant="neutral">{{ t(`activity.format.${detail.format}`) }}</UiBadge>
          <UiBadge variant="neutral">{{ t(`activity.visibility.${detail.visibility}`) }}</UiBadge>
          <UiBadge variant="info">{{ t(`activity.eligibility.${detail.eligibility}`) }}</UiBadge>
          <UiBadge v-if="detail.pulse_open" variant="success">
            {{ t("activity.pulseLiveBadge") }}
          </UiBadge>
        </div>
        <h1>{{ detail.title }}</h1>
        <p v-if="detail.summary">{{ detail.summary }}</p>
        <div class="activity-meta">
          <span>{{ formatDateRange(detail.starts_at, detail.ends_at, locale) }}</span>
          <span v-if="detail.location">{{ detail.location }}</span>
          <span v-if="detail.organizer_label">{{ detail.organizer_label }}</span>
        </div>
      </header>

      <div class="activity-detail-grid">
        <div class="activity-stack">
          <UiSegmentedControl
            :model-value="activeTab"
            :options="tabOptions"
            @update:model-value="activeTab = $event as typeof activeTab"
          />

          <UiCard v-if="activeTab === 'overview'" class="activity-panel" surface="auto">
            <ActivityMarkdown v-if="detail.description_md" :content="detail.description_md" />
            <p v-else>{{ detail.summary }}</p>
            <template v-if="detail.speakers.length">
              <UiDivider />
              <h3>{{ t("activity.speakers") }}</h3>
              <div class="activity-stack">
                <div v-for="(sp, idx) in detail.speakers" :key="idx">
                  <strong>{{ sp.name }}</strong>
                  <span v-if="sp.role"> · {{ sp.role }}</span>
                  <p v-if="sp.bio" class="activity-meta">{{ sp.bio }}</p>
                </div>
              </div>
            </template>
          </UiCard>

          <UiCard v-else-if="activeTab === 'agenda'" class="activity-panel" surface="auto">
            <div v-if="detail.agenda.length" class="activity-stack">
              <div v-for="(item, idx) in detail.agenda" :key="idx" class="activity-toolbar">
                <div>
                  <strong>{{ item.time }} · {{ item.title }}</strong>
                  <div v-if="item.speaker" class="activity-meta">{{ item.speaker }}</div>
                  <p v-if="item.description" class="activity-meta">{{ item.description }}</p>
                </div>
              </div>
            </div>
            <p v-else>{{ t("activity.noAgenda") }}</p>
          </UiCard>

          <UiCard v-else-if="activeTab === 'checkpoints'" class="activity-panel" surface="auto">
            <div v-for="cp in detail.checkpoints" :key="cp.id" class="activity-toolbar">
              <div>
                <strong>{{ cp.title }}</strong>
                <div class="activity-meta">
                  <span>{{ t(`activity.checkpoint.${cp.kind}`) }}</span>
                  <span>{{
                    cp.required_for_completion
                      ? t("activity.checkpoint.required")
                      : t("activity.checkpoint.optional")
                  }}</span>
                  <span v-if="cp.require_passkey">{{ t("activity.checkpoint.passkey") }}</span>
                </div>
              </div>
              <UiBadge
                :variant="
                  cp.session_status === 'open'
                    ? 'success'
                    : cp.session_status === 'paused'
                      ? 'warning'
                      : 'neutral'
                "
              >
                {{ t(`activity.console.session.${cp.session_status ?? "closed"}`) }}
              </UiBadge>
            </div>
          </UiCard>

          <UiCard v-else class="activity-panel" surface="auto">
            <template v-if="detail.resources.length">
              <h3>{{ t("activity.resources") }}</h3>
              <ul>
                <li v-for="(res, idx) in detail.resources" :key="idx">
                  <a :href="res.url" target="_blank" rel="noopener noreferrer">{{ res.title }}</a>
                </li>
              </ul>
            </template>
            <template v-if="detail.recap_md">
              <UiDivider v-if="detail.resources.length" />
              <h3>{{ t("activity.recap") }}</h3>
              <ActivityMarkdown :content="detail.recap_md" />
            </template>
            <p v-if="!detail.resources.length && !detail.recap_md">
              {{ t("activity.noResources") }}
            </p>
          </UiCard>
        </div>

        <aside class="activity-stack">
          <UiCard class="activity-panel" surface="auto">
            <div class="activity-meta">
              <strong>
                {{
                  detail.capacity
                    ? t("activity.capacitySeats", {
                        registered: detail.registered_count,
                        capacity: detail.capacity,
                      })
                    : t("activity.capacityUnlimited")
                }}
              </strong>
              <span v-if="detail.waitlisted_count > 0">
                {{ t("activity.waitlistCount", { count: detail.waitlisted_count }) }}
              </span>
            </div>

            <div v-if="detail.my_registration" class="activity-stack">
              <UiBadge :variant="registrationBadgeVariant(detail.my_registration.status)">
                {{ t(`activity.reg.${detail.my_registration.status}`) }}
              </UiBadge>
              <span
                v-if="
                  detail.my_registration.status === 'waitlisted' &&
                  detail.my_registration.waitlist_position
                "
                class="activity-meta"
              >
                {{
                  t("activity.waitlistPosition", {
                    position: detail.my_registration.waitlist_position,
                  })
                }}
              </span>
              <span class="activity-meta">
                {{ formatDateTime(detail.my_registration.registered_at, locale) }}
              </span>
            </div>

            <UiNotice v-if="feedback" :variant="feedback.variant" role="status">
              {{ feedback.text }}
            </UiNotice>

            <div class="activity-stack">
              <template v-if="!actorId">
                <UiAction :as="NuxtLink" :to="TERMINAL_LOGIN_LINK" variant="primary" stretch>
                  {{ t("activity.signinToRegister") }}
                </UiAction>
              </template>
              <template
                v-else-if="
                  detail.my_registration_status === 'registered' ||
                  detail.my_registration_status === 'waitlisted'
                "
              >
                <UiButton
                  variant="secondary"
                  stretch
                  :loading="busy"
                  data-testid="activity-cancel-reg-btn"
                  @click="handleCancel"
                >
                  {{ t("activity.cancelRegistration") }}
                </UiButton>
              </template>
              <template v-else-if="detail.registration_open">
                <UiButton
                  variant="primary"
                  stretch
                  :loading="busy"
                  :disabled="
                    !detail.eligible_for_register || (seatsFull && !detail.waitlist_enabled)
                  "
                  data-testid="activity-register-btn"
                  @click="handleRegister"
                >
                  {{
                    seatsFull && detail.waitlist_enabled
                      ? t("activity.joinWaitlist")
                      : t("activity.register")
                  }}
                </UiButton>
              </template>
              <UiNotice v-else variant="info">{{ t("activity.registrationClosed") }}</UiNotice>

              <UiAction
                v-if="detail.status === 'published'"
                :as="NuxtLink"
                :to="`/activities/${detail.slug}/checkin`"
                variant="secondary"
                stretch
                data-testid="activity-enter-pulse"
              >
                {{ t("activity.enterPulse") }}
              </UiAction>

              <UiButton
                v-if="detail.my_registration || detail.my_attendance_count > 0"
                variant="ghost"
                stretch
                data-testid="activity-view-pass-btn"
                @click="openPass"
              >
                {{ t("activity.viewPass") }}
              </UiButton>

              <UiAction
                v-if="detail.can_manage"
                :as="NuxtLink"
                :to="`/activities/${detail.slug}/console`"
                variant="secondary"
                stretch
                data-testid="activity-open-console"
              >
                {{ t("activity.openConsole") }}
              </UiAction>
            </div>

            <template v-if="detail.format !== 'offline'">
              <UiDivider />
              <div v-if="detail.online_url">
                <UiAction
                  :href="detail.online_url"
                  target="_blank"
                  rel="noopener noreferrer"
                  variant="ghost"
                  size="sm"
                >
                  {{ t("activity.onlineEntry") }}
                </UiAction>
              </div>
              <p v-else class="activity-meta">{{ t("activity.onlineEntryRestricted") }}</p>
            </template>
          </UiCard>
        </aside>
      </div>

      <UiDialog
        :open="passDialog"
        :title="t('activity.pass.title')"
        @update:open="passDialog = $event"
      >
        <ActivityPassCard v-if="passData" :pass="passData" />
      </UiDialog>
    </template>
  </main>
</template>
