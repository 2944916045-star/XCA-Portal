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
import { computed, ref } from "vue";
import { createAdminActivity, updateAdminActivity } from "~/features/activity/api";
import { activityDraft, activityPayload } from "~/features/activity/editor";
import {
  ACTIVITY_CATEGORIES,
  ACTIVITY_ELIGIBILITIES,
  ACTIVITY_FORMATS,
  ACTIVITY_ONLINE_POLICIES,
  ACTIVITY_VISIBILITIES,
  type ActivityDetail,
  activityErrorKey,
} from "~/features/activity/types";
import type { MessageKey } from "~/i18n";

const props = defineProps<{ editing?: ActivityDetail; actorId: string }>();
const emit = defineEmits<{ close: []; saved: [detail: ActivityDetail] }>();
const { t } = useSiteLocale();
const form = ref(activityDraft(props.editing));
const busy = ref(false);
const error = ref<MessageKey>();
const categories = computed(() =>
  ACTIVITY_CATEGORIES.map((value) => ({ value, label: t(`activity.category.${value}`) })),
);
const formats = computed(() =>
  ACTIVITY_FORMATS.map((value) => ({ value, label: t(`activity.format.${value}`) })),
);
const visibility = computed(() =>
  ACTIVITY_VISIBILITIES.map((value) => ({ value, label: t(`activity.visibility.${value}`) })),
);
const eligibility = computed(() =>
  ACTIVITY_ELIGIBILITIES.map((value) => ({ value, label: t(`activity.eligibility.${value}`) })),
);
const policies = computed(() =>
  ACTIVITY_ONLINE_POLICIES.map((value) => ({ value, label: t(`activity.policy.${value}`) })),
);

async function save() {
  if (busy.value) return;
  const edit = props.editing;
  const payload = activityPayload(form.value, edit);
  if ("error" in payload) {
    error.value = payload.error;
    return;
  }
  busy.value = true;
  error.value = undefined;
  const res = edit
    ? await updateAdminActivity(edit.id, { ...payload.input, version: edit.version }, props.actorId)
    : await createAdminActivity(payload.input, props.actorId);
  busy.value = false;
  if (res.ok) emit("saved", res.data);
  else
    error.value = activityErrorKey(
      res.code,
      !edit || form.value.slug.trim() !== edit.slug ? "create" : "edit",
    );
}
</script>

