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
} from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import { NuxtLink } from "#components";
import {
  addActivityOrganizer,
  archiveAdminActivity,
  cancelAdminActivity,
  completeAdminActivity,
  createActivityCheckpoint,
  publishAdminActivity,
  revokeActivityOrganizer,
} from "~/features/activity/api";
import {
  type ActivityDetail,
  activityErrorKey,
  type CheckpointKind,
  type ConflictAction,
  formatDateRange,
  statusBadgeVariant,
} from "~/features/activity/types";
import { useAdmin } from "~/features/admin/context";
import type { MessageKey } from "~/i18n";
import ActivityRecords from "./ActivityRecords.vue";
import ActivityStepUpDialog from "./ActivityStepUpDialog.vue";
import PulseRotationField from "./PulseRotationField.vue";
import PulseRotationSetting from "./PulseRotationSetting.vue";

const props = defineProps<{ detail: ActivityDetail; actorId: string; refreshing: boolean }>();
const emit = defineEmits<{ refresh: []; edit: [] }>();
const { locale, t } = useSiteLocale();
const admin = useAdmin();
const panel = ref("registrations");
const error = ref<MessageKey>();
const busy = ref(false);
const pending = computed(() => busy.value || props.refreshing);
const published = computed(() => props.detail.status === "published");
const editableCheckpoints = computed(
  () => props.detail.status !== "cancelled" && props.detail.status !== "archived",
);
const newOrgUserId = ref("");
const cpTitle = ref("");
const cpKind = ref<CheckpointKind>("checkpoint");
const cpPasskey = ref(false);
const cpRequired = ref(true);
const cpRotation = ref<number | null>(30);
const stepUp = ref<
  | { kind: "cancel" }
  | { kind: "archive" }
  | { kind: "org_add"; userId: string }
  | { kind: "org_revoke"; userId: string }
>();
const panels = computed(() => [
  { value: "registrations", label: t("activity.admin.manageRegistrations") },
  { value: "checkpoints", label: t("activity.admin.manageCheckpoints") },
  { value: "organizers", label: t("activity.admin.manageOrganizers") },
  { value: "audit", label: t("activity.admin.audit") },
]);
const kinds = computed(() =>
  (["check_in", "checkpoint", "check_out"] as const).map((value) => ({
    value,
    label: t(`activity.checkpoint.${value}`),
  })),
);

async function run(action: ConflictAction, fn: () => Promise<{ ok: boolean; code?: string }>) {
  if (pending.value) return false;
  busy.value = true;
  error.value = undefined;
  const res = await fn();
  busy.value = false;
  if (!res.ok) {
    error.value = activityErrorKey(res.code, action);
    if (res.code === "activity_conflict" || res.code === "version_conflict") emit("refresh");
    return false;
  }
  emit("refresh");
  return true;
}

async function addCheckpoint() {
  const rotation = cpRotation.value;
  if (!cpTitle.value.trim() || rotation === null) return;
  const saved = await run("checkpoint", () =>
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
        rotation_seconds: rotation,
        grace_seconds: 15,
      },
      props.actorId,
    ),
  );
  if (saved) cpTitle.value = "";
}

function addOrganizer() {
  const userId = newOrgUserId.value.trim();
  if (props.detail.organizers?.some((org) => org.user_id === userId)) {
    error.value = "activity.conflict.org_add";
    return;
  }
  if (userId) stepUp.value = { kind: "org_add", userId };
}

const stepUpTarget = computed(() => {
  const op = stepUp.value;
  if (!op) return;
  const { id: activity_id, version } = props.detail;
  if (op.kind === "cancel" || op.kind === "archive") return { activity_id, version };
  return { activity_id, action: op.kind === "org_add" ? "add" : "revoke", user_id: op.userId };
});

async function onVerified({ reason, stepUpId }: { reason: string; stepUpId: string }) {
  const op = stepUp.value;
  stepUp.value = undefined;
  if (!op) return;
  const { id, version } = props.detail;
  if (op.kind === "cancel" || op.kind === "archive") {
    const transition = op.kind === "cancel" ? cancelAdminActivity : archiveAdminActivity;
    await run(op.kind, () => transition(id, version, reason, stepUpId, props.actorId));
  } else {
    const update = op.kind === "org_add" ? addActivityOrganizer : revokeActivityOrganizer;
    const saved = await run(op.kind, () => update(id, op.userId, reason, stepUpId, props.actorId));
    if (saved && op.kind === "org_add") newOrgUserId.value = "";
  }
}
</script>

