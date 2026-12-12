<script setup lang="ts">
import { UiButton, UiInput, UiInputGroup, UiPopover } from "@neoverse-ui/vue";
import { computed, ref } from "vue";
import AuditClockWheel from "~/components/admin/AuditClockWheel.vue";
import SiteIcon from "~/components/site/SiteIcon.vue";
import { useSiteLocale } from "~/composables/useSiteLocale";

const props = defineProps<{ label: string; disabled: boolean; invalid: boolean }>();
const time = defineModel<string>({ required: true });
const { t } = useSiteLocale();
const open = ref(false);
const editing = ref(false);
const validation = computed(() => (props.invalid && !editing.value ? "error" : "none"));
const adjust = computed(() => t("adminAudit.adjustTime", { label: props.label }));
const hour = ref(0);
const minute = ref(0);

function toggle(show: boolean) {
  if (show) {
    hour.value = props.invalid ? 0 : Number(time.value.slice(0, 2));
    minute.value = props.invalid ? 0 : Number(time.value.slice(3));
  }
  open.value = show;
}

function confirm() {
  time.value = `${String(hour.value).padStart(2, "0")}:${String(minute.value).padStart(2, "0")}`;
  open.value = false;
}

function focus(event: FocusEvent) {
  editing.value = true;
  if (event.target instanceof HTMLInputElement) event.target.select();
}

function input(value: string | number) {
  time.value = String(value)
    .replace(/^(\d\d)(\d\d)$/, "$1:$2")
    .replace(/^(\d):/, "0$1:");
}
</script>

<template>
  <UiInputGroup :aria-label="label" :disabled="disabled" :validation="validation">
    <UiInput
      :model-value="time"
      :disabled="disabled"
      :validation="validation"
      :aria-label="label"
      inputmode="numeric"
      autocomplete="off"
      maxlength="5"
      placeholder="HH:mm"
      @focus="focus"
      @blur="editing = false"
      @update:model-value="input"
    />
    <UiPopover
      :open="open"
      class="clock-trigger"
      :disabled="disabled"
      :aria-label="adjust"
      placement="bottom-end"
      trigger-size="sm"
      trigger-variant="ghost"
      @update:open="toggle"
    >
      <template #trigger>
        <span role="img" :aria-label="adjust" class="clock-icon">
          <SiteIcon name="clock" />
        </span>
      </template>
      <div v-if="open" class="clock-panel">
        <div class="clock-labels" aria-hidden="true">
          <span>{{ t("adminAudit.hour") }}</span>
          <span>{{ t("adminAudit.minute") }}</span>
        </div>
        <div class="clock-wheels">
          <AuditClockWheel
            v-model="hour"
            :label="t('adminAudit.hour')"
            :count="24"
            @confirm="confirm"
          />
          <AuditClockWheel
            v-model="minute"
            :label="t('adminAudit.minute')"
            :count="60"
            @confirm="confirm"
          />
        </div>
        <div class="clock-actions">
          <UiButton type="button" variant="ghost" size="sm" @click="open = false">
            {{ t("interaction.cancel") }}
          </UiButton>
          <UiButton type="button" size="sm" @click="confirm">
            {{ t("adminAudit.done") }}
          </UiButton>
        </div>
      </div>
    </UiPopover>
  </UiInputGroup>
</template>

<style scoped>
.clock-trigger {
  flex: none;
  align-self: center;
  margin-inline-end: var(--neoverse-space-1);
}
.clock-icon {
  display: grid;
  color: var(--neoverse-color-text-secondary);
}
.clock-icon svg {
  inline-size: var(--neoverse-icon-size-md);
  block-size: var(--neoverse-icon-size-md);
}
.clock-panel {
  display: grid;
  inline-size: min(14rem, 100vw - 2 * (var(--neoverse-space-4) + var(--neoverse-overlay-padding)));
  gap: var(--neoverse-space-2);
}
.clock-labels,
.clock-wheels {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--neoverse-space-3);
  text-align: center;
}
.clock-labels {
  padding-block-start: var(--neoverse-space-1);
  color: var(--neoverse-color-text-secondary);
  font-size: var(--neoverse-font-size-xs);
}
.clock-wheels {
  position: relative;
  isolation: isolate;
}
.clock-wheels::before {
  content: ":";
  position: absolute;
  z-index: -1;
  inset-inline: 0;
  align-self: center;
  line-height: var(--neoverse-button-height-md);
  font-weight: var(--neoverse-font-weight-semibold);
  background: var(--neoverse-select-option-selected-background);
  border-radius: var(--neoverse-select-option-radius);
}
/* Keep the selected row sharp even when only three rows fit.
   只显示三行时，渐隐和模糊也不覆盖选中行。 */
@media (forced-colors: none) {
  .clock-wheels {
    --edge: min(var(--neoverse-space-12), 50% - var(--neoverse-button-height-md) / 2);
    --fade: linear-gradient(
      transparent,
      var(--neoverse-color-black) var(--edge),
      var(--neoverse-color-black) calc(100% - var(--edge)),
      transparent
    );
    -webkit-mask-image: var(--fade);
    mask-image: var(--fade);
  }
  .clock-wheels::after {
    --blur: linear-gradient(
      var(--neoverse-color-black),
      transparent var(--edge),
      transparent calc(100% - var(--edge)),
      var(--neoverse-color-black)
    );
    content: "";
    position: absolute;
    inset: 0;
    pointer-events: none;
    -webkit-backdrop-filter: blur(0.2em);
    backdrop-filter: blur(0.2em);
    -webkit-mask-image: var(--blur);
    mask-image: var(--blur);
  }
}
.clock-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-color-border-subtle);
  padding-block-start: var(--neoverse-space-2);
}
</style>
