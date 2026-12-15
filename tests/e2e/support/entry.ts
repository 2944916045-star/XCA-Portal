import type { BrowserContext, Page } from "@playwright/test";

const prepared = new WeakSet<BrowserContext>();

// Activate the notice's own button on each document, without moving the pointer or dismissing other dialogs.
// 每次加载文档时使用预览说明自身的按钮，避免移动指针或关闭其他对话框。
export async function acknowledgePreview({ context }: { context: BrowserContext }) {
  if (prepared.has(context)) return;
  await context.addInitScript(() => {
    function dismiss(event: Event) {
      const dialog = event.target;
      if (!(dialog instanceof HTMLDialogElement) || !dialog.open) return;
      const button = dialog.querySelector<HTMLButtonElement>('[data-testid="preview-dismiss"]');
      if (!button) return;
      document.removeEventListener("toggle", dismiss, true);
      button.click();
    }
    document.addEventListener("toggle", dismiss, true);
  });
  prepared.add(context);
}

/**
 * Start the document in the brief entry that a later navigation in the same session uses.
 * The long scene is covered by the intro specs; functional specs only need a ready terminal,
 * and every extra second of choreography costs a software-rendered runner several more.
 * 让文档走会话内后续导航的短入场。长场景由入场专项用例覆盖，功能用例只需要就绪终端；
 * 而编排每多一秒，软件渲染的运行器就要多花数秒。
 */
export async function useBriefEntry(page: Page): Promise<void> {
  await acknowledgePreview({ context: page.context() });
  await page.addInitScript(() => {
    try {
      sessionStorage.setItem("xca-intro-session", "1");
    } catch {
      // Unavailable storage keeps the full entry for this document.
      // 存储不可用时该文档仍走完整入场。
    }
  });
}
