<script setup lang="ts">
import {
  UiAction,
  UiBadge,
  UiButton,
  UiCard,
  UiDialog,
  UiField,
  UiInput,
  UiNotice,
  UiSegmentedControl,
} from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import { NuxtLink } from "#components";
import {
  addActivityOrganizer,
  archiveAdminActivity,
  cancelAdminActivity,
  completeAdminActivity,
  createActivityCheckpoint,
  deleteActivityCheckpoint,
  publishAdminActivity,
  revokeActivityOrganizer,
  updateActivityCheckpoint,
} from "~/features/activity/api";
import { useActivityCategories } from "~/features/activity/categories";
import {
  type ActivityCheckpoint,
  type ActivityDetail,
  activityErrorKey,
  type CheckpointSettings,
  type ConflictAction,
  checkpointHasHistory,
  formatDateRange,
  statusBadgeVariant,
} from "~/features/activity/types";
import { useAdmin } from "~/features/admin/context";
import type { MessageKey } from "~/i18n";
import ActivityCheckpointForm from "./ActivityCheckpointForm.vue";
import ActivityRecords from "./ActivityRecords.vue";
import ActivityStepUpDialog from "./ActivityStepUpDialog.vue";
import PulseRotationSetting from "./PulseRotationSetting.vue";

const props = defineProps<{ detail: ActivityDetail; actorId: string; refreshing: boolean }>();
const emit = defineEmits<{ refresh: []; edit: [] }>();
const { locale, t } = useSiteLocale();
const { categoryNames } = useActivityCategories();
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
const checkpointDialog = ref<{ id: string; deleting: boolean }>();
const target = computed(() => {
  const id = checkpointDialog.value?.id;
  if (id) return props.detail.checkpoints.find((cp) => cp.id === id);
});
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

async function run(action: ConflictAction, fn: () => Promise<{ ok: boolean; code?: string }>) {
  if (pending.value) return false;
  busy.value = true;
  error.value = undefined;
  const res = await fn();
  busy.value = false;
  if (!res.ok) {
    error.value = activityErrorKey(res.code, action);
    if (
      res.code === "activity_conflict" ||
      res.code === "version_conflict" ||
      res.code === "checkpoint_has_history" ||
      res.code === "checkpoint_session_active" ||
      res.code === "last_checkpoint" ||
      (action === "checkpoint" && res.code === "activity_not_found")
    ) {
      emit("refresh");
    }
    return false;
  }
  emit("refresh");
  return true;
}

function addCheckpoint(settings: CheckpointSettings) {
  const last = props.detail.checkpoints.at(-1);
  return run("checkpoint", () =>
    createActivityCheckpoint(
      props.detail.id,
      {
        ...settings,
        sort_order: last ? Math.min(1000, last.sort_order + 1) : 0,
        allow_qr: true,
        allow_code: true,
        require_registration: true,
        grace_seconds: 15,
      },
      props.actorId,
    ),
  );
}

function openCheckpoint(id: string, deleting: boolean) {
  error.value = undefined;
  checkpointDialog.value = { id, deleting };
}

function closeCheckpoint() {
  if (busy.value) return;
  checkpointDialog.value = undefined;
  error.value = undefined;
}

async function editCheckpoint(settings: CheckpointSettings) {
  const cp = target.value;
  if (!cp || !editableCheckpoints.value) return false;
  const changes = checkpointHasHistory(cp)
    ? { rotation_seconds: settings.rotation_seconds }
    : settings;
  const saved = await run("checkpoint", () => updateActivityCheckpoint(cp, changes, props.actorId));
  if (saved) closeCheckpoint();
  return saved;
}

function deleteBlocker(cp: ActivityCheckpoint): MessageKey | undefined {
  if (!editableCheckpoints.value) return "activity.conflict.checkpoint";
  if (cp.session_status === "open" || cp.session_status === "paused")
    return "activity.error.checkpoint_session_active";
  if (props.detail.checkpoints.length === 1) return "activity.error.last_checkpoint";
}

async function removeCheckpoint() {
  const cp = target.value;
  if (!cp || deleteBlocker(cp)) return;
  const saved = await run("checkpoint", () =>
    deleteActivityCheckpoint(props.detail.id, cp.id, props.actorId),
  );
  if (saved) closeCheckpoint();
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
            <span>{{ categoryNames(detail.categories) }}</span>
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
      <UiNotice v-if="error && !target" variant="warning" role="alert">{{ t(error) }}</UiNotice>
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
    <KeepAlive>
      <UiCard v-if="panel === 'checkpoints'" class="activity-panel" surface="auto">
        <ActivityCheckpointForm
          v-if="editableCheckpoints"
          :disabled="pending"
          :save="addCheckpoint"
        />
        <p v-else class="activity-muted">{{ t("activity.conflict.checkpoint") }}</p>
        <div v-for="cp in detail.checkpoints" :key="cp.id" class="activity-section">
          <div class="activity-toolbar">
            <strong>{{ cp.title }}</strong>
            <div v-if="editableCheckpoints" class="activity-inline-actions">
              <UiButton
                size="sm"
                variant="secondary"
                :disabled="pending"
                @click="openCheckpoint(cp.id, false)"
              >
                {{ t("activity.admin.editCheckpoint") }}
              </UiButton>
              <UiButton
                size="sm"
                variant="danger"
                :disabled="pending || !!deleteBlocker(cp)"
                @click="openCheckpoint(cp.id, true)"
              >
                {{ t("activity.admin.deleteCheckpoint") }}
              </UiButton>
            </div>
          </div>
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
          <template v-if="editableCheckpoints">
            <p v-if="deleteBlocker(cp) || checkpointHasHistory(cp)" class="activity-muted">
              {{ t(deleteBlocker(cp) ?? "activity.error.checkpoint_has_history") }}
            </p>
            <PulseRotationSetting
              :checkpoint="cp"
              :actor-id="actorId"
              :disabled="pending"
              @refresh="emit('refresh')"
            />
          </template>
        </div>
        <UiDialog
          v-if="checkpointDialog && target"
          open
          :title="
            t(
              checkpointDialog.deleting
                ? 'activity.admin.deleteCheckpoint'
                : 'activity.admin.editCheckpoint',
            )
          "
          :description="target.title"
          @update:open="!$event && closeCheckpoint()"
        >
          <p v-if="checkpointDialog.deleting">{{ t("activity.admin.deleteCheckpointHint") }}</p>
          <ActivityCheckpointForm
            v-else
            :checkpoint="target"
            :disabled="pending || !editableCheckpoints"
            :save="editCheckpoint"
            @cancel="closeCheckpoint"
          />
          <UiNotice v-if="error" variant="warning" role="alert">{{ t(error) }}</UiNotice>
          <template v-if="checkpointDialog.deleting" #footer>
            <UiButton variant="secondary" :disabled="busy" @click="closeCheckpoint">
              {{ t("activity.admin.cancelBtn") }}
            </UiButton>
            <UiButton
              variant="danger"
              :loading="busy"
              :disabled="pending || !!deleteBlocker(target)"
              @click="removeCheckpoint"
            >
              {{ t("activity.admin.confirmDeleteCheckpoint") }}
            </UiButton>
          </template>
        </UiDialog>
      </UiCard>
    </KeepAlive>
    <UiCard v-if="panel === 'organizers'" class="activity-panel" surface="auto">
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
