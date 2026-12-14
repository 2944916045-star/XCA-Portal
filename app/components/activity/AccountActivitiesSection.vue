<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiCard,
  UiDialog,
  UiEmptyState,
  UiNotice,
  UiSpinner,
  UiStatCard,
} from "@neoverse-ui/vue";
import { computed, onMounted, ref } from "vue";
import { NuxtLink } from "#components";
import { getMyActivityPass, getMyPassport } from "~/features/activity/api";
import {
  type ActivityPass,
  formatDateRange,
  type PassportSummary,
  type RegistrationStatus,
  registrationBadgeVariant,
} from "~/features/activity/types";
import ActivityPassCard from "./ActivityPassCard.vue";
import "./activity.css";

function registrationStatus(value: string | null): RegistrationStatus | undefined {
  if (
    value === "registered" ||
    value === "waitlisted" ||
    value === "cancelled" ||
    value === "rejected"
  ) {
    return value;
  }
  return undefined;
}

const props = defineProps<{ userId: string }>();
const { locale, t } = useSiteLocale();

const loading = ref(true);
const unavailable = ref(false);
const passport = ref<PassportSummary>();
const passportItems = computed(() => passport.value?.items ?? []);
const passDialog = ref(false);
const activePass = ref<ActivityPass>();

async function load() {
  loading.value = true;
  unavailable.value = false;
  const res = await getMyPassport(props.userId);
  loading.value = false;
  if (!res.ok) {
    unavailable.value = true;
    return;
  }
  passport.value = res.data;
}

async function openPass(activityId: string) {
  const res = await getMyActivityPass(activityId, props.userId);
  if (res.ok) {
    activePass.value = res.data;
    passDialog.value = true;
  }
}

onMounted(load);
</script>

<template>
  <section class="activity-stack" data-testid="account-activity-passport">
    <UiCard class="activity-panel" surface="auto">
      <div>
        <h2>{{ t("activity.passport.heading") }}</h2>
        <p class="activity-meta">{{ t("activity.passport.subtitle") }}</p>
      </div>

      <UiSpinner v-if="loading" :label="t('activity.loading')" />
      <template v-else-if="unavailable || !passport">
        <UiNotice variant="warning">{{ t("activity.unavailable") }}</UiNotice>
        <div>
          <UiButton variant="secondary" @click="load">{{ t("activity.retry") }}</UiButton>
        </div>
      </template>
      <template v-else>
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

        <UiEmptyState v-if="!passportItems.length" :title="t('activity.passport.empty')">
          <template #actions>
            <UiAction :as="NuxtLink" to="/activities" variant="primary" size="sm">
              {{ t("activity.passport.browse") }}
            </UiAction>
          </template>
        </UiEmptyState>

        <div v-else class="activity-stack">
          <UiCard
            v-for="item in passportItems"
            :key="item.activity_id"
            class="activity-panel"
            surface="auto"
            data-testid="passport-activity-item"
          >
            <div class="activity-toolbar">
              <div class="activity-stack">
                <div class="activity-badges">
                  <UiBadge variant="neutral">{{ t(`activity.category.${item.category}`) }}</UiBadge>
                  <UiBadge
                    v-if="registrationStatus(item.registration_status)"
                    :variant="
                      registrationBadgeVariant(
                        registrationStatus(item.registration_status) ?? 'registered',
                      )
                    "
                  >
                    {{
                      t(
                        `activity.reg.${registrationStatus(item.registration_status) ?? "registered"}`,
                      )
                    }}
                  </UiBadge>
                  <UiBadge :variant="item.completed ? 'success' : 'neutral'">
                    {{
                      item.completed
                        ? t("activity.pass.completed")
                        : t("activity.pass.inProgress", {
                            done: item.completed_count,
                            total: item.required_count,
                          })
                    }}
                  </UiBadge>
                </div>
                <h3>
                  <NuxtLink :to="`/activities/${item.activity_slug}`">{{
                    item.activity_title
                  }}</NuxtLink>
                </h3>
                <div class="activity-meta">
                  <span>{{ formatDateRange(item.starts_at, item.ends_at, locale) }}</span>
                  <span v-if="item.location">{{ item.location }}</span>
                </div>
              </div>
              <UiButton
                variant="secondary"
                size="sm"
                data-testid="passport-open-pass-btn"
                @click="openPass(item.activity_id)"
              >
                {{ t("activity.viewPass") }}
              </UiButton>
            </div>
          </UiCard>
        </div>
      </template>
    </UiCard>

    <UiDialog
      :open="passDialog"
      :title="t('activity.pass.title')"
      @update:open="passDialog = $event"
    >
      <ActivityPassCard v-if="activePass" :pass="activePass" />
    </UiDialog>
  </section>
</template>
