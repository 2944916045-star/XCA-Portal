<script setup lang="ts">
import { UiAction, UiBadge, UiButton, UiCard, UiNotice } from "@neoverse-ui/vue";
import { computed } from "vue";
import { NuxtLink } from "#components";
import { TERMINAL_LOGIN_LINK } from "~/config/site";
import { registrationAction } from "~/features/activity/participation";
import {
  type ActivityDetail,
  formatDateTime,
  registrationBadgeVariant,
} from "~/features/activity/types";
import type { MessageKey } from "~/i18n";
import ActivityPassButton from "./ActivityPassButton.vue";

const props = defineProps<{
  detail: ActivityDetail;
  actorId?: string;
  busy: boolean;
  error?: MessageKey;
}>();
const emit = defineEmits<{ change: [cancel: boolean]; refresh: [] }>();
const { locale, t } = useSiteLocale();
const registration = computed(() => registrationAction(props.detail, !!props.actorId));
const confirmed = computed(() => props.detail.my_registration_status === "registered");
const onlineHint = computed(() => {
  const { online_access_policy: policy, can_manage } = props.detail;
  if (!can_manage && policy === "registered" && !confirmed.value)
    return "activity.onlineRegistered";
  if (!can_manage && policy === "authenticated" && !props.actorId) return "activity.onlineLogin";
  return "activity.onlineMissing";
});
const paused = computed(() =>
  props.detail.checkpoints.some((cp) => cp.session_status === "paused"),
);
</script>

<template>
  <aside class="activity-stack">
    <UiCard class="activity-panel" surface="auto">
      <section class="activity-section">
        <div class="activity-toolbar">
          <h2>{{ t("activity.participation") }}</h2>
          <UiBadge
            v-if="detail.my_registration_status"
            :variant="registrationBadgeVariant(detail.my_registration_status)"
            >{{
              t(`activity.reg.${detail.my_registration_status}`)
            }}</UiBadge
          >
        </div>
        <div class="activity-heading">
          <strong>{{
            detail.capacity
              ? t("activity.capacitySeats", {
                  registered: detail.registered_count,
                  capacity: detail.capacity,
                })
              : t("activity.capacityUnlimited")
          }}</strong>
          <span v-if="detail.my_registration?.waitlist_position" class="activity-accent">{{
            t("activity.waitlistPosition", { position: detail.my_registration.waitlist_position })
          }}</span>
          <span v-else-if="detail.waitlisted_count" class="activity-muted">{{
            t("activity.waitlistCount", { count: detail.waitlisted_count })
          }}</span>
          <p class="activity-muted">
            {{
              t(
                `activity.eligibility.${detail.visibility === "member" ? "active_member" : detail.eligibility}`,
              )
            }}
          </p>
          <p
            v-if="detail.my_registration && registration.action === 'cancel'"
            class="activity-muted"
          >
            {{
              t("activity.registeredAt", {
                time: formatDateTime(detail.my_registration.registered_at, locale),
              })
            }}
          </p>
          <p
            v-if="detail.registration_open && detail.registration_closes_at"
            class="activity-muted"
          >
            {{
              t("activity.registrationDeadline", {
                time: formatDateTime(detail.registration_closes_at, locale),
              })
            }}
          </p>
        </div>
        <UiNotice v-if="error" role="alert" variant="warning">{{ t(error) }}</UiNotice>
        <p v-if="registration.reason" role="status">
          {{
            t(registration.reason, { time: formatDateTime(detail.registration_opens_at, locale) })
          }}
        </p>
        <UiAction
          v-else-if="registration.action === 'login'"
          :as="NuxtLink"
          :to="TERMINAL_LOGIN_LINK"
          variant="primary"
          stretch
          >{{
            t("activity.signinToRegister")
          }}</UiAction
        >
        <UiButton
          v-else-if="registration.action !== 'cancel'"
          stretch
          :loading="busy"
          data-testid="activity-register-btn"
          @click="emit('change', false)"
          >{{
            registration.action === "waitlist" ? t("activity.joinWaitlist") : t("activity.register")
          }}</UiButton
        >
      </section>
      <section v-if="detail.status === 'published'" class="activity-section">
        <h3>{{ t("activity.tabCheckpoints") }}</h3>
        <UiAction
          v-if="detail.pulse_open"
          :as="NuxtLink"
          :to="`/activities/${detail.slug}/checkin`"
          :variant="confirmed ? 'primary' : 'secondary'"
          stretch
          data-testid="activity-enter-pulse"
          >{{
            t("activity.enterPulse")
          }}</UiAction
        >
        <template v-else>
          <p class="activity-muted">
            {{ t(paused ? "activity.projection.paused" : "activity.pulse.closed") }}
          </p>
          <div>
            <UiButton size="sm" variant="secondary" :disabled="busy" @click="emit('refresh')">{{
              t("activity.refreshStatus")
            }}</UiButton>
          </div>
        </template>
        <template v-if="detail.format !== 'offline'">
          <UiAction
            v-if="detail.online_url"
            :href="detail.online_url"
            target="_blank"
            rel="noopener noreferrer"
            variant="secondary"
            stretch
            >{{
              t("activity.onlineEntry")
            }}</UiAction
          >
          <p v-else class="activity-muted">{{ t(onlineHint) }}</p>
        </template>
      </section>
      <section
        v-if="actorId && (detail.my_registration_status || detail.my_attendance_count)"
        class="activity-section"
      >
        <ActivityPassButton
          :activity-id="detail.id"
          :actor-id="actorId"
          test-id="activity-view-pass-btn"
        />
        <UiButton
          v-if="registration.action === 'cancel'"
          variant="ghost"
          :loading="busy"
          data-testid="activity-cancel-reg-btn"
          @click="emit('change', true)"
          >{{
            t("activity.cancelRegistration")
          }}</UiButton
        >
      </section>
    </UiCard>
    <UiAction
      v-if="detail.can_manage"
      :as="NuxtLink"
      :to="`/activities/${detail.slug}/console`"
      variant="secondary"
      stretch
      data-testid="activity-open-console"
      >{{
        t("activity.openConsole")
      }}</UiAction
    >
  </aside>
</template>
