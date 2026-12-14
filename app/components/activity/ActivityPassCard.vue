<script setup lang="ts">
import { UiBadge, UiCard, UiDivider, UiNotice } from "@neoverse-ui/vue";
import { type ActivityPass, formatDateRange, formatDateTime } from "~/features/activity/types";

defineProps<{ pass: ActivityPass }>();
const { locale, t } = useSiteLocale();
</script>

<template>
  <UiCard class="activity-pass" surface="auto" data-testid="activity-pass-card">
    <div class="activity-pass-header">
      <div class="activity-stack">
        <div class="activity-badges">
          <UiBadge variant="info">{{ t("activity.pass.title") }}</UiBadge>
          <UiBadge variant="neutral">{{ t(`activity.category.${pass.category}`) }}</UiBadge>
          <UiBadge :variant="pass.completed ? 'success' : 'warning'">
            {{
              pass.completed
                ? t("activity.pass.completed")
                : t("activity.pass.inProgress", {
                    done: pass.completed_count,
                    total: pass.required_count,
                  })
            }}
          </UiBadge>
        </div>
        <h3>{{ pass.activity_title }}</h3>
        <div class="activity-meta">
          <span>{{ formatDateRange(pass.starts_at, pass.ends_at, locale) }}</span>
          <span v-if="pass.location">{{ pass.location }}</span>
        </div>
      </div>
    </div>

    <UiDivider />

    <div class="activity-pass-grid">
      <div>
        <div class="activity-pass-label">{{ t("activity.pass.participant") }}</div>
        <strong>{{ pass.display_name }}</strong> · {{ pass.login_name }}
      </div>
      <div>
        <div class="activity-pass-label">{{ t("activity.pass.firstCheckIn") }}</div>
        <strong>{{ formatDateTime(pass.first_checked_in_at, locale) }}</strong>
      </div>
    </div>

    <div class="activity-stack">
      <div
        v-for="cp in pass.checkpoints"
        :key="cp.checkpoint_id"
        class="activity-toolbar"
        data-testid="activity-pass-checkpoint"
      >
        <div>
          <strong>{{ cp.title }}</strong>
          <div class="activity-meta">
            <span>{{ t(`activity.checkpoint.${cp.kind}`) }}</span>
            <span v-if="cp.verification_method">{{
              t(`activity.method.${cp.verification_method}`)
            }}</span>
            <span v-if="cp.checked_in_at">{{ formatDateTime(cp.checked_in_at, locale) }}</span>
          </div>
        </div>
        <div class="activity-badges">
          <UiBadge v-if="cp.is_late" variant="warning">{{ t("activity.pass.late") }}</UiBadge>
          <UiBadge
            :variant="
              cp.status === 'valid' ? 'success' : cp.status === 'revoked' ? 'danger' : 'neutral'
            "
          >
            {{ t(`activity.mark.${cp.status}`) }}
          </UiBadge>
        </div>
      </div>
    </div>

    <UiNotice variant="info">{{ t("activity.pass.notice") }}</UiNotice>
  </UiCard>
</template>
