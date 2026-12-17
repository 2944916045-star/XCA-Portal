<script setup lang="ts">
import {
  attachLayoutSizeMotion,
  presenceAppearClassName,
  presenceDataAttribute,
} from "@neoverse-ui/motion";
import { type TabOption, UiTabs } from "@neoverse-ui/vue";
import { computed, nextTick, ref, shallowRef, watch } from "vue";
import "./site-navigation.css";
import { ACCOUNT_ROUTE, SITE } from "~/config/site";
import { ContextMenuHost, useNavigationMenu } from "~/features/context-menu";

const props = defineProps<{ account: boolean; docked: boolean; keyboardOpen: boolean }>();
const emit = defineEmits<{ navigate: [] }>();
const { locale, t } = useSiteLocale();
const route = useRoute();
const router = useRouter();
const dockIntent = shallowRef<{ path: string }>();
const selectedPath = computed(() => {
  const path = props.docked
    ? (dockIntent.value?.path ?? router.currentRoute.value.path)
    : route.path;
  if (path === SITE.routes.vibeSubmit) return SITE.routes.vibe;
  if (path.startsWith(`${SITE.routes.activities}/`)) return SITE.routes.activities;
  if (path.startsWith(`${ACCOUNT_ROUTE}/`)) return ACCOUNT_ROUTE;
  return path === "/admin" || path.startsWith("/admin/") ? ACCOUNT_ROUTE : path;
});
const menu = useNavigationMenu();
const navigation = ref<HTMLElement | null>(null);
const options = computed<TabOption[]>(() => [
  ...SITE.navigation.map((item) => ({
    value: SITE.routes[item.route],
    label: t(item.label),
  })),
  // A signed-out visitor never sees the account tab, so the route stays reachable through
  // the terminal alone until a session exists.
  // 未登录访客看不到个人中心标签，因此在会话建立前只能通过终端进入该路由。
  ...(props.account ? [{ value: ACCOUNT_ROUTE, label: t("account.personal") }] : []),
]);

function bindRegion(element: Element | object | null) {
  navigation.value = element instanceof HTMLElement ? element : null;
}

watch(
  [navigation, () => props.docked],
  ([root, docked], _, onCleanup) => {
    // The mobile Dock only handles activation and horizontal dragging.
    // 移动端 Dock 只负责点按与横向拖动，不绑定站点上下文菜单。
    menu.regionRef(docked ? null : root);
    if (docked) menu.isOpen.value = false;
    if (!root || !docked) return;
    onCleanup(
      attachLayoutSizeMotion(root, {
        targets: ".ui-tabs__list",
        attributes: ["data-xca-locale", "data-xca-account"],
        rootAttributesOnly: true,
      }),
    );
  },
  { flush: "post" },
);

function tabs() {
  return [...(navigation.value?.querySelectorAll<HTMLElement>('[role="tab"]') ?? [])];
}

// A tab that joins the list arrives through the shared presence engine while the header's
// size motion slides the surviving tabs to their new places.
// 新加入的标签经由共享出现动效入场，页头尺寸动效同时把既有标签滑动到新位置。
watch(
  () => props.account,
  async (signedIn, previous) => {
    if (signedIn === previous) return;
    const before = new Set(tabs());
    await nextTick();
    for (const tab of tabs()) {
      if (before.has(tab)) continue;
      tab.classList.add(presenceAppearClassName);
      tab.setAttribute(presenceDataAttribute, "fade");
    }
  },
);

// Nuxt 4's NavigateToOptions drops `force`, but the runtime forwards it to Vue Router's push,
// which needs it to restart a navigation when the active tab is clicked again.
// Nuxt 4 的 NavigateToOptions 类型移除了 force，但运行时会转发给 Vue Router 的 push；
// 重复点击当前标签时需要它重新启动导航。
type ForcedNavigateOptions = Parameters<typeof navigateTo>[1] & { force: boolean };
async function navigate(path: string) {
  // Keep the dragged plate on its destination while the route snapshot delays the commit.
  // 路由快照延后提交时，滑块留在刚选中的目标上，不弹回旧标签。
  const intent = props.docked ? { path } : undefined;
  if (intent) dockIntent.value = intent;
  try {
    const navigation = navigateTo(path, { force: true } as ForcedNavigateOptions);
    emit("navigate");
    await navigation;
  } finally {
    if (intent && dockIntent.value === intent) dockIntent.value = undefined;
  }
}

// UiTabs only emits on a changed value, but re-clicking the active tab must still start a
// navigation so a delayed route transition can be interrupted as it was with links.
// UiTabs 仅在选中值变化时发出事件，但重复点击当前标签仍需启动导航，以便像链接一样打断延迟的路由过渡。
async function handleClick(event: MouseEvent) {
  const tab = (event.target as Element).closest<HTMLElement>("[role=tab]");
  if (tab?.getAttribute("aria-selected") !== "true") return;
  const index = [...(tab.parentElement?.querySelectorAll("[role=tab]") ?? [])].indexOf(tab);
  const path = options.value[index]?.value;
  if (path) await navigate(path);
}
</script>

<template>
  <!-- The tabs are native buttons, so Enter and Space already dispatch the click handled below.
       标签本身是原生按钮，Enter 与空格已经会派发下方处理的点击事件。 -->
  <!-- biome-ignore lint/a11y/useKeyWithClickEvents: native tab buttons bubble keyboard activation as clicks. -->
  <nav
    v-show="!docked || !keyboardOpen"
    :ref="bindRegion"
    class="site-navigation"
    :class="{ 'site-navigation--dock': docked }"
    :style="{ '--xca-dock-max-tabs': SITE.navigation.length + 1 }"
    :data-xca-locale="docked ? locale : undefined"
    :data-xca-account="docked ? (account ? 'member' : 'guest') : undefined"
    :aria-label="t('nav.label')"
    @contextmenu="docked && $event.preventDefault()"
    @click="handleClick"
  >
    <ContextMenuHost v-if="!docked" :menu="menu" />
    <UiTabs
      variant="pill"
      :options="options"
      :model-value="selectedPath"
      v-bind="{ ariaLabel: t('nav.label') }"
      @update:model-value="navigate"
    />
  </nav>
</template>