<template>
  <section class="admin-stack" data-testid="admin-activity-detail">
    <UiCard class="activity-panel" surface="auto">
      <div class="activity-toolbar">
        <div class="activity-heading">
          <div class="activity-inline-actions">
            <h2>{{ detail.title }}</h2>
            <UiBadge :variant="statusBadgeVariant(detail.status)">{{
              t(`activity.status.${detail.status}`)
            }}</UiBadge>
          </div>
          <div class="activity-meta">
            <span>{{ formatDateRange(detail.starts_at, detail.ends_at, locale) }}</span>
            <span>{{ t(`activity.format.${detail.format}`) }}</span>
            <span v-if="detail.format !== 'online' && detail.location">{{ detail.location }}</span>
          </div>
        </div>
        <UiAction
          :as="NuxtLink"
          :to="`/activities/${detail.slug}/console`"
          :variant="published ? 'primary' : 'secondary'"
          >{{
            t(published ? "activity.openConsole" : "activity.admin.records")
          }}</UiAction
        >
      </div>
      <p v-if="detail.status !== 'published'" class="activity-muted">
        {{ t(`activity.admin.lifecycle.${detail.status}`) }}
      </p>
      <div v-if="detail.status !== 'archived'" class="activity-inline-actions">
        <UiButton variant="secondary" :disabled="pending" @click="emit('edit')">{{
          t("activity.admin.edit")
        }}</UiButton>
        <UiButton
          v-if="detail.status === 'draft'"
          :disabled="pending"
          data-testid="admin-act-publish"
          @click="run('publish', () => publishAdminActivity(detail.id, detail.version, actorId))"
          >{{
            t("activity.admin.publish")
          }}</UiButton
        >
        <template v-else-if="published">
          <UiButton
            variant="secondary"
            :disabled="pending"
            @click="
              run('complete', () => completeAdminActivity(detail.id, detail.version, actorId))
            "
            >{{
              t("activity.admin.complete")
            }}</UiButton
          >
          <UiButton variant="danger" :disabled="pending" @click="stepUp = { kind: 'cancel' }">{{
            t("activity.admin.cancel")
          }}</UiButton>
        </template>
        <UiButton
          v-else-if="admin.can('activity.manage')"
          :disabled="pending"
          variant="secondary"
          @click="stepUp = { kind: 'archive' }"
          >{{
            t("activity.admin.archive")
          }}</UiButton
        >
      </div>
      <UiNotice v-if="error" variant="warning" role="alert">{{ t(error) }}</UiNotice>
    </UiCard>
    <div class="activity-tabs">
      <UiSegmentedControl
        v-model="panel"
        class="site-segmented-control"
        :disabled="pending"
        :options="panels"
        :aria-label="t('activity.admin.heading')"
        @update:model-value="error = undefined"
      />
    </div>
    <ActivityRecords
      v-if="panel === 'registrations' || panel === 'audit'"
      :detail="detail"
      :actor-id="actorId"
      :audit="panel === 'audit'"
      @refresh="emit('refresh')"
    />
    <UiCard v-else-if="panel === 'checkpoints'" class="activity-panel" surface="auto">
      <form v-if="editableCheckpoints" class="activity-section" @submit.prevent="addCheckpoint">
        <div class="activity-form-grid checkpoint-fields">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="cp-title"
            :label="t('activity.admin.checkpointTitle')"
            required
          >
            <UiInput v-bind="controlAttrs" v-model="cpTitle" maxlength="120" />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="cp-kind"
            :label="t('activity.admin.checkpointKind')"
            required
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="cpKind"
              :options="kinds"
              :aria-label="t('activity.admin.checkpointKind')"
            />
          </UiField>
          <PulseRotationField v-model="cpRotation" :disabled="pending" />
        </div>
        <div class="activity-toolbar">
          <div class="activity-inline-actions">
            <UiCheckbox v-model="cpPasskey">{{ t("activity.checkpoint.passkey") }}</UiCheckbox>
            <UiCheckbox v-model="cpRequired">{{ t("activity.checkpoint.required") }}</UiCheckbox>
          </div>
          <UiButton
            type="submit"
            variant="secondary"
            :disabled="pending || !cpTitle.trim() || cpRotation === null"
            >{{
              t("activity.admin.addCheckpoint")
            }}</UiButton
          >
        </div>
      </form>
      <p v-else class="activity-muted">{{ t("activity.conflict.checkpoint") }}</p>
      <div v-for="cp in detail.checkpoints" :key="cp.id" class="activity-section">
        <strong>{{ cp.title }}</strong>
        <div class="activity-meta">
          <span>{{ t(`activity.checkpoint.${cp.kind}`) }}</span>
          <span>{{
            t(
              cp.required_for_completion
                ? "activity.checkpoint.required"
                : "activity.checkpoint.optional",
            )
          }}</span>
          <span v-if="cp.require_passkey">{{ t("activity.checkpoint.passkey") }}</span>
          <span>{{ t(`activity.console.session.${cp.session_status ?? "closed"}`) }}</span>
        </div>
        <PulseRotationSetting
          v-if="editableCheckpoints"
          :checkpoint="cp"
          :actor-id="actorId"
          :disabled="pending"
          @refresh="emit('refresh')"
        />
      </div>
    </UiCard>
    <UiCard v-else class="activity-panel" surface="auto">
      <form
        v-if="admin.can('activity.manage')"
        class="activity-control-row"
        @submit.prevent="addOrganizer"
      >
        <UiField
          v-slot="{ controlAttrs }"
          control-id="org-uid"
          :label="t('activity.admin.userId')"
          required
        >
          <UiInput v-bind="controlAttrs" v-model="newOrgUserId" />
        </UiField>
        <UiButton type="submit" :disabled="pending || !newOrgUserId.trim()" variant="secondary">{{
          t("activity.admin.addOrganizer")
        }}</UiButton>
      </form>
      <p v-else class="activity-muted">{{ t("activity.admin.organizerPermission") }}</p>
      <div v-for="org in detail.organizers" :key="org.id" class="activity-toolbar">
        <span>{{ org.display_name }} · {{ org.login_name }}</span>
        <UiButton
          v-if="admin.can('activity.manage')"
          :disabled="pending"
          size="sm"
          variant="ghost"
          @click="stepUp = { kind: 'org_revoke', userId: org.user_id }"
          >{{
            t("activity.admin.revokeOrganizer")
          }}</UiButton
        >
      </div>
    </UiCard>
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
  </section>
</template>
