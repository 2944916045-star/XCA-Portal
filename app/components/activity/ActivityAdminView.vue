<script setup lang="ts">
import {
  UiBadge,
  UiButton,
  UiCard,
  UiEmptyState,
  UiNotice,
  UiSpinner,
  UiTable,
} from "@neoverse-ui/vue";
import { onMounted, ref } from "vue";
import { getAdminActivity, listAdminActivities } from "~/features/activity/api";
import {
  type ActivityDetail,
  type ActivitySummary,
  activityErrorKey,
  formatDateRange,
  statusBadgeVariant,
} from "~/features/activity/types";
import { useAdmin } from "~/features/admin/context";
import ActivityFormDialog from "./ActivityFormDialog.vue";
import ActivityManagePanel from "./ActivityManagePanel.vue";
import "./activity.css";

const { locale, t } = useSiteLocale();
const admin = useAdmin();

const loading = ref(true);
const errorText = ref("");
const items = ref<ActivitySummary[]>([]);
const selected = ref<ActivityDetail>();
const editorOpen = ref(false);
const editingTarget = ref<ActivityDetail>();

async function loadList() {
  loading.value = true;
  errorText.value = "";
  const res = await listAdminActivities(admin.actor.value);
  loading.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  items.value = res.data;
  if (selected.value) {
    await selectActivity(selected.value.id);
  }
}

async function selectActivity(id: string) {
  const res = await getAdminActivity(id, admin.actor.value);
  if (res.ok) selected.value = res.data;
}

function openCreate() {
  editingTarget.value = undefined;
  editorOpen.value = true;
}

function openEdit() {
  if (!selected.value) return;
  editingTarget.value = selected.value;
  editorOpen.value = true;
}

async function onSaved(detail: ActivityDetail) {
  editorOpen.value = false;
  selected.value = detail;
  await loadList();
}

onMounted(loadList);
</script>

<template>
  <section class="activity-stack" data-testid="admin-activities-screen">
    <UiCard class="activity-panel" surface="auto">
      <div class="activity-toolbar">
        <h2>{{ t("activity.admin.heading") }}</h2>
        <div class="activity-inline-actions">
          <UiButton variant="secondary" size="sm" @click="loadList">
            {{ t("adminRoles.refresh") }}
          </UiButton>
          <UiButton
            v-if="admin.can('activity.manage')"
            variant="primary"
            size="sm"
            data-testid="admin-act-create"
            @click="openCreate"
          >
            {{ t("activity.admin.create") }}
          </UiButton>
        </div>
      </div>

      <UiNotice v-if="errorText" variant="warning" role="status">{{ errorText }}</UiNotice>
      <UiSpinner v-if="loading" :label="t('activity.loading')" />
      <UiEmptyState v-else-if="!items.length" :title="t('activity.empty')" />
      <UiTable v-else>
        <thead>
          <tr>
            <th>{{ t("activity.admin.title") }}</th>
            <th>{{ t("adminRoles.state") }}</th>
            <th>{{ t("activity.admin.startsAt") }}</th>
            <th>{{ t("adminRoles.action") }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in items" :key="item.id">
            <td>
              <strong>{{ item.title }}</strong>
              <div class="activity-meta">{{ item.slug }}</div>
            </td>
            <td>
              <UiBadge :variant="statusBadgeVariant(item.status)">
                {{ t(`activity.status.${item.status}`) }}
              </UiBadge>
            </td>
            <td>{{ formatDateRange(item.starts_at, item.ends_at, locale) }}</td>
            <td>
              <UiButton
                size="sm"
                variant="secondary"
                data-testid="admin-act-select"
                @click="selectActivity(item.id)"
              >
                {{ t("activity.admin.edit") }}
              </UiButton>
            </td>
          </tr>
        </tbody>
      </UiTable>
    </UiCard>

    <ActivityManagePanel
      v-if="selected"
      :detail="selected"
      :actor-id="admin.actor.value"
      @refresh="loadList"
      @edit="openEdit"
    />

    <ActivityFormDialog
      :open="editorOpen"
      :editing="editingTarget"
      :actor-id="admin.actor.value"
      @close="editorOpen = false"
      @saved="onSaved"
    />
  </section>
</template>
