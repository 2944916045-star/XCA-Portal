<script setup lang="ts">
import {
  UiButton,
  UiCheckbox,
  UiDialog,
  UiField,
  UiInput,
  UiNotice,
  UiSelect,
  UiTextarea,
} from "@neoverse-ui/vue";
import { computed, reactive, ref, watch } from "vue";
import { createAdminActivity, updateAdminActivity } from "~/features/activity/api";
import {
  ACTIVITY_CATEGORIES,
  ACTIVITY_ELIGIBILITIES,
  ACTIVITY_FORMATS,
  ACTIVITY_ONLINE_POLICIES,
  ACTIVITY_VISIBILITIES,
  type ActivityDetail,
  type ActivityInput,
  activityErrorKey,
} from "~/features/activity/types";

const props = defineProps<{
  open: boolean;
  editing?: ActivityDetail;
  actorId?: string;
}>();
const emit = defineEmits<{ close: []; saved: [detail: ActivityDetail] }>();
const { t } = useSiteLocale();

function localInput(iso?: string): string {
  const d = iso ? new Date(iso) : new Date(Date.now() + 24 * 3600_000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

const form = reactive({
  slug: "",
  title: "",
  summary: "",
  description_md: "",
  recap_md: "",
  category: "tech_talk",
  format: "offline",
  location: "",
  online_url: "",
  online_access_policy: "registered",
  organizer_label: "",
  starts_at: localInput(),
  ends_at: localInput(new Date(Date.now() + 26 * 3600_000).toISOString()),
  visibility: "public",
  eligibility: "active_member",
  capacity: "",
  waitlist_enabled: false,
  featured: false,
});

const busy = ref(false);
const errorText = ref("");

const categoryOpts = computed(() =>
  ACTIVITY_CATEGORIES.map((c) => ({ value: c, label: t(`activity.category.${c}`) })),
);
const formatOpts = computed(() =>
  ACTIVITY_FORMATS.map((f) => ({ value: f, label: t(`activity.format.${f}`) })),
);
const visOpts = computed(() =>
  ACTIVITY_VISIBILITIES.map((v) => ({ value: v, label: t(`activity.visibility.${v}`) })),
);
const eligOpts = computed(() =>
  ACTIVITY_ELIGIBILITIES.map((e) => ({ value: e, label: t(`activity.eligibility.${e}`) })),
);
const onlinePolicyOpts = computed(() =>
  ACTIVITY_ONLINE_POLICIES.map((p) => ({ value: p, label: p })),
);

watch(
  () => [props.open, props.editing] as const,
  ([isOpen, edit]) => {
    if (!isOpen) return;
    errorText.value = "";
    form.slug = edit?.slug ?? "";
    form.title = edit?.title ?? "";
    form.summary = edit?.summary ?? "";
    form.description_md = edit?.description_md ?? "";
    form.recap_md = edit?.recap_md ?? "";
    form.category = edit?.category ?? "tech_talk";
    form.format = edit?.format ?? "offline";
    form.location = edit?.location ?? "";
    form.online_url = edit?.online_url ?? "";
    form.online_access_policy = edit?.online_access_policy ?? "registered";
    form.organizer_label = edit?.organizer_label ?? "";
    form.starts_at = localInput(edit?.starts_at);
    form.ends_at = localInput(edit?.ends_at ?? new Date(Date.now() + 26 * 3600_000).toISOString());
    form.visibility = edit?.visibility ?? "public";
    form.eligibility = edit?.eligibility ?? "active_member";
    form.capacity = edit?.capacity ? String(edit.capacity) : "";
    form.waitlist_enabled = edit?.waitlist_enabled ?? false;
    form.featured = edit?.featured ?? false;
  },
);

async function save() {
  if (busy.value) return;
  busy.value = true;
  errorText.value = "";
  const cap = form.capacity.trim() ? Number.parseInt(form.capacity.trim(), 10) : null;
  const payload: ActivityInput = {
    slug: form.slug.trim(),
    title: form.title.trim(),
    summary: form.summary.trim(),
    description_md: form.description_md,
    recap_md: form.recap_md,
    category: form.category as ActivityInput["category"],
    format: form.format as ActivityInput["format"],
    location: form.location.trim(),
    online_url: form.online_url.trim() || null,
    online_access_policy: form.online_access_policy as ActivityInput["online_access_policy"],
    organizer_label: form.organizer_label.trim(),
    starts_at: new Date(form.starts_at).toISOString(),
    ends_at: new Date(form.ends_at).toISOString(),
    visibility: form.visibility as ActivityInput["visibility"],
    eligibility: form.eligibility as ActivityInput["eligibility"],
    capacity: Number.isFinite(cap) ? cap : null,
    waitlist_enabled: form.waitlist_enabled,
    featured: form.featured,
    speakers: props.editing?.speakers ?? [],
    agenda: props.editing?.agenda ?? [],
    resources: props.editing?.resources ?? [],
  };
  const res = props.editing
    ? await updateAdminActivity(
        props.editing.id,
        { ...payload, version: props.editing.version },
        props.actorId,
      )
    : await createAdminActivity(payload, props.actorId);
  busy.value = false;
  if (!res.ok) {
    errorText.value = t(activityErrorKey(res.code));
    return;
  }
  emit("saved", res.data);
}
</script>

<template>
  <UiDialog
    :open="open"
    :title="editing ? t('activity.admin.edit') : t('activity.admin.create')"
    @update:open="!$event && emit('close')"
  >
    <form id="activity-editor-form" class="activity-stack" @submit.prevent="save">
      <div class="pulse-form-grid">
        <UiField control-id="act-slug" :label="t('activity.admin.slug')" required>
          <template #default="{ controlAttrs }">
            <UiInput
              v-bind="controlAttrs"
              id="act-slug"
              v-model="form.slug"
              :disabled="Boolean(editing && editing.status !== 'draft')"
              data-testid="admin-act-slug"
            />
          </template>
        </UiField>
        <UiField control-id="act-title" :label="t('activity.admin.title')" required>
          <template #default="{ controlAttrs }">
            <UiInput
              v-bind="controlAttrs"
              id="act-title"
              v-model="form.title"
              data-testid="admin-act-title"
            />
          </template>
        </UiField>
      </div>

      <UiField control-id="act-summary" :label="t('activity.admin.summary')">
        <template #default="{ controlAttrs }">
          <UiInput v-bind="controlAttrs" id="act-summary" v-model="form.summary" />
        </template>
      </UiField>

      <div class="pulse-form-grid">
        <UiField control-id="act-cat" :label="t('activity.admin.category')">
          <UiSelect
            :model-value="form.category"
            :options="categoryOpts"
            @update:model-value="form.category = String($event)"
          />
        </UiField>
        <UiField control-id="act-fmt" :label="t('activity.admin.format')">
          <UiSelect
            :model-value="form.format"
            :options="formatOpts"
            @update:model-value="form.format = String($event)"
          />
        </UiField>
      </div>

      <div class="pulse-form-grid">
        <UiField control-id="act-vis" :label="t('activity.admin.visibility')">
          <UiSelect
            :model-value="form.visibility"
            :options="visOpts"
            @update:model-value="form.visibility = String($event)"
          />
        </UiField>
        <UiField control-id="act-elig" :label="t('activity.admin.eligibility')">
          <UiSelect
            :model-value="form.eligibility"
            :options="eligOpts"
            @update:model-value="form.eligibility = String($event)"
          />
        </UiField>
      </div>

      <div class="pulse-form-grid">
        <UiField control-id="act-start" :label="t('activity.admin.startsAt')" required>
          <template #default="{ controlAttrs }">
            <UiInput
              v-bind="controlAttrs"
              id="act-start"
              v-model="form.starts_at"
              type="datetime-local"
            />
          </template>
        </UiField>
        <UiField control-id="act-end" :label="t('activity.admin.endsAt')" required>
          <template #default="{ controlAttrs }">
            <UiInput
              v-bind="controlAttrs"
              id="act-end"
              v-model="form.ends_at"
              type="datetime-local"
            />
          </template>
        </UiField>
      </div>

      <div class="pulse-form-grid">
        <UiField control-id="act-loc" :label="t('activity.admin.location')">
          <template #default="{ controlAttrs }">
            <UiInput v-bind="controlAttrs" id="act-loc" v-model="form.location" />
          </template>
        </UiField>
        <UiField control-id="act-cap" :label="t('activity.admin.capacity')">
          <template #default="{ controlAttrs }">
            <UiInput v-bind="controlAttrs" id="act-cap" v-model="form.capacity" />
          </template>
        </UiField>
      </div>

      <div class="pulse-form-grid">
        <UiField control-id="act-online" :label="t('activity.admin.onlineUrl')">
          <template #default="{ controlAttrs }">
            <UiInput v-bind="controlAttrs" id="act-online" v-model="form.online_url" />
          </template>
        </UiField>
        <UiField control-id="act-policy" :label="t('activity.admin.onlinePolicy')">
          <UiSelect
            :model-value="form.online_access_policy"
            :options="onlinePolicyOpts"
            @update:model-value="form.online_access_policy = String($event)"
          />
        </UiField>
      </div>

      <div class="activity-inline-actions">
        <UiCheckbox v-model="form.waitlist_enabled" :label="t('activity.admin.waitlist')" />
        <UiCheckbox v-model="form.featured" :label="t('activity.admin.featured')" />
      </div>

      <UiField control-id="act-desc" :label="t('activity.admin.descriptionMd')">
        <template #default="{ controlAttrs }">
          <UiTextarea v-bind="controlAttrs" id="act-desc" v-model="form.description_md" :rows="4" />
        </template>
      </UiField>
      <UiField v-if="editing" control-id="act-recap" :label="t('activity.admin.recapMd')">
        <template #default="{ controlAttrs }">
          <UiTextarea v-bind="controlAttrs" id="act-recap" v-model="form.recap_md" :rows="3" />
        </template>
      </UiField>

      <UiNotice v-if="errorText" variant="warning" role="status">{{ errorText }}</UiNotice>
    </form>
    <template #footer>
      <UiButton variant="secondary" @click="emit('close')">
        {{ t("activity.admin.cancelBtn") }}
      </UiButton>
      <UiButton
        type="submit"
        form="activity-editor-form"
        variant="primary"
        :loading="busy"
        data-testid="admin-act-save"
      >
        {{ t("activity.admin.save") }}
      </UiButton>
    </template>
  </UiDialog>
</template>
