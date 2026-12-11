import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { type AuthSnapshot, getAuthClient } from "~/features/auth/session/client";

/**
 * Subscribe one component to the shared session snapshot. The client counts its users, so
 * several components may read the same session without starting extra queries.
 * 让单个组件订阅共享会话快照。客户端对使用者计数，多个组件可读取同一会话而不触发额外查询。
 */
export function useAuthStatus() {
  const status = ref<AuthSnapshot["status"]>("unknown");
  let unsubscribe: (() => void) | undefined;
  let stop: (() => void) | undefined;

  onMounted(() => {
    const auth = getAuthClient();
    status.value = auth.getSnapshot().status;
    unsubscribe = auth.subscribe((snapshot) => {
      status.value = snapshot.status;
    });
    stop = auth.start();
  });

  onBeforeUnmount(() => {
    unsubscribe?.();
    stop?.();
  });

  return { status, authenticated: computed(() => status.value === "authenticated") };
}
