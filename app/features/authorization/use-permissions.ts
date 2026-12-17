import { onBeforeUnmount, onMounted, watch } from "vue";
import { getAuthClient } from "../auth/session/client";
import { PERMISSIONS_CHANGED, permissionEvents } from "../auth/session/tab-sync";
import { PermissionController } from "./controller";

export function usePermissions(accountId: () => string) {
  const auth = getAuthClient();
  const controller = new PermissionController(auth, accountId);
  let stopAuth: (() => void) | undefined;
  const invalidate = () => void controller.refresh(true);
  function foreground() {
    if (document.visibilityState === "visible") void controller.foreground();
  }
  const stop = watch(accountId, () => controller.reconcile(), { flush: "sync" });
  onMounted(() => {
    stopAuth = auth.start();
    controller.start();
    window.addEventListener("focus", foreground);
    document.addEventListener("visibilitychange", foreground);
    permissionEvents.addEventListener(PERMISSIONS_CHANGED, invalidate);
  });
  onBeforeUnmount(() => {
    stop();
    controller.dispose();
    stopAuth?.();
    window.removeEventListener("focus", foreground);
    document.removeEventListener("visibilitychange", foreground);
    permissionEvents.removeEventListener(PERMISSIONS_CHANGED, invalidate);
  });
  return controller;
}
