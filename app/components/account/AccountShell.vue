<script setup lang="ts">
import { UiAvatar, UiButton, UiCard, UiDrawer, UiIconButton, UiSidebar } from "@neoverse-ui/vue";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import AccountNavigation from "~/components/account/AccountNavigation.vue";
import SiteIcon from "~/components/site/SiteIcon.vue";
import type { AccountSection } from "~/features/account/sections";
import type { AdminModule } from "~/features/admin/modules";
import type { Permission } from "~/features/authorization/client";
import "./account-shell.css";

const props = defineProps<{
  section?: AccountSection;
  module?: AdminModule;
  identity?: { label: string; user: string } | null;
  can?: (permission: Permission) => boolean;
}>();
const { t } = useSiteLocale();
const { currentRoute } = useRouter();
const title = computed(() => {
  if (props.module) return t(`admin.${props.module}`);
  return props.section ? t(`accountCenter.${props.section}`) : t("accountCenter.heading");
});
const compact = useState("account-sidebar-compact", () => false);
const mobile = ref(false);
const open = ref(false);
const content = ref<HTMLElement>();
let media: MediaQueryList | undefined;
function updateLayout() {
  mobile.value = !!media?.matches;
  open.value = false;
}
onMounted(() => {
  media = window.matchMedia("(max-width: 54rem)");
  updateLayout();
  media.addEventListener("change", updateLayout);
});
onBeforeUnmount(() => media?.removeEventListener("change", updateLayout));
watch(
  () => currentRoute.value.fullPath,
  () => {
    open.value = false;
    content.value?.focus();
  },
  { flush: "post" },
);
watch(
  () => props.identity?.user,
  () => {
    open.value = false;
  },
);
</script>

<template>
  <div class="account-shell" :class="{ 'account-shell--single': !identity }">
    <template v-if="identity">
      <UiCard v-if="!mobile" class="workspace-sidebar" surface="auto">
        <UiSidebar
          v-model:collapsed="compact"
          class="workspace-rail"
          :aria-label="t('accountCenter.navigation')"
          :expand-label="t('accountCenter.expand')"
          :collapse-label="t('accountCenter.collapse')"
        >
          <template #header>
            <div class="workspace-user" :title="`${identity.label} · @${identity.user}`">
              <UiAvatar :name="identity.label" size="sm" shape="circle" />
              <div v-if="!compact">
                <strong>{{ identity.label }}</strong>
                <small>@{{ identity.user }}</small>
              </div>
            </div>
          </template>
          <AccountNavigation :section="section" :module="module" :can="can" :compact="compact" />
        </UiSidebar>
      </UiCard>
      <UiDrawer
        v-else
        v-model:open="open"
        id="account-drawer"
        :aria-label="t('accountCenter.navigation')"
      >
        <div class="workspace-drawer">
          <div class="workspace-heading">
            <div class="workspace-user">
              <UiAvatar :name="identity.label" size="sm" shape="circle" />
              <div>
                <strong>{{ identity.label }}</strong>
                <small>@{{ identity.user }}</small>
              </div>
            </div>
            <UiIconButton variant="ghost" :label="t('accountCenter.close')" @click="open = false">
              <SiteIcon name="close" />
            </UiIconButton>
          </div>
          <AccountNavigation
            :section="section"
            :module="module"
            :can="can"
            @navigate="open = false"
          />
        </div>
      </UiDrawer>
    </template>
    <section ref="content" class="workspace-main" tabindex="-1" aria-labelledby="workspace-title">
      <header class="workspace-heading">
        <h1 id="workspace-title">{{ title }}</h1>
        <UiButton
          v-if="mobile && identity"
          variant="secondary"
          aria-controls="account-drawer"
          aria-haspopup="dialog"
          :aria-expanded="open"
          @click="open = true"
        >
          <template #leading><SiteIcon name="sidebar" /></template>
          {{ t("accountCenter.navigation") }}
        </UiButton>
      </header>
      <slot />
    </section>
  </div>
</template>
