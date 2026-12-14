<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiCard,
  UiCheckbox,
  UiField,
  UiInput,
  UiNotice,
  UiSegmentedControl,
  UiSelect,
  UiTable,
} from "@neoverse-ui/vue";
import { computed, ref, watch } from "vue";
import { NuxtLink } from "#components";
import {
  addActivityOrganizer,
  adjustActivityRegistration,
  archiveAdminActivity,
  cancelAdminActivity,
  completeAdminActivity,
  createActivityCheckpoint,
  listActivityAudit,
  listActivityRegistrations,
  publishAdminActivity,
  revokeActivityOrganizer,
} from "~/features/activity/api";
import {
  type ActivityAuditEvent,
  type ActivityDetail,
  type AdminActivityRegistration,
  activityErrorKey,
  type CheckpointKind,
  formatDateTime,
  type RegistrationStatus,
  registrationBadgeVariant,
  statusBadgeVariant,
} from "~/features/activity/types";
import ActivityStepUpDialog from "./ActivityStepUpDialog.vue";

const props = defineProps<{ detail: ActivityDetail; actorId?: string }>();
const emit = defineEmits<{ refresh: []; edit: [] }>();
const { locale, t } = useSiteLocale();

const panel = ref<"registrations" | "checkpoints" | "organizers" | "audit">("registrations");
const registrations = ref<AdminActivityRegistration[]>([]);
const auditEvents = ref<ActivityAuditEvent[]>([]);
const errorText = ref("");
const busy = ref(false);

const newOrgUserId = ref("");
const cpTitle = ref("");
const cpKind = ref<CheckpointKind>("checkpoint");
const cpPasskey = ref(false);
const cpRequired = ref(true);

const stepUp = ref<
  | { kind: "cancel" }
  | { kind: "archive" }
  | { kind: "org_add"; userId: string }
  | { kind: "org_revoke"; userId: string }
>();

const panelOpts = computed(() => [
  { value: "registrations", label: t("activity.admin.manageRegistrations") },
  { value: "checkpoints", label: t("activity.admin.manageCheckpoints") },
  { value: "organizers", label: t("activity.admin.manageOrganizers") },
  { value: "audit", label: t("activity.admin.audit") },
]);

const kindOpts = computed(() => [
  { value: "check_in", label: t("activity.checkpoint.check_in") },
  { value: "checkpoint", label: t("activity.checkpoint.checkpoint") },
  { value: "check_out", label: t("activity.checkpoint.check_out") },
]);

async function loadSubdata() {
  const [regs, aud] = await Promise.all([
    listActivityRegistrations(props.detail.id, props.actorId),
    listActivityAudit(props.detail.id, props.actorId),
  ]);
  if (regs.ok) registrations.value = regs.data;
  if (aud.ok) auditEvents.value = aud.data;
}

async function runSimple(fn: () => Promise<{ ok: boolean; code?: string }>) {
  if (busy.value) return;
  busy.value = true;
  errorText.value = "";
  const res = await fn();
  busy.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  emit("refresh");
}

async function addCheckpoint() {
  if (!cpTitle.value.trim()) return;
  await runSimple(() =>
    createActivityCheckpoint(
      props.detail.id,
      {
        kind: cpKind.value,
        title: cpTitle.value.trim(),
        sort_order: props.detail.checkpoints.length,
        required_for_completion: cpRequired.value,
        allow_qr: true,
        allow_code: true,
        require_passkey: cpPasskey.value,
        require_registration: true,
        rotation_seconds: 30,
        grace_seconds: 15,
      },
      props.actorId,
    ),
  );
  cpTitle.value = "";
}

async function adjustReg(userId: string, status: RegistrationStatus) {
  await runSimple(() =>
    adjustActivityRegistration(
      props.detail.id,
      userId,
      status,
      "Admin roster adjustment",
      props.actorId,
    ),
  );
  await loadSubdata();
}

