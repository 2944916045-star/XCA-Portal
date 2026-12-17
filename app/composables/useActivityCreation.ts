import { type Ref, watch } from "vue";
import { type ActivityDraft, activityDraft } from "~/features/activity/editor";
import { getAuthClient } from "~/features/auth/session/client";
import type { PermissionController } from "~/features/authorization/controller";
import type { MessageKey } from "~/i18n";

type Creation = {
  owner: string;
  form: ActivityDraft;
  busy: boolean;
  error: MessageKey | undefined;
};

export function useActivityCreation() {
  return useState<Creation | undefined>("activity-creation");
}

// Route changes and permission expiry can unmount the editor. Keep only unsent input,
// never an authorized activity detail or a permission grant, in this tab's memory.
// 路由切换和权限到期会卸载编辑器。标签页内存只暂存输入，不缓存活动详情和权限。
export function beginActivityCreation(current: Ref<Creation | undefined>, owner: string) {
  current.value = { owner, form: activityDraft(), busy: false, error: undefined };
  const unsubscribe = getAuthClient().subscribe(({ status, identity }) => {
    if (status === "guest" || (identity && identity.user_id !== owner)) current.value = undefined;
  });
  function warn(event: BeforeUnloadEvent) {
    event.preventDefault();
    event.returnValue = true;
  }
  const stop = watch(current.value.form, () => window.addEventListener("beforeunload", warn), {
    once: true,
    flush: "sync",
  });
  watch(
    current,
    () => {
      stop();
      unsubscribe();
      window.removeEventListener("beforeunload", warn);
    },
    { once: true, flush: "sync" },
  );
}

export function guardActivityCreation(permissions: PermissionController) {
  const current = useActivityCreation();
  watch(permissions.state, (state) => {
    if (!current.value) return;
    if (
      state.status === "denied" ||
      state.status === "unauthenticated" ||
      (state.status === "ready" &&
        (state.value.user_id !== current.value.owner ||
          !state.value.permissions.includes("activity.manage")))
    ) {
      current.value = undefined;
    }
  });
}
