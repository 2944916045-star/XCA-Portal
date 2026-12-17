<script setup lang="ts">
import { UiButton, UiToast } from "@neoverse-ui/vue";
import type { VNodeRef } from "vue";
import { computed, markRaw, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { onBeforeRouteLeave } from "vue-router";
import { SITE, TERMINAL_ANCHOR } from "~/config/site";
import { type AuthSnapshot, getAuthClient } from "~/features/auth/session/client";
import {
  applyPreferenceRow,
  ContextMenuHost,
  copyText,
  preferenceMenuEntries,
  type RegionRef,
  readClipboard,
  runTerminalMenuAction,
  terminalMenuEntries,
  useContextMenu,
  useTitleMenu,
} from "~/features/context-menu";
import { CaIntroMark, IntroSkipHint, useIntroPresentation } from "~/features/intro";
import { createTerminalAuth } from "~/features/terminal/client-auth";
import { restoreTerminalOnMount, useTerminalSession } from "~/features/terminal/client-session";
import TerminalFocusBackdrop from "~/features/terminal/components/TerminalFocusBackdrop.vue";
import TerminalHost from "~/features/terminal/components/TerminalHost.vue";
import type { TerminalServices } from "~/features/terminal/core/types";
import type { MessageKey } from "~/i18n";
import HeroTitle from "./HeroTitle.vue";
import { useHeroSubtitle } from "./useHeroSubtitle";
import { useOidcLogin } from "./useOidcLogin";

const { locale, setLocale, t } = useSiteLocale();
const route = useRoute();
const { $invitationLink } = useNuxtApp();
// Finish the current subtitle before pausing it while the terminal is in use.
// 使用终端时，副标题打完当前句再暂停。
const terminalEngaged = ref(false);
const headingSettled = ref(false);
const { theme, setTheme } = useSiteTheme();
const {
  phase,
  fullEntry,
  revealing,
  introScene,
  markStage,
  bootLines,
  bootProgress,
  bannerRowsVisible,
  bannerCaptionLines,
  expanded,
  shadeActive,
  anchor,
  terminalRef,
  markRef,
  startIntro,
  skipIntro,
  toggleExpanded,
} = useIntroPresentation(
  () => session.registry.list().length,
  () => $invitationLink.value !== undefined,
);
const {
  variants: subtitleVariants,
  line: subtitleLine,
  letters: subtitleLetters,
  visible: subtitleVisibleLetters,
  paused: subtitlePaused,
  cursorReady: subtitleCursorReady,
  settled: subtitleSettled,
  root: subtitleRoot,
} = useHeroSubtitle({
  active: computed(() => headingSettled.value),
  engaged: terminalEngaged,
});
// The welcome retypes with the intro brand stage and keeps typing into the ready page, so a
// replay runs the typewriter together with the animation instead of after it.
// 欢迎语随入场的 brand 阶段重新打字，并延续到就绪页面，使重播的打字机与动画同步。
const headingActive = computed(
  () => phase.value === "brand" || phase.value === "reveal" || phase.value === "ready",
);
watch(headingActive, (active) => {
  if (active) return;
  headingSettled.value = false;
  terminalEngaged.value = false;
});
const terminalActions = {
  toggleExpanded,
  expanded: () => expanded.value,
  insertText: (text: string) => terminalRef.value?.insertText(text),
};
// The page centre reports preparation until the CA mark starts drawing.
// 标识开始绘制前，页面中央报告准备状态。
const caPreparing = computed(() => phase.value === "logo" && markStage.value === "preparing");
// The skip hint waits for the loading report to leave and the CA mark to finish drawing; it
// then stays through the handoff until the boot output takes over with its own skip action.
// 跳过提示等载入报告退出、CA 标识绘制完成后才出现，并保留到交接屏，随后由启动输出的跳过按钮接替。
const skipHintVisible = computed(() => phase.value === "logo" && markStage.value === "journey");
const touchSkipVisible = computed(
  () => skipHintVisible.value || (phase.value === "handoff" && !revealing.value),
);
// The terminal menu owns the command-line field: it offers paste, which is the browser
// command a custom menu has to replace rather than drop.
// 终端菜单接管命令行输入框：它提供粘贴，这正是自定义菜单必须替代而不能丢弃的浏览器命令。
const terminalMenu = useContextMenu({
  label: () => t("contextMenu.terminal"),
  entries: () => terminalMenuEntries(session, terminalActions, t, anchor.value),
  sharedEntries: () => preferenceMenuEntries(t, theme.value, locale.value),
  keepNativeMenu: () => false,
  select: (id, _target, point) => {
    if (applyPreferenceRow(id, { setTheme, setLocale }, point)) return undefined;
    if (id === "paste") {
      return readClipboard().then((text) => {
        if (!text) return t("contextMenu.pasteFailed");
        terminalActions.insertText(text);
        return undefined;
      });
    }
    const copied = runTerminalMenuAction(id, session, terminalActions, anchor.value);
    if (copied === undefined) return undefined;
    return copyText(copied).then((ok) =>
      ok ? t("contextMenu.copied") : t("contextMenu.copyFailed"),
    );
  },
});
const titleMenu = useTitleMenu(
  () => SITE.brand.portalName,
  () => subtitleLine.value,
  () => void session.execute("xca intro"),
);
// The anchor feeds the intro presentation, the menu listeners and the focus target.
// 锚点同时提供入场编排、菜单监听与焦点目标。
const bindTerminalRegion: RegionRef = (instance) => {
  anchor.value = instance instanceof HTMLElement ? instance : null;
  terminalMenu.regionRef(instance);
};
const bindTerminal: VNodeRef = (instance) => {
  terminalRef.value = instance as InstanceType<typeof TerminalHost> | null;
};
const bindIntroMark: VNodeRef = (instance) => {
  markRef.value = instance as InstanceType<typeof CaIntroMark> | null;
};
const bindSubtitle: VNodeRef = (instance) => {
  subtitleRoot.value = instance instanceof HTMLElement ? instance : null;
};
function engageTerminal() {
  if (terminalEngaged.value || phase.value !== "ready") return;
  terminalEngaged.value = true;
}
function resumeTitleOutsideTerminal(event: PointerEvent) {
  if (
    !terminalEngaged.value ||
    phase.value !== "ready" ||
    (event.target instanceof Node && anchor.value?.contains(event.target))
  )
    return;
  terminalEngaged.value = false;
}
function onTerminalKeydown(event: KeyboardEvent) {
  // Escape skips the intro and Tab traverses the UI; neither signals interest.
  // Escape 跳过开场，Tab 切换界面焦点。两者都不算开始使用终端。
  if (event.key !== "Escape" && event.key !== "Tab") engageTerminal();
}
const services: TerminalServices = {
  getLocale: () => locale.value,
  navigate: async (path) => {
    await navigateTo(path);
  },
  getTheme: () => theme.value,
  setTheme: (value) => setTheme(value),
  replayIntro: () => {
    void nextTick().then(() => startIntro({ explicit: true }));
  },
};
const session = markRaw(useTerminalSession(services));
const { arrival, cancel, cancelFailed, resumeAfterLogin } = useOidcLogin(session);
let terminalArrival = false;
let terminalFocusFrame = 0;
let activating = false;
const invitationNotice = ref<MessageKey>();

function targetsTerminal() {
  return (
    route.hash === `#${TERMINAL_ANCHOR}` || $invitationLink?.value !== undefined || !!arrival.value
  );
}

function invitationInterrupted(snapshot: AuthSnapshot): MessageKey {
  return snapshot.identity ? "auth.invitationSignedIn" : "auth.invitationRestart";
}

async function focusTerminalArrival() {
  const host = terminalRef.value;
  if (!targetsTerminal() || phase.value !== "ready" || !host) return;
  const link = $invitationLink.value;
  if (link === undefined) {
    if (session.running) return;
    if (!session.draft) host.insertText("login");
    else host.focusInput();
    return;
  }
  if (activating) return;
  if (!link) invitationNotice.value = "auth.invitationMalformed";
  else if (!link.pending)
    invitationNotice.value = invitationInterrupted(getAuthClient().getSnapshot());
  else if (session.running || session.application) invitationNotice.value = "auth.invitationBusy";
  else {
    // Only run the fixed command, never a draft or any text from the URL.
    // 只执行固定命令，不执行输入草稿或链接中的文本。
    engageTerminal();
    anchor.value?.scrollIntoView({ block: "center", behavior: "instant" });
    activating = true;
    await session.execute("login");
    activating = false;
  }
  link?.clear();
  if ($invitationLink.value === link) $invitationLink.value = undefined;
}

watch(
  [() => route.hash, phase, terminalRef, () => $invitationLink?.value, arrival],
  ([, stage, host, link, flow], [, , , previousLink, previousFlow]) => {
    if (!targetsTerminal()) {
      terminalArrival = false;
      return;
    }
    if (link !== previousLink || flow !== previousFlow) terminalArrival = false;
    if (stage !== "ready" || !host || terminalArrival) return;
    terminalArrival = true;
    window.cancelAnimationFrame(terminalFocusFrame);
    terminalFocusFrame = window.requestAnimationFrame(() => {
      // Let Nuxt replace the outgoing focused link before moving focus to the prompt.
      // 先等页面撤掉原来的链接，再将焦点移到命令行。
      terminalFocusFrame = window.requestAnimationFrame(focusTerminalArrival);
    });
  },
  { flush: "post" },
);
let stopAuth: (() => void) | undefined;
let unsubscribeAuth: (() => void) | undefined;

onMounted(() => {
  restoreTerminalOnMount(session);
  const auth = getAuthClient();
  services.auth = resumeAfterLogin(
    createTerminalAuth(auth, () => $invitationLink.value ?? undefined),
  );
  const syncAuth = (snapshot: AuthSnapshot) => {
    $invitationLink.value?.sync(snapshot);
    if (
      activating &&
      session.interaction &&
      (snapshot.identity || snapshot.needsReconciliation || snapshot.status === "error")
    ) {
      session.cancel();
      invitationNotice.value = invitationInterrupted(snapshot);
    }
    if (snapshot.status === "authenticated" || snapshot.status === "guest")
      session.syncIdentity(snapshot.identity);
  };
  unsubscribeAuth = auth.subscribe(syncAuth);
  syncAuth(auth.getSnapshot());
  stopAuth = auth.start();
  watch(
    [$invitationLink, arrival],
    ([link], [previous]) => {
      if (link !== previous) {
        previous?.clear();
        if (activating) session.cancel();
        if (link !== undefined) invitationNotice.value = undefined;
      }
      link?.sync(auth.getSnapshot());
      if (targetsTerminal() && phase.value !== "ready") skipIntro();
    },
    { immediate: true, flush: "sync" },
  );
  document.addEventListener("pointerdown", resumeTitleOutsideTerminal);
});
onBeforeRouteLeave(() => {
  $invitationLink.value = undefined;
});
onBeforeUnmount(() => {
  $invitationLink.value = undefined;
  window.cancelAnimationFrame(terminalFocusFrame);
  unsubscribeAuth?.();
  stopAuth?.();
  document.removeEventListener("pointerdown", resumeTitleOutsideTerminal);
});
</script>

<template>
  <section
    class="xca-terminal-hero page-container"
    :class="{
      'xca-terminal-hero--intro': phase !== 'ready',
      'xca-terminal-hero--logo': phase === 'logo',
      'xca-terminal-hero--boot': phase === 'boot',
      'xca-terminal-hero--branding': phase === 'brand',
      'xca-terminal-hero--docking': revealing,
      'xca-terminal-hero--revealing': revealing,
      'xca-terminal-hero--focused': expanded,
      'xca-terminal-hero--en': locale === 'en',
    }"
    aria-labelledby="xca-terminal-title"
  >
    <div v-if="phase !== 'ready'" class="xca-terminal-hero__intro-backdrop" aria-hidden="true" />
    <IntroSkipHint :visible="skipHintVisible" :touch-visible="touchSkipVisible" @skip="skipIntro" />
    <CaIntroMark
      v-if="introScene"
      :ref="bindIntroMark"
      :preparing="caPreparing"
      :flat="introScene === 'flat'"
    />
    <TerminalFocusBackdrop
      :expanded="expanded"
      :shade-active="shadeActive"
      @dismiss="toggleExpanded"
    />
    <div class="xca-terminal-hero__heading" :ref="titleMenu.regionRef">
      <HeroTitle
        :active="headingActive"
        :first-entry="fullEntry"
        @settled="headingSettled = true"
      />
      <p
        class="xca-terminal-hero__subtitle"
        :class="{ 'xca-terminal-hero__subtitle--waiting': !headingSettled }"
      >
        <span
          v-for="(value, index) in subtitleVariants"
          :key="index"
          class="xca-terminal-hero__subtitle-sizing"
          aria-hidden="true"
          >{{
            value
          }}</span
        >
        <span :ref="bindSubtitle" class="xca-terminal-subtitle">
          <span class="xca-terminal-sr-only">{{ subtitleLine }}</span>
          <span class="xca-typewriter__text xca-terminal-subtitle__text" aria-hidden="true">
            <span
              v-for="(letter, index) in subtitleLetters"
              :key="index"
              class="xca-typewriter__letter xca-terminal-subtitle__letter"
              :class="{
                'xca-typewriter__letter--visible': index < subtitleVisibleLetters,
                'xca-typewriter__letter--cursor':
                  !subtitleSettled && index === Math.max(0, subtitleVisibleLetters - 1),
                'xca-typewriter__letter--cursor-before':
                  subtitleVisibleLetters === 0 && index === 0,
                'xca-terminal-subtitle__letter--punctuation': /[，,。.!！?？;；:：]/u.test(letter),
              }"
              >{{
                letter
              }}</span
            >
            <span
              class="xca-typewriter__caret xca-terminal-subtitle__caret"
              :class="{
                'xca-typewriter__caret--hidden':
                  subtitleSettled || (subtitleVisibleLetters === 0 && subtitlePaused),
                'xca-typewriter__caret--paused': subtitlePaused,
                'xca-typewriter__caret--ready': subtitleCursorReady,
              }"
              aria-hidden="true"
            />
          </span>
        </span>
      </p>
    </div>
    <ContextMenuHost :menu="terminalMenu" />
    <ContextMenuHost :menu="titleMenu" />
    <UiToast
      v-if="invitationNotice"
      :open="true"
      :message="t(invitationNotice)"
      :dismiss-label="t('contextMenu.dismiss')"
      :duration="0"
      @update:open="invitationNotice = undefined"
    />
    <UiToast
      v-if="cancelFailed"
      v-model:open="cancelFailed"
      :message="t('oidc.cancelFailed')"
      :dismiss-label="t('contextMenu.dismiss')"
      :duration="0"
    />
    <section
      :id="TERMINAL_ANCHOR"
      :aria-label="t('terminal.label')"
      class="xca-terminal-anchor"
      :ref="bindTerminalRegion"
      @pointerdown="engageTerminal"
      @keydown="onTerminalKeydown"
      @input="engageTerminal"
    >
      <TerminalHost
        :ref="bindTerminal"
        :session="session"
        :intro="phase !== 'ready'"
        :intro-stage="phase"
        :projected="introScene === 'spatial' && !revealing"
        :boot-lines="bootLines"
        :boot-progress="bootProgress"
        :banner-rows-visible="bannerRowsVisible"
        :banner-caption-lines="bannerCaptionLines"
        :expanded="expanded"
        :engaged="terminalEngaged"
        @skip="skipIntro"
        @expand="toggleExpanded"
      >
        <template #actions>
          <UiButton
            v-if="arrival"
            type="button"
            variant="ghost"
            size="sm"
            data-testid="oidc-cancel"
            :disabled="arrival.cancelling"
            @click.stop.prevent="cancel"
            >{{
              t("oidc.cancel")
            }}</UiButton
          >
        </template>
      </TerminalHost>
    </section>
  </section>
</template>
