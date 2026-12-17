<script setup lang="ts">
import { UiAction, UiDialog } from "@neoverse-ui/vue";
import { onBeforeUnmount, onMounted, ref } from "vue";
import { SITE } from "~/config/site";
import { type MessageKey, translate } from "~/i18n";

const DISMISSED_KEY = "xca-preview-notice";
const NOTICE_KEYS: MessageKey[] = [
  "preview.title",
  "preview.description",
  "preview.limitations",
  "preview.feedback",
  "preview.thanks",
  "preview.issue",
  "preview.dismiss",
];

// Any bilingual copy change produces a new revision so the announcement appears once again.
// 任一双语文案变化都会产生新的修订值，使公告重新显示一次。
function previewRevision(): string {
  const content = (["zh-CN", "en"] as const)
    .flatMap((locale) => NOTICE_KEYS.map((key) => translate(locale, key)))
    .join("\n");
  let hash = 2166136261;
  for (let index = 0; index < content.length; index += 1) {
    hash ^= content.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0).toString(36);
}

const revision = previewRevision();
const { t } = useSiteLocale();
const { $invitationLink } = useNuxtApp();
const ready = ref(false);
const open = ref(false);
let intro: MutationObserver | undefined;

function isDismissed(): boolean {
  try {
    return localStorage.getItem(DISMISSED_KEY) === revision;
  } catch {
    // Storage access can fail under strict privacy policies and keeps the notice available.
    // 严格隐私策略下存储访问可能失败，此时仍保持公告可用。
    return false;
  }
}

function rememberDismissed(): void {
  try {
    localStorage.setItem(DISMISSED_KEY, revision);
  } catch {
    // Storage access can fail under strict privacy policies and only affects later reloads.
    // 严格隐私策略下存储访问可能失败，仅影响后续刷新。
  }
}

function setOpen(value: boolean): void {
  open.value = value;
  if (!value) rememberDismissed();
}

onMounted(() => {
  // Leave activation unobstructed without acknowledging the notice on the visitor's behalf.
  // 不遮挡邀请激活，也不替访客确认公告。
  if ($invitationLink.value !== undefined || isDismissed()) return;
  // The home entry releases the same gate on completion, skip and interruption.
  // 首页入场正常结束、跳过或中断时都会解除同一个标记。
  const root = document.documentElement;
  if (!root.hasAttribute("data-xca-intro")) {
    ready.value = true;
    open.value = true;
    return;
  }
  intro = new MutationObserver(() => {
    if (root.hasAttribute("data-xca-intro")) return;
    intro?.disconnect();
    ready.value = true;
    open.value = true;
  });
  intro.observe(root, { attributeFilter: ["data-xca-intro"] });
});
onBeforeUnmount(() => intro?.disconnect());
</script>

<template>
  <UiDialog
    v-if="ready"
    :open="open"
    class="site-preview-notice"
    :title="t('preview.title')"
    :description="t('preview.description')"
    :motion-source="null"
    close-on-backdrop
    @update:open="setOpen"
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
        :href="`${SITE.links.repository}/issues/new?template=bug_report.yml`"
        target="_blank"
        rel="noopener noreferrer"
      >
        {{ t("preview.issue") }}
      </UiAction>
      <UiAction as="button" variant="primary" data-testid="preview-dismiss" @click="setOpen(false)">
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