async function onVerified(payload: { reason: string; stepUpId: string }) {
  const op = stepUp.value;
  stepUp.value = undefined;
  if (!op) return;
  if (op.kind === "cancel") {
    await runSimple(() =>
      cancelAdminActivity(
        props.detail.id,
        props.detail.version,
        payload.reason,
        payload.stepUpId,
        props.actorId,
      ),
    );
  } else if (op.kind === "archive") {
    await runSimple(() =>
      archiveAdminActivity(
        props.detail.id,
        props.detail.version,
        payload.reason,
        payload.stepUpId,
        props.actorId,
      ),
    );
  } else if (op.kind === "org_add") {
    await runSimple(() =>
      addActivityOrganizer(
        props.detail.id,
        op.userId,
        payload.reason,
        payload.stepUpId,
        props.actorId,
      ),
    );
    newOrgUserId.value = "";
  } else if (op.kind === "org_revoke") {
    await runSimple(() =>
      revokeActivityOrganizer(
        props.detail.id,
        op.userId,
        payload.reason,
        payload.stepUpId,
        props.actorId,
      ),
    );
  }
}

const stepUpTarget = computed(() => {
  const op = stepUp.value;
  if (!op) return undefined;
  if (op.kind === "cancel" || op.kind === "archive") {
    return { activity_id: props.detail.id, version: props.detail.version };
  }
  return {
    activity_id: props.detail.id,
    action: op.kind === "org_add" ? "add" : "revoke",
    user_id: op.userId,
  };
});

watch(() => props.detail.id, loadSubdata, { immediate: true });
</script>

