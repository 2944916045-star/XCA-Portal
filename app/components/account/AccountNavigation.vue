<script setup lang="ts">
import { UiNavigationItem } from "@neoverse-ui/vue";
import { computed } from "vue";
import { NuxtLink } from "#components";
import SiteIcon from "~/components/site/SiteIcon.vue";
import { type AccountSection, accountLink, accountSections } from "~/features/account/sections";
import { type AdminModule, adminModules, allowsModule } from "~/features/admin/modules";
import type { Permission } from "~/features/authorization/client";

const props = defineProps<{
  compact?: boolean;
  section?: AccountSection;
  module?: AdminModule;
  can?: (permission: Permission) => boolean;
}>();
const emit = defineEmits<{ navigate: [] }>();
const { t } = useSiteLocale();
const modules = computed(() => {
  const can = props.can;
  return can ? adminModules.filter(({ name }) => allowsModule(name, can)) : [];
});
</script>

<template>
  <nav
    class="workspace-group"
    :class="{ 'workspace-group--compact': compact }"
    :aria-label="t('accountCenter.heading')"
    data-neoverse-selection-group
  >
    <p v-if="!compact">{{ t("accountCenter.heading") }}</p>
    <UiNavigationItem
      v-for="item in accountSections"
      :key="item"
      :as="NuxtLink"
      :to="accountLink(item)"
      :label="t(`accountCenter.${item}`)"
      :title="compact ? t(`accountCenter.${item}`) : undefined"
      :active="section === item"
      :aria-current="section === item ? 'page' : 'false'"
      :compact="compact"
      :stretch="!compact"
      :prefetch="false"
      indicator-placement="start"
      @click="emit('navigate')"
    >
      <template #icon><SiteIcon :name="item" /></template>
    </UiNavigationItem>
  </nav>
  <nav
    v-if="modules.length"
    class="workspace-group"
    :class="{ 'workspace-group--compact': compact }"
    :aria-label="t('admin.nav')"
    data-neoverse-selection-group
  >
    <p v-if="!compact">{{ t("admin.title") }}</p>
    <UiNavigationItem
      v-for="item in modules"
      :key="item.name"
      :as="NuxtLink"
      :to="item.path"
      :label="t(`admin.${item.name}`)"
      :title="compact ? t(`admin.${item.name}`) : undefined"
      :active="module === item.name"
      :aria-current="module === item.name ? 'page' : 'false'"
      :compact="compact"
      :stretch="!compact"
      :prefetch="false"
      :data-testid="item.name === 'overview' ? 'account-admin-entry' : undefined"
      indicator-placement="start"
      @click="emit('navigate')"
    >
      <template #icon
        ><SiteIcon :name="item.name === 'overview' ? 'metrics' : item.name" /></template
      >
    </UiNavigationItem>
  </nav>
</template>

<style scoped>
.workspace-group {
  display: grid;
  gap: var(--neoverse-sidebar-gap);
  padding-block-start: var(--neoverse-space-4);
}
.workspace-group p {
  margin: 0 var(--neoverse-space-2) var(--neoverse-space-2);
  color: var(--neoverse-color-text-muted);
  font-size: var(--neoverse-font-size-xs);
  line-height: var(--neoverse-line-height-snug);
}
.workspace-group:not(.workspace-group--compact) > a {
  justify-content: flex-start;
}
.workspace-group--compact {
  justify-items: center;
  padding-block-start: var(--neoverse-space-2);
}
.workspace-group + .workspace-group {
  margin-block-start: var(--neoverse-space-2);
  border-block-start: var(--neoverse-border-width-thin) solid var(--neoverse-color-border-subtle);
}
</style>
