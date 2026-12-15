<script setup lang="ts">
import { UiAction, UiDialog } from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref } from "vue";
import { SITE } from "~/config/site";

const { t } = useSiteLocale();
const open = ref(false);
let intro: MutationObserver | undefined;

onMounted(() => {
  // The home entry releases the same gate on completion, skip and interruption.
  // 首页入场正常结束、跳过或中断时都会解除同一个标记。
  const root = document.documentElement;
  if (!root.hasAttribute("data-xca-intro")) {
    open.value = true;
    return;
  }
  intro = new MutationObserver(() => {
    if (root.hasAttribute("data-xca-intro")) return;
    intro?.disconnect();
    open.value = true;
  });
  intro.observe(root, { attributeFilter: ["data-xca-intro"] });
});
onBeforeUnmount(() => intro?.disconnect());
</script>

<template>
  <UiDialog
    v-if="open"
    open
    :title="t('preview.title')"
    :description="t('preview.description')"
    :motion-source="null"
    close-on-backdrop
    @update:open="open = $event"
  >
    <div class="preview-letter">
      <p>{{ t("preview.limitations") }}</p>
      <p>{{ t("preview.feedback") }}</p>
      <p>{{ t("preview.thanks") }}</p>
      <p class="preview-letter__signature">
        <strong>{{ t("footer.copyrightAuthor") }}</strong>
        <span>{{ SITE.brand.acronym }} {{ t("brand.name") }}</span>
      </p>
    </div>
    <template #footer>
      <UiAction
        variant="secondary"
        :href="`${SITE.links.repository}/issues/new`"
        target="_blank"
        rel="noopener noreferrer"
      >
        {{ t("preview.issue") }}
      </UiAction>
      <UiAction as="button" variant="primary" data-testid="preview-dismiss" @click="open = false">
        {{ t("preview.dismiss") }}
      </UiAction>
    </template>
  </UiDialog>
</template>

<style scoped>
.preview-letter {
  display: grid;
  gap: var(--neoverse-space-3);
  line-height: var(--neoverse-line-height-relaxed);
}
.preview-letter p {
  margin: 0;
}
.preview-letter__signature {
  display: grid;
  text-align: end;
  font-size: var(--neoverse-font-size-sm);
  color: var(--neoverse-color-text-secondary);
}
.preview-letter__signature strong {
  color: var(--neoverse-color-text-primary);
  font-weight: var(--neoverse-font-weight-semibold);
}
</style>