<template>
  <UiDialog
    open
    size="lg"
    :title="editing ? t('activity.admin.edit') : t('activity.admin.create')"
    @update:open="!$event && !busy && emit('close')"
  >
    <form
      id="activity-editor-form"
      class="activity-stack"
      @submit.prevent="save"
      @input="error = undefined"
    >
      <section class="activity-section">
        <h3>{{ t("activity.editor.basics") }}</h3>
        <div class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-title"
            :label="t('activity.admin.title')"
            required
          >
            <UiInput
              v-bind="controlAttrs"
              v-model="form.title"
              maxlength="160"
              data-testid="admin-act-title"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-slug"
            :label="t('activity.admin.slug')"
            required
          >
            <UiInput
              v-bind="controlAttrs"
              v-model="form.slug"
              maxlength="80"
              :disabled="Boolean(editing && editing.status !== 'draft')"
              data-testid="admin-act-slug"
            />
          </UiField>
        </div>
        <p v-if="editing && editing.status !== 'draft'" class="activity-muted">
          {{ t("activity.editor.fixedSlug") }}
        </p>
        <div class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-cat"
            :label="t('activity.admin.category')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="form.category"
              :options="categories"
              :aria-label="t('activity.admin.category')"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-organizer"
            :label="t('activity.admin.organizerLabel')"
          >
            <UiInput v-bind="controlAttrs" v-model="form.organizer_label" maxlength="120" />
          </UiField>
        </div>
        <UiField
          v-slot="{ controlAttrs }"
          control-id="act-summary"
          :label="t('activity.admin.summary')"
        >
          <UiInput v-bind="controlAttrs" v-model="form.summary" maxlength="400" />
        </UiField>
        <UiCheckbox v-model="form.featured">{{ t("activity.admin.featured") }}</UiCheckbox>
      </section>

      <section class="activity-section">
        <h3>{{ t("activity.editor.schedule") }}</h3>
        <div class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-start"
            :label="t('activity.admin.startsAt')"
            required
          >
            <UiInput v-bind="controlAttrs" v-model="form.starts_at" type="datetime-local" />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-end"
            :label="t('activity.admin.endsAt')"
            required
          >
            <UiInput v-bind="controlAttrs" v-model="form.ends_at" type="datetime-local" />
          </UiField>
        </div>
        <div class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-fmt"
            :label="t('activity.admin.format')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="form.format"
              :options="formats"
              :aria-label="t('activity.admin.format')"
              @update:model-value="error = undefined"
            />
          </UiField>
          <UiField
            v-if="form.format !== 'online'"
            v-slot="{ controlAttrs }"
            control-id="act-loc"
            :label="t('activity.admin.location')"
          >
            <UiInput v-bind="controlAttrs" v-model="form.location" maxlength="240" />
          </UiField>
        </div>
        <div v-if="form.format !== 'offline'" class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-online"
            :label="t('activity.admin.onlineUrl')"
          >
            <UiInput
              v-bind="controlAttrs"
              v-model="form.online_url"
              inputmode="url"
              maxlength="500"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-policy"
            :label="t('activity.admin.onlinePolicy')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="form.online_access_policy"
              :options="policies"
              :aria-label="t('activity.admin.onlinePolicy')"
            />
          </UiField>
        </div>
      </section>

      <section class="activity-section">
        <h3>{{ t("activity.editor.registration") }}</h3>
        <div class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-vis"
            :label="t('activity.admin.visibility')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="form.visibility"
              :options="visibility"
              :aria-label="t('activity.admin.visibility')"
            />
          </UiField>
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-elig"
            :label="t('activity.admin.eligibility')"
          >
            <UiSelect
              v-bind="controlAttrs"
              v-model="form.eligibility"
              :options="eligibility"
              :aria-label="t('activity.admin.eligibility')"
            />
          </UiField>
        </div>
        <div class="activity-form-grid">
          <UiField
            v-slot="{ controlAttrs }"
            control-id="act-cap"
            :label="t('activity.admin.capacity')"
          >
            <UiInput v-bind="controlAttrs" v-model="form.capacity" inputmode="numeric" />
          </UiField>
          <UiCheckbox v-model="form.waitlist_enabled">{{
            t("activity.admin.waitlist")
          }}</UiCheckbox>
        </div>
      </section>
      <section class="activity-section">
        <UiField
          v-slot="{ controlAttrs }"
          control-id="act-desc"
          :label="t('activity.admin.descriptionMd')"
        >
          <UiTextarea
            v-bind="controlAttrs"
            v-model="form.description_md"
            :rows="4"
            maxlength="32000"
          />
        </UiField>
        <UiField
          v-if="editing"
          v-slot="{ controlAttrs }"
          control-id="act-recap"
          :label="t('activity.admin.recapMd')"
        >
          <UiTextarea v-bind="controlAttrs" v-model="form.recap_md" :rows="3" maxlength="32000" />
        </UiField>
      </section>
    </form>
    <template #footer>
      <UiNotice v-if="error" role="alert" variant="warning">{{
        t(error, { count: editing?.registered_count ?? 0 })
      }}</UiNotice>
      <UiButton variant="secondary" :disabled="busy" @click="emit('close')">{{
        t("activity.admin.cancelBtn")
      }}</UiButton>
      <UiButton
        type="submit"
        form="activity-editor-form"
        :loading="busy"
        data-testid="admin-act-save"
        >{{
          t("activity.admin.save")
        }}</UiButton
      >
    </template>
  </UiDialog>
</template>
