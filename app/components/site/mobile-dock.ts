import { onBeforeUnmount, onMounted, ref } from "vue";
import { TERMINAL_ANCHOR } from "~/config/site";

const DOCK_QUERY = "(max-width: 38rem)";
const KEYBOARD_INSET = 100;

export function useMobileDock() {
  const docked = ref(false);
  const keyboardOpen = ref(false);
  let query: MediaQueryList | undefined;
  let viewport: VisualViewport | null;
  let focusFrame = 0;

  function syncKeyboard() {
    const editor = document.activeElement;
    const editingTerminal =
      editor instanceof HTMLElement &&
      editor.closest(`#${TERMINAL_ANCHOR}`) !== null &&
      (editor.isContentEditable ||
        editor.matches(
          "textarea:not(:read-only), input:not(:read-only):is(:not([type]), [type=text], [type=email], [type=password], [type=number], [type=search], [type=tel], [type=url])",
        ));
    // A focused input alone is not a keyboard; ignore viewport loss due to pinch zoom.
    // 输入框聚焦不等于键盘弹出；忽略双指缩放造成的可视视口变化。
    keyboardOpen.value =
      docked.value &&
      editingTerminal &&
      viewport?.scale === 1 &&
      window.innerHeight - viewport.height >= KEYBOARD_INSET;
  }

  function syncFocus() {
    cancelAnimationFrame(focusFrame);
    focusFrame = requestAnimationFrame(syncKeyboard);
  }

  function syncBreakpoint() {
    docked.value = query?.matches ?? false;
    syncKeyboard();
  }

  onMounted(() => {
    query = window.matchMedia(DOCK_QUERY);
    viewport = window.visualViewport;
    syncBreakpoint();
    query.addEventListener("change", syncBreakpoint);
    viewport?.addEventListener("resize", syncKeyboard);
    document.addEventListener("focusin", syncFocus);
    document.addEventListener("focusout", syncFocus);
  });

  onBeforeUnmount(() => {
    query?.removeEventListener("change", syncBreakpoint);
    viewport?.removeEventListener("resize", syncKeyboard);
    document.removeEventListener("focusin", syncFocus);
    document.removeEventListener("focusout", syncFocus);
    cancelAnimationFrame(focusFrame);
  });

  return { docked, keyboardOpen };
}
