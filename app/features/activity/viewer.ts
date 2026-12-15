import { onBeforeUnmount, onMounted, ref } from "vue";
import { type AuthSnapshot, getAuthClient } from "../auth/session/client";

export function useActivityViewer(reload: () => void) {
  const actor = ref<string>();
  const auth = getAuthClient();
  let unsubscribe: (() => void) | undefined;
  let disposed = false;

  function subject(snapshot: AuthSnapshot) {
    return snapshot.status === "authenticated" ? snapshot.identity?.user_id : undefined;
  }

  onMounted(async () => {
    await auth.getSession();
    if (disposed) return;
    actor.value = subject(auth.getSnapshot());
    unsubscribe = auth.subscribe((snapshot) => {
      const next = subject(snapshot);
      if (next === actor.value) return;
      actor.value = next;
      reload();
    });
    reload();
  });
  onBeforeUnmount(() => {
    disposed = true;
    unsubscribe?.();
  });
  return actor;
}