<template>
  <UiCard class="activity-panel" surface="auto" data-testid="admin-activity-detail">
    <div class="activity-toolbar">
      <div>
        <div class="activity-badges">
          <UiBadge :variant="statusBadgeVariant(detail.status)">
            {{ t(`activity.status.${detail.status}`) }}
          </UiBadge>
          <UiBadge variant="neutral">v{{ detail.version }}</UiBadge>
        </div>
        <h2>{{ detail.title }}</h2>
      </div>
      <div class="activity-inline-actions">
        <UiButton size="sm" variant="secondary" @click="emit('edit')">
          {{ t("activity.admin.edit") }}
        </UiButton>
        <UiButton
          v-if="detail.status === 'draft'"
          size="sm"
          variant="primary"
          data-testid="admin-act-publish"
          @click="runSimple(() => publishAdminActivity(detail.id, detail.version, actorId))"
        >
          {{ t("activity.admin.publish") }}
        </UiButton>
        <UiButton
          v-if="detail.status === 'published'"
          size="sm"
          variant="secondary"
          @click="runSimple(() => completeAdminActivity(detail.id, detail.version, actorId))"
        >
          {{ t("activity.admin.complete") }}
        </UiButton>
        <UiButton
          v-if="detail.status === 'published'"
          size="sm"
          variant="danger"
          @click="stepUp = { kind: 'cancel' }"
        >
          {{ t("activity.admin.cancel") }}
        </UiButton>
        <UiButton
          v-if="detail.status === 'completed' || detail.status === 'cancelled'"
          size="sm"
          variant="secondary"
          @click="stepUp = { kind: 'archive' }"
        >
          {{ t("activity.admin.archive") }}
        </UiButton>
        <UiAction
          :as="NuxtLink"
          :to="`/activities/${detail.slug}/console`"
          size="sm"
          variant="primary"
        >
          {{ t("activity.openConsole") }}
        </UiAction>
      </div>
    </div>

    <UiNotice v-if="errorText" variant="warning" role="status">{{ errorText }}</UiNotice>

    <UiSegmentedControl
      :model-value="panel"
      :options="panelOpts"
      @update:model-value="panel = $event as typeof panel"
    />

    <template v-if="panel === 'registrations'">
      <UiTable v-if="registrations.length">
        <thead>
          <tr>
            <th>{{ t("activity.pass.participant") }}</th>
            <th>{{ t("adminRoles.state") }}</th>
            <th>{{ t("adminRoles.action") }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in registrations" :key="r.id">
            <td>{{ r.display_name }} · {{ r.login_name }}</td>
            <td>
              <UiBadge :variant="registrationBadgeVariant(r.status)">
                {{ t(`activity.reg.${r.status}`) }}
              </UiBadge>
            </td>
            <td class="activity-inline-actions">
              <UiButton
                v-if="r.status !== 'registered'"
                size="sm"
                variant="secondary"
                @click="adjustReg(r.user_id, 'registered')"
              >
                {{ t("activity.reg.registered") }}
              </UiButton>
              <UiButton
                v-if="r.status === 'registered'"
                size="sm"
                variant="ghost"
                @click="adjustReg(r.user_id, 'cancelled')"
              >
                {{ t("activity.reg.cancelled") }}
              </UiButton>
            </td>
          </tr>
        </tbody>
      </UiTable>
      <p v-else class="activity-meta">{{ t("activity.empty") }}</p>
    </template>

    <template v-else-if="panel === 'checkpoints'">
      <form class="activity-filters" @submit.prevent="addCheckpoint">
        <UiField control-id="cp-title" :label="t('activity.admin.title')">
          <template #default="{ controlAttrs }">
            <UiInput v-bind="controlAttrs" id="cp-title" v-model="cpTitle" />
          </template>
        </UiField>
        <UiSelect
          :model-value="cpKind"
          :options="kindOpts"
          @update:model-value="cpKind = $event as CheckpointKind"
        />
        <UiCheckbox v-model="cpPasskey" :label="t('activity.checkpoint.passkey')" />
        <UiCheckbox v-model="cpRequired" :label="t('activity.checkpoint.required')" />
        <UiButton type="submit" size="sm" variant="secondary">
          {{ t("activity.admin.addCheckpoint") }}
        </UiButton>
      </form>
      <div v-for="cp in detail.checkpoints" :key="cp.id" class="activity-toolbar">
        <strong>{{ cp.title }}</strong>
        <div class="activity-badges">
          <UiBadge variant="neutral">{{ t(`activity.checkpoint.${cp.kind}`) }}</UiBadge>
          <UiBadge v-if="cp.require_passkey" variant="warning">{{
            t("activity.checkpoint.passkey")
          }}</UiBadge>
        </div>
      </div>
    </template>

    <template v-else-if="panel === 'organizers'">
      <form
        class="activity-filters"
        @submit.prevent="
          newOrgUserId.trim() && (stepUp = { kind: 'org_add', userId: newOrgUserId.trim() })
        "
      >
        <UiField control-id="org-uid" :label="t('activity.admin.userId')">
          <template #default="{ controlAttrs }">
            <UiInput v-bind="controlAttrs" id="org-uid" v-model="newOrgUserId" />
          </template>
        </UiField>
        <UiButton type="submit" size="sm" variant="secondary">
          {{ t("activity.admin.addOrganizer") }}
        </UiButton>
      </form>
      <div v-for="org in detail.organizers ?? []" :key="org.id" class="activity-toolbar">
        <span>{{ org.display_name }} · {{ org.login_name }}</span>
        <UiButton
          size="sm"
          variant="ghost"
          @click="stepUp = { kind: 'org_revoke', userId: org.user_id }"
        >
          {{ t("activity.admin.revokeOrganizer") }}
        </UiButton>
      </div>
    </template>

    <template v-else>
      <UiTable v-if="auditEvents.length">
        <thead>
          <tr>
            <th>Time</th>
            <th>Operation</th>
            <th>State</th>
            <th>Reason</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="e in auditEvents" :key="e.id">
            <td>{{ formatDateTime(e.occurred_at, locale) }}</td>
            <td>{{ e.operation }}</td>
            <td>{{ e.before_state ? `${e.before_state} → ` : "" }}{{ e.after_state }}</td>
            <td>{{ e.reason ?? "—" }}</td>
          </tr>
        </tbody>
      </UiTable>
    </template>

    <ActivityStepUpDialog
      v-if="stepUp && stepUpTarget"
      open
      :purpose="
        stepUp.kind === 'cancel'
          ? 'activity_cancel'
          : stepUp.kind === 'archive'
            ? 'activity_archive'
            : 'activity_organizer'
      "
      :actor-id="actorId"
      :target="stepUpTarget"
      @close="stepUp = undefined"
      @verified="onVerified"
    />
  </UiCard>
</template>
