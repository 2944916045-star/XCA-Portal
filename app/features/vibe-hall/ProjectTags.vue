<script setup lang="ts">
import { attachLayoutReflow, presenceTransitionName } from "@neoverse-ui/motion";
import { presence, UiBadge, UiTag } from "@neoverse-ui/vue";
import { useTemplateRef, watchPostEffect } from "vue";
import { normalizeSearch } from "./projects";

const props = defineProps<{
  tags: readonly string[];
  filterTerm?: string;
  removable?: boolean;
  disabled?: boolean;
  reflowRoot?: HTMLElement | null;
}>();
defineEmits<{ filter: [term: string]; remove: [tag: string] }>();
const { t } = useSiteLocale();
const list = useTemplateRef<HTMLUListElement>("list");

watchPostEffect((onCleanup) => {
  if (props.reflowRoot && list.value) {
    onCleanup(attachLayoutReflow(props.reflowRoot, list.value, "li"));
  }
});
</script>

<template>
  <ul v-if="removable || tags.length" ref="list" class="project-tags" :aria-label="t('vibe.tags')">
    <!-- Shared reflow handles movement while Vue applies the presence transitions.
      共享重排负责位移，Vue 负责应用入场和离场过渡。 -->
    <TransitionGroup
      :name="presenceTransitionName"
      :css="removable === true"
      move-class="project-tags-move"
      @before-leave="(element) => element.setAttribute('inert', '')"
    >
      <li v-for="tag in tags" :key="tag" v-bind="removable ? presence('fade') : undefined">
        <UiTag
          v-if="filterTerm !== undefined || removable"
          class="project-tags__item"
          :size="removable ? 'md' : 'sm'"
          :interactive="filterTerm !== undefined"
          :selected="filterTerm === normalizeSearch(tag)"
          :removable="removable"
          :disabled="disabled"
          :remove-label="removable ? t('vibe.removeTag', { tag }) : undefined"
          @update:selected="$emit('filter', $event ? tag : '')"
          @remove="$emit('remove', tag)"
        >
          <span class="project-tags__label">{{ tag }}</span>
        </UiTag>
        <UiBadge v-else class="project-tags__item" variant="neutral">
          <span class="project-tags__label">{{ tag }}</span>
        </UiBadge>
      </li>
    </TransitionGroup>
  </ul>
</template>

<style scoped>
.project-tags {
  display: flex;
  flex-wrap: wrap;
  gap: var(--neoverse-space-2);
  min-inline-size: 0;
  overflow-wrap: anywhere;
  padding: 0;
  margin: 0;
  list-style: none;
}

.project-tags:empty {
  display: none;
}

.project-tags li,
.project-tags__item {
  max-inline-size: 100%;
}

.project-tags__label {
  white-space: normal;
}
</style>
