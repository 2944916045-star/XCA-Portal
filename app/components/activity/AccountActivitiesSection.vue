<script setup lang="ts">
import { UiAction, UiButton, UiCard, UiEmptyState, UiNotice, UiStatCard } from "@neoverse-ui/vue";
import { onMounted, ref, watch } from "vue";
import { NuxtLink } from "#components";
import AccountReveal from "~/components/account/AccountReveal.vue";
import { getMyPassport } from "~/features/activity/api";
import { useActivityCategories } from "~/features/activity/categories";
import { activityErrorKey, formatDateRange, type PassportSummary } from "~/features/activity/types";
import type { MessageKey } from "~/i18n";
import ActivityPassButton from "./ActivityPassButton.vue";
import "./activity.css";

const props = defineProps<{ userId: string }>();
const { locale, t } = useSiteLocale();
const { categoryNames } = useActivityCategories();
const error = ref<MessageKey>();
const passport = ref<PassportSummary>();
let sequence = 0;

async function load() {
  const current = ++sequence;
  passport.value = undefined;
  error.value = undefined;
  const res = await getMyPassport(props.userId);
  if (current !== sequence) return;
  if (res.ok) passport.value = res.data;
  else error.value = activityErrorKey(res.code);
}

function registrationLabel(status: string | null) {
  if (
    status === "registered" ||
    status === "waitlisted" ||
    status === "cancelled" ||
    status === "rejected"
  ) {
    return t(`activity.reg.${status}`);
  }
}
watch(() => props.userId, load);
onMounted(load);
</script>

<template>
  <section class="activity-stack" data-testid="account-activity-passport">
    <header class="activity-toolbar">
      <div class="activity-heading">
        <h2>{{ t("activity.passport.heading") }}</h2>
        <p class="activity-muted">{{ t("activity.passport.subtitle") }}</p>
      </div>
      <UiAction :as="NuxtLink" to="/activities" variant="secondary">{{
        t("activity.passport.browse")
      }}</UiAction>
    </header>
    <AccountReveal :loading="!passport && !error" :label="t('activity.loading')" variant="cards">
      <template v-if="error">
        <UiNotice variant="warning">{{ t(error) }}</UiNotice>
        <div><UiButton variant="secondary" @click="load">{{ t("activity.retry") }}</UiButton></div>
      </template>
      <template v-else-if="passport">
        <div class="activity-stats-row">
          <UiStatCard
            :label="t('activity.passport.registered')"
            :value="String(passport.total_registered)"
          />
          <UiStatCard
            :label="t('activity.passport.upcoming')"
            :value="String(passport.upcoming_count)"
          />
          <UiStatCard
            :label="t('activity.passport.attended')"
            :value="String(passport.total_attended)"
          />
          <UiStatCard
            :label="t('activity.passport.completed')"
            :value="String(passport.total_completed)"
          />
        </div>
        <UiEmptyState v-if="!passport.items.length" :title="t('activity.passport.empty')" />
        <UiCard
          v-for="item in passport.items"
          :key="item.activity_id"
          class="activity-panel"
          surface="auto"
          data-testid="passport-activity-item"
        >
          <div class="activity-toolbar">
            <div class="activity-heading">
              <div class="activity-meta">
                <span>{{ categoryNames(item.categories) }}</span>
                <span v-if="item.registration_status">{{
                  registrationLabel(item.registration_status)
                }}</span>
                <span v-if="item.activity_status !== 'published'">{{
                  t(`activity.status.${item.activity_status}`)
                }}</span>
              </div>
              <h3>
                <NuxtLink :to="`/activities/${item.activity_slug}`">{{
                  item.activity_title
                }}</NuxtLink>
              </h3>
              <div class="activity-meta">
                <span>{{ formatDateRange(item.starts_at, item.ends_at, locale) }}</span>
                <span v-if="item.format !== 'online' && item.location">{{ item.location }}</span>
              </div>
              <strong v-if="item.waitlist_position">{{
                t("activity.waitlistPosition", { position: item.waitlist_position })
              }}</strong>
              <strong
                v-else-if="
                  item.required_count > 0 &&
                  (item.completed_count || item.registration_status === 'registered')
                "
                >{{
                  item.completed
                    ? t("activity.pass.completed")
                    : t("activity.pass.inProgress", {
                        done: item.completed_count,
                        total: item.required_count,
                      })
                }}</strong
              >
            </div>
            <ActivityPassButton
              :actor-id="userId"
              :activity-id="item.activity_id"
              test-id="passport-open-pass-btn"
            />
          </div>
        </UiCard>
      </template>
    </AccountReveal>
  </section>
</template>
