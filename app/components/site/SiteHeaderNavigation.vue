<script setup lang="ts">
import { type TabOption, UiTabs } from "@neoverse-ui/vue";
import { computed } from "vue";
import { SITE } from "~/config/site";
import { ContextMenuHost, useNavigationMenu } from "~/features/context-menu";

const emit = defineEmits<{ navigate: [] }>();
const { t } = useSiteLocale();
const route = useRoute();
const menu = useNavigationMenu();
const options = computed<TabOption[]>(() =>
  SITE.navigation.map((item) => ({
    value: SITE.routes[item.route],
    label: t(item.label),
  })),
);
const activePath = computed(() =>
  route.path === SITE.routes.vibeSubmit ? SITE.routes.vibe : route.path,
);

// Nuxt 4's NavigateToOptions drops `force`, but the runtime forwards it to Vue Router's push,
// which needs it to restart a navigation when the active tab is clicked again.
// Nuxt 4 的 NavigateToOptions 类型移除了 force，但运行时会转发给 Vue Router 的 push；
// 重复点击当前标签时需要它重新启动导航。
type ForcedNavigateOptions = Parameters<typeof navigateTo>[1] & { force: boolean };
function go(path: string) {
  void navigateTo(path, { force: true } as ForcedNavigateOptions);
}

function navigate(path: string) {
  go(path);
  emit("navigate");
}

// UiTabs only emits on a changed value, but re-clicking the active tab must still start a
// navigation so a delayed route transition can be interrupted as it was with links.
// UiTabs 仅在选中值变化时发出事件，但重复点击当前标签仍需启动导航，以便像链接一样打断延迟的路由过渡。
function handleClick(event: MouseEvent) {
  const tab = (event.target as Element).closest<HTMLElement>("[role=tab]");
  if (!tab || tab.getAttribute("aria-selected") !== "true") return;
  const index = [...(tab.parentElement?.querySelectorAll("[role=tab]") ?? [])].indexOf(tab);
  const path = options.value[index]?.value;
  if (path) go(path);
  emit("navigate");
}
</script>

<template>
  <!-- The tabs are native buttons, so Enter and Space already dispatch the click handled below.
       标签本身是原生按钮，Enter 与空格已经会派发下方处理的点击事件。 -->
  <!-- biome-ignore lint/a11y/useKeyWithClickEvents: native tab buttons bubble keyboard activation as clicks. -->
  <nav
    class="site-navigation"
    :aria-label="t('nav.label')"
    :ref="menu.regionRef"
    @click="handleClick"
  >
    <ContextMenuHost :menu="menu" />
    <UiTabs
      variant="pill"
      :options="options"
      :model-value="activePath"
      :ariaLabel="t('nav.label')"
      @update:model-value="navigate"
    />
  </nav>
</template>
