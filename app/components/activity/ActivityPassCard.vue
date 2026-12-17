<script setup lang="ts">
import { UiCard, UiProgress } from "@neoverse-ui/vue";
import AccountWave from "~/components/account/AccountWave.vue";
import SiteIcon from "~/components/site/SiteIcon.vue";
import { SITE } from "~/config/site";
import { useActivityCategories } from "~/features/activity/categories";
import { type ActivityPass, formatDateRange, formatDateTime } from "~/features/activity/types";
import "./activity-pass.css";

defineProps<{ pass: ActivityPass }>();
const { locale, t } = useSiteLocale();
const { categoryNames } = useActivityCategories();
</script>

<template>
  <UiCard as="article" class="activity-pass" surface="auto" data-testid="activity-pass-card">
    <header class="pass-cover">
      <AccountWave class="pass-wave" />
      <div class="pass-masthead">
        <span class="pass-brand">
          <img :src="SITE.brand.mark" alt="">
          {{ t("activity.pass.title") }}
        </span>
        <span>{{ categoryNames(pass.categories) }}</span>
      </div>
      <h3>{{ pass.activity_title }}</h3>
      <div class="pass-event">
        <span>
          <SiteIcon name="activities" aria-hidden="true" />
          {{ formatDateRange(pass.starts_at, pass.ends_at, locale) }}
        </span>
        <span v-if="pass.location">
          <SiteIcon name="location" aria-hidden="true" />
          {{ pass.location }}
        </span>
      </div>
    </header>

    <dl class="pass-holder">
      <div>
        <dt>{{ t("activity.pass.participant") }}</dt>
        <dd>
          <strong><bdi>{{ pass.display_name }}</bdi></strong>
          <bdi class="pass-handle">@{{ pass.login_name }}</bdi>
        </dd>
      </div>
      <div>
        <dt>{{ t("activity.pass.firstCheckIn") }}</dt>
        <dd>
          <time v-if="pass.first_checked_in_at" :datetime="pass.first_checked_in_at">{{
            formatDateTime(pass.first_checked_in_at, locale)
          }}</time>
          <span v-else>{{ t("activity.pass.notCheckedIn") }}</span>
        </dd>
      </div>
    </dl>
    <div class="pass-perforation" aria-hidden="true"></div>

    <section class="pass-records">
      <div v-if="pass.required_count" class="pass-progress">
        <strong>{{
          t(pass.completed ? "activity.pass.completed" : "activity.pass.required")
        }}</strong>
        <div class="pass-count">
          <UiProgress
            size="sm"
            :tone="pass.completed ? 'success' : 'accent'"
            :aria-label="t('activity.pass.required')"
            :value="pass.completed_count"
            :max="pass.required_count"
          />
          <span>{{ pass.completed_count }} / {{ pass.required_count }}</span>
        </div>
      </div>
      <strong v-else>{{ t("activity.pass.noRequired") }}</strong>

      <ol v-if="pass.checkpoints.length" class="pass-timeline">
        <li
          v-for="cp in pass.checkpoints"
          :key="cp.checkpoint_id"
          :data-mark="cp.status"
          data-testid="activity-pass-checkpoint"
        >
          <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" aria-hidden="true">
            <circle cx="10" cy="10" r="8" stroke-width="1.5" />
            <path v-if="cp.status === 'valid'" d="m6.5 10 2.4 2.5 4.7-5" />
            <path v-else-if="cp.status === 'revoked'" d="m7.5 7.5 5 5m0-5-5 5" />
          </svg>
          <div>
            <div class="pass-heading">
              <strong>{{ cp.title }}</strong>
              <span
                >{{ t(`activity.mark.${cp.status}`)
                }}<template v-if="cp.is_late"> · {{ t("activity.pass.late") }}</template></span
              >
            </div>
            <div class="pass-evidence">
              <span v-if="!cp.title.includes(t(`activity.checkpoint.${cp.kind}`))">{{
                t(`activity.checkpoint.${cp.kind}`)
              }}</span>
              <span v-if="!cp.required">{{ t("activity.checkpoint.optional") }}</span>
              <span v-if="cp.verification_method">{{
                t(`activity.method.${cp.verification_method}`)
              }}</span>
              <time v-if="cp.checked_in_at" :datetime="cp.checked_in_at">{{
                formatDateTime(cp.checked_in_at, locale)
              }}</time>
            </div>
          </div>
        </li>
      </ol>
      <footer>
        <SiteIcon name="security" aria-hidden="true" />
        {{ t("activity.pass.notice") }}
      </footer>
    </section>
  </UiCard>
</template>
