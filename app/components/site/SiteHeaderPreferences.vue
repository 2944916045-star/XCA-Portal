<script setup lang="ts">
import {
  type SegmentOption,
  UiAction,
  UiControlSurface,
  UiSegmentedControl,
} from "@neoverse-ui/vue";
import { type Component, computed, h, onBeforeUnmount, onMounted, ref } from "vue";
import { NuxtLink } from "#components";
import type { SiteTheme } from "~/composables/useSiteTheme";
import { SITE, TERMINAL_LOGIN_LINK } from "~/config/site";
import { getAuthClient } from "~/features/auth/session/client";
import { locales } from "~/i18n";
import SiteIcon from "./SiteIcon.vue";

const props = defineProps<{ labelled?: boolean }>();
const { selectedLocale, t, setLocale } = useSiteLocale();
const { theme, setTheme } = useSiteTheme();
const writesReady = ref<boolean>();
const accountStatus = ref(getAuthClient().getSnapshot().status);
let stopAuth: (() => void) | undefined;
let unsubscribe: (() => void) | undefined;
onMounted(() => {
  const auth = getAuthClient();
  accountStatus.value = auth.getSnapshot().status;
  unsubscribe = auth.subscribe(({ status }) => {
    accountStatus.value = status;
  });
  stopAuth = auth.start();
  void auth.canCoordinateWrites().then((ready) => {
    writesReady.value = ready;
  });
});
onBeforeUnmount(() => {
  unsubscribe?.();
  stopAuth?.();
});

// Keep the standard mode shapes: selection changes only move the shared plate, so the sun,
// moon and monitor never swap silhouettes or play a separate spring resize.
// 保持标准模式外形：选中变化只移动共享选中底板，太阳、月亮与显示器不换轮廓，
// 也不播放额外的弹簧缩放。
const themeIcons: Record<SiteTheme, Component> = {
  system: () => h(SiteIcon, { name: "system" }),
  light: () => h(SiteIcon, { name: "light" }),
  dark: () => h(SiteIcon, { name: "dark" }),
};
const themeGroup = ref<HTMLElement | null>(null);
const themeOptions = computed<SegmentOption[]>(() =>
  SITE.themes.map((value) => ({
    value,
    label: t(`theme.${value}`),
    ariaLabel: t(`theme.${value}`),
    icon: themeIcons[value],
  })),
);
const localeOptions = computed<SegmentOption[]>(() =>
  locales.map((value) => ({
    value,
    label: t(`locale.short.${value}`),
    ariaLabel: t(`locale.${value}`),
  })),
);
function selectTheme(value: string) {
  if (value !== "light" && value !== "dark" && value !== "system") return;
  const index = SITE.themes.indexOf(value);
  const origin =
    themeGroup.value?.querySelectorAll<HTMLElement>("[role=radio]")[index] ??
    themeGroup.value ??
    undefined;
  setTheme(value, { origin });
}
</script>

<template>
  <div class="site-controls">
    <div class="site-preference-group">
      <p v-if="props.labelled" class="site-preference-label">{{ t("locale.label") }}</p>
      <UiControlSurface edge-mode="local">
        <UiSegmentedControl
          surface="none"
          shape="pill"
          variant="language"
          :options="localeOptions"
          :model-value="selectedLocale"
          :aria-label="t('locale.label')"
          @update:model-value="setLocale"
        />
      </UiControlSurface>
    </div>
    <div ref="themeGroup" class="site-preference-group" data-xca-theme-origin>
      <p v-if="props.labelled" class="site-preference-label">{{ t("theme.label") }}</p>
      <UiControlSurface edge-mode="local">
        <UiSegmentedControl
          surface="none"
          shape="pill"
          variant="icon"
          :options="themeOptions"
          class="site-theme-control"
          :model-value="theme"
          :aria-label="t('theme.label')"
          @update:model-value="selectTheme"
        />
      </UiControlSurface>
    </div>
    <UiAction
      :as="NuxtLink"
      :to="accountStatus === 'guest' ? TERMINAL_LOGIN_LINK : '/account'"
      variant="ghost"
      size="sm"
      data-xca-theme-anchor
      :title="writesReady === false ? t('account.writeCoordinationUnavailable') : undefined"
    >
      {{
        t(
          writesReady === false
            ? "account.readOnly"
            : writesReady && accountStatus === "guest"
              ? "account.signin"
              : "account.personal",
        )
      }}
    </UiAction>
  </div>
</template>
