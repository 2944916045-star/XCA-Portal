<script setup lang="ts">
import { UiButton, UiCard, UiNotice, UiTable } from "@neoverse-ui/vue";
import { ref, watch } from "vue";
import AccountReveal from "~/components/account/AccountReveal.vue";
import {
  adjustActivityRegistration,
  listActivityAudit,
  listActivityRegistrations,
} from "~/features/activity/api";
import {
  type ActivityAuditEvent,
  type ActivityDetail,
  type AdminActivityRegistration,
  activityErrorKey,
  formatDateTime,
} from "~/features/activity/types";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ detail: ActivityDetail; actorId: string; audit: boolean }>();
const emit = defineEmits<{ refresh: [] }>();
const { locale, t } = useSiteLocale();
const registrations = ref<AdminActivityRegistration[]>([]);
const events = ref<ActivityAuditEvent[]>([]);
const error = ref<MessageKey>();
const loading = ref(true);
const busy = ref(false);
let sequence = 0;

async function adjust(userId: string, status: "registered" | "cancelled") {
  if (busy.value) return;
  const current = sequence;
  busy.value = true;
  error.value = undefined;
  const res = await adjustActivityRegistration(
    props.detail.id,
    userId,
    status,
    t("activity.admin.rosterReason"),
    props.actorId,
  );
  busy.value = false;
  if (current !== sequence) return;
  if (!res.ok) error.value = activityErrorKey(res.code, "roster");
  else emit("refresh");
}

async function load() {
  const current = ++sequence;
  loading.value = true;
  error.value = undefined;
  if (props.audit) {
    const res = await listActivityAudit(props.detail.id, props.actorId);
    if (current !== sequence) return;
    if (res.ok) events.value = res.data;
    else error.value = activityErrorKey(res.code);
  } else {
    const res = await listActivityRegistrations(props.detail.id, props.actorId);
    if (current !== sequence) return;
    if (res.ok) registrations.value = res.data;
    else error.value = activityErrorKey(res.code);
  }
  loading.value = false;
}
watch([() => props.detail, () => props.audit], load, { immediate: true });
</script>

<template>
  <UiCard class="admin-panel admin-stack" surface="auto">
    <AccountReveal :loading="loading" :label="t('activity.loading')">
      <div v-if="error" class="activity-toolbar">
        <UiNotice role="alert" variant="warning">{{ t(error) }}</UiNotice>
        <UiButton variant="secondary" @click="load">{{ t("activity.refreshStatus") }}</UiButton>
      </div>
      <template v-else-if="audit">
        <UiTable v-if="events.length" class="admin-table">
          <thead>
            <tr>
              <th scope="col">{{ t("adminAudit.time") }}</th>
              <th scope="col">{{ t("adminAudit.operation") }}</th>
              <th scope="col">{{ t("adminRoles.state") }}</th>
              <th scope="col">{{ t("activity.admin.reason") }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="event in events" :key="event.id">
              <td>{{ formatDateTime(event.occurred_at, locale) }}</td>
              <td>
                <details v-if="event.operation === 'activity.checkpoint.deleted'">
                  <summary>{{ t("activity.admin.deleteCheckpoint") }}</summary>
                  <div>{{ t("adminAudit.targetId") }}: {{ event.target_id }}</div>
                  <div>{{ t("adminAudit.actor_id") }}: {{ event.actor_id }}</div>
                </details>
                <template v-else>{{ event.operation }}</template>
              </td>
              <td>
                {{ event.before_state ? `${event.before_state} → ` : "" }}{{ event.after_state }}
              </td>
              <td>{{ event.reason ?? "—" }}</td>
            </tr>
          </tbody>
        </UiTable>
        <p v-else class="activity-muted">{{ t("activity.admin.noAudit") }}</p>
      </template>
      <template v-else>
        <div class="activity-meta">
          <strong>{{
            detail.capacity
              ? t("activity.capacitySeats", {
                  registered: detail.registered_count,
                  capacity: detail.capacity,
                })
              : t("activity.capacityUnlimited")
          }}</strong>
          <span>{{ t("activity.waitlistCount", { count: detail.waitlisted_count }) }}</span>
        </div>
        <UiTable v-if="registrations.length" class="admin-table">
          <thead>
            <tr>
              <th scope="col">{{ t("activity.pass.participant") }}</th>
              <th scope="col">{{ t("adminRoles.state") }}</th>
              <th scope="col">{{ t("adminRoles.action") }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in registrations" :key="r.id">
              <td>{{ r.display_name }} · {{ r.login_name }}</td>
              <td>{{ t(`activity.reg.${r.status}`) }}</td>
              <td>
                <UiButton
                  v-if="
                    r.status === 'registered' &&
                    (detail.status === 'published' || detail.status === 'completed')
                  "
                  size="sm"
                  variant="secondary"
                  :disabled="busy"
                  @click="adjust(r.user_id, 'cancelled')"
                  >{{
                    t("activity.cancelRegistration")
                  }}</UiButton
                >
                <template v-else-if="detail.status === 'published'">
                  <span
                    v-if="detail.capacity && detail.registered_count >= detail.capacity"
                    class="activity-muted"
                    >{{
                      t("activity.error.activity_full")
                    }}</span
                  >
                  <UiButton
                    v-else
                    size="sm"
                    variant="secondary"
                    :disabled="busy"
                    @click="adjust(r.user_id, 'registered')"
                    >{{
                      t("activity.admin.confirmRegistration")
                    }}</UiButton
                  >
                </template>
                <span v-else>—</span>
              </td>
            </tr>
          </tbody>
        </UiTable>
        <p v-else class="activity-muted">{{ t("activity.admin.noRegistrations") }}</p>
      </template>
    </AccountReveal>
  </UiCard>
</template>
